# osc508 for Go

The program side of [OSC 508](https://osc508.github.io), the Semantic Tree
Protocol, for Go TUIs. It follows draft 0.3.2.

A program describes its interface as a tree of controls after each frame. The
library gives them stable ids, sends only what changed, answers the terminal's
requests for a whole tree, and passes back the actions that screen readers and
agents ask for. It has no dependencies, and doesn't know about any TUI
framework.

The module is `github.com/osc508/go` and the package is `osc508`:

```go
import osc508 "github.com/osc508/go"
```

```go
client := osc508.New(osc508.NewSocket("myapp"), osc508.Options{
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

## Transports

- `Socket` uses the local socket in `OSC508_SOCKET`, or the platform's
  well-known path. Use it under zellij and tmux, which drop the escape
  sequences. It reconnects when the terminal restarts.
- `InBand` uses escape sequences on the terminal itself. Give it a writer that
  keeps each write whole, and pass what the program reads to `Feed`.
- `Auto` asks the terminal, and falls back to the socket.

Call `Suspend` before handing the terminal to another program and `Resume`
afterwards.

## Tests

```
go test -race ./...
```
