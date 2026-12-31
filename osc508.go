// Package osc508 adds OSC 508 support to terminal programs.
//
// OSC 508 is a draft escape sequence protocol that lets a terminal program
// describe its interface using semantics similar to ARIA alongside each frame
// it draws. OSC 508 support gives assistive technology such as screen readers
// access to a semantic tree representation of the UI instead of a grid of
// characters.
//
// After each frame, build a [Tree] that describes what's on screen and give it
// to [Client.Publish]. The client sends the terminal only what changed, sends
// the whole tree again when the terminal asks, and passes user actions, such as
// clicks, back to the program:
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
//		err := client.Publish(osc508.Tree{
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
//		if err != nil {
//			logError(err)
//		}
//	}
//
// Add the module with:
//
//	go get github.com/osc508/go
//
// It follows draft 0.3.26 of the spec,
// https://osc508.github.io/specification/0.3.26/. The
// protocol is a draft, so expect breaking changes in 0.x releases.
//
// # Handling input
//
// Pass everything your program reads from the terminal through [Client.Feed]
// before you handle it yourself.
//
// OSC 508 is two-way, so the terminal sends messages back to your program. They
// arrive mixed in with key presses. The client needs to see them to know when
// to send the accessibility tree, and when the user has clicked something.
//
// Feed returns true when the input was for the client, so your own input
// handling can skip it:
//
//	input := readInput()
//
//	if !client.Feed(input) {
//		// Not an OSC 508 message, so handle it as usual.
//		handleKey(input)
//	}
//
// # Opening other programs and exiting
//
// Some programs hand the terminal over to another one for a while, such as when
// lazygit opens your editor to write a commit message. Tell the client before
// you do that, and again when you're back:
//
//	client.Suspend()
//	openEditor()
//	client.Resume()
//
// While the client is suspended, the terminal stops showing your program's
// accessibility tree and stops sending it messages. Without this, a screen
// reader could keep describing your program while the editor is open, and
// leftover OSC 508 messages could end up in the editor as if the user had typed
// them.
//
// Before your program exits, call [Client.Close], which does the same cleanup.
//
// [Client.Suspend] and [Client.Close] wait for the terminal's last messages.
// That's usually instant, but can take up to a second. Keep passing input to
// [Client.Feed] during that time, on a different goroutine from the one that's
// waiting.
//
// The package works with any TUI framework, and nothing here logs what a tree
// says.
package osc508

import "fmt"

// Limits that hold whatever the terminal advertises (§13).
const (
	maxDepth         = 64
	maxChildren      = 2000
	maxText          = 1024
	maxValue         = 16 * 1024
	maxCustomActions = 16
	// maxCells is the most columns or rows a terminal can have.
	maxCells = 65535
)

// capabilities is what the terminal can take (§5.1).
type capabilities struct {
	// chunk is the largest single escape sequence, in bytes.
	chunk int
	// message is the largest message, in bytes of JSON.
	message int
	// nodes is the most nodes in a tree.
	nodes int
	// key is what the terminal wants back in every sequence, as k=, to tell the
	// program from text that is only printed (§6.2). Never log it. Terminals from
	// before draft 0.3.25 have none, and then it's empty.
	key string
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

// sessionKey is the key at the start of the numbers p, or "" if part of it is
// missing or out of range (§6.2).
func sessionKey(p []int) string {
	if len(p) < 3 {
		return ""
	}
	for _, n := range p[:3] {
		if n < 1 || n > 0xffff {
			return ""
		}
	}
	return fmt.Sprintf("%d.%d.%d", p[0], p[1], p[2])
}
