// Package osc508 is the program side of OSC 508, the Semantic Tree Protocol
// draft 0.3.12 (https://osc508.github.io/spec/). A program describes its
// interface as a tree of controls, and the terminal hands the tree to screen
// readers, agents and tests.
//
// Build a [Tree] of [Element] values after each frame and give it to
// [Client.Publish]. The client assigns node ids, sends only what changed, and
// resynchronises when the terminal asks:
//
//	client := osc508.New(tty, osc508.Options{ // tty has to keep each write whole
//		Name:     "myapp",
//		OnDemand: func() { app.Post(app.Redraw) },
//		OnAction: func(a osc508.Action) { app.Post(func() { app.Act(a) }) },
//	})
//	client.Start()
//	defer client.Close()
//
//	// For everything the program reads from the terminal:
//	client.Feed(input)
//
//	// After each frame, on the program's own goroutine:
//	if client.Wanted() {
//		client.Publish(osc508.Tree{
//			Root: &osc508.Element{
//				Key: "files", Role: osc508.RoleListbox, Label: "Files",
//				Children: []*osc508.Element{{
//					Key: "file:main.go", Role: osc508.RoleOption, Label: "main.go, modified",
//					Selected: osc508.True, Pos: 1, Size: 1,
//					Actions: []osc508.ActionName{osc508.ActionClick},
//				}},
//			},
//			Focus: "file:main.go",
//		})
//	}
//
// Add the module with:
//
//	go get github.com/osc508/go
//
// The protocol is a draft, so expect breaking changes in 0.x releases.
//
// # Hearing the terminal
//
// Everything travels in-band, as escape sequences on the terminal itself. Give
// [New] a writer that keeps each write whole, and pass what the program reads
// from the terminal to [Client.Feed]. Set TextActions in [Options] if the
// program's input parser skips OSC sequences it doesn't know.
//
// # Suspending and exiting
//
// Call [Client.Suspend] before handing the terminal to another program, such as
// an editor, and [Client.Resume] afterwards. Call [Client.Close] before exiting.
// Suspend and Close wait up to a second for the terminal's last messages, so
// keep feeding the input until they return.
//
// The package knows nothing about any TUI framework, and nothing here logs what
// a tree says.
package osc508

// Limits that hold whatever the terminal advertises (§13).
const (
	maxDepth         = 64
	maxChildren      = 2000
	maxText          = 1024
	maxValue         = 16 * 1024
	maxCustomActions = 16
)

// capabilities is what the terminal can take (§5.1).
type capabilities struct {
	// chunk is the largest single escape sequence, in bytes.
	chunk int
	// message is the largest message, in bytes of JSON.
	message int
	// nodes is the most nodes in a tree.
	nodes int
}

// minimumCapabilities is what every terminal has to accept.
var minimumCapabilities = capabilities{chunk: 4 * 1024, message: 256 * 1024, nodes: 2000}

// newCapabilities converts the numbers on the wire, keeping the minimum for
// anything the terminal sent less of.
func newCapabilities(chunkKiB, messageKiB, nodes int) capabilities {
	c := minimumCapabilities
	c.chunk = max(c.chunk, chunkKiB*1024)
	c.message = max(c.message, messageKiB*1024)
	c.nodes = max(c.nodes, nodes)
	return c
}
