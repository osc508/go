// Package osc508 is the program side of OSC 508, the Semantic Tree Protocol
// draft 0.3.12 (https://osc508.github.io/spec/). A program describes its
// interface as a tree of controls, and the terminal hands the tree to screen
// readers, agents and tests.
//
// Build a [Tree] of [Element] values after each frame and give it to
// [Client.Publish]. The client assigns node ids, sends only what changed, and
// resynchronises when the terminal asks:
//
//	inBand := osc508.NewInBand(tty) // and pass what the program reads to inBand.Feed
//	client := osc508.New(inBand, osc508.Options{
//		Name:     "myapp",
//		OnDemand: app.Redraw,
//		OnAction: func(a osc508.Action) { app.Post(a) },
//	})
//	client.Start()
//	defer client.Close()
//
//	// After each frame:
//	if client.Wanted() {
//		client.Publish(buildTree())
//	}
//
// Messages travel in-band, as escape sequences on the terminal itself, through
// [InBand]. The client only knows the [Transport] interface, so tests can
// stand in for the terminal, and it knows nothing about any TUI framework.
//
// Nothing here logs what a tree says.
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
