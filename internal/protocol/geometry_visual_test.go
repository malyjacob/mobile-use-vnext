package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

// ReadBounds has a standalone codec. Complete rows omit hidden geometry.
func TestReadBoundsDecodeForms(t *testing.T) {
	valid := []struct {
		body string
		want ReadBounds
	}{
		{`null`, UnknownBounds()},
		{`"hidden"`, HiddenBounds()},
		{`[-5,0,8,12]`, KnownBounds(Bounds{Left: -5, Right: 8, Bottom: 12})},
		{`[1,2,3,4]`, KnownBounds(Bounds{Left: 1, Top: 2, Right: 3, Bottom: 4})},
		{`[7,8,7,8]`, KnownBounds(Bounds{Left: 7, Top: 8, Right: 7, Bottom: 8})},
	}
	for _, tc := range valid {
		var decoded ReadBounds
		if err := json.Unmarshal([]byte(tc.body), &decoded); err != nil {
			t.Fatalf("decode %s: %v", tc.body, err)
		}
		if !decoded.Equal(tc.want) || string(marshal(t, decoded)) != tc.body {
			t.Fatalf("decode %s = %#v, want %#v", tc.body, decoded, tc.want)
		}
	}
	invalid := []string{
		`nullish`, `"visible"`, `true`, `{}`, `[]`, `[1]`, `[1,2]`, `[-5,0]`, `[1,2,3]`,
		`[1,2,3,4,5]`, `[1.5,2,3,4]`, `["1",2,3,4]`, `[3,4,1,2]`, `[0,0,0,-1]`,
		`[1,2.0,3,4]`, `[1e2,2,300,4]`, `[0,null,3,4]`,
	}
	for _, body := range invalid {
		var decoded ReadBounds
		if err := json.Unmarshal([]byte(body), &decoded); err == nil {
			t.Fatalf("admitted invalid bounds %s as %#v", body, decoded)
		}
	}
}

func compactTreeWithChild(role Role, bounds ReadBounds) *ReadTree {
	root := &ReadNode{Ref: "n1", Role: RoleRoot, Bounds: KnownBounds(Bounds{Left: 0, Top: 0, Right: 10, Bottom: 20})}
	root.Children = []*ReadNode{{Ref: "n2", Role: role, Bounds: bounds}}
	return &ReadTree{Format: "full", Scope: Scope, View: ViewCompact, Root: root}
}

func TestReadTreeValidateCompactGeometry(t *testing.T) {
	rect := KnownBounds(Bounds{Right: 10, Bottom: 20})
	for _, tc := range []struct {
		role   Role
		bounds ReadBounds
		valid  bool
	}{
		{RoleRoot, rect, true},
		{RoleRoot, UnknownBounds(), true},
		{RoleRoot, HiddenBounds(), false},
		{RoleScroll, rect, true},
		{RoleScroll, UnknownBounds(), true},
		{RoleScroll, HiddenBounds(), false},
		{RoleButton, HiddenBounds(), true},
		{RoleButton, UnknownBounds(), true},
		{RoleButton, rect, false},
		{RoleText, rect, false},
		{RoleGroup, ReadBounds{Kind: GeometryKind(3)}, false},
		{RoleScroll, KnownBounds(Bounds{Left: 1}), false},
	} {
		tree := compactTreeWithChild(tc.role, tc.bounds)
		if tc.role == RoleRoot {
			tree.Root.Bounds = tc.bounds
			tree.Root.Children = nil
		}
		if err := tree.Validate(); (err == nil) != tc.valid {
			t.Errorf("validate %s %+v: %v, want valid=%t", tc.role, tc.bounds, err, tc.valid)
		}
		if _, err := json.Marshal(tree); (err == nil) != tc.valid {
			t.Errorf("marshal %s %+v: %v, want valid=%t", tc.role, tc.bounds, err, tc.valid)
		}
	}
	unsupported := compactTreeWithChild(RoleButton, HiddenBounds())
	unsupported.View = "expanded"
	if err := unsupported.Validate(); err == nil {
		t.Fatal("unsupported tree view was admitted")
	}
}

// TestReadTreeValidateDetailedGeometry pins the detailed view invariant: every
// geometry is a rectangle or unknown.
func TestReadTreeValidateDetailedGeometry(t *testing.T) {
	detailedTree := func(bounds ReadBounds) *ReadTree {
		tree := compactTreeWithChild(RoleButton, KnownBounds(Bounds{Left: 1, Top: 2, Right: 3, Bottom: 4}))
		tree.View = ViewDetailed
		tree.Root.Children[0].Bounds = bounds
		return tree
	}
	if err := detailedTree(KnownBounds(Bounds{Left: 1, Top: 2, Right: 3, Bottom: 4})).Validate(); err != nil {
		t.Fatalf("detailed rectangle rejected: %v", err)
	}
	if err := detailedTree(UnknownBounds()).Validate(); err != nil {
		t.Fatalf("detailed unknown geometry rejected: %v", err)
	}
	for _, bounds := range []ReadBounds{
		HiddenBounds(), ReadBounds{Kind: GeometryKind(3)},
	} {
		if err := detailedTree(bounds).Validate(); err == nil {
			t.Fatalf("detailed %#v was admitted", bounds)
		}
	}
}

func TestReadTreeGeometryRoundTrip(t *testing.T) {
	root := testReadNode("n1", RoleRoot)
	button := testReadNode("n2", RoleButton)
	button.Bounds = HiddenBounds()
	button.Label = []string{"确定"}
	button.Actions = []Action{ActionTap}
	button.TapConfidence = TapNative
	scroll := testReadNode("n3", RoleScroll)
	scroll.Bounds = KnownBounds(Bounds{Left: 0, Top: 50, Right: 100, Bottom: 200})
	text := testReadNode("n4", RoleText)
	text.Bounds = HiddenBounds()
	text.Label = []string{"标题"}
	image := testReadNode("n5", RoleImage)
	image.Bounds = UnknownBounds()
	root.Children = []*ReadNode{button, scroll, text, image}
	tree := &ReadTree{Format: "full", Scope: Scope, View: ViewCompact, Root: root}
	if err := tree.Validate(); err != nil {
		t.Fatalf("fixture tree is invalid: %v", err)
	}
	decoded := roundTripDecode(t, tree)
	if !decoded.Root.Children[0].Bounds.Equal(button.Bounds) ||
		!decoded.Root.Children[2].Bounds.Equal(HiddenBounds()) ||
		!decoded.Root.Children[3].Bounds.Equal(UnknownBounds()) {
		t.Fatalf("geometry did not round trip: %#v", decoded.Root.Children)
	}
}

func TestReadUpdateBoundsRoundTrip(t *testing.T) {
	delta := &ReadDelta{
		Format: "delta", Base: "O1", View: ViewCompact,
		Updates: []*ReadNode{testReadNode("n1", RoleRoot), testReadNode("n2", RoleView), testReadNode("n3", RoleScroll)},
	}
	delta.Updates[0].Bounds = KnownBounds(Bounds{Right: 10, Bottom: 20})
	delta.Updates[1].Bounds = HiddenBounds()
	delta.Updates[2].Bounds = UnknownBounds()
	wire := string(marshal(t, delta))
	for _, want := range []string{`"bounds":[0,0,10,20]`, `"role":"view","focused":null`, `"bounds":null`} {
		if !strings.Contains(wire, want) {
			t.Errorf("missing %s", want)
		}
	}
	roundTripDecode(t, delta)
	for _, invalid := range []ReadBounds{KnownBounds(Bounds{Left: 10}), {Kind: GeometryKind(3)}} {
		delta.Updates[0].Bounds = invalid
		if delta.Validate() == nil {
			t.Fatalf("invalid bounds admitted in update: %+v", invalid)
		}
		if _, err := json.Marshal(delta); err == nil {
			t.Fatalf("invalid bounds encoded in update: %+v", invalid)
		}
	}
}

func TestReadGeometryRejectsInvalidDefinitionsAtAnyDepth(t *testing.T) {
	// Start with valid full, new child and update payloads. Change only the leaf
	// geometry in each case so malformed surrounding syntax cannot mask a pass.
	leaf := &ReadNode{Ref: "n3", Role: RoleButton, Bounds: UnknownBounds()}
	parent := &ReadNode{Ref: "n2", Role: RoleGroup, Children: []*ReadNode{leaf}}
	full := testReadFullTree(ViewCompact)
	full.Root.Children = []*ReadNode{parent}
	add := &ReadDelta{Format: "delta", Base: "O1", View: ViewCompact,
		Children: map[string][]ReadChild{"n1": {{Node: parent.CloneOwn(), Children: []ReadChild{{Node: leaf}}}}}}
	update := &ReadDelta{Format: "delta", Base: "O1", View: ViewCompact, Updates: []*ReadNode{leaf}}
	for _, tc := range []struct {
		name string
		tree any
	}{
		{"full", full}, {"new", add}, {"update", update},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dst any = new(ReadDelta)
			if tc.name == "full" {
				dst = new(ReadTree)
			}
			for _, role := range []Role{RoleButton, RoleScroll} {
				leaf.Role, leaf.Bounds = role, UnknownBounds()
				wire := string(marshal(t, tc.tree))
				if err := json.Unmarshal([]byte(wire), dst); err != nil {
					t.Fatalf("control rejected: %v", err)
				}
				bad := []string{`"bounds":[1,2]`}
				if role == RoleButton {
					leaf.Bounds = KnownBounds(Bounds{Right: 3, Bottom: 4})
					bad = append(bad, `"bounds":[1,2,3,4]`)
				} else {
					leaf.Bounds = HiddenBounds()
					bad = append(bad, `"bounds":"hidden"`, `"label":["scroll"]`) // explicit or omitted
				}
				if _, err := json.Marshal(tc.tree); err == nil {
					t.Errorf("encoded invalid geometry on %s", role)
				}
				for _, field := range bad {
					raw := strings.Replace(wire, `"bounds":null`, field, 1)
					if err := json.Unmarshal([]byte(raw), dst); err == nil {
						t.Errorf("decoded invalid geometry on %s: %s", role, field)
					}
				}
			}
		})
	}
	for _, value := range []string{`[1,2]`, `[0,0,null,4]`, `[2,1,0,3]`} {
		raw := deltaPrefix + `,"updates":[{"ref":"n2","role":"scroll","bounds":` + value + `}]}`
		if err := json.Unmarshal([]byte(raw), new(ReadDelta)); err == nil {
			t.Errorf("decoded invalid bounds in update: %s", value)
		}
	}
}
