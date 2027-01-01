package osc508

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

// replies are the spec's shared examples of what a terminal sends. The file is a
// copy of https://github.com/osc508/spec/blob/main/tests/replies.json.
//
//go:embed testdata/replies.json
var replies []byte

func TestSharedReplies(t *testing.T) {
	var examples []struct {
		Name   string
		Node   struct{ Multiline bool }
		Reads  []string
		Expect []map[string]any
	}
	if err := json.Unmarshal(replies, &examples); err != nil || len(examples) == 0 {
		t.Fatal("no examples", err)
	}
	for _, example := range examples {
		t.Run(example.Name, func(t *testing.T) {
			var s scanner
			got := []map[string]any{}
			for _, read := range example.Reads {
				sequences, _ := s.scan([]byte(read))
				for _, seq := range sequences {
					if e, ok := seq.event(); ok {
						got = append(got, describe(e, example.Node.Multiline))
					}
				}
			}
			if !reflect.DeepEqual(got, example.Expect) {
				t.Errorf("got %v, want %v", got, example.Expect)
			}
		})
	}
}

// describe is a message as the examples write it.
func describe(e event, lines bool) map[string]any {
	switch e.kind {
	case eventCapabilities:
		found := map[string]any{
			"kind":    "capabilities",
			"chunk":   float64(e.capabilities.chunk),
			"message": float64(e.capabilities.message),
			"nodes":   float64(e.capabilities.nodes),
		}
		if e.capabilities.key != "" {
			found["key"] = e.capabilities.key
		}
		return found
	case eventDemand:
		reason := 0.0
		if e.resync {
			reason = 1
		}
		return map[string]any{"kind": "demand", "reason": reason}
	case eventIdle:
		return map[string]any{"kind": "idle"}
	}
	m := map[string]any{"kind": "action", "node": float64(e.node), "action": e.action.Name.String()}
	switch {
	case e.action.Name == ActionCustom:
		m["custom_id"] = float64(e.action.CustomID)
	case e.action.Name == ActionSetSelection:
		m["anchor"] = float64(e.action.Selection.Anchor)
		m["focus"] = float64(e.action.Selection.Focus)
	case e.action.Num != nil:
		m["num"] = *e.action.Num
	case e.action.Name == ActionSetValue:
		m["value"] = typed(e.action.Value, lines)
	}
	return m
}

// trees are the spec's shared examples of trees and what's sent for them. The
// file is a copy of https://github.com/osc508/spec/blob/main/tests/trees.json.
//
//go:embed testdata/trees.json
var trees []byte

func TestSharedTrees(t *testing.T) {
	var examples []struct {
		Name   string
		Tree   sharedTree
		Update any
		Format string
		Then   *sharedTree
		Change any
	}
	d := json.NewDecoder(bytes.NewReader(trees))
	if err := d.Decode(&examples); err != nil || len(examples) == 0 {
		t.Fatal("no examples", err)
	}
	sent := func(t *testing.T, u update) (out any) {
		data, err := encode(u)
		if err != nil || json.Unmarshal(data, &out) != nil {
			t.Fatalf("%s %v", data, err)
		}
		return out
	}
	for _, example := range examples {
		t.Run(example.Name, func(t *testing.T) {
			var c compiler
			tree := example.Tree.tree()
			if got := Format(tree); got != example.Format {
				t.Errorf("got  %s\nwant %s", got, example.Format)
			}
			first, err := c.compile(tree, 2000)
			if err != nil {
				t.Fatal(err)
			}
			if got := sent(t, first.full("t", 1)); !reflect.DeepEqual(got, example.Update) {
				t.Errorf("got  %v\nwant %v", got, example.Update)
			}
			if example.Then == nil {
				return
			}
			next, err := c.compile(example.Then.tree(), 2000)
			if err != nil {
				t.Fatal(err)
			}
			var change any
			if u, changed := next.since(first, 2); changed {
				change = sent(t, u)
			}
			if !reflect.DeepEqual(change, example.Change) {
				t.Errorf("got  %v\nwant %v", change, example.Change)
			}
		})
	}
}

// sharedTree is a tree as the examples write it.
type sharedTree struct {
	Root         sharedElement
	Focus        string
	Presentation Presentation
	Region       *Region
}

func (s sharedTree) tree() Tree {
	return Tree{Root: s.Root.element(), Focus: s.Focus, Presentation: s.Presentation, Region: s.Region}
}

// sharedElement is a node with keys in place of ids. The fields here hide the
// node's own.
type sharedElement struct {
	node
	Key         string          `json:"key"`
	Children    []sharedElement `json:"children"`
	LabelledBy  []string        `json:"labelled_by"`
	DescribedBy []string        `json:"described_by"`
	Controls    []string        `json:"controls"`
	Active      string          `json:"active_descendant"`
}

// UnmarshalJSON fails on a field that isn't here, so that no example passes
// without what it's about.
func (s *sharedElement) UnmarshalJSON(data []byte) error {
	type plain sharedElement
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode((*plain)(s))
}

func (s sharedElement) element() *Element {
	n := s.node
	e := &Element{
		Key: s.Key, Role: n.Role, Label: n.Label, Description: n.Description, Placeholder: n.Placeholder, Lang: n.Lang,
		Actions: slices.Clone(n.Actions), CustomActions: n.CustomActions,
		Selected: n.Selected, Checked: n.Checked, Expanded: n.Expanded, Pressed: n.Pressed, HasPopup: n.HasPopup, Orientation: n.Orientation,
		Busy: n.Busy, Disabled: n.Disabled, Required: n.Required, Invalid: n.Invalid, Secret: n.Secret,
		Multiline: n.Multiline, Multiselectable: n.Multiselectable, ReadOnly: n.ReadOnly,
		Num: n.Num, Min: n.Min, Max: n.Max, Step: n.Step,
		Pos: n.Pos, Size: n.Size, Level: n.Level, Rows: n.Rows, Cols: n.Cols, Row: n.Row, Col: n.Col,
		Live: n.Live, Selection: n.Selection, Bounds: n.Bounds,
		LabelledBy: s.LabelledBy, DescribedBy: s.DescribedBy, Controls: s.Controls, ActiveDescendant: s.Active,
	}
	if n.Value != nil {
		e.Value = *n.Value
	}
	for _, child := range s.Children {
		e.Children = append(e.Children, child.element())
	}
	return e
}
