package osc508_test

import (
	"fmt"
	"strings"

	osc508 "github.com/osc508/go"
)

func Example() {
	var tty strings.Builder // stands in for the terminal
	inBand := osc508.NewInBand(&tty)
	client := osc508.New(inBand, osc508.Options{
		Name:     "myapp",
		OnAction: func(a osc508.Action) { fmt.Println(a.Name, a.Key) },
	})
	client.Start()

	// The terminal supports the protocol, and wants trees.
	inBand.Feed([]byte("\x1b[?2508;2$y\x1b[?508;2y"))

	// After each frame:
	if client.Wanted() {
		err := client.Publish(osc508.Tree{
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
		if err != nil {
			fmt.Println(err)
		}
	}

	// A screen reader clicks the second node.
	inBand.Feed([]byte("\x1b[?508;4;0;2;1y"))
	// Output: click file:main.go
}
