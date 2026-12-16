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
