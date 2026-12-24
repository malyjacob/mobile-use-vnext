package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

const deltaPrefix = `{"format":"delta","base":"O100_1","view":"compact"`

func TestReadDeltaCanonicalWire(t *testing.T) {
	const example = deltaPrefix + `,"updates":[{"ref":"n11","role":"button","label":["晨跑"],"actions":["tap"],"selected":true}],` +
		`"children":{"n10":[{"rest":true,"except":["n12","n13"]},{"ref":"n20","role":"group","label":["特别关注"],` +
		`"children":[{"refs":["n12"]},{"ref":"n21","role":"button","label":["学习"],"actions":["tap"]}]}]}}`
	for _, want := range []string{
		deltaPrefix + `}`, example,
		deltaPrefix + `,"updates":[{"ref":"n2","role":"view"},{"ref":"n10","role":"text","label":["rest - n3"]}],` +
			`"children":{"n2":[],"n10":[{"refs":["n20","n5"]},{"rest":true}],"n100":[{"rest":true,"except":["n40","n3"]}]}}`,
	} {
		var tree ReadTreeValue
		if err := json.Unmarshal([]byte(want), &tree); err != nil {
			t.Fatal(err)
		}
		if tree.Delta == nil || tree.Delta.IsEmpty() != (want == deltaPrefix+`}`) {
			t.Fatalf("wrong shape for %s", want)
		}
		if got := string(marshal(t, &tree)); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}

func TestReadDeltaRejectWire(t *testing.T) {
	reject := func(body string) {
		t.Helper()
		var tree ReadTreeValue
		if err := json.Unmarshal([]byte(body), &tree); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
	for _, bad := range []string{
		`{"format":"delta","base":"O1"}`, `{"format":"delta","view":"compact"}`,
		`{"base":"O1","view":"compact"}`, `{"format":"delta","base":"O1","view":"detailed"}`,
	} {
		reject(bad)
	}
	for _, base := range []string{"", "_1", "P100", "O", "O1 x", "O1=2", "n2", "O" + strings.Repeat("a", MaxReferenceLen)} {
		reject(strings.Replace(deltaPrefix+`}`, "O100_1", base, 1))
	}
	for _, member := range []string{
		`"updates":[]`, `"updates":null`, `"children":{}`, `"children":null`,
		`"set":{}`, `"add":[]`, `"remove":[]`, `"replace":{}`, `"Updates":[]`,
		`"children":{"n1":null}`, `"children":{"n01":[]}`, `"children":{"n1":["n2"]}`,
		`"children":{"n1":[],"n1":[]}`, `"children":{"n1":[]},"children":{"n2":[]}`,
		`"updates":[{"ref":"n2","role":"view"},{"ref":"n2","role":"view"}]`,
		`"updates":[{"ref":"n10","role":"view"},{"ref":"n2","role":"view"}]`,
		`"updates":[{"ref":"n2","role":"view"}],"children":{"n1":[{"ref":"n2","role":"view"}]}`,
		`"children":{"n2":[],"n1":[{"ref":"n2","role":"view"}]}`,
		`"children":{"n2":[{"refs":["n3"]}],"n1":[{"refs":["n3"]}]}`,
		`"children":{"n1":[{"refs":["n1"]}]}`,
		`"children":{"n2":[{"ref":"n3","role":"group","children":[{"refs":["n2"]}]}]}`,
		`"children":{"n1":[{"rest":true,"except":["n1"]}]}`,
		`"children":{"n1":[{"rest":true,"except":["n3"]}],"n2":[{"rest":true,"except":["n3"]}]}`,
		`"updates":[{"ref":"n1","role":"root","bounds":null},{"ref":"n2","role":"root","bounds":null}]`,
		`"updates":[{"ref":"n1","role":"root","bounds":null}],"children":{"n2":[{"refs":["n1"]}]}`,
		`"updates":[{"ref":"n1","role":"root","bounds":null}],"children":{"n2":[{"rest":true,"except":["n1"]}]}`,
		`"children":{"n2":[{"rest":true,"except":["n3"]}],"n1":[{"ref":"n3","role":"view"}]}`,
	} {
		reject(deltaPrefix + "," + member + "}")
	}
	for _, row := range []string{
		`null`, `{}`, `{"role":"view"}`, `{"ref":"n2"}`, `{"ref":"n0","role":"view"}`,
		`{"ref":"n2","Role":"view"}`, `{"ref":"n2","role":"view","role":"text"}`,
		`{"chain":["n2","n3"],"role":"view"}`, `{"ref":"n2","chain":[],"role":"view"}`,
		`{"ref":"n2","role":"view","children":null}`, `{"ref":"n2","role":"view","children":[]}`,
		`{"ref":"n2","role":"view","children":[{"rest":true}]}`,
		`{"ref":"n2","role":"view","actions":null}`, `{"ref":"n2","role":"view","label":[null]}`,
		`{"ref":"n2","role":"view","label":null}`, `{"ref":"n2","role":"view","context":null}`,
		`{"ref":"n2","role":"view","actions":["tap","tap"]}`, `{"ref":"n2","role":"view","actions":["tap"],"tap_confidence":null}`,
		`{"ref":"n2","role":"button","tap_confidence":"declared"}`, `{"ref":"n2","role":"view","axis":"unknown"}`,
		`{"ref":"n2","role":"view","selected":0}`, `{"ref":"n2","role":"view","bounds":"hidden"}`,
		`{"ref":"n2","role":"view","bounds":[1,2,3,4]}`, `{"ref":"n2","role":"scroll"}`,
	} {
		reject(deltaPrefix + `,"updates":[` + row + `]}`)
		reject(deltaPrefix + `,"children":{"n1":[` + row + `]}}`)
	}
	reject(deltaPrefix + `,"updates":[{"ref":"n2","role":"view","children":[{"ref":"n3","role":"text"}]}]}`)
	for _, items := range []string{
		`{"refs":null}`, `{"refs":[]}`, `{"refs":["n0"]}`, `{"refs":["n2","n2"]}`,
		`{"refs":["n2"],"children":[]}`, `{"refs":["n2"],"context":false}`, `{"refs":["n2"],"role":"view"}`,
		`{"refs":["n2"]},{"refs":["n3"]}`, `{"refs":["n2"],"rest":true}`,
		`{"rest":false}`, `{"rest":null}`, `{"rest":true},{"rest":true}`, `{"except":["n2"]}`,
		`{"rest":true,"except":[]}`, `{"rest":true,"except":null}`, `{"rest":true,"except":["n2","n2"]}`,
		`{"rest":true,"except":["n2"]},{"refs":["n2"]}`, `{"refs":["n2"]},{"rest":true,"except":["n2"]}`,
		`{"rest":true,"ref":"n2","role":"view"}`, `{"rest":true,"unknown":false}`,
		`{"ref":"n2","role":"view"},{"refs":["n2"]}`, `{"refs":["n2"]},{"ref":"n2","role":"view"}`,
		`{"ref":"n2","role":"root","bounds":null}`,
		`{"ref":"n2","role":"view","children":[{"ref":"n2","role":"view"}]}`,
	} {
		reject(deltaPrefix + `,"children":{"n1":[` + items + `]}}`)
	}
}

func TestReadDeltaDirectivesNeverEnterFullTrees(t *testing.T) {
	for _, view := range []string{ViewCompact, ViewDetailed} {
		for _, item := range []string{`{"refs":["n2"]}`, `{"rest":true}`, `{"ref":"n2","role":"view","bounds":null,"except":["n3"]}`} {
			wire := `{"format":"full","scope":"` + Scope + `","view":"` + view + `","root":{"ref":"n1","role":"root","bounds":null,"children":[` + item + `]}}`
			if err := json.Unmarshal([]byte(wire), new(ReadTree)); err == nil {
				t.Errorf("accepted %s", wire)
			}
		}
	}
}
