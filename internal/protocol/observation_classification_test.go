package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestObservationChangesWire(t *testing.T) {
	o := testObservation()
	o.Missing = nil
	o.TreeChange = TreeChangeDetailOnly
	o.VisualChange = VisualChangeMinor
	wire := string(marshal(t, o))
	if !strings.Contains(wire, `"foreground":{"state":"present","package":"com.example.app","task_id":42},`) ||
		!strings.Contains(wire, `},"tree_change":"detail_only","visual_change":"minor","tree":`) {
		t.Fatalf("unexpected observation order: %s", wire)
	}
	roundTripDecode(t, o)
	o.TreeChange, o.VisualChange = "", ""
	wire = string(marshal(t, o))
	for _, key := range []string{"visual", "hint", "tree_change", "visual_change"} {
		if strings.Contains(wire, `"`+key+`":`) {
			t.Fatalf("unexpected member %s in %s", key, wire)
		}
	}

	for _, change := range []string{"unchanged", "minor", "major", "unknown"} {
		o.VisualChange = change
		roundTripDecode(t, o)
	}
	o.VisualChange = ""
	o.ID = "O2"
	o.Tree = &ReadTreeValue{Delta: &ReadDelta{Format: "delta", Base: "O1", View: ViewCompact}}
	for _, change := range []string{"unchanged", "detail_only", "matched_base"} {
		o.TreeChange = change
		roundTripDecode(t, o)
	}
}

func TestObservationChangesRejectInvalidWire(t *testing.T) {
	tree := string(marshal(t, testObservation().Tree))
	reject := func(members string) {
		t.Helper()
		var o Observation
		if err := json.Unmarshal([]byte(`{"status":"complete",`+members+`}`), &o); err == nil {
			t.Errorf("accepted %s", members)
		}
	}
	for _, member := range []string{`"visual":"loading"`, `"hint":"snap"`, `"visual":null`, `"hint":null`,
		`"visual_change":"detail_only"`, `"tree_change":"unknown"`, `"tree_change":"matched_base","visual_change":"major"`} {
		reject(member + `,"tree":` + tree)
	}
	for _, key := range []string{"tree_change", "visual_change"} {
		prefix := `"` + key + `":`
		for _, value := range []string{"null", `""`, `"Unchanged"`, `"other"`, "42", "false", "[]", "{}"} {
			reject(prefix + value + `,"tree":` + tree)
		}
		reject(prefix + `"unchanged"`)
		reject(prefix + `"unchanged","tree":null`)
	}
}

func TestObservationChangesRejectInvalidEncoding(t *testing.T) {
	tree := testObservation().Tree
	for _, o := range []*Observation{
		{TreeChange: TreeChangeUnchanged},
		{VisualChange: VisualChangeUnknown},
		{Tree: &ReadTreeValue{}, VisualChange: VisualChangeMajor},
		{Tree: tree, TreeChange: "major"},
		{Tree: tree, VisualChange: "loading"},
		{Tree: tree, TreeChange: TreeChangeMatchedBase, VisualChange: VisualChangeMinor},
	} {
		if _, err := json.Marshal(o); err == nil {
			t.Errorf("encoded invalid observation %+v", o)
		}
	}
}

func TestObservationChangesPreserveNestedHintsAndExtensions(t *testing.T) {
	tree := compactTreeWithChild(RoleInput, HiddenBounds())
	hint := "Search"
	tree.Root.Children[0].Hint = &hint
	body := `{"status":"complete","future":{"visual":null,"hint":"nested"},"tree":` + string(marshal(t, tree)) + `}`
	var o Observation
	if err := json.Unmarshal([]byte(body), &o); err != nil {
		t.Fatal(err)
	}
	if got := o.Tree.Full.Root.Children[0].Hint; got == nil || *got != hint {
		t.Fatal("lost node hint")
	}
}

func TestObservationChangesPreserveDeltaHintStates(t *testing.T) {
	for _, hint := range []string{"", `,"hint":null`, `,"hint":""`, `,"hint":"Search"`} {
		body := `{"status":"complete","visual_change":"unchanged","tree":{"format":"delta","base":"O1","view":"compact",` +
			`"updates":[{"ref":"n2","role":"input"` + hint + `}]}}`
		var o Observation
		if err := json.Unmarshal([]byte(body), &o); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(body, `,"hint":null`, "", 1)
		if got := string(marshal(t, &o)); got != want {
			t.Errorf("delta hint changed: got %s, want %s", got, want)
		}
	}
}
