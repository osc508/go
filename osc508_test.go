package osc508

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// fake is a transport the test plays the terminal through.
type fake struct {
	events func(Event)
	sent   []Message
	err    error
}

func (f *fake) Start(events func(Event)) { f.events = events }
func (f *fake) Close() error             { return nil }
func (f *fake) Send(m Message) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, m)
	return nil
}

type gotUpdate struct {
	Seq   uint64
	Full  bool
	Root  uint32
	Focus uint32
	Nodes []map[string]any
}

// take returns the updates sent since the last call.
func (f *fake) take(t *testing.T) []gotUpdate {
	t.Helper()
	var out []gotUpdate
	for _, m := range f.sent {
		if m.Kind != MessageUpdate {
			continue
		}
		var u gotUpdate
		if err := json.Unmarshal(m.JSON, &u); err != nil {
			t.Fatal(err)
		}
		if u.Full != m.Full {
			t.Fatal("message and payload disagree about full")
		}
		out = append(out, u)
	}
	f.sent = nil
	return out
}

func connected(t *testing.T, options Options) (*Client, *fake) {
	t.Helper()
	f := &fake{}
	c := New(f, options)
	c.Start()
	f.events(Event{Kind: EventConnected})
	f.events(Event{Kind: EventDemand})
	return c, f
}

func list(focus string, items ...string) Tree {
	box := &Element{Key: "list", Role: RoleListbox, Label: "Files"}
	for _, item := range items {
		box.Children = append(box.Children, &Element{
			Key: item, Role: RoleOption, Label: item, Selected: StateOf(item == focus), Actions: []ActionName{Click},
		})
	}
	return Tree{Root: &Element{Key: "app", Role: RoleGroup, Children: []*Element{box}}, Focus: focus}
}

func publish(t *testing.T, c *Client, tree Tree) {
	t.Helper()
	if err := c.Publish(tree); err != nil {
		t.Fatal(err)
	}
}

func TestUpdates(t *testing.T) {
	demands := 0
	c, f := connected(t, Options{Name: "x", OnDemand: func() { demands++ }})
	if demands != 1 || !c.Wanted() || f.sent[0].Kind != MessageEnable {
		t.Fatal("no session")
	}
	publish(t, c, list("a", "a", "b", "c"))
	first := f.take(t)
	if len(first) != 1 || !first[0].Full || first[0].Seq != 1 || len(first[0].Nodes) != 5 {
		t.Fatalf("%+v", first)
	}

	publish(t, c, list("a", "a", "b", "c"))
	if got := f.take(t); len(got) != 0 {
		t.Fatalf("sent an unchanged tree: %+v", got)
	}

	// Only the two options whose selection changed.
	publish(t, c, list("b", "a", "b", "c"))
	second := f.take(t)
	if len(second) != 1 || second[0].Full || second[0].Seq != 2 || len(second[0].Nodes) != 2 || second[0].Focus == 0 {
		t.Fatalf("%+v", second)
	}

	// Removing one changes only its parent, and the others keep their ids.
	publish(t, c, list("b", "b", "c"))
	third := f.take(t)
	if len(third) != 1 || len(third[0].Nodes) != 1 || third[0].Nodes[0]["role"] != "listbox" {
		t.Fatalf("%+v", third)
	}

	// A demand gets a full tree even though nothing changed.
	f.events(Event{Kind: EventDemand})
	publish(t, c, list("b", "b", "c"))
	if got := f.take(t); len(got) != 1 || !got[0].Full || got[0].Seq != 4 {
		t.Fatalf("%+v", got)
	}

	f.events(Event{Kind: EventIdle})
	publish(t, c, list("c", "b", "c"))
	if got := f.take(t); c.Wanted() || len(got) != 0 {
		t.Fatal("sent to an idle terminal")
	}
}

func TestBoundsAndRegion(t *testing.T) {
	c, f := connected(t, Options{Name: "x"})
	tree := list("a", "a")
	tree.Root.Children[0].Children[0].Bounds = &Bounds{2, 1, 10, 1}
	zero := 0
	tree.Region = &Region{Rows: 5, Cursor: &zero}
	publish(t, c, tree)
	if len(f.sent) != 2 || !strings.Contains(string(f.sent[1].JSON), `"region":{"rows":5,"cursor":0}`) ||
		!strings.Contains(string(f.sent[1].JSON), `"bounds":[2,1,10,1]`) {
		t.Fatalf("%s", f.sent[len(f.sent)-1].JSON)
	}
	f.take(t)

	tree.Root.Children[0].Children[0].Bounds = &Bounds{2, 2, 10, 1}
	tree.Region = &Region{Rows: 5}
	publish(t, c, tree)
	got := string(f.sent[0].JSON)
	if !strings.Contains(got, `"region":{"rows":5}`) || !strings.Contains(got, `"bounds":[2,2,10,1]`) {
		t.Fatalf("%s", got)
	}
}

func TestOnlyFullUpdatesAfterRepeatedResyncs(t *testing.T) {
	c, f := connected(t, Options{})
	for i := range resyncsBeforeFull {
		publish(t, c, list("a", "a", "b", "c"))
		publish(t, c, list("b", "a", "b", "c"))
		if got := f.take(t); got[1].Full {
			t.Fatalf("full only, after %d resyncs", i)
		}
		f.events(Event{Kind: EventDemand}) // a consumer attaching doesn't count
		publish(t, c, list("a", "a", "b", "c"))
		if got := f.take(t); len(got) != 1 || !got[0].Full {
			t.Fatalf("%+v", got)
		}
		publish(t, c, list("b", "a", "b", "c"))
		f.take(t)
		f.events(Event{Kind: EventDemand, Resync: true})
	}
	publish(t, c, list("a", "a", "b", "c"))
	publish(t, c, list("b", "a", "b", "c"))
	publish(t, c, list("b", "a", "b", "c"))
	if got := f.take(t); len(got) != 2 || !got[1].Full {
		t.Fatalf("%+v", got)
	}
}

func TestActions(t *testing.T) {
	var got []Action
	c, f := connected(t, Options{OnAction: func(a Action) { got = append(got, a) }})
	publish(t, c, list("a", "a", "b"))
	id := f.take(t)[0].Nodes[3]["id"].(float64)
	f.events(Event{Kind: EventAction, Node: uint32(id), Action: Action{Name: Click}})
	f.events(Event{Kind: EventAction, Node: uint32(id), Action: Action{Name: Expand}}) // not offered
	f.events(Event{Kind: EventAction, Node: 999, Action: Action{Name: Click}})
	if len(got) != 1 || got[0].Key != "b" || got[0].Name != Click {
		t.Fatalf("%+v", got)
	}
}

func TestSuspend(t *testing.T) {
	c, f := connected(t, Options{})
	publish(t, c, list("a", "a"))
	c.Suspend()
	if f.sent[len(f.sent)-1].Kind != MessageDisable || c.Wanted() {
		t.Fatal("not suspended")
	}
	f.sent = nil
	f.events(Event{Kind: EventDemand})
	publish(t, c, list("a", "a"))
	if c.Wanted() || len(f.sent) != 0 {
		t.Fatal("sent while suspended")
	}
	c.Resume()
	f.events(Event{Kind: EventDemand})
	publish(t, c, list("a", "a"))
	if len(f.sent) != 2 || f.sent[0].Kind != MessageEnable || !f.sent[1].Full {
		t.Fatalf("%+v", f.sent)
	}
}

func TestLimits(t *testing.T) {
	c, f := connected(t, Options{})
	if err := c.Publish(Tree{}); !errors.Is(err, ErrNoRoot) {
		t.Fatal(err)
	}
	deep := &Element{}
	for range maxDepth {
		deep = &Element{Children: []*Element{deep}}
	}
	if err := c.Publish(Tree{Root: deep}); !errors.Is(err, ErrTooDeep) {
		t.Fatal(err)
	}
	wide := &Element{Children: make([]*Element, maxChildren+1)}
	if err := c.Publish(Tree{Root: wide}); !errors.Is(err, ErrTooManyChildren) {
		t.Fatal(err)
	}
	many := &Element{}
	for range 2000 {
		many.Children = append(many.Children, &Element{})
	}
	if err := c.Publish(Tree{Root: many}); !errors.Is(err, ErrTooManyNodes) {
		t.Fatal(err)
	}
	large := &Element{}
	for range 20 {
		large.Children = append(large.Children, &Element{Role: RoleTextbox, Value: strings.Repeat("x", maxValue)})
	}
	if err := c.Publish(Tree{Root: large}); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if got := f.take(t); len(got) != 0 {
		t.Fatal("sent a bad tree")
	}
	// None of which used up a sequence number.
	publish(t, c, list("a", "a"))
	if got := f.take(t); got[0].Seq != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestText(t *testing.T) {
	n := wire(&Element{Label: "a\x1b[31mb\nc\u009bd", Value: "x\ny"})
	if n.Label != "a [31mb c d" || n.Value != "x y" {
		t.Fatalf("%q %q", n.Label, n.Value)
	}
	if n := wire(&Element{Multiline: true, Value: "x\n\ty\r"}); n.Value != "x\n\ty " {
		t.Fatalf("%q", n.Value)
	}
	if n := wire(&Element{Label: "bad\xff"}); !utf8.ValidString(n.Label) {
		t.Fatal("not UTF-8")
	}
	if n := wire(&Element{Label: strings.Repeat("é", 1000)}); len(n.Label) > maxText || !utf8.ValidString(n.Label) || !strings.HasSuffix(n.Label, "…") {
		t.Fatalf("%d", len(n.Label))
	}
	secret := wire(&Element{Protected: true, Value: "hunter2", Selection: &Selection{7, 7}})
	if secret.Value != "" || secret.Selection != nil {
		t.Fatal("leaked")
	}
	if n := wire(&Element{Value: "héj", Selection: &Selection{-1, 9}}); *n.Selection != (Selection{0, 3}) {
		t.Fatalf("%+v", n.Selection)
	}
}

func TestDuplicateAndRelatedKeys(t *testing.T) {
	var c compiler
	got, err := c.compile(Tree{Root: &Element{Key: "r", Children: []*Element{
		{Key: "a", LabelledBy: []string{"b", "missing"}}, {Key: "a"}, {Key: "b"}, {}, nil,
	}}}, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.nodes) != 5 {
		t.Fatalf("%d nodes", len(got.nodes))
	}
	want := fmt.Sprintf(`"labelled_by":[%d]`, c.ids["b"])
	if !strings.Contains(string(got.nodes[c.ids["a"]]), want) {
		t.Fatalf("%s", got.nodes[c.ids["a"]])
	}
}

func TestStates(t *testing.T) {
	data, _ := encode(node{ID: 1, Role: RoleOption, Selected: False, Checked: Mixed, Label: "<a> & b"})
	if want := `{"id":1,"role":"option","label":"<a> & b","selected":false,"checked":"mixed"}`; string(data) != want {
		t.Fatalf("%s", data)
	}
}

func TestChunks(t *testing.T) {
	payload := []byte(`{"seq":1,"pad":"` + strings.Repeat("x", 20000) + `"}`)
	out, err := Message{Kind: MessageUpdate, JSON: payload, Full: true}.sequences(7, 4096, false)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`^t=update:f=1:i=7:n=(\d+)(:m=1)?$`)
	var joined string
	parts := bytes.SplitAfter(out, []byte("\x1b\\"))
	parts = parts[:len(parts)-1]
	for i, part := range parts {
		if len(part) > 4096 {
			t.Fatalf("chunk of %d bytes", len(part))
		}
		params, data, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(string(part), "\x1b]508;"), "\x1b\\"), ";")
		m := re.FindStringSubmatch(params)
		if m == nil || m[1] != strconv.Itoa(i) || strings.HasSuffix(params, "m=1") != (i < len(parts)-1) {
			t.Fatalf("chunk %d: %s", i, params)
		}
		joined += data
	}
	if back, err := base64.RawStdEncoding.DecodeString(joined); err != nil || !bytes.Equal(back, payload) {
		t.Fatal("didn't survive", err)
	}
}

// safeBuffer is a terminal's end of the output.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) take() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.b.String()
	s.b.Reset()
	return out
}

func TestInBand(t *testing.T) {
	value := base64.StdEncoding.EncodeToString([]byte(`{"value":"héj"}`))
	input := "j\x1b[A\x1b[?2508;2$y\x1b[?62;c" +
		"\x1b[?508;1;1;8;1024;10000;3y\x1b[?508;2;1y\x1b[<0;3;4M" +
		"\x1b[?508;4;1;2;1y\x1b[?508;4;0;9;12;300y\x1b[?508;4;0;9;99y\x1b[?508;9y" +
		"\x1b]508;t=action:node=6:do=set_value;" + value + "\x1b\\\x1b]11;rgb:0/0/0\x07\x1b[?508;3yk"
	// However it's split.
	for _, size := range []int{1, 7, len(input)} {
		var out safeBuffer
		var got []Event
		b := NewInBand(&out)
		b.TextActions = true
		b.Start(func(e Event) { got = append(got, e) })
		if out.take() != Query+"\x1b[c" {
			t.Fatal("no query")
		}
		for rest := input; rest != ""; {
			n := min(size, len(rest))
			b.Feed([]byte(rest[:n]))
			rest = rest[n:]
		}
		var kinds []EventKind
		for _, e := range got {
			kinds = append(kinds, e.Kind)
		}
		want := []EventKind{EventConnected, EventCapabilities, EventDemand, EventAction, EventAction, EventAction, EventIdle}
		if fmt.Sprint(kinds) != fmt.Sprint(want) {
			t.Fatalf("size %d: %v", size, kinds)
		}
		if got[1].Capabilities != (Capabilities{1, 8192, 1 << 20, 10000, 3}) {
			t.Fatalf("%+v", got[1].Capabilities)
		}
		if got[3].Node != 1<<16|2 || got[3].Action.Name != Click || got[4].Action.CustomID != 300 {
			t.Fatalf("%+v", got)
		}
		if !got[2].Resync {
			t.Fatal("not a resync")
		}
		if got[5].Node != 6 || got[5].Action.Value != "héj" {
			t.Fatalf("%+v", got[5])
		}
		_ = b.Send(Message{Kind: MessageEnable, Actions: true, TextActions: true})
		if s := out.take(); s != "\x1b[?2508h\x1b[?2509h\x1b[?2510h" {
			t.Fatalf("%q", s)
		}
	}
}

func TestInBandUnsupported(t *testing.T) {
	for _, answer := range []string{"\x1b[?62;c", "\x1b[?2508;0$y\x1b[?62;c", "\x1b[?2508;4$y"} {
		b := NewInBand(&safeBuffer{})
		b.Start(func(Event) { t.Error("event") })
		b.Feed([]byte(answer))
		select {
		case <-b.Decided():
		default:
			t.Fatalf("%q: undecided", answer)
		}
		if b.Supported() || !errors.Is(b.Send(Message{Kind: MessageClear}), ErrNotConnected) {
			t.Fatalf("%q", answer)
		}
	}
}

func FuzzFeed(f *testing.F) {
	f.Add([]byte("\x1b[?508;4;1;2;1y\x1b]508;t=action:node=6:do=set_value;e30\x1b\\"))
	f.Fuzz(func(t *testing.T, input []byte) {
		b := NewInBand(&safeBuffer{})
		b.Start(func(Event) {})
		b.Feed([]byte("\x1b[?2508;1$y"))
		b.Feed(input)
	})
}

// terminal is a socket server that reads one connection at a time.
type terminal struct {
	net.Listener
	path string
}

func listen(t *testing.T) terminal {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "osc508") // socket paths are short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return terminal{l, path}
}

type conn struct {
	net.Conn
	lines *bufio.Scanner
}

func (l terminal) accept(t *testing.T) conn {
	t.Helper()
	_ = l.Listener.(*net.UnixListener).SetDeadline(time.Now().Add(10 * time.Second))
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	lines := bufio.NewScanner(c)
	lines.Buffer(nil, 1<<21)
	return conn{c, lines}
}

func (c conn) read(t *testing.T) map[string]any {
	t.Helper()
	if !c.lines.Scan() {
		t.Fatal("hung up", c.lines.Err())
	}
	var line map[string]any
	if err := json.Unmarshal(c.lines.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	return line
}

func TestSocket(t *testing.T) {
	l := listen(t)
	actions := make(chan Action, 1)
	var client *Client
	client = New(NewSocketAt("app", []Multiplexer{{"zellij", "work", "3"}, {"tmux", "/t", "%1"}}, filepath.Join(filepath.Dir(l.path), "missing"), l.path), Options{
		Name:     "app",
		OnDemand: func() { _ = client.Publish(list("a", "a")) },
		OnAction: func(a Action) { actions <- a },
	})
	client.Start()
	defer client.Close()

	for range 2 { // and again after the terminal restarts
		c := l.accept(t)
		hello := c.read(t)
		if hello["t"] != "hello" || fmt.Sprint(hello["mux"]) != "[map[kind:zellij pane:3 server:work] map[kind:tmux pane:%1 server:/t]]" || hello["v"] != 1.0 {
			t.Fatalf("%v", hello)
		}
		if enable := c.read(t); enable["t"] != "enable" || enable["trees"] != true || enable["text_actions"] != true {
			t.Fatalf("%v", enable)
		}
		fmt.Fprintln(c, `{"t":"caps","v":1,"chunk":4,"msg":1024,"nodes":10000,"flags":3}`)
		fmt.Fprintln(c, `{"t":"from-the-future"}`)
		fmt.Fprintln(c, `{"t":"demand"}`)
		update := c.read(t)
		if update["t"] != "update" || update["full"] != true {
			t.Fatalf("%v", update)
		}
		fmt.Fprintf(c, `{"t":"action","node":%v,"do":"click"}`+"\n", update["focus"])
		if a := <-actions; a.Key != "a" || a.Name != Click {
			t.Fatalf("%+v", a)
		}
		c.Close()
	}
}

func TestSocketCloseSaysGoodbye(t *testing.T) {
	l := listen(t)
	client := New(NewSocketAt("app", nil, l.path), Options{})
	client.Start()
	c := l.accept(t)
	if hello := c.read(t); hello["mux"] != nil {
		t.Fatalf("%v", hello)
	}
	c.read(t)
	client.Close()
	if line := c.read(t); line["t"] != "disable" {
		t.Fatalf("%v", line)
	}
	if c.lines.Scan() {
		t.Fatal("still there")
	}
}

func TestAuto(t *testing.T) {
	l := listen(t)
	var out safeBuffer
	inBand := NewInBand(&out)
	client := New(NewAuto(inBand, NewSocketAt("app", nil, l.path)), Options{})
	client.Start()
	defer client.Close()
	inBand.Feed([]byte("\x1b[?62;c"))
	if hello := l.accept(t).read(t); hello["t"] != "hello" {
		t.Fatalf("%v", hello)
	}

	inBand = NewInBand(&out)
	client = New(NewAuto(inBand, NewSocketAt("app", nil, l.path)), Options{})
	client.Start()
	out.take()
	inBand.Feed([]byte("\x1b[?2508;2$y\x1b[?62;c"))
	if s := out.take(); s != "\x1b[?2508h" {
		t.Fatalf("%q", s)
	}
	client.Close()
	if s := out.take(); s != "\x1b[?2508l\x1b[c" {
		t.Fatalf("%q", s)
	}
}

func TestSocketStaysWithATerminalThatHangsUp(t *testing.T) {
	first, second := listen(t), listen(t)
	client := New(NewSocketAt("app", nil, first.path, second.path), Options{})
	client.Start()
	defer client.Close()
	first.accept(t).Close()
	first.accept(t).Close()
	_ = second.Listener.(*net.UnixListener).SetDeadline(time.Now().Add(50 * time.Millisecond))
	if _, err := second.Accept(); err == nil {
		t.Fatal("went on to the next terminal")
	}
}

func TestMultiplexersAndPaths(t *testing.T) {
	env := func(vars map[string]string) func(string) string { return func(k string) string { return vars[k] } }
	zellij := env(map[string]string{"ZELLIJ_PANE_ID": "4", "ZELLIJ_SESSION_NAME": "s", "OSC508_SOCKET": "/x", "HOME": "/h", "XDG_RUNTIME_DIR": "/r"})
	if got := MultiplexersFromEnv(zellij); !slices.Equal(got, []Multiplexer{{"zellij", "s", "4"}}) {
		t.Fatalf("%+v", got)
	}
	both := env(map[string]string{"ZELLIJ_PANE_ID": "4", "ZELLIJ_SESSION_NAME": "s", "TMUX": "/tmp/tmux-501/default,123,0", "TMUX_PANE": "%3"})
	if got := MultiplexersFromEnv(both); !slices.Equal(got, []Multiplexer{{"zellij", "s", "4"}, {"tmux", "/tmp/tmux-501/default", "%3"}}) {
		t.Fatalf("%+v", got)
	}
	if got := MultiplexersFromEnv(env(nil)); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if got := SocketPaths(zellij); len(got) != 2 || got[0] != "/x" {
		t.Fatalf("%v", got)
	}
}

func TestDrain(t *testing.T) {
	var out safeBuffer
	b := NewInBand(&out)
	c := New(b, Options{Name: "t"})
	c.Start()
	b.Feed([]byte("\x1b[?2508;2$y\x1b[?62;c"))
	out.take()
	done := make(chan struct{})
	go func() {
		c.Close()
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for !strings.Contains(out.String(), "\x1b[c") {
		if time.Now().After(deadline) {
			t.Fatal("no fence")
		}
		time.Sleep(time.Millisecond)
	}
	if s := out.take(); s != "\x1b[?2508l\x1b[c" {
		t.Fatalf("%q", s)
	}
	select {
	case <-done:
		t.Fatal("closed before the fence was answered")
	case <-time.After(20 * time.Millisecond):
	}
	b.Feed([]byte("\x1b[?508;2y\x1b[?62;c"))
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("still draining")
	}
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
