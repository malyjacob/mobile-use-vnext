package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

// TestReadNodeTruncatedWireOrderAndDefault pins the compact-only truncation
// flag: it is written only when true, its column sits after resource and before
// context, and every other encoding omits it. Reverse control: writing the flag
// unconditionally or placing it in another column breaks the exact positions.
func TestReadNodeTruncatedWireOrderAndDefault(t *testing.T) {
	resource := "app:id/btn"
	node := &ReadNode{
		Ref: "n2", Role: RoleButton,
		Bounds:   KnownBounds(Bounds{Left: 10, Top: 20, Right: 110, Bottom: 220}),
		Label:    []string{"标题"},
		Resource: &resource, Truncated: true, Context: true,
	}
	wire := string(marshal(t, node))
	resourceAt := strings.Index(wire, `"resource":"app:id/btn"`)
	truncatedAt := strings.Index(wire, `"truncated":true`)
	contextAt := strings.Index(wire, `"context":true`)
	if resourceAt < 0 || truncatedAt < 0 || contextAt < 0 ||
		!(resourceAt < truncatedAt && truncatedAt < contextAt) {
		t.Fatalf("truncated column order: %s", wire)
	}

	node.Truncated = false
	if string(marshal(t, node)) != strings.Replace(wire, `,"truncated":true`, "", 1) {
		t.Fatalf("false truncated must be omitted: %s", wire)
	}

	var decoded ReadNode
	if err := json.Unmarshal([]byte(wire), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !decoded.Truncated {
		t.Fatalf("truncated=true lost: %#v", decoded)
	}
	if clone := decoded.Clone(); !clone.Truncated {
		t.Fatalf("clone lost truncated: %#v", clone)
	}
}

// TestReadNodeTruncatedWireDecodeMatrix rejects explicit null and non-boolean
// values while keeping absent and explicit false as the known-false fact.
func TestReadNodeTruncatedWireDecodeMatrix(t *testing.T) {
	base := `{"ref":"n2","role":"button"`
	cases := []struct {
		name string
		body string
		ok   bool
		want bool
	}{
		{"absent", base + `}`, true, false},
		{"explicit false", base + `,"truncated":false}`, true, false},
		{"explicit true", `{"ref":"n2","role":"button","truncated":true}`, true, true},
		{"null", base + `,"truncated":null}`, false, false},
		{"string", base + `,"truncated":"true"}`, false, false},
		{"number", base + `,"truncated":1}`, false, false},
		{"array", base + `,"truncated":[]}`, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var node ReadNode
			err := json.Unmarshal([]byte(tc.body), &node)
			if tc.ok && err != nil {
				t.Fatalf("decode: %v", err)
			}
			if !tc.ok {
				if err == nil {
					t.Fatalf("accepted invalid truncated value: %s", tc.body)
				}
				return
			}
			if node.Truncated != tc.want {
				t.Fatalf("truncated = %v, want %v", node.Truncated, tc.want)
			}
		})
	}
}

// TestReadTreeValidateTruncatedViewRules keeps truncated labels out of the
// detailed view and out of the compact root and context positions.
func TestReadTreeValidateTruncatedViewRules(t *testing.T) {
	build := func(view string, rootTruncated, childContext, childTruncated bool) *ReadTree {
		root := testReadNode("n1", RoleRoot)
		root.Truncated = rootTruncated
		child := testReadNode("n2", RoleView)
		child.Bounds = HiddenBounds()
		child.Context = childContext
		child.Truncated = childTruncated
		root.Children = []*ReadNode{child}
		return &ReadTree{Format: "full", Scope: Scope, View: view, Root: root}
	}
	cases := []struct {
		name string
		tree *ReadTree
		ok   bool
	}{
		{"compact actionable", build(ViewCompact, false, false, true), true},
		{"compact known false", build(ViewCompact, false, false, false), true},
		{"detailed truncated", build(ViewDetailed, false, false, true), false},
		{"compact root truncated", build(ViewCompact, true, false, false), false},
		{"compact context truncated", build(ViewCompact, false, true, true), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.tree.Validate(); (err == nil) != tc.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, tc.ok)
			}
		})
	}

	// The same tree must survive the wire round trip.
	tree := build(ViewCompact, false, false, true)
	wire := string(marshal(t, tree))
	var decoded ReadTree
	if err := json.Unmarshal([]byte(wire), &decoded); err != nil {
		t.Fatalf("decode compact tree: %v", err)
	}
	if !decoded.Root.Children[0].Truncated {
		t.Fatalf("tree round trip lost truncated: %s", wire)
	}
}

func TestReadDeltaTruncatedDefinitions(t *testing.T) {
	node := testReadNode("n2", RoleButton)
	node.Bounds = HiddenBounds()
	node.Actions = []Action{ActionTap}
	node.TapConfidence = TapNative
	for _, delta := range []*ReadDelta{
		{Format: "delta", Base: "O1", View: ViewCompact, Updates: []*ReadNode{node}},
		{Format: "delta", Base: "O1", View: ViewCompact, Children: map[string][]ReadChild{"n1": {{Node: node}}}},
	} {
		for _, flag := range []bool{false, true} {
			node.Truncated = flag
			wire := string(marshal(t, delta))
			if strings.Contains(wire, `"truncated"`) != flag {
				t.Fatalf("wrong truncation encoding: %s", wire)
			}
			roundTripDecode(t, delta)
		}
		node.Context = true
		node.Actions, node.TapConfidence = []Action{}, ""
		if delta.Validate() == nil {
			t.Fatal("accepted truncated context")
		}
		node.Context = false
		node.Actions, node.TapConfidence = []Action{ActionTap}, TapNative
	}
	for _, invalid := range []string{"null", `"true"`, "1", `true,"unknown":1`, `true,"truncated":false`} {
		body := deltaPrefix + `,"updates":[{"ref":"n2","role":"view","truncated":` + invalid + `}]}`
		if err := json.Unmarshal([]byte(body), new(ReadDelta)); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
