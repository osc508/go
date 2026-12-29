package osc508

import (
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// Options for a [Client]. Only Name is needed.
type Options struct {
	// Name is the program's display name.
	Name string
	// OnDemand is called when the terminal starts wanting trees, or needs a
	// whole one again. Draw a frame and publish its tree. It's called on the
	// goroutine that calls [Client.Feed].
	OnDemand func()
	// OnAction is called when a consumer acts on an element, on the goroutine
	// that calls [Client.Feed]. Pass the action to the program's own event
	// loop. If it's nil, the terminal isn't told that actions are welcome.
	OnAction func(Action)
	// TextActions says that OSC sequences in the program's input reach
	// [Client.Feed], and that its own input parser doesn't take them for typing.
	// If not, text actions aren't asked for (§9.3).
	TextActions bool
	// SkipQuery says that the program has asked whether the terminal supports
	// the protocol itself, and been told that it does. Start then begins the
	// session without asking again.
	SkipQuery bool
	// SkipDrain leaves draining to the program, for one that reads and drops
	// the terminal's last messages itself when a session ends (§6.6).
	SkipDrain bool
}

// resyncsBeforeFull is how many times the terminal can lose its place among
// incremental updates before the rest of the session is full ones (§8.4).
const resyncsBeforeFull = 3

// drainTimeout is how long to wait for the terminal to answer the fence sent
// when a session ends (§6.6).
const drainTimeout = time.Second

// support is what the terminal has said about the protocol.
type support uint8

const (
	supportNotAsked support = iota
	supportAsked
	supportYes
	supportNo
)

// Client is a program's side of a session. Its methods can be called from any
// goroutine, and only Suspend and Close wait for the terminal.
type Client struct {
	out     io.Writer
	options Options
	wanted  atomic.Bool

	mu      sync.Mutex
	scanner scanner
	support support
	// assumed is whether the terminal only seemed to say no, by answering a
	// fence first.
	assumed bool
	// unanswered counts the fences that the terminal hasn't answered yet, and
	// settled is closed when there are none left, if something is waiting.
	unanswered int
	settled    chan struct{}
	suspended  bool
	closed     bool
	limits     capabilities
	ids        compiler
	// sent is the tree the terminal has, or nil if it needs a full one.
	sent *compiled
	// shown is whether the terminal may have a tree, even if it needs a full one.
	shown bool
	seq   uint64
	// group is the last message's (§3.3).
	group int
	// sinceFull counts incremental updates since the last full one.
	sinceFull int
	resyncs   int
}

// New makes a client that writes to the terminal through out. Each write is one
// or more whole sequences, so out has to keep its writes whole among the
// program's own. Nothing is written until Start.
func New(out io.Writer, options Options) *Client {
	return &Client{out: out, options: options, limits: minimumCapabilities}
}

// Start asks the terminal whether it supports the protocol, unless SkipQuery is
// set. The answer comes in through Feed, and starts the session.
func (c *Client) Start() {
	c.mu.Lock()
	if c.support != supportNotAsked || c.closed {
		c.mu.Unlock()
		return
	}
	if c.options.SkipQuery {
		c.decide(supportYes)
		c.mu.Unlock()
		return
	}
	c.support = supportAsked
	c.unanswered++
	c.mu.Unlock()
	// Not locked: the terminal's answer can come back through Feed first.
	_, _ = io.WriteString(c.out, query+fence)
}

// Feed takes the program's input, which can be split anywhere, and looks for the
// terminal's messages in it. It can be called before Start. It reports whether
// the input was nothing but whole messages of the protocol's, so that a program
// that passes one sequence at a time can drop those. Others are safe to skip.
func (c *Client) Feed(input []byte) bool {
	c.mu.Lock()
	sequences, own := c.scanner.scan(input)
	c.mu.Unlock()
	for _, seq := range sequences {
		c.mu.Lock()
		call := c.receive(seq)
		c.mu.Unlock()
		if call != nil {
			call()
		}
	}
	return own
}

// receive handles a sequence from the terminal, and returns what to call about
// it once the lock is released.
func (c *Client) receive(seq sequence) func() {
	if seq.isDeviceAttributes() {
		if c.unanswered > 0 {
			c.unanswered--
		}
		c.settle()
		if c.support == supportAsked {
			c.assumed = true
			c.decide(supportNo)
		}
		return nil
	}
	if status, ok := seq.mode(modeTrees); ok {
		supported := status == 1 || status == 2
		if supported && c.support == supportNo && c.assumed {
			// The answer that seemed to mean no was to someone else's question,
			// so the one to this client's is still to come.
			c.support = supportAsked
			c.unanswered++
		}
		c.assumed = false
		if c.support == supportAsked {
			if supported {
				c.decide(supportYes)
			} else {
				c.decide(supportNo)
			}
		}
		return nil
	}
	if c.support != supportYes || c.closed || c.suspended {
		return nil
	}
	e, ok := seq.event()
	if !ok {
		return nil
	}
	switch e.kind {
	case eventCapabilities:
		c.limits = e.capabilities
	case eventDemand:
		// Only a terminal that rejected an incremental update counts against
		// them, not a consumer attaching (§8.4).
		if e.resync && c.wanted.Load() && c.sinceFull > 0 {
			c.resyncs++
		}
		// The terminal can ask again about the same one, which counts once.
		c.sinceFull = 0
		c.sent = nil
		c.wanted.Store(true)
		return c.options.OnDemand
	case eventIdle:
		c.wanted.Store(false)
		c.sent = nil
	case eventAction:
		if c.options.OnAction == nil || c.sent == nil || !c.sent.takes(e.node, e.action.Name, e.action.CustomID) {
			return nil
		}
		action := e.action
		action.Key = c.sent.keys[e.node]
		action.Value = typed(action.Value, c.sent.lines[e.node])
		return func() { c.options.OnAction(action) }
	}
	return nil
}

// decide takes the answer to the query, and starts the session if it's yes.
func (c *Client) decide(answer support) {
	c.support = answer
	if answer == supportYes && !c.suspended && !c.closed {
		c.enable()
	}
}

// Supported reports whether the terminal supports the protocol, and whether it
// has answered yet.
func (c *Client) Supported() (supported, answered bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.support == supportYes, c.support == supportYes || c.support == supportNo
}

// Wanted reports whether anything is reading trees. It's cheap, so check it
// before building one.
func (c *Client) Wanted() bool {
	return c.wanted.Load()
}

// Publish sends what has changed since the last tree. It does nothing if
// nothing has, or if no one wants trees. An error means the tree itself can't
// be sent, or the terminal can't be written to, and the terminal still has the
// last one that could.
func (c *Client) Publish(tree Tree) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.wanted.Load() {
		return nil
	}
	next, err := c.ids.compile(tree, c.limits.nodes)
	if err != nil {
		return err
	}
	var u update
	if c.sent != nil {
		var changed bool
		if u, changed = next.since(c.sent, c.seq+1); !changed {
			return nil
		}
	}
	if c.sent == nil || c.resyncs >= resyncsBeforeFull || len(u.Nodes) >= len(next.nodes) {
		u = next.full(clean(c.options.Name, maxText, false), c.seq+1)
	}
	data, err := encode(u)
	if err != nil {
		return err
	}
	if len(data) > c.limits.message {
		return ErrTooLarge
	}
	params := "t=update"
	if u.Full {
		params += ":f=1"
	}
	if err := c.send(params, data); err != nil {
		return err
	}
	c.seq++
	c.sent = next
	c.shown = true
	if u.Full {
		c.sinceFull = 0
	} else {
		c.sinceFull++
	}
	return nil
}

// Clear says that there's no tree right now, such as on a screen the program
// can't describe yet (§4). Consumers go back to the terminal's text, and the
// session goes on, so publish a tree again when there is one. It does nothing if
// the terminal has no tree, or if no one wants trees.
func (c *Client) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.wanted.Load() || !c.shown {
		return nil
	}
	if _, err := io.WriteString(c.out, clearTree(c.limits.key)); err != nil {
		return err
	}
	c.sent = nil
	c.shown = false
	c.sinceFull = 0
	return nil
}

// Announce asks for something to be said that isn't on screen as an element,
// such as "Copied to clipboard" (§4). Where it is on screen, use a status
// element. It does nothing if no one wants trees.
func (c *Client) Announce(text string, priority Priority) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.wanted.Load() {
		return nil
	}
	if priority != PriorityAssertive {
		priority = PriorityPolite
	}
	data, err := encode(struct {
		Text     string   `json:"text"`
		Priority Priority `json:"priority"`
	}{clean(text, maxText, false), priority})
	if err != nil {
		return err
	}
	return c.send("t=announce", data)
}

// send writes a message. A terminal that reads the output slowly holds up the
// program here, as it does when the program draws.
func (c *Client) send(params string, payload []byte) error {
	c.group = (c.group + 1) & 0x7fffffff
	_, err := c.out.Write(sequences(params, payload, c.group, c.limits))
	return err
}

// Suspend ends the session before the program hands the terminal to another,
// such as an editor, or stops itself (§6.4). It returns once the terminal has
// sent its last messages for the session, or after a second, so keep passing
// input to Feed until it does (§6.6).
func (c *Client) Suspend() {
	c.mu.Lock()
	ending := !c.suspended && !c.closed
	c.suspended = true
	if ending {
		c.end()
	}
	c.mu.Unlock()
	c.drain(ending)
}

// Resume starts a session again after Suspend.
func (c *Client) Resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.suspended || c.closed {
		return
	}
	c.suspended = false
	if c.support == supportYes {
		c.enable()
	}
}

// Close ends the session. Like Suspend, it waits up to a second for the
// terminal's last messages, so keep passing input to Feed until it returns
// (§6.6).
func (c *Client) Close() {
	c.mu.Lock()
	ending := !c.suspended && !c.closed
	c.closed = true
	if ending {
		c.end()
	}
	c.mu.Unlock()
	c.drain(ending)
}

func (c *Client) enable() {
	acts := c.options.OnAction != nil
	_, _ = io.WriteString(c.out, enable(acts, acts && c.options.TextActions))
}

// end resets the mode, and forgets the session, because the terminal does too.
func (c *Client) end() {
	if c.support == supportYes {
		_, _ = io.WriteString(c.out, disable)
	}
	c.wanted.Store(false)
	c.sent = nil
	c.shown = false
	c.limits = minimumCapabilities
	c.sinceFull = 0
	c.resyncs = 0
}

// settle lets drain go on once the terminal has answered every fence.
func (c *Client) settle() {
	if c.unanswered == 0 && c.settled != nil {
		close(c.settled)
		c.settled = nil
	}
}

// drain waits until the terminal has answered every fence, and so has sent
// everything it's going to send, so that none of it reaches whatever reads the
// terminal next (§6.6). ended is whether a session has just ended, which takes
// another fence.
func (c *Client) drain(ended bool) {
	if c.options.SkipDrain {
		return
	}
	c.mu.Lock()
	ended = ended && c.support == supportYes
	if ended {
		c.unanswered++
	}
	if c.unanswered == 0 {
		c.mu.Unlock()
		return
	}
	if c.settled == nil {
		c.settled = make(chan struct{})
	}
	settled := c.settled
	c.mu.Unlock()
	if ended {
		// Not locked: the answer can come back through Feed first.
		if _, err := io.WriteString(c.out, fence); err != nil {
			c.giveUp()
			return
		}
	}
	timeout := time.NewTimer(drainTimeout)
	defer timeout.Stop()
	select {
	case <-settled:
	case <-timeout.C:
		c.giveUp()
	}
}

// giveUp stops waiting for answers.
func (c *Client) giveUp() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unanswered = 0
	c.settle()
}
