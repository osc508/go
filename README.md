# OSC 508 for Go

[OSC 508](https://osc508.github.io) is a draft escape sequence protocol that
lets a terminal program describe its interface using semantics similar to ARIA
alongside each frame it draws. OSC 508 support gives assistive technology such
as screen readers access to a semantic tree representation of the UI instead of
a grid of characters.

This library adds OSC 508 support to terminal programs written in Go. After each
frame, give it an accessibility tree that describes what's on screen. It sends
the terminal only what changed, sends the whole tree again when the terminal
asks, and passes user actions, such as clicks, back to the program. It has no
dependencies, and works with any TUI framework. It follows [draft 0.3.12 of the
spec](https://osc508.github.io/spec/).

The module is `github.com/osc508/go` and the package is `osc508`:

```sh
go get github.com/osc508/go
```

The [API documentation](https://osc508.github.io/go/) covers every type.

```go
import osc508 "github.com/osc508/go"
```

```go
client := osc508.New(tty, osc508.Options{ // tty has to keep each write whole
	Name:     "myapp",
	OnDemand: func() { app.Post(app.Redraw) },
	OnAction: func(a osc508.Action) { app.Post(func() { app.Act(a) }) },
})
client.Start()
defer client.Close()

// For everything the program reads from the terminal:
client.Feed(input)

// After each frame, on the program's own goroutine:
if client.Wanted() {
	client.Publish(osc508.Tree{
		Root: &osc508.Element{
			Key: "files", Role: osc508.RoleListbox, Label: "Files",
			Children: []*osc508.Element{{
				Key: "file:main.go", Role: osc508.RoleOption, Label: "main.go, modified",
				Selected: osc508.True, Pos: 1, Size: 1,
				Actions: []osc508.ActionName{osc508.ActionClick},
			}},
		},
		Focus: "file:main.go",
	})
}
```

The protocol is a draft, so expect breaking changes in 0.x releases.

## Handling input

Pass everything your program reads from the terminal through `client.Feed`
before you handle it yourself.

OSC 508 is two-way, so the terminal sends messages back to your program. They
arrive mixed in with key presses. The client needs to see them to know when to
send the accessibility tree, and when the user has clicked something.

`Feed` returns `true` when the input was for the client, so your own input
handling can skip it:

```go
input := readInput()

if !client.Feed(input) {
	// Not an OSC 508 message, so handle it as usual.
	handleKey(input)
}
```

## Opening other programs and exiting

Some programs hand the terminal over to another one for a while, such as when
lazygit opens your editor to write a commit message. Tell the client before you
do that, and again when you're back:

```go
client.Suspend()
openEditor()
client.Resume()
```

While the client is suspended, the terminal stops showing your program's
accessibility tree and stops sending it messages. Without this, a screen reader
could keep describing your program while the editor is open, and leftover OSC
508 messages could end up in the editor as if the user had typed them.

Before your program exits, call `client.Close()`, which does the same cleanup.

`Suspend` and `Close` wait for the terminal's last messages. That's usually
instant, but can take up to a second. Keep passing input to `client.Feed` during
that time, on a different goroutine from the one that's waiting.

## Testing a program

`Format` writes a tree out for snapshot tests (§11.5). Nothing in the library
logs what a tree says.

## Tests

```
go test -race ./...
```
