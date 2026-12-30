package protocol

import (
	"encoding/json/v2"
	"testing"
)

func TestFlatActContract(t *testing.T) {
	const tap = `{"reference":"O1","kind":"tap","target":{"ref":"n6"}}`
	req, err := DecodeAct([]byte(tap))
	if err != nil || req.Operation.Type != "tap" {
		t.Fatalf("flat tap: %v", err)
	}
	for _, body := range []string{
		`{"reference":"O1","operation":{"type":"tap","target":{"ref":"n6"}}}`,
		`{"reference":"O1","type":"tap","target":{"ref":"n6"}}`,
		tap[:len(tap)-1] + `,"operation":{}}`,
		tap[:len(tap)-1] + `,"submit":"enter_key"}`,
		tap[:len(tap)-1] + `,"auto_submit":false}`,
		tap[:len(tap)-1] + `,"submit_ref":"enter_key"}`,
		tap[:len(tap)-1] + `,"kind":"tap"}`,
		tap + `{}`,
	} {
		if _, e := DecodeAct([]byte(body)); e == nil || e.HTTPStatus != 422 {
			t.Errorf("accepted %s: %v", body, e)
		}
	}
	_, act := DecodeAct([]byte(`{"reference":"O1","kind":"open"}`))
	_, app := DecodeApp([]byte(`{"kind":"tap"}`))
	for tool, e := range map[string]*APIError{"act": act, "app": app} {
		if e == nil || e.Details["reason"] != "invalid_enum" || e.Details["field"] != "kind" || (e.Details["allowed_kinds"] != nil) != (tool == "app") {
			t.Errorf("%s: %+v", tool, e)
		}
	}
}

func TestFlatActRequiredAndForeignFields(t *testing.T) {
	point := map[string]int{"x": 0, "y": 0}
	for kind, fields := range map[string]map[string]any{
		"tap": {"target": point}, "long_press": {"target": point}, "text": {"target": point, "text": ""},
		"swipe":  {"from": point, "to": map[string]int{"x": 1, "y": 2}},
		"scroll": {"target": point, "direction": "down"}, "key": {"key": "BACK"},
		"double_tap": {"target": point}, "pinch": {"target": point, "direction": "expand"},
	} {
		t.Run(kind, func(t *testing.T) {
			fields["reference"] = "O1"
			fields["kind"] = kind
			check := func(want bool) {
				t.Helper()
				body, e := json.Marshal(fields)
				if e != nil {
					t.Fatal(e)
				}
				_, err := DecodeAct(body)
				if (err == nil) != want {
					t.Fatalf("body=%s error=%v", body, err)
				}
			}
			check(true)
			for k, v := range fields {
				delete(fields, k)
				check(false)
				fields[k] = v
			}
			if kind == "text" {
				fields["key"] = "BACK"
			} else {
				fields["submit"] = "enter_key"
			}
			check(false)
		})
	}
}
