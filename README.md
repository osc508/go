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

## Hearing the terminal

Everything travels in-band, as escape sequences on the terminal itself. Give
`New` a writer that keeps each write whole, and pass what the program reads from
the terminal to `Feed`, split anywhere. `Feed` reports whether the input was
nothing but the protocol's, so a program that passes whole sequences can drop
those. Set `TextActions` if the program's input parser skips OSC sequences it
doesn't know.

## Suspending and exiting

Call `Suspend` before handing the terminal to another program and `Resume`
afterwards. `Suspend` and `Close` wait up to a second for the terminal's last
messages, so keep feeding the input until they return.

## Testing a program

`Format` writes a tree out for snapshot tests (§11.5). Nothing in the library
logs what a tree says.

## Tests

```
go test -race ./...
```
