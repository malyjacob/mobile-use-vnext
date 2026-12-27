package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestTapConfidenceWire(t *testing.T) {
	for _, variant := range []string{"", `,"tap_confidence":"native"`, `,"tap_confidence":"declared"`, `,"tap_confidence":"inferred"`} {
		raw := `{"ref":"n2","role":"button","actions":["tap"]` + variant + `}`
		for _, obj := range []any{new(Node), new(ReadNode)} {
			if err := json.Unmarshal([]byte(raw), obj); err != nil {
				t.Errorf("valid %T rejected: %v", obj, err)
				continue
			}
			b, err := JSON(obj)
			emit := variant != "" && !strings.Contains(variant, "native")
			if err != nil || strings.Contains(string(b), "tap_confidence") != emit {
				t.Errorf("wrong confidence %T: %s, %v", obj, b, err)
			}
		}
	}
	for _, v := range []string{
		`"tap_confidence":"native"`, `"tap_confidence":null`, `"actions":["tap"],"tap_confidence":null`,
		`"actions":["tap"],"tap_confidence":"inferred","tap_confidence":"native"`,
		`"actions":["tap"],"tap_confidence":"Native"`, `"actions":["tap"],"tap_confidence":1`,
		`"actions":["tap"],"tap_confidence":""`, `"actions":["tap"],"tap_confidence":"declared","context":true`,
		`"actions":["tap"],"confidence":"native"`,
	} {
		for _, obj := range []any{new(Node), new(ReadNode)} {
			if json.Unmarshal([]byte(`{"ref":"n2","role":"button",`+v+`}`), obj) == nil {
				t.Fatalf("accepted %T %s", obj, v)
			}
		}
	}
}
func TestTapConfidenceSetWire(t *testing.T) {
	for _, v := range []string{`"native"`, `"declared"`, `"inferred"`, "null", `"maybe"`, "false", "0", `""`} {
		obj := new(SetNode)
		raw := `{"tap_confidence":` + v + "}"
		err := json.Unmarshal([]byte(raw), obj)
		good := v == `"native"` || v == `"declared"` || v == `"inferred"` || v == "null"
		if (err == nil) != good {
			t.Errorf("%T %s: %v", obj, v, err)
			continue
		}
		if good {
			out, e := JSON(obj)
			if e != nil || string(out) != raw {
				t.Errorf("%T: %s: %v", obj, out, e)
			}
		}
	}
}

func TestTapConfidenceCandidates(t *testing.T) {
	const raw = `{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n3","relation":"child","executable":true`
	for _, tc := range []struct {
		extra         string
		good, emitted bool
	}{
		{"", true, false}, {`,"tap_confidence":"native"`, true, false},
		{`,"tap_confidence":"declared"`, true, true}, {`,"tap_confidence":"inferred"`, true, true},
		{`,"tap_confidence":null`, false, false}, {`,"tap_confidence":"other"`, false, false},
		{`,"tap_confidence":"declared","tap_confidence":"inferred"`, false, false},
		{`,"tap_confidence":17`, false, false}, {`,"Tap_Confidence":"declared"`, false, false},
		{`,"confidence":"declared"`, false, false}, {`,"label":["x"]`, false, false},
		{`,"role":"view"`, false, false}, {`,"actions":["tap"]`, false, false},
		{`,"bounds":[0,0,30,50]`, false, false},
	} {
		var e Error
		err := json.Unmarshal([]byte(raw+tc.extra+"}]}}"), &e)
		if (err == nil) != tc.good {
			t.Fatalf("candidate %s: %v", tc.extra, err)
		}
		if err == nil {
			c := e.Details["candidates"].([]any)[0].(map[string]any)
			if _, ok := c["tap_confidence"]; ok != tc.emitted {
				t.Fatalf("candidate %s: %v", tc.extra, c)
			}
		}
	}
	for _, relation := range []string{"child", "ancestor", "overlapping", "competing", "page_scroll"} {
		body := `{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n3","relation":"` + relation + `","executable":true}]}}`
		if err := json.Unmarshal([]byte(body), new(Error)); err != nil {
			t.Fatalf("rejected valid relation %q: %v", relation, err)
		}
	}
	for _, bad := range []string{
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":null}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":{}}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n1","relation":"child","executable":true},{"ref":"n2","relation":"child","executable":true},{"ref":"n3","relation":"child","executable":true},{"ref":"n4","relation":"child","executable":true},{"ref":"n5","relation":"child","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"relation":"child","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"","relation":"child","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"x1","relation":"child","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n0","relation":"child","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n3","relation":"sibling","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n3","relation":"nearby","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n3","relation":"","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n3","executable":true}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n3","relation":"child"}]}}`,
		`{"code":"no_safe_point","message":"blocked","details":{"candidates":[{"ref":"n3","relation":"child","executable":"true"}]}}`,
	} {
		if json.Unmarshal([]byte(bad), new(Error)) == nil {
			t.Fatalf("accepted invalid candidate payload: %s", bad)
		}
	}
}
