package osc508

import (
	_ "embed"
	"encoding/json"
	"reflect"
	"testing"
)

// replies are the spec's shared examples of what a terminal sends. The file is a
// copy of https://github.com/osc508/spec/blob/main/tests/replies.json.
//
//go:embed testdata/replies.json
var replies []byte

func TestSharedExamples(t *testing.T) {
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
		return map[string]any{
			"kind":    "capabilities",
			"chunk":   float64(e.capabilities.chunk),
			"message": float64(e.capabilities.message),
			"nodes":   float64(e.capabilities.nodes),
		}
	case eventDemand:
		reason := 0.0
		if e.resync {
			reason = 1
		}
		return map[string]any{"kind": "demand", "reason": reason}
	case eventIdle:
		return map[string]any{"kind": "idle"}
	}
	m := map[string]any{"kind": "action", "node": float64(e.node), "action": string(e.action.Name)}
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
