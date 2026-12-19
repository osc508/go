package osc508

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"
)

// SocketEnv names the terminal's socket.
const SocketEnv = "OSC508_SOCKET"

// ErrNotConnected means there's no terminal to send to at the moment.
var ErrNotConnected = errors.New("osc508: not connected")

const (
	dialTimeout  = time.Second
	writeTimeout = 5 * time.Second
	// How long to leave between attempts to connect. A terminal may be
	// started, or restarted, long after the program in a multiplexer.
	minRetry = 2 * time.Second
	maxRetry = 30 * time.Second
	// Messages waiting for a terminal that isn't reading. Past this the
	// connection is dropped, and the next one starts from a full tree.
	queueLength = 64
	// How long Close waits for what's queued to be written.
	closeTimeout = 250 * time.Millisecond
)

// Pane is where the program is running, for terminals that show it through a
// multiplexer (§10).
type Pane struct {
	Mux     string `json:"mux,omitzero"`
	Session string `json:"session,omitzero"`
	ID      string `json:"pane,omitzero"`
}

// PaneFromEnv finds the multiplexer pane the program is in, if any. tmux comes
// first because inside tmux inside zellij both sets of variables are there,
// and the reverse is rarer: there's no telling them apart.
func PaneFromEnv(getenv func(string) string) Pane {
	if tmux := getenv("TMUX"); tmux != "" {
		return Pane{"tmux", tmux, getenv("TMUX_PANE")}
	}
	if pane := getenv("ZELLIJ_PANE_ID"); pane != "" {
		return Pane{"zellij", getenv("ZELLIJ_SESSION_NAME"), pane}
	}
	return Pane{}
}

// SocketPaths lists where the terminal's socket may be, best first. A
// long-lived multiplexer can pass on a variable from a terminal that has since
// gone, so the well-known path is there even when the variable is set.
func SocketPaths(getenv func(string) string) []string {
	var paths []string
	if path := getenv(SocketEnv); path != "" {
		paths = append(paths, path)
	}
	switch dir := getenv("XDG_RUNTIME_DIR"); {
	case runtime.GOOS == "darwin":
		if home := getenv("HOME"); home != "" {
			paths = append(paths, filepath.Join(home, "Library/Application Support/osc508/socket"))
		}
	case runtime.GOOS == "windows":
	case dir != "":
		paths = append(paths, filepath.Join(dir, "osc508", "socket"))
	default:
		paths = append(paths, filepath.Join("/tmp", "osc508-"+strconv.Itoa(os.Getuid()), "socket"))
	}
	return paths
}

// Socket carries messages as JSON lines over a Unix socket (§10). It keeps
// trying to connect for as long as it's open.
type Socket struct {
	name  string
	paths []string
	pane  Pane

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu    sync.Mutex
	queue chan []byte // nil when not connected
	conn  net.Conn
	// written is closed when the current connection's writer has finished.
	written chan struct{}
}

// NewSocket makes a transport for the socket and pane the environment names.
func NewSocket(name string) *Socket {
	return NewSocketAt(name, PaneFromEnv(os.Getenv), SocketPaths(os.Getenv)...)
}

// NewSocketAt makes a transport for a particular pane and places to look.
func NewSocketAt(name string, pane Pane, paths ...string) *Socket {
	ctx, cancel := context.WithCancel(context.Background())
	return &Socket{name: name, paths: paths, pane: pane, ctx: ctx, cancel: cancel}
}

func (s *Socket) Start(events func(Event)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil || s.ctx.Err() != nil {
		return
	}
	s.done = make(chan struct{})
	go s.run(events, s.done)
}

func (s *Socket) run(events func(Event), done chan struct{}) {
	defer close(done)
	if len(s.paths) == 0 {
		return
	}
	retry := minRetry
	for {
		for _, path := range s.paths {
			if s.session(path, events) {
				// A terminal that answered is worth coming straight back to.
				retry = minRetry
				break
			}
		}
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(retry):
		}
		retry = min(retry*2, maxRetry)
	}
}

// session is one connection, from start to finish. It reports whether the
// terminal accepted the program: one that doesn't show its pane hangs up.
func (s *Socket) session(path string, events func(Event)) bool {
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(s.ctx, "unix", path)
	if err != nil {
		return false
	}
	queue, written := make(chan []byte, queueLength), make(chan struct{})
	hello, _ := encode(struct {
		Type    string `json:"t"`
		Version int    `json:"v"`
		Name    string `json:"name"`
		PID     int    `json:"pid"`
		Pane
	}{"hello", Version, s.name, os.Getpid(), s.pane})
	queue <- append(hello, '\n')

	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		conn.Close()
		return false
	}
	s.queue, s.conn, s.written = queue, conn, written
	s.mu.Unlock()

	go func() {
		defer close(written)
		for line := range queue {
			_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if _, err := conn.Write(line); err != nil {
				conn.Close() // ends the read below
				for range queue {
				}
				return
			}
		}
	}()

	events(Event{Kind: EventConnected})
	accepted := false
	lines := bufio.NewScanner(conn)
	lines.Buffer(nil, 1024*1024)
	for lines.Scan() {
		if event, ok := parseLine(lines.Bytes()); ok {
			accepted = accepted || event.Kind == EventCapabilities
			events(event)
		}
	}
	s.hangUp(queue)
	conn.Close()
	<-written
	events(Event{Kind: EventDisconnected})
	return accepted
}

// hangUp stops anything more being queued.
func (s *Socket) hangUp(queue chan []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queue == queue {
		s.queue = nil
		close(queue)
	}
}

func (s *Socket) Send(m Message) error {
	line, err := m.line()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queue == nil {
		return ErrNotConnected
	}
	select {
	case s.queue <- line:
		return nil
	default:
		s.conn.Close()
		return ErrNotConnected
	}
}

func (s *Socket) Close() error {
	s.cancel()
	s.mu.Lock()
	done, conn, written := s.done, s.conn, s.written
	if s.queue != nil {
		close(s.queue)
		s.queue = nil
	}
	s.mu.Unlock()
	if conn != nil {
		select {
		case <-written:
		case <-time.After(closeTimeout):
		}
		conn.Close()
	}
	if done != nil {
		// Not forever: an event handler may be waiting for the caller.
		select {
		case <-done:
		case <-time.After(closeTimeout):
		}
	}
	return nil
}

// line is the message as a line of JSON.
func (m Message) line() ([]byte, error) {
	switch m.Kind {
	case MessageEnable:
		line, err := encode(struct {
			Type        string `json:"t"`
			Trees       bool   `json:"trees"`
			Actions     bool   `json:"actions"`
			TextActions bool   `json:"text_actions"`
		}{"enable", true, m.Actions, m.TextActions})
		return append(line, '\n'), err
	case MessageDisable:
		return []byte("{\"t\":\"disable\"}\n"), nil
	case MessageClear:
		return []byte("{\"t\":\"clear\"}\n"), nil
	case MessageUpdate:
		return tagged("update", m.JSON)
	case MessageAnnounce:
		return tagged("announce", m.JSON)
	}
	return nil, errors.New("osc508: unknown message")
}

// tagged adds a line's type to a payload, which is a JSON object.
func tagged(kind string, payload []byte) ([]byte, error) {
	if len(payload) < 2 || payload[0] != '{' {
		return nil, errors.New("osc508: payload isn't an object")
	}
	line := make([]byte, 0, len(payload)+len(kind)+8)
	line = append(line, `{"t":"`...)
	line = append(line, kind...)
	line = append(line, '"')
	if payload[1] != '}' {
		line = append(line, ',')
	}
	return append(append(line, payload[1:]...), '\n'), nil
}

func parseLine(line []byte) (Event, bool) {
	var in struct {
		Type    string     `json:"t"`
		Version int        `json:"v"`
		Chunk   int        `json:"chunk"`
		Message int        `json:"msg"`
		Nodes   int        `json:"nodes"`
		Flags   int        `json:"flags"`
		Node    uint32     `json:"node"`
		Do      ActionName `json:"do"`
		Data    actionData `json:"data"`
	}
	if json.Unmarshal(line, &in) != nil {
		return Event{}, false
	}
	switch in.Type {
	case "caps":
		return Event{Kind: EventCapabilities, Capabilities: capabilities(in.Version, in.Chunk, in.Message, in.Nodes, in.Flags)}, true
	case "demand":
		return Event{Kind: EventDemand}, true
	case "idle":
		return Event{Kind: EventIdle}, true
	case "action":
		return Event{Kind: EventAction, Node: in.Node, Action: in.Data.action(in.Do)}, true
	}
	return Event{}, false // from a later revision
}

// actionData is what goes with an action that isn't just a name.
type actionData struct {
	ID     int      `json:"id"`
	Value  string   `json:"value"`
	Num    *float64 `json:"num"`
	Anchor int      `json:"anchor"`
	Focus  int      `json:"focus"`
}

func (d actionData) action(name ActionName) Action {
	return Action{Name: name, CustomID: d.ID, Value: d.Value, Num: d.Num, Selection: Selection{d.Anchor, d.Focus}}
}
