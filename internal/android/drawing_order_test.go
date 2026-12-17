package android

import "testing"

func TestPrivateDrawingOrder(t *testing.T) {
	for _, s := range []string{"", "0", "4", "-1", "2147483648", "x"} {
		b := hierarchyBuilder{target: "0"}
		n, err := b.convert(&xmlElement{attrs: map[string]string{"drawing-order": s, "bounds": "[0,0][10,10]"}}, -1, 0, false, false)
		if err != nil || n.HasDrawingOrder != (s == "0" || s == "4") || n.EvidenceInvalid || s == "4" && n.DrawingOrder != 4 {
			t.Errorf("bad order %q", s)
		}
	}
}

func TestParseHierarchySiblingOrder(t *testing.T) {
	nodes, root, err := parseHierarchy([]byte(`<hierarchy><node display-id="0" bounds="[0,0][10,10]">
 <node index="9" text="first" drawing-order="0" bounds="[0,0][10,10]"/>
 <node index="1" text="second" drawing-order="0" bounds="[0,0][10,10]"/>
 </node></hierarchy>`), 0, 10, 10)
	if err != nil || len(nodes) != 3 || len(nodes[root].Children) != 2 {
		t.Fatalf("invalid topology: %v", err)
	}
	kids := nodes[root].Children
	if nodes[kids[0]].Text != "first" || nodes[kids[1]].Text != "second" {
		t.Fatal("XML element order changed")
	}
}
