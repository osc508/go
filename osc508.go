// Package osc508 is the program side of OSC 508, the Semantic Tree Protocol
// draft 0.3.12 (https://osc508.github.io/spec/). A program describes its
// interface as a tree of controls, and the terminal hands the tree to screen
// readers, agents and tests.
//
// Build a [Tree] of [Element] values after each frame and give it to
// [Client.Publish]. The client assigns node ids, sends only what changed, and
// resynchronises when the terminal asks:
//
//	inBand := osc508.NewInBand(tty) // give it whole writes, and Feed it the input
//	client := osc508.New(inBand, osc508.Options{
//		Name:     "myapp",
//		OnDemand: func() { app.Post(app.Redraw) },
//		OnAction: func(a osc508.Action) { app.Post(func() { app.Act(a) }) },
//	})
//	client.Start()
//	defer client.Close()
//
//	// After each frame, on the program's own goroutine:
//	if client.Wanted() {
//		client.Publish(osc508.Tree{
//			Root: &osc508.Element{
//				Key: "files", Role: osc508.RoleListbox, Label: "Files",
//				Children: []*osc508.Element{{
//					Key: "file:main.go", Role: osc508.RoleOption, Label: "main.go, modified",
//					Selected: osc508.True, Pos: 1, Size: 1,
//					Actions: []osc508.ActionName{osc508.Click},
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
// Everything travels in-band, as escape sequences on the terminal itself.
// [InBand] writes them: give it a writer that keeps each write whole, and pass
// what the program reads from the terminal to [InBand.Feed]. Set
// [InBand.TextActions] if the program's input parser skips OSC sequences it
// doesn't know. The client only knows the [Transport] interface, so tests can
// stand in for the terminal.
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

// Version is the protocol version this package speaks.
const Version = 1

// Limits that hold whatever the terminal advertises (§13).
const (
	maxDepth         = 64
	maxChildren      = 2000
	maxText          = 1024
	maxValue         = 16 * 1024
	maxCustomActions = 16
)

// Capabilities is what the terminal can take (§5.1).
type Capabilities struct {
	Version int
	// Chunk is the largest single escape sequence, in bytes.
	Chunk int
	// Message is the largest message, in bytes of JSON.
	Message int
	// Nodes is the most nodes in a tree.
	Nodes int
	// Flags is the sum of the Flag constants that apply.
	Flags int
}

// Flags in [Capabilities].
const (
	FlagActions     = 1
	FlagTextActions = 2
	FlagBounds      = 4
)

// minimumCapabilities is what every terminal has to accept.
func minimumCapabilities() Capabilities {
	return Capabilities{Version: 1, Chunk: 4 * 1024, Message: 256 * 1024, Nodes: 2000}
}

// capabilities converts the numbers on the wire, keeping the minimum for
// anything the terminal sent less of.
func capabilities(version, chunkKiB, messageKiB, nodes, flags int) Capabilities {
	c := minimumCapabilities()
	c.Version = max(c.Version, version)
	c.Chunk = max(c.Chunk, chunkKiB*1024)
	c.Message = max(c.Message, messageKiB*1024)
	c.Nodes = max(c.Nodes, nodes)
	c.Flags = flags
	return c
}
