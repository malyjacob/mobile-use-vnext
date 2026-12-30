package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestDiagnosisReferenceBudget(t *testing.T) {
	for _, size := range []int{64, 65, 16385} {
		ref := "n" + strings.Repeat("1", size-1)
		w := []WarningView{{Code: "action_assumed", Refs: []string{ref}}}
		if !ValidWarnings(w) {
			t.Fatal("unrelated warning contract changed")
		}
		for _, field := range []string{`"warnings":[{"code":"action_assumed","refs":["REF"]}]`, `"wait":{"trigger":"timeout","condition":"unmet","observation_id":"O1","total":1,"matches":["REF"],"elapsed_ms":0}`, `"auto_recovery":{"strategy":"transient_retry","original_ref":"REF","recovered_ref":"REF","attempts":1}`} {
			raw := `{"coverage":"original_record","operation":"P1","operation_info":{"tool":"act","action":"tap","state":"finished"},"summary":"ok","issues":[],"truncated":false,"outcome":"executed",` + strings.ReplaceAll(field, "REF", ref) + "}"
			var d DiagnosisView
			err := json.Unmarshal([]byte(raw), &d)
			if (err == nil) != (size <= 64) {
				t.Errorf("size %d field %s: %v", size, field, err)
			}
		}
	}
}
func TestDiagnosisUnavailableShape(t *testing.T) {
	const raw = `{"truncated":false,"issues":[],"coverage":"record_unavailable","summary":"未找到可用的原记录"`
	for _, extra := range []string{"", `,"operation":"P1"`, `,"timing_ms":{}`, `,"unknown":true`, `,"issues":[]`, `,"stats":null`} {
		var d DiagnosisView
		if err := json.Unmarshal([]byte(raw+extra+"}"), &d); (err == nil) != (extra == "") {
			t.Errorf("%s: %v", extra, err)
		}
	}
}
