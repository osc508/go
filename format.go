package osc508

import (
	"fmt"
	"strings"
)

// Format writes a tree out for a test to compare, one element to a line, without
// a terminal (§11.5):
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
		role := e.Role
		if role == "" {
			role = RoleGeneric
		}
		parts := []string{string(role)}
		add := func(show bool, format string, args ...any) {
			if show {
				parts = append(parts, fmt.Sprintf(format, args...))
			}
		}
		quote := func(s string) string {
			data, _ := encode(s)
			return string(data)
		}
		value := e.Value
		if e.Protected {
			value = ""
		}
		add(e.Label != "", "%s", quote(e.Label))
		add(e.Value != "", "value=%s", quote(value))
		add(e.Placeholder != "", "placeholder=%s", quote(e.Placeholder))
		add(e.Description != "", "(%s)", e.Description)
		add(e.Selected == True, "selected")
		add(e.Checked != Unset, "checked=%s", e.Checked)
		add(e.Pressed != Unset, "pressed=%s", e.Pressed)
		add(e.Expanded == True, "expanded")
		add(e.Expanded == False, "collapsed")
		add(e.Busy, "busy")
		add(e.Disabled, "disabled")
		add(e.Required, "required")
		add(e.Invalid, "invalid")
		add(e.Protected, "protected")
		add(e.Multiselectable, "multiselectable")
		add(e.ReadOnly, "readonly")
		add(e.Level > 0, "level=%d", e.Level)
		if e.Pos > 0 {
			size := "?"
			if e.Size > 0 {
				size = fmt.Sprint(e.Size)
			}
			add(true, "%d/%s", e.Pos, size)
		}
		if e.Selection != nil {
			add(true, "caret=%d", e.Selection.Focus)
		}
		var actions []string
		for _, action := range e.Actions {
			actions = append(actions, string(action))
		}
		for _, action := range e.CustomActions {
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
