package osc508

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// screen is a terminal's end of the output.
type screen struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// take returns what was written since the last call.
func (s *screen) take() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.b.Reset()
	return s.b.String()
}

const (
	yes    = "\x1b[?2508;2$y\x1b[?62;c"
	demand = "\x1b[?508;2y"
	resync = "\x1b[?508;2;1y"
	idle   = "\x1b[?508;3y"
)

type gotUpdate struct {
	Seq   uint64
	Full  bool
	Root  uint32
	Focus uint32
	Nodes []map[string]any
}

var message = regexp.MustCompile(`\x1b\]508;t=(\w+)([^;]*);([^\x1b]*)\x1b\\`)

// payloads returns the messages of a type sent since the last call.
func (s *screen) payloads(t *testing.T, kind string) []string {
	t.Helper()
	var out []string
	for _, m := range message.FindAllStringSubmatch(s.take(), -1) {
		if m[1] != kind {
			continue
		}
		data, err := base64.RawStdEncoding.DecodeString(m[3])
		if err != nil {
			t.Fatal(err)
		}
		if kind == "update" && strings.Contains(m[2], ":f=1") != strings.Contains(string(data), `"full":true`) {
			t.Fatal("parameters and payload disagree about full")
		}
		out = append(out, string(data))
	}
	return out
}

// updates returns the updates sent since the last call.
func (s *screen) updates(t *testing.T) []gotUpdate {
	t.Helper()
	var out []gotUpdate
	for _, data := range s.payloads(t, "update") {
		var u gotUpdate
		if err := json.Unmarshal([]byte(data), &u); err != nil {
			t.Fatal(err)
		}
		out = append(out, u)
	}
	return out
}

// connected is a client in a session, with a terminal that takes trees of any
// size in one sequence, and wants one.
func connected(t *testing.T, options Options) (*Client, *screen) {
	t.Helper()
	out := &screen{}
	options.SkipDrain = true
	c := New(out, options)
	c.Start()
	c.Feed([]byte(yes + "\x1b[?508;1;1;1024;256;2000;0y" + demand))
	return c, out
}

func list(focus string, items ...string) Tree {
	box := &Element{Key: "list", Role: RoleListbox, Label: "Files"}
	for _, item := range items {
		box.Children = append(box.Children, &Element{
			Key: item, Role: RoleOption, Label: item, Selected: StateOf(item == focus), Actions: []ActionName{ActionClick},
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
	if out := f.take(); demands != 1 || !c.Wanted() || out != query+fence+"\x1b[?2508h" {
		t.Fatal("no session")
	}
	publish(t, c, list("a", "a", "b", "c"))
	first := f.updates(t)
	if len(first) != 1 || !first[0].Full || first[0].Seq != 1 || len(first[0].Nodes) != 5 {
		t.Fatalf("%+v", first)
	}

	publish(t, c, list("a", "a", "b", "c"))
	if got := f.updates(t); len(got) != 0 {
		t.Fatalf("sent an unchanged tree: %+v", got)
	}

	// Only the two options whose selection changed.
	publish(t, c, list("b", "a", "b", "c"))
	second := f.updates(t)
	if len(second) != 1 || second[0].Full || second[0].Seq != 2 || len(second[0].Nodes) != 2 || second[0].Focus == 0 {
		t.Fatalf("%+v", second)
	}

	// Removing one changes only its parent, and the others keep their ids.
	publish(t, c, list("b", "b", "c"))
	third := f.updates(t)
	if len(third) != 1 || len(third[0].Nodes) != 1 || third[0].Nodes[0]["role"] != "listbox" {
		t.Fatalf("%+v", third)
	}

	// A demand gets a full tree even though nothing changed.
	c.Feed([]byte(demand))
	publish(t, c, list("b", "b", "c"))
	if got := f.updates(t); len(got) != 1 || !got[0].Full || got[0].Seq != 4 {
		t.Fatalf("%+v", got)
	}

	c.Feed([]byte(idle))
	publish(t, c, list("c", "b", "c"))
	if got := f.updates(t); c.Wanted() || len(got) != 0 {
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
	if got := f.payloads(t, "update"); len(got) != 1 || !strings.Contains(got[0], `"region":{"rows":5,"cursor":0}`) ||
		!strings.Contains(got[0], `"bounds":[2,1,10,1]`) {
		t.Fatalf("%s", got)
	}

	tree.Root.Children[0].Children[0].Bounds = &Bounds{2, 2, 10, 1}
	tree.Region = &Region{Rows: 5}
	publish(t, c, tree)
	got := f.payloads(t, "update")
	if len(got) != 1 || !strings.Contains(got[0], `"region":{"rows":5}`) || !strings.Contains(got[0], `"bounds":[2,2,10,1]`) {
		t.Fatalf("%s", got)
	}
}

func TestOnlyFullUpdatesAfterRepeatedResyncs(t *testing.T) {
	c, f := connected(t, Options{})
	for i := range resyncsBeforeFull {
		publish(t, c, list("a", "a", "b", "c"))
		publish(t, c, list("b", "a", "b", "c"))
		if got := f.updates(t); got[1].Full {
			t.Fatalf("full only, after %d resyncs", i)
		}
		c.Feed([]byte(demand)) // a consumer attaching doesn't count
		publish(t, c, list("a", "a", "b", "c"))
		if got := f.updates(t); len(got) != 1 || !got[0].Full {
			t.Fatalf("%+v", got)
		}
		publish(t, c, list("b", "a", "b", "c"))
		f.updates(t)
		c.Feed([]byte(resync))
	}
	publish(t, c, list("a", "a", "b", "c"))
	publish(t, c, list("b", "a", "b", "c"))
	publish(t, c, list("b", "a", "b", "c"))
	if got := f.updates(t); len(got) != 2 || !got[1].Full {
		t.Fatalf("%+v", got)
	}
}

func TestActions(t *testing.T) {
	var got []Action
	c, f := connected(t, Options{OnAction: func(a Action) { got = append(got, a) }})
	publish(t, c, list("a", "a", "b"))
	if id := f.updates(t)[0].Nodes[3]["id"]; id != 4.0 {
		t.Fatal(id)
	}
	c.Feed([]byte("\x1b[?508;4;0;4;1y"))
	c.Feed([]byte("\x1b[?508;4;0;4;3y")) // expand, which isn't offered
	c.Feed([]byte("\x1b[?508;4;0;999;1y"))
	if len(got) != 1 || got[0].Key != "b" || got[0].Name != ActionClick {
		t.Fatalf("%+v", got)
	}
}

func TestSuspend(t *testing.T) {
	c, f := connected(t, Options{})
	publish(t, c, list("a", "a"))
	f.take()
	c.Suspend()
	if out := f.take(); out != disable || c.Wanted() {
		t.Fatalf("not suspended: %q", out)
	}
	c.Feed([]byte(demand))
	publish(t, c, list("a", "a"))
	if out := f.take(); c.Wanted() || out != "" {
		t.Fatalf("sent while suspended: %q", out)
	}
	c.Resume()
	if out := f.take(); out != "\x1b[?2508h" {
		t.Fatalf("%q", out)
	}
	c.Feed([]byte(demand))
	publish(t, c, list("a", "a"))
	if got := f.updates(t); len(got) != 1 || !got[0].Full {
		t.Fatalf("%+v", got)
	}
}

func TestClear(t *testing.T) {
	c, f := connected(t, Options{})
	f.take()
	clears := func(want string) {
		t.Helper()
		if err := c.Clear(); err != nil {
			t.Fatal(err)
		}
		if out := f.take(); out != want {
			t.Fatalf("%q", out)
		}
	}
	clears("") // there's no tree yet
	publish(t, c, list("a", "a", "b", "c"))
	publish(t, c, list("b", "a", "b", "c"))
	f.take()
	c.Feed([]byte(demand)) // the terminal still has the old one
	clears("\x1b]508;t=clear\x1b\\")
	clears("")
	if !c.Wanted() {
		t.Fatal("the session ended")
	}
	publish(t, c, list("b", "a", "b", "c"))
	if got := f.updates(t); len(got) != 1 || !got[0].Full || got[0].Seq != 3 {
		t.Fatalf("%+v", got)
	}
	c.Feed([]byte(idle))
	clears("") // no one wants trees
	c.Suspend()
	c.Resume()
	c.Feed([]byte(demand))
	f.take()
	clears("") // a new session has none
}

func TestAnnounce(t *testing.T) {
	c, f := connected(t, Options{})
	_ = c.Announce("Copied\n2 files", 0)
	_ = c.Announce("Disk full", PriorityAssertive)
	want := []string{`{"text":"Copied 2 files","priority":"polite"}`, `{"text":"Disk full","priority":"assertive"}`}
	if got := f.payloads(t, "announce"); !slices.Equal(got, want) {
		t.Fatalf("%s", got)
	}
	c.Feed([]byte(idle))
	_ = c.Announce("Copied", PriorityPolite)
	if out := f.take(); out != "" {
		t.Fatalf("announced to no one: %q", out)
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
	if got := f.updates(t); len(got) != 0 {
		t.Fatal("sent a bad tree")
	}
	// None of which used up a sequence number.
	publish(t, c, list("a", "a"))
	if got := f.updates(t); got[0].Seq != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestText(t *testing.T) {
	n := wire(&Element{Label: "a\x1b[31mb\nc\u009bd", Value: "x\ny"})
	if n.Label != "a [31mb c d" || *n.Value != "x y" {
		t.Fatalf("%q %q", n.Label, *n.Value)
	}
	if n := wire(&Element{Multiline: true, Value: "x\n\ty\r"}); *n.Value != "x\n\ty " {
		t.Fatalf("%q", *n.Value)
	}
	if n := wire(&Element{Label: "bad\xff"}); !utf8.ValidString(n.Label) {
		t.Fatal("not UTF-8")
	}
	if n := wire(&Element{Label: strings.Repeat("é", 1000)}); len(n.Label) > maxText || !utf8.ValidString(n.Label) || !strings.HasSuffix(n.Label, "…") {
		t.Fatalf("%d", len(n.Label))
	}
	secret := wire(&Element{Secret: true, Value: "hunter2", Selection: &Selection{7, 7}})
	if secret.Value != nil || secret.Selection != nil {
		t.Fatal("leaked")
	}
	if n := wire(&Element{Role: RoleTextbox}); n.Value == nil || *n.Value != "" {
		t.Fatal("an empty field has no value")
	}
	if n := wire(&Element{Role: RoleCombobox}); n.Value != nil {
		t.Fatal("a combobox that opens a menu has a value")
	}
	if n := wire(&Element{Role: RoleCombobox, Selection: &Selection{}}); n.Value == nil || *n.Value != "" {
		t.Fatal("an empty combobox with a caret has no value")
	}
	if n := wire(&Element{Role: RoleStatus}); n.Value == nil || *n.Value != "" {
		t.Fatal("an empty status has no value")
	}
	for _, e := range []*Element{{Role: RoleStatus, Label: "3 results"}, {Role: RoleStatus, Children: []*Element{{}}}} {
		if n := wire(e); n.Value != nil {
			t.Fatal("a status with its text elsewhere has a value")
		}
	}
	if n := wire(&Element{Role: RoleButton}); n.Value != nil {
		t.Fatal("a button has a value")
	}
	if n := wire(&Element{Value: "héj", Selection: &Selection{-1, 9}}); *n.Selection != (Selection{0, 3}) {
		t.Fatalf("%+v", n.Selection)
	}
}

func TestMissingAndRelatedKeys(t *testing.T) {
	var c compiler
	tree := Tree{Root: &Element{Key: "r", Children: []*Element{
		{Key: "a", LabelledBy: []string{"b", "missing"}}, {Key: "b"}, {}, nil, {},
	}}}
	got, err := c.compile(tree, 2000)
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
	again, _ := c.compile(tree, 2000)
	if _, changed := again.since(got, 2); changed {
		t.Fatal("elements without keys didn't stay the same")
	}
}

func TestRepeatedKeys(t *testing.T) {
	var got []Action
	c, f := connected(t, Options{OnAction: func(a Action) { got = append(got, a) }})
	publish(t, c, list("a", "a", "b", "a"))
	if u := f.updates(t); len(u) != 1 || len(u[0].Nodes) != 5 || u[0].Focus != 3 {
		t.Fatalf("%+v", u)
	}
	publish(t, c, list("a", "a", "b", "a"))
	if u := f.updates(t); len(u) != 0 {
		t.Fatalf("the ids changed: %+v", u)
	}
	c.Feed([]byte("\x1b[?508;4;0;3;1y\x1b[?508;4;0;5;1y"))
	if len(got) != 2 || got[0].Key != "a" || got[1].Key != "list\x00/2" {
		t.Fatalf("%+v", got)
	}
}

func TestNumbers(t *testing.T) {
	nan, infinite, half, minus, zero := math.NaN(), math.Inf(1), 0.5, -1, 0
	c, f := connected(t, Options{})
	publish(t, c, Tree{
		Root: &Element{Role: RoleGroup, Children: []*Element{
			{Role: RoleProgressBar, Num: &nan, Min: &half, Max: &infinite, Bounds: &Bounds{-1, 2, 3, 1}},
			{Role: RoleCell, Row: &minus, Col: &zero, Pos: -1},
		}},
		Region: &Region{Rows: 3, Cursor: &minus},
	})
	got := f.payloads(t, "update")
	want := `"region":{"rows":3},"nodes":[{"id":1,"role":"group","children":[2,3]},` +
		`{"id":2,"role":"progressbar","min":0.5,"bounds":[0,2,2,1]},{"id":3,"role":"cell","col":0}]`
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Fatalf("%s", got)
	}

	// More rows than a terminal can have is no region.
	publish(t, c, Tree{Root: &Element{Role: RoleGroup}, Region: &Region{Rows: 65536}})
	if got := f.payloads(t, "update"); !strings.Contains(got[len(got)-1], `"region":null`) {
		t.Fatalf("%s", got)
	}
}

func TestSetValue(t *testing.T) {
	var got []string
	c, f := connected(t, Options{OnAction: func(a Action) { got = append(got, a.Value) }, TextActions: true})
	actions := []ActionName{ActionSetValue}
	publish(t, c, Tree{Root: &Element{Children: []*Element{
		{Role: RoleTextbox, Actions: actions}, {Role: RoleTextbox, Actions: actions, Multiline: true},
	}}})
	f.take()
	data, _ := json.Marshal(map[string]string{"value": "ls\n\t\x1b[2J\u009brm\r"})
	for id := 2; id <= 3; id++ {
		c.Feed(fmt.Appendf(nil, "\x1b]508;t=action:node=%d:do=set_value;%s\x1b\\", id, base64.RawStdEncoding.EncodeToString(data)))
	}
	if !slices.Equal(got, []string{"ls[2Jrm", "ls\n\t[2Jrm"}) {
		t.Fatalf("%q", got)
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
	out := sequences("t=update:f=1", payload, 7, capabilities{chunk: 4096, key: "12345.54321.33333"})
	re := regexp.MustCompile(`^t=update:f=1:k=12345\.54321\.33333:i=7:n=(\d+)(:m=1)?$`)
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

func TestSessionKey(t *testing.T) {
	out := &screen{}
	c := New(out, Options{Name: "x", SkipDrain: true})
	c.Start()
	c.Feed([]byte(yes + "\x1b[?508;1;1;4;1024;10000;7;12345;54321;33333y" + demand))
	out.take()
	tree := func(label string) Tree {
		return Tree{Root: &Element{Key: "root", Children: []*Element{{Key: "a", Role: RoleButton, Label: label}, {Key: "b"}, {Key: "c"}}}}
	}
	publish(t, c, tree("a"))
	publish(t, c, tree("b"))
	if err := c.Announce("hi", PriorityPolite); err != nil {
		t.Fatal(err)
	}
	if err := c.Clear(); err != nil {
		t.Fatal(err)
	}
	// The terminal starts a session over if the mode is set again.
	c.Feed([]byte("\x1b[?508;1;1;4;1024;10000;7;1;2;3y" + demand))
	long := tree("a")
	for i := range 20 {
		long.Root.Children = append(long.Root.Children, &Element{Key: strconv.Itoa(i), Label: strings.Repeat("x", 500)})
	}
	publish(t, c, long)
	written := out.take()
	for _, start := range []string{
		"t=update:f=1:k=12345.54321.33333;", "t=update:k=12345.54321.33333;", "t=announce:k=12345.54321.33333;",
		"t=clear:k=12345.54321.33333\x1b\\", "t=update:f=1:k=1.2.3:i=",
	} {
		if !strings.Contains(written, start) {
			t.Errorf("no %q", start)
		}
	}
	for _, s := range strings.SplitAfter(written, "\x1b\\") {
		if s != "" && !strings.Contains(s, ":k=") || len(s) > 4096 {
			t.Errorf("%d bytes: %.60q", len(s), s)
		}
	}
	// The next session has its own.
	c.Suspend()
	c.Resume()
	c.Feed([]byte(demand))
	out.take()
	publish(t, c, tree("a"))
	if s := out.take(); !strings.Contains(s, "t=update:f=1;") {
		t.Errorf("%.60q", s)
	}
}

func TestFeed(t *testing.T) {
	text := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	input := "j\x1b[A" + yes + "\x1b[?508;1;1;8;1024;10000;3y" + demand + "\x1b[<0;3;4M"
	actions := "\x1b[?508;4;0;2;1y\x1b[?508;4;0;2;12;300y\x1b[?508;4;0;2;99y\x1b[?508;9y" +
		"\x1b]508;t=action:node=3:do=set_value;" + text(`{"value":"héj"}`) + "\x1b\\" +
		"\x1b]508;t=action:node=3:do=set_selection;" + text(`{"anchor":1,"focus":2}`) + "\x07" +
		"\x1b]11;rgb:0/0/0\x07k"
	tree := Tree{Root: &Element{Key: "root", Children: []*Element{
		{Key: "go", Role: RoleButton, Actions: []ActionName{ActionClick}, CustomActions: []CustomAction{{ID: 300, Label: "Stage"}}},
		{Key: "query", Role: RoleSearchbox, Actions: []ActionName{ActionSetValue, ActionSetSelection}},
	}}}
	want := []Action{
		{Key: "go", Name: ActionClick},
		{Key: "go", Name: ActionCustom, CustomID: 300},
		{Key: "query", Name: ActionSetValue, Value: "héj"},
		{Key: "query", Name: ActionSetSelection, Selection: Selection{1, 2}},
	}
	// However it's split.
	for _, size := range []int{1, 7, 1000} {
		out := &screen{}
		var got []Action
		demands := 0
		c := New(out, Options{
			Name: "x", TextActions: true, SkipDrain: true,
			OnDemand: func() { demands++ },
			OnAction: func(a Action) { got = append(got, a) },
		})
		feed := func(input string) {
			for rest := input; rest != ""; {
				n := min(size, len(rest))
				if c.Feed([]byte(rest[:n])) {
					t.Fatalf("size %d: took %q for its own", size, rest[:n])
				}
				rest = rest[n:]
			}
		}
		c.Start()
		feed(input)
		if s := out.take(); s != query+fence+"\x1b[?2508h\x1b[?2509h\x1b[?2510h" {
			t.Fatalf("%q", s)
		}
		if demands != 1 || c.limits != (capabilities{chunk: 8192, message: 1 << 20, nodes: 10000}) {
			t.Fatalf("%d demands, %+v", demands, c.limits)
		}
		publish(t, c, tree)
		feed(actions)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("size %d: %+v", size, got)
		}
	}
}

func TestFeedReportsItsOwn(t *testing.T) {
	c := New(&screen{}, Options{})
	for input, own := range map[string]bool{
		demand:                         true,
		demand + idle:                  true,
		"\x1b[?2508;2$y":               true,
		"\x1b[?508;9y":                 true,
		"\x1b]508;t=x;\x1b\\":          true,
		"":                             false,
		"j":                            false,
		"j" + demand:                   false,
		demand + "j":                   false,
		demand + "\x1b":                false,
		demand + "j" + demand:          false,
		"\x1b" + demand:                false,
		"\x1b[?62;c":                   false,
		"\x1b[?2026;2$y":               false,
		"\x1b]11;rgb:0/0/0\x07":        false,
		"\x1b]508;t=x;" + "\x1b[?62;c": false,
	} {
		if got := c.Feed([]byte(input)); got != own {
			t.Errorf("%q: %v", input, got)
		}
		c.Feed([]byte("\x18"))
	}
}

func TestUnsupported(t *testing.T) {
	for _, answer := range []string{"\x1b[?62;c", "\x1b[?2508;0$y\x1b[?62;c", "\x1b[?2508;4$y\x1b[?62;c"} {
		out := &screen{}
		c := New(out, Options{OnDemand: func() { t.Error("demand") }})
		c.Start()
		if _, answered := c.Supported(); answered {
			t.Fatal("answered already")
		}
		out.take()
		c.Feed([]byte(answer + demand))
		if supported, answered := c.Supported(); supported || !answered {
			t.Fatalf("%q", answer)
		}
		publish(t, c, list("a", "a"))
		_ = c.Announce("x", PriorityPolite)
		c.Close()
		if s := out.take(); s != "" {
			t.Fatalf("%q: wrote %q", answer, s)
		}
	}
}

func TestAlreadyAsked(t *testing.T) {
	out := &screen{}
	c := New(out, Options{SkipQuery: true})
	c.Start()
	if supported, _ := c.Supported(); !supported {
		t.Fatal("no session")
	}
	if s := out.take(); s != "\x1b[?2508h" {
		t.Fatalf("%q", s)
	}
}

func FuzzFeed(f *testing.F) {
	f.Add([]byte("\x1b[?508;4;1;2;1y\x1b]508;t=action:node=6:do=set_value;e30\x1b\\"))
	f.Fuzz(func(t *testing.T, input []byte) {
		c := New(&screen{}, Options{OnAction: func(Action) {}})
		c.Start()
		c.Feed([]byte(yes))
		c.Feed(input)
	})
}

func TestDrain(t *testing.T) {
	out := &screen{}
	c := New(out, Options{Name: "t"})
	c.Start()
	c.Feed([]byte(yes))
	out.take()
	done := make(chan struct{})
	go func() {
		c.Close()
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for !strings.Contains(out.String(), fence) {
		if time.Now().After(deadline) {
			t.Fatal("no fence")
		}
		time.Sleep(time.Millisecond)
	}
	if s := out.take(); s != disable+fence {
		t.Fatalf("%q", s)
	}
	select {
	case <-done:
		t.Fatal("closed before the fence was answered")
	case <-time.After(20 * time.Millisecond):
	}
	c.Feed([]byte(demand + "\x1b[?62;c"))
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("still draining")
	}
}

// closing closes the client in the background.
func closing(c *Client) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		c.Close()
		close(done)
	}()
	return done
}

func TestDrainWaitsForEveryAnswer(t *testing.T) {
	const support, attributes = "\x1b[?2508;2$y", "\x1b[?62;c"
	for name, answers := range map[string]struct{ before, early, last string }{
		"closed before any answer":          {"", support, attributes},
		"closed before its first fence's":   {support, attributes, attributes},
		"after an answer to someone else's": {attributes + support, attributes, attributes},
	} {
		t.Run(name, func(t *testing.T) {
			out := &screen{}
			c := New(out, Options{})
			c.Start()
			c.Feed([]byte(answers.before))
			if supported, _ := c.Supported(); supported != (answers.before != "") {
				t.Fatal("supported is", supported)
			}
			done := closing(c)
			time.Sleep(20 * time.Millisecond)
			c.Feed([]byte(answers.early))
			select {
			case <-done:
				t.Fatal("closed too early")
			case <-time.After(20 * time.Millisecond):
			}
			c.Feed([]byte(answers.last))
			select {
			case <-done:
			case <-time.After(500 * time.Millisecond):
				t.Fatal("still waiting")
			}
		})
	}
}

func TestPopups(t *testing.T) {
	for popup, name := range map[Popup]string{
		PopupMenu: "menu", PopupListbox: "listbox", PopupTree: "tree", PopupGrid: "grid", PopupDialog: "dialog",
	} {
		tree := Tree{Root: &Element{Role: RoleButton, HasPopup: popup}}
		if got := Format(tree); got != "button has_popup="+name {
			t.Error(got)
		}
	}
}

func TestOrientations(t *testing.T) {
	for orientation, name := range map[Orientation]string{
		OrientationHorizontal: "horizontal", OrientationVertical: "vertical",
	} {
		tree := Tree{Root: &Element{Role: RoleRadioGroup, Orientation: orientation}}
		if got := Format(tree); got != "radiogroup orientation="+name {
			t.Error(got)
		}
	}
}

func TestFormat(t *testing.T) {
	want := `group
  listbox "Files"
    option "a" [click]
    option "b" selected [click] *`
	if got := Format(list("b", "a", "b")); got != want {
		t.Fatalf("%s", got)
	}
	secret := Format(Tree{Root: &Element{Role: RoleTextbox, Label: "Key", Value: "hunter2", Secret: true}})
	if secret != `textbox "Key" value="" secret` {
		t.Fatalf("%s", secret)
	}
	if status := Format(Tree{Root: &Element{Role: RoleStatus}}); status != `status value=""` {
		t.Fatalf("%s", status)
	}
}

func TestRepeatedDemandsForOneUpdateCountOnce(t *testing.T) {
	c, f := connected(t, Options{})
	publish(t, c, list("a", "a", "b", "c"))
	publish(t, c, list("b", "a", "b", "c"))
	for range resyncsBeforeFull + 1 {
		c.Feed([]byte(resync))
	}
	publish(t, c, list("a", "a", "b", "c"))
	publish(t, c, list("b", "a", "b", "c"))
	if got := f.updates(t); len(got) != 4 || got[3].Full {
		t.Fatalf("%+v", got)
	}
}

func TestForgetsIdsThatAreGone(t *testing.T) {
	var c compiler
	for i := range 6000 {
		if _, err := c.compile(list("", "kept", strconv.Itoa(i)), 2000); err != nil {
			t.Fatal(err)
		}
		if len(c.ids) > 4096+4*4 {
			t.Fatalf("%d ids", len(c.ids))
		}
	}
	if c.ids["app"] != 1 || c.ids["kept"] != 3 {
		t.Fatal("an element that stayed has a new id")
	}
}

func TestStopsWaitingForATerminalThatNeverAnswers(t *testing.T) {
	c := New(&screen{}, Options{})
	c.Start()
	c.Feed([]byte(yes))
	start := time.Now()
	c.Close()
	if waited := time.Since(start); waited < drainTimeout || waited > drainTimeout+5*time.Second {
		t.Fatal(waited)
	}
	c.Close() // and doesn't wait again
	if waited := time.Since(start); waited > 2*drainTimeout {
		t.Fatal(waited)
	}
}

func TestStateNames(t *testing.T) {
	for state, name := range map[State]string{Unset: "unset", False: "false", True: "true", Mixed: "mixed"} {
		if state.String() != name {
			t.Errorf("%s isn't %s", state, name)
		}
	}
}

// Every constant has a name, and numbers that aren't constants have one that
// terminals ignore.
func TestNames(t *testing.T) {
	for r := RoleGeneric; r <= RoleTooltip; r++ {
		var back Role
		if err := back.UnmarshalText([]byte(r.String())); err != nil || back != r {
			t.Errorf("%d is %q, which is %d (%v)", r, r, back, err)
		}
	}
	for a := ActionClick; a <= ActionSetSelection; a++ {
		var back ActionName
		if err := back.UnmarshalText([]byte(a.String())); err != nil || back != a {
			t.Errorf("%d is %q, which is %d (%v)", a, a, back, err)
		}
	}
	for _, text := range []string{"", "lisbox"} {
		var r Role
		if r.UnmarshalText([]byte(text)) == nil {
			t.Errorf("%q is a role", text)
		}
	}
	if got := Role(200).String(); got != "Role(200)" {
		t.Error(got)
	}
	n := wire(&Element{Actions: []ActionName{0, ActionClick}})
	if got := string(mustEncode(t, n)); got != `{"id":0,"role":"generic","actions":["click"]}` {
		t.Error(got)
	}
	if got := string(mustEncode(t, wire(&Element{Role: RoleLog, Live: LiveOff}))); !strings.Contains(got, `"live":"off"`) {
		t.Error(got)
	}
}

func mustEncode(t *testing.T, v any) []byte {
	t.Helper()
	data, err := encode(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBoundsClip(t *testing.T) {
	pane := &Bounds{10, 5, 20, 10}
	for _, test := range []struct{ from, want *Bounds }{
		{&Bounds{12, 6, 3, 1}, &Bounds{12, 6, 3, 1}},
		{&Bounds{-5, -5, 80, 24}, pane},
		{&Bounds{5, 14, 10, 4}, &Bounds{10, 14, 5, 1}},
		{&Bounds{25, 3, 10, 4}, &Bounds{25, 5, 5, 2}},
		{&Bounds{30, 5, 5, 1}, nil},
		{&Bounds{10, 0, 5, 5}, nil},
		{&Bounds{12, 6, 0, 1}, nil},
		{&Bounds{12, 6, 3, -1}, nil},
		{nil, nil},
	} {
		if got := test.from.Clip(pane); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%v.Clip(%v) = %v, want %v", test.from, pane, got, test.want)
		}
		if got := pane.Clip(test.from); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%v.Clip(%v) = %v, want %v", pane, test.from, got, test.want)
		}
	}
}

func TestBoundsUnion(t *testing.T) {
	label := &Bounds{2, 3, 6, 1}
	for _, test := range []struct{ other, want *Bounds }{
		{&Bounds{10, 3, 20, 1}, &Bounds{2, 3, 28, 1}},
		{&Bounds{-1, 5, 4, 2}, &Bounds{-1, 3, 9, 4}},
		{&Bounds{3, 3, 1, 1}, label},
		{&Bounds{50, 50, 0, 1}, label},
		{nil, label},
	} {
		if got := label.Union(test.other); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%v.Union(%v) = %v, want %v", label, test.other, got, test.want)
		}
		if got := test.other.Union(label); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%v.Union(%v) = %v, want %v", test.other, label, got, test.want)
		}
	}
	var none *Bounds
	if got := none.Union(&Bounds{1, 1, 0, 0}); got != nil {
		t.Errorf("the union of nothing = %v, want nil", got)
	}
}

func TestConnectList(t *testing.T) {
	list := &Element{Key: "list", Role: RoleListbox, Children: []*Element{
		{Key: "a", Role: RoleOption},
		{Key: "more", Role: RoleGroup, Children: []*Element{{Key: "b", Role: RoleOption}}},
	}}
	for _, test := range []struct {
		list          *Element
		current       string
		atItem        bool
		focus, active string
	}{
		{list, "a", false, "field", "a"},
		{list, "a", true, "a", ""},
		{list, "b", true, "b", ""},
		{list, "gone", true, "field", ""},
		{list, "", true, "field", ""},
		{nil, "a", true, "field", ""},
	} {
		field := &Element{Key: "field", Role: RoleCombobox}
		if focus := field.ConnectList(test.list, test.current, test.atItem); focus != test.focus || field.ActiveDescendant != test.active {
			t.Errorf("%+v: focus %q, active %q", test, focus, field.ActiveDescendant)
		}
		if field.Expanded != StateOf(test.list != nil) || (len(field.Controls) == 1) != (test.list != nil) {
			t.Errorf("%+v: expanded %v, controls %v", test, field.Expanded, field.Controls)
		}
	}
	field := &Element{Key: "field", Role: RoleTextbox}
	if field.ConnectList(list, "a", false); field.Expanded != 0 {
		t.Errorf("a textbox got expanded %v", field.Expanded)
	}
}
