package osc508

import (
	"fmt"
	"strconv"
	"strings"
)

// Format writes a tree out as it would be sent, for a test to compare, one
// element to a line, without a terminal (§11.5):
//
//	group "Files"
//	  option "main.go" selected 1/2 [click] *
//
// The focus is marked with a star. Don't log the result: it has everything
// that's on screen in it (§12.4).
func Format(tree Tree) string {
	var lines []string
	var write func(e *Element, indent string)
	write = func(e *Element, indent string) {
		if e == nil {
			return
		}
		n := wire(e)
		parts := []string{n.Role.String()}
		add := func(show bool, format string, args ...any) {
			if show {
				parts = append(parts, fmt.Sprintf(format, args...))
			}
		}
		quote := func(s string) string {
			data, _ := encode(s)
			return string(data)
		}
		add(n.Label != "", "%s", quote(n.Label))
		if n.Value != nil {
			add(true, "value=%s", quote(*n.Value))
		} else {
			add(e.Value != "" && n.Secret, `value=""`)
		}
		add(n.Placeholder != "", "placeholder=%s", quote(n.Placeholder))
		add(n.Description != "", "(%s)", n.Description)
		add(n.Selected == True, "selected")
		add(n.Checked != Unset, "checked=%s", n.Checked)
		add(n.Pressed != Unset, "pressed=%s", n.Pressed)
		add(n.Expanded == True, "expanded")
		add(n.Expanded == False, "collapsed")
		if n.HasPopup != 0 {
			add(true, "has_popup=%s", n.HasPopup)
		}
		if n.Orientation != 0 {
			add(true, "orientation=%s", n.Orientation)
		}
		add(n.Busy, "busy")
		add(n.Disabled, "disabled")
		add(n.Required, "required")
		add(n.Invalid, "invalid")
		add(n.Secret, "secret")
		add(n.Multiselectable, "multiselectable")
		add(n.ReadOnly, "readonly")
		add(n.Level > 0, "level=%d", n.Level)
		if n.Num != nil {
			add(true, "num=%s", strconv.FormatFloat(*n.Num, 'f', -1, 64))
		}
		if n.Pos > 0 {
			size := "?"
			if n.Size > 0 {
				size = fmt.Sprint(n.Size)
			}
			add(true, "%d/%s", n.Pos, size)
		}
		if n.Selection != nil {
			add(true, "caret=%d", n.Selection.Focus)
		}
		var actions []string
		for _, action := range n.Actions {
			actions = append(actions, action.String())
		}
		for _, action := range n.CustomActions {
			actions = append(actions, action.Label)
		}
		add(len(actions) > 0, "[%s]", strings.Join(actions, ", "))
		add(e.Key != "" && e.Key == tree.Focus, "*")
		lines = append(lines, indent+strings.Join(parts, " "))
		for _, child := range e.Children {
			write(child, indent+"  ")
		}
	}
	write(tree.Root, "")
	return strings.Join(lines, "\n")
}
