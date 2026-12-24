package observation

import (
	"bytes"
	"encoding/json/v2"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestTapProjectionAndIdentity(t *testing.T) {
	fixture := func(seq string) *device.Capture {
		f := stripCapture(seq, true)
		for k, i := range []int{2, 6, 10} {
			f.Nodes[i] = withRes(f.Nodes[i], []string{"first", "second", "third"}[k])
			f.Nodes[i+3].Text = []string{"12", "45", "6"}[k]
		}
		return f
	}
	f := fixture("UND")
	prep, err := PrepareTap(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder()
	original, err := b.Build(prep)
	if err != nil {
		t.Fatal(err)
	}
	check := func(s *Snapshot, err error) {
		t.Helper()
		if err != nil || s.Capture != prep || !EqualPublicTreeContent(original.Tree, s.Tree) {
			t.Fatalf("prepared frame diverged: %v", err)
		}
		for ref, i := range s.Source {
			if i != 2 {
				continue
			}
			full := find(s.Tree, ref)
			detailed := childOf(t, ProjectDetailedTree(s.Tree).Root, ref)
			compact := childOf(t, ProjectCompactTree(s.Tree).Root, ref)
			if full.Role != protocol.RoleView || detailed.TapConfidence != protocol.TapInferred || len(detailed.Children) != 1 ||
				compact == nil || compact.Role != protocol.RoleButton || compact.TapConfidence != protocol.TapInferred || len(compact.Children) != 0 ||
				len(compact.Label) != 1 || compact.Label[0] != "12" {
				t.Fatalf("failed promotion %+v %+v", full, compact)
			}
			return
		}
		t.Fatal("missing inferred source")
	}
	check(original, nil)
	check(b.Preview(prep))
	s, _, err := b.Candidate(prep)
	check(s, err)
	s, _, err = b.CandidateAgainst(original, prep)
	check(s, err)

	// Same visible actions. A source-only change must keep the original ref.
	f = fixture("UDD")
	now, err := b.Build(f)
	if err != nil {
		t.Fatal(err)
	}
	for ref, i := range original.Source {
		if i == 6 && now.Source[ref] != i {
			t.Fatalf("changed ref %s", ref)
		}
	}
	if EqualPublicTreeContent(now.Tree, original.Tree) || EqualCompactContent(ProjectCompactTree(now.Tree), ProjectCompactTree(original.Tree)) {
		t.Fatal("grade was lost")
	}
	// Removing a private prerequisite from a reference leaves public content
	// unchanged. The new frame must still have a different binding proof.
	f = fixture("UDD")
	f.Nodes[6].TapEvidence.HasHints = false
	last, err := b.Build(f)
	if err != nil || last.Capture.Nodes[2].TapProof() != device.TapUnit || now.Capture.Nodes[2].TapProof() != device.TapGroup ||
		!EqualPublicTreeContent(last.Tree, now.Tree) || !EqualCompactContent(ProjectCompactTree(last.Tree), ProjectCompactTree(now.Tree)) {
		t.Fatalf("private proof %v", err)
	}
}

func TestTapExplicitClasses(t *testing.T) {
	for _, name := range []string{"android.widget.Button", "android.widget.ImageButton", "androidx.appcompat.widget.AppCompatButton", "androidx.appcompat.widget.AppCompatImageButton", "com.google.android.material.button.MaterialButton", "com.google.android.material.floatingactionbutton.FloatingActionButton"} {
		n := tapRaw(rect(0, 0, 100, 100), name)
		if classifyRole(&n) != protocol.RoleButton || n.EffectiveTap() {
			t.Fatal(name)
		}
		n.TapEvidence.A11yClick = true
		if !hasSemantics(&n) || classifyRole(&n) != protocol.RoleButton {
			t.Fatal(name)
		}
		n.Children = []int{2}
		if classifyRole(&n) != protocol.RoleView {
			t.Fatal(name)
		}
		n.Scrollable = true
		if classifyRole(&n) != protocol.RoleScroll {
			t.Fatal(name)
		}
		n.Checkable = true
		if classifyRole(&n) != protocol.RoleToggle {
			t.Fatal(name)
		}
		n.Editable = true
		if classifyRole(&n) != protocol.RoleInput {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"ShineButton", "RadioButton", "ToggleButton", "NotAButtonLayout", "custom.Button"} {
		n := tapRaw(rect(0, 0, 100, 100), name)
		if classifyRole(&n) == protocol.RoleButton || n.EffectiveTap() {
			t.Fatal(name)
		}
	}
}

func tapTree(c protocol.TapConfidence, long bool) *protocol.Tree {
	n := nodeT("n2", protocol.RoleButton, rectT(20, 40, 220, 150), "sample")
	if c != "" {
		n.Actions = append(n.Actions, protocol.ActionTap)
		n.TapConfidence = c
	}
	if long {
		n.Actions = append(n.Actions, protocol.ActionLongPress)
	}
	return rootT(n)
}

func TestTapDeltaTransitions(t *testing.T) {
	levels := []protocol.TapConfidence{"", protocol.TapNative, protocol.TapDeclared, protocol.TapInferred}
	for _, a := range levels {
		for _, z := range levels {
			for _, long := range []bool{false, true} {
				base, current := tapTree(a, false), tapTree(z, long)
				rb, rc := ProjectCompactTree(base), ProjectCompactTree(current)
				d, err := Diff("O1", base, current)
				if err != nil {
					t.Fatal(a, z, err)
				}
				rd, err := ReadDiff("O1", rb, rc)
				if err != nil {
					t.Fatal(a, z, err)
				}
				for _, raw := range []any{d, rd} {
					wire, err := protocol.JSON(raw)
					wantGrade := a != z
					if raw == rd {
						wantGrade = !rd.IsEmpty() && (z == protocol.TapDeclared || z == protocol.TapInferred)
					}
					if err != nil || bytes.Contains(wire, []byte("tap_confidence")) != wantGrade {
						t.Fatalf("%s -> %s %s %v", a, z, wire, err)
					}
					if raw == d && a != z && z == "" && !bytes.Contains(wire, []byte(`"tap_confidence":null`)) {
						t.Fatalf("missing null %s", wire)
					}
					if raw == d && a != z && z == protocol.TapNative && !bytes.Contains(wire, []byte(`"tap_confidence":"native"`)) {
						t.Fatalf("missing native %s", wire)
					}
					switch raw.(type) {
					case *protocol.Delta:
						var x protocol.Delta
						if err := json.Unmarshal(wire, &x); err != nil {
							t.Fatal(err)
						}
						got, err := Apply(base, &x)
						if err != nil || !Equal(got, current) {
							t.Fatalf("full %s, %v", wire, err)
						}
					case *protocol.ReadDelta:
						var x protocol.ReadDelta
						if err := json.Unmarshal(wire, &x); err != nil {
							t.Fatal(err)
						}
						got, err := ReadApply(rb, &x)
						if err != nil || !ReadEqual(got, rc) {
							t.Fatalf("compact %s, %v", wire, err)
						}
					}
				}
			}
		}
	}
}

func TestTapDeltaRejectIncomplete(t *testing.T) {
	for _, tc := range []struct {
		c           protocol.TapConfidence
		key, change string
	}{
		{"", "n2", `{"actions":["tap"]}`},
		{protocol.TapDeclared, "n2", `{"actions":[]}`},
		{protocol.TapNative, "n2", `{"tap_confidence":null}`},
		{"", "n2", `{"tap_confidence":"declared"}`},
		{"", "n1", `{"tap_confidence":null}`},
	} {
		base := tapTree(tc.c, false)
		rb := ProjectCompactTree(base)
		before, readBefore := mustJSON(base), mustJSON(rb)
		var s protocol.SetNode
		var rs protocol.ReadDelta
		if err := json.Unmarshal([]byte(tc.change), &s); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(`{"format":"delta","view":"compact","base":"O1","updates":[`+tc.change+`]}`), &rs); err == nil {
			t.Fatal("incomplete own row")
		}
		if _, err := Apply(base, &protocol.Delta{Format: "delta", Base: "O1", Set: map[string]protocol.SetNode{tc.key: s}}); err == nil {
			t.Fatal(tc)
		}
		if !bytes.Equal(before, mustJSON(base)) || !bytes.Equal(readBefore, mustJSON(rb)) {
			t.Fatal("modified baseline")
		}
	}
}
