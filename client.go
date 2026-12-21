package osc508

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Options for a [Client]. Only Name is needed.
type Options struct {
	// Name is the program's display name.
	Name string
	// OnDemand is called when the terminal starts wanting trees, or needs a
	// whole one again. Draw a frame and publish its tree. It's called on a
	// goroutine of the client's.
	OnDemand func()
	// OnAction is called when a consumer acts on an element, on a goroutine
	// of the client's. Pass the action to the program's own event loop. If
	// it's nil, the terminal isn't told that actions are welcome.
	OnAction func(Action)
}

// resyncsBeforeFull is how many times the terminal can lose its place among
// incremental updates before the rest of the session is full ones (§8.4).
const resyncsBeforeFull = 3

// drainTimeout is how long to wait for the terminal to answer the fence sent
// when a session ends (§6.6).
const drainTimeout = time.Second

// drainer is a transport whose terminal can send things to the program's input
// that the next reader of it mustn't get (§6.6). [InBand] and [Auto] are.
type drainer interface {
	Drain(timeout time.Duration)
}

// Client is a program's side of a session. Its methods can be called from any
// goroutine, and none of them wait for the terminal.
type Client struct {
	transport Transport
	options   Options
	wanted    atomic.Bool

	mu        sync.Mutex
	connected bool
	suspended bool
	closed    bool
	limits    Capabilities
	ids       compiler
	// sent is the tree the terminal has, or nil if it needs a full one.
	sent *compiled
	seq  uint64
	// sinceFull counts incremental updates since the last full one.
	sinceFull int
	resyncs   int
}

// New makes a client. It does nothing until Start.
func New(transport Transport, options Options) *Client {
	return &Client{transport: transport, options: options, limits: minimumCapabilities()}
}

// Start begins looking for a terminal.
func (c *Client) Start() {
	c.transport.Start(c.event)
}

// Wanted reports whether anything is reading trees. It's cheap, so check it
// before building one.
func (c *Client) Wanted() bool {
	return c.wanted.Load()
}

// Publish sends what has changed since the last tree. It does nothing if
// nothing has, or if no one wants trees. An error means the tree itself can't
// be sent, and the terminal still has the last one that could.
func (c *Client) Publish(tree Tree) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.wanted.Load() {
		return nil
	}
	next, err := c.ids.compile(tree, c.limits.Nodes)
	if err != nil {
		return err
	}
	var u update
	if c.sent != nil && c.resyncs < resyncsBeforeFull {
		var changed bool
		if u, changed = next.since(c.sent, c.seq+1); !changed {
			return nil
		}
	} else if c.sent != nil {
		if _, changed := next.since(c.sent, 0); !changed {
			return nil
		}
	}
	if u.Seq == 0 || len(u.Nodes) >= len(next.nodes) {
		u = next.full(clean(c.options.Name, maxText, false), c.seq+1)
	}
	data, err := encode(u)
	if err != nil {
		return err
	}
	if len(data) > c.limits.Message {
		return ErrTooLarge
	}
	if err := c.transport.Send(Message{Kind: MessageUpdate, JSON: data, Full: u.Full}); err != nil {
		if errors.Is(err, ErrNotConnected) {
			return nil // EventDisconnected is on its way
		}
		return err
	}
	c.seq++
	c.sent = next
	if u.Full {
		c.sinceFull = 0
	} else {
		c.sinceFull++
	}
	return nil
}

// Announce asks for something to be said that isn't on screen as an element,
// such as "Copied to clipboard". Where it is on screen, use a status element.
func (c *Client) Announce(text string, live Live) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.wanted.Load() {
		return nil
	}
	if live != LiveAssertive {
		live = LivePolite
	}
	data, err := encode(struct {
		Text     string `json:"text"`
		Priority Live   `json:"priority"`
	}{clean(text, maxText, false), live})
	if err != nil {
		return err
	}
	return c.transport.Send(Message{Kind: MessageAnnounce, JSON: data})
}

// Suspend ends the session before the program hands the terminal to another,
// such as an editor, or stops itself (§6.4). It returns once the terminal has
// sent its last messages for the session, or after a second, so keep passing
// input to [InBand.Feed] until it does (§6.6).
func (c *Client) Suspend() {
	c.mu.Lock()
	if c.suspended || c.closed {
		c.mu.Unlock()
		return
	}
	c.suspended = true
	if c.connected {
		_ = c.transport.Send(Message{Kind: MessageDisable})
	}
	c.reset()
	c.mu.Unlock()
	c.drain()
}

// Resume starts a session again after Suspend.
func (c *Client) Resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.suspended {
		return
	}
	c.suspended = false
	if c.connected {
		c.enable()
	}
}

// Close ends the session. Like [Client.Suspend], it waits up to a second for
// the terminal's last messages, so keep passing input to [InBand.Feed] until it
// returns (§6.6).
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	suspended := c.suspended
	if c.connected && !suspended {
		_ = c.transport.Send(Message{Kind: MessageDisable})
	}
	c.reset()
	c.mu.Unlock()
	if !suspended {
		c.drain()
	}
	return c.transport.Close()
}

// drain reads and drops what the terminal sent for the session that has just
// ended. Not locked: what it waits for comes back through the client's events.
func (c *Client) drain() {
	if d, ok := c.transport.(drainer); ok {
		d.Drain(drainTimeout)
	}
}

// reset forgets the session, because the terminal has too.
func (c *Client) reset() {
	c.wanted.Store(false)
	c.sent = nil
	c.sinceFull = 0
	c.resyncs = 0
}

func (c *Client) enable() {
	acts := c.options.OnAction != nil
	_ = c.transport.Send(Message{Kind: MessageEnable, Actions: acts, TextActions: acts})
}

func (c *Client) event(e Event) {
	if action, ok := c.apply(e); ok {
		c.options.OnAction(action)
	} else if e.Kind == EventDemand && c.options.OnDemand != nil && c.wanted.Load() {
		c.options.OnDemand()
	}
}

// apply updates the session, and returns the action if there's one to pass on.
func (c *Client) apply(e Event) (Action, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Action{}, false
	}
	switch e.Kind {
	case EventConnected:
		c.connected = true
		c.reset()
		c.limits = minimumCapabilities()
		if !c.suspended {
			c.enable()
		}
	case EventDisconnected:
		c.connected = false
		c.reset()
	case EventCapabilities:
		c.limits = e.Capabilities
	case EventDemand:
		if c.suspended {
			break
		}
		// Only a terminal that rejected an incremental update counts against
		// them, not a consumer attaching (§8.4).
		if e.Resync && c.wanted.Load() && c.sinceFull > 0 {
			c.resyncs++
		}
		c.sent = nil
		c.wanted.Store(true)
	case EventIdle:
		c.wanted.Store(false)
		c.sent = nil
	case EventAction:
		if c.options.OnAction == nil || c.sent == nil || !c.sent.takes(e.Node, e.Action.Name, e.Action.CustomID) {
			break
		}
		action := e.Action
		action.Key = c.sent.keys[e.Node]
		return action, true
	}
	return Action{}, false
}
