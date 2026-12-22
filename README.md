# osc508 for Go

The program side of [OSC 508](https://osc508.github.io), the Semantic Tree
Protocol, for Go TUIs. It follows draft 0.3.12 of [the
specification](https://osc508.github.io/spec/).

A program describes its interface as a tree of controls after each frame. The
library gives them stable ids, sends only what changed, answers the terminal's
requests for a whole tree, and passes back the actions that screen readers and
agents ask for. It has no dependencies, and doesn't know about any TUI
framework.

The module is `github.com/osc508/go` and the package is `osc508`:

```sh
go get github.com/osc508/go
```

The [API documentation](https://osc508.github.io/go/) covers every type.

```go
import osc508 "github.com/osc508/go"
```

```go
inBand := osc508.NewInBand(tty) // give it whole writes, and Feed it the input
client := osc508.New(inBand, osc508.Options{
	Name:     "myapp",
	OnDemand: func() { app.Post(app.Redraw) },
	OnAction: func(a osc508.Action) { app.Post(func() { app.Act(a) }) },
})
client.Start()
defer client.Close()

// After each frame, on the program's own goroutine:
if client.Wanted() {
	client.Publish(osc508.Tree{
		Root: &osc508.Element{
			Key: "files", Role: osc508.RoleListbox, Label: "Files",
			Children: []*osc508.Element{{
				Key: "file:main.go", Role: osc508.RoleOption, Label: "main.go, modified",
				Selected: osc508.True, Pos: 1, Size: 1,
				Actions: []osc508.ActionName{osc508.Click},
			}},
		},
		Focus: "file:main.go",
	})
}
```

The protocol is a draft, so expect breaking changes in 0.x releases.

## Hearing the terminal

Everything travels in-band, as escape sequences on the terminal itself.
`InBand` writes them: give it a writer that keeps each write whole, and pass
what the program reads from the terminal to `Feed`. Set `TextActions` if the
program's input parser skips OSC sequences it doesn't know.

## Suspending and exiting

Call `Suspend` before handing the terminal to another program and `Resume`
afterwards. `Suspend` and `Close` wait up to a second for the terminal's last
messages, so keep feeding the input until they return.

## Tests

```
go test -race ./...
```
