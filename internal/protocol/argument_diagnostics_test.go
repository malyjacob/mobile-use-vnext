package protocol

import (
	"strings"
	"testing"
)

type testArgumentCodec struct {
	decode    func([]byte) *APIError
	roundTrip func([]byte) error
}

func argumentDecode[T interface{ Encode() ([]byte, error) }](decode func([]byte) (T, *APIError)) testArgumentCodec {
	return testArgumentCodec{
		decode: func(body []byte) *APIError { _, err := decode(body); return err },
		roundTrip: func(body []byte) error {
			req, err := decode(body)
			if err != nil {
				return err
			}
			canonical, encodeErr := req.Encode()
			if encodeErr != nil {
				return encodeErr
			}
			if _, err = decode(canonical); err != nil {
				return err
			}
			return nil
		},
	}
}

var admissionCodecs = map[string]testArgumentCodec{
	"start":     argumentDecode(DecodeStart),
	"status":    argumentDecode(DecodeStatus),
	"observe":   argumentDecode(DecodeObserve),
	"end":       argumentDecode(DecodeEnd),
	"keepalive": argumentDecode(DecodeKeepalive),
	"snap":      argumentDecode(DecodeSnap),
	"watch":     argumentDecode(DecodeWatch),
	"act":       argumentDecode(DecodeAct),
	"app":       argumentDecode(DecodeApp),
	"notify":    argumentDecode(DecodeNotify),
	"shell":     argumentDecode(DecodeShell),
	"wait_for":  argumentDecode(DecodeWaitFor),
	"inspect":   argumentDecode(DecodeInspect),
	"diagnose":  argumentDecode(DecodeDiagnose),
}

func TestArgumentRepair(t *testing.T) {
	cases := []struct{ tool, valid, invalid, reason, field, hint string }{
		{"app", `{"kind":"find"}`, `{"Kind":"find","kind":"find"}`, "field_case", "kind", "移除"},
		{"app", `{"kind":"find","target":{"task_id":1}}`, `{"kind":"find","target":{"task_id":"1"}}`, "wrong_type", "target.task_id", "整数"},
		{"snap", `{"reference":"O1","node":"n1","strict":false}`, `{"reference":"O1","strict":false}`, "requires_field_value", "strict", "node"},
		{"snap", `{"reference":"O1","region":[0,1,2,3]}`, `{"reference":"P1","region":[0,1,2,3]}`, "requires_field_value", "reference", "O"},
		{"watch", `{"reference":"O1","fps":1}`, `{"reference":"O1","fps":3}`, "invalid_enum", "fps", "0.5"},
		{"wait_for", `{"reference":"P1","timeout_s":2}`, `{"reference":"P1"}`, "missing_field", "timeout_s", "整数秒"},
		{"wait_for", `{"reference":"P1","timeout_s":2,"target":{"text":"a","match":"regex"}}`, `{"reference":"P1","timeout_s":2,"target":{"text":"(?:(?:abcd){1000}){1000}","match":"regex"}}`, "regex_too_complex", "target.text", "简化"},
		{"wait_for", `{"reference":"P1","timeout_s":2,"target":{"text":"a"}}`, `{"reference":"P1","timeout_s":2,"target":{}}`, "missing_field", "target", "text"},
		{"inspect", `{"reference":"O1","target":{"role":"text"},"state":{"value":""}}`, `{"reference":"O1","target":{"role":"text"},"state":{}}`, "empty_value", "state", "value"},
		{"inspect", `{"reference":"O1","target":{"text":"a","match":"exact"}}`, `{"reference":"O1","target":{"match":"exact"}}`, "requires_field_value", "target.match", "target.text"},
		{"inspect", `{"reference":"O1","target":{"role":"text"}}`, `{"reference":"O1","target":{"role":"unknown"}}`, "invalid_enum", "target.role", "text"},
		{"act", `{"reference":"O1","kind":"key","key":"A"}`, `{"reference":"O1","kind":"key","key":"A","text":"bad"}`, "field_not_allowed", "text", "移除"},
		{"act", `{"reference":"O1","kind":"key","key":"A"}`, `{"reference":"O1","kind":"key","key":"A","Text":"bad"}`, "field_case", "text", "移除"},
		{"act", `{"reference":"O1","kind":"key","key":"A","watch":{}}`, `{"reference":"O1","kind":"key","key":"A","watch":{},"wait_for":{}}`, "conflicting_fields", "", "wait_for"},
		{"act", `{"reference":"O1","kind":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4}}`, `{"reference":"O1","kind":"swipe","from":{"x":1},"to":{"x":3,"y":4}}`, "missing_field", "from.y", "整数"},
		{"act", `{"reference":"O1","kind":"tap","target":{"ref":"n1"}}`, `{"reference":"O1","kind":"tap","target":{"ref":"n1","x":0,"y":0}}`, "conflicting_fields", "target", "二选一"},
		{"notify", `{"title":"x","message":"y"}`, `{"title":"","message":"y"}`, "empty_value", "title", "空白"},
		{"shell", `{"reference":"P1","command":"x"}`, `{"reference":"P1","command":"x\u0000"}`, "invalid_format", "command", "NUL"},
		{"app", `{"kind":"find"}`, `{"kind":"find","query":[]}`, "invalid_length", "query", "16"},
		{"start", `{}`, `{"extra":"PRIVATE"}`, "unknown_field", "", "{}"},
		{"status", `{}`, `{"reference":null}`, "null_not_allowed", "reference", "省略"},
		{"diagnose", `{"reference":"O1"}`, `{"Reference":"O1"}`, "field_case", "reference", "reference"},
		{"observe", `{"reference":"P1","wait_ms":0}`, `{"reference":"P1","wait_ms":-1}`, "out_of_range", "wait_ms", "10000"},
		{"end", `{"reference":"P1","allow_borrowed":false}`, `{"reference":"P1","allow_borrowed":"false"}`, "wrong_type", "allow_borrowed", "布尔"},
		{"keepalive", `{"reference":"P1","duration_minutes":30}`, `{"reference":"P1","duration_minutes":0}`, "out_of_range", "duration_minutes", "120"},
		{"shell", `{"reference":"P1","command":"ok","timeout_s":1}`, `{"reference":"P1","command":"ok","timeout":1}`, "unknown_field", "", "timeout_s"},
		{"notify", `{"title":"a","message":"b"}`, `{"title":"a","body":"PRIVATE"}`, "unknown_field", "", "message"},
		{"notify", `{"title":"a","message":"b"}`, `{"title":"a","message":1}`, "wrong_type", "message", "字符串"},
		{"snap", `{"reference":"O1","region":[0,1,2,3]}`, `{"reference":"O1","region":[0,"1",2,3]}`, "wrong_type", "region[1]", "整数"},
		{"watch", `{"reference":"O1","frames":6}`, `{"reference":"O1","frames":"6"}`, "wrong_type", "frames", "整数"},
		{"wait_for", `{"reference":"O1","timeout_s":2,"stable":true}`, `{"reference":"O1","timeout_s":1,"stable":true}`, "out_of_range", "timeout_s", "2"},
		{"inspect", `{"reference":"O1","target":{"action":"tap"},"state":{"focused":false}}`, `{"reference":"O1","target":{"action":"tap"},"state":{"focused":"false"}}`, "wrong_type", "state.focused", "布尔"},
		{"inspect", `{"reference":"O1","ref":"n1"}`, `{"reference":"O1","ref":"bad"}`, "invalid_format", "ref", "n1"},
		{"inspect", `{"reference":"O1"}`, `{"reference":"P1"}`, "invalid_format", "reference", "O"},
		{"act", `{"reference":"O1","kind":"tap","target":{"ref":"n1"}}`, `{"reference":"O1","Kind":"tap","target":{"ref":"n1"}}`, "field_case", "kind", "kind"},
		{"act", `{"reference":"O1","kind":"long_press","target":{"x":0,"y":0}}`, `{"reference":"O1","kind":"long_press","target":{"x":0,"y":null}}`, "null_not_allowed", "target.y", "整数"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","submit":null}`, "null_not_allowed", "submit", "enter_key"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","submit":42}`, "wrong_type", "submit", "enter_key"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","submit":""}`, "empty_value", "submit", "enter_key"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","submit":"Enter_Key"}`, "invalid_format", "submit", "enter_key"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","submit":"n0"}`, "invalid_format", "submit", "enter_key"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","submit":"` + "n" + strings.Repeat("1", MaxSubmitLen) + `"}`, "invalid_length", "submit", "64"},
		{"act", `{"reference":"O1","kind":"tap","target":{"ref":"n1"}}`, `{"reference":"O1","kind":"tap","target":{"ref":"n1"},"submit":"n2"}`, "field_not_allowed", "submit", "移除"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","auto_submit":true}`, "unknown_field", "", "submit"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","submit_ref":"enter_key"}`, "unknown_field", "", "submit"},
		{"act", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":""}`, `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"","press_enter":true}`, "unknown_field", "", "submit"},
		{"act", `{"reference":"O1","kind":"swipe","from":{"x":0,"y":0},"to":{"x":1,"y":0}}`, `{"reference":"O1","kind":"swipe","from":{"x":0,"y":0},"to":{"x":0,"y":0}}`, "conflicting_fields", "", "to"},
		{"act", `{"reference":"O1","kind":"scroll","target":{"ref":"n1"},"direction":"down"}`, `{"reference":"O1","kind":"scroll","target":{"ref":"n1"},"direction":"near"}`, "invalid_enum", "direction", "down"},
		{"act", `{"reference":"O1","kind":"scroll","target":{"ref":"n1"},"direction":"down"}`, `{"reference":"O1","kind":"scroll","container":{"ref":"n1"},"direction":"down"}`, "unknown_field", "", "target"},
		{"act", `{"reference":"O1","kind":"key","key":"A","modifiers":["CTRL"]}`, `{"reference":"O1","kind":"key","key":"A","modifiers":["CTRL","CTRL"]}`, "duplicate_item", "modifiers[1]", "重复"},
		{"act", `{"reference":"O1","kind":"double_tap","target":{"x":1,"y":0}}`, `{"reference":"O1","kind":"double_tap","target":{"ref":"n1"}}`, "field_not_allowed", "target.ref", "x"},
		{"act", `{"reference":"O1","kind":"pinch","direction":"expand","target":{"x":1,"y":0}}`, `{"reference":"O1","kind":"pinch","direction":"up","target":{"x":1,"y":0}}`, "invalid_enum", "direction", "expand"},
		{"act", `{"reference":"O1","kind":"key","key":"A","watch":{"frames":6}}`, `{"reference":"O1","kind":"key","key":"A","watch":{"frames":"6"}}`, "wrong_type", "watch.frames", "整数"},
		{"act", `{"reference":"O1","kind":"key","key":"A","wait_for":{"target":{"match":"regex","text":"a"}}}`, `{"reference":"O1","kind":"key","key":"A","wait_for":{"target":{"match":"regex","text":"["}}}`, "invalid_regex", "wait_for.target.text", "正则"},
		{"app", `{"kind":"find","query":["ok","abc"]}`, `{"kind":"find","query":["ok",null]}`, "null_not_allowed", "query[1]", "字符串"},
		{"app", `{"kind":"list","reference":"P1"}`, `{"kind":"list"}`, "missing_field", "reference", "list"},
		{"app", `{"kind":"open","reference":"O1","target":{"app":"com.example"}}`, `{"kind":"open","reference":"O1","target":{}}`, "missing_field", "target.app", "包名"},
		{"app", `{"kind":"open","reference":"O1","target":{"app":"com.example"}}`, `{"kind":"open","reference":"O1","target":{"app":"com.example","task_id":1}}`, "field_not_allowed", "target.task_id", "移除"},
		{"app", `{"kind":"claim","reference":"O1","target":{"task_id":1}}`, `{"kind":"claim","reference":"O1","target":{"app":"com.example","task_id":1}}`, "conflicting_fields", "target", "二选一"},
		{"app", `{"kind":"handoff","reference":"O1","target":{"task_id":1},"restore_foreground":false}`, `{"kind":"handoff","reference":"O1","target":{"task_id":1},"restore_foreground":"false"}`, "wrong_type", "restore_foreground", "布尔"},
		{"app", `{"kind":"close","reference":"O1","target":{"task_id":1}}`, `{"kind":"close","reference":"O1","target":{"task_id":0}}`, "out_of_range", "target.task_id", "正整数"},
		{"app", `{"kind":"kill","reference":"O1","target":{"app":"com.example"}}`, `{"kind":"kill","reference":"O1","target":{"app":"bad!"}}`, "invalid_format", "target.app", "包名"},
		{"app", `{"kind":"find"}`, `{"Kind":"find"}`, "field_case", "kind", "kind"},
		{"start", `{}`, ``, "invalid_json", "", "{}"},
		{"start", `{}`, `[]`, "expected_object", "", "对象"},
		{"start", `{}`, `{} {}`, "trailing_value", "", "一个"},
		{"notify", `{"title":"a","message":"b"}`, `{"title":"a","title":"a","message":"b"}`, "duplicate_field", "title", "保留"},
		{"wait_for", `{"reference":"O1","timeout_s":1,"target":{"text":"a","match":"regex"}}`, `{"reference":"O1","timeout_s":1,"target":{"text":"a*","match":"regex"}}`, "regex_empty_match", "target.text", "字符"},
		{"notify", `{"title":"x","message":"x"}`, `{"title":" ","message":"x"}`, "empty_value", "title", "空白"},
		{"snap", `{"reference":"O1","region":[0,1,2,3]}`, `{"reference":"O1","region":[0,1,2]}`, "invalid_length", "region", "4"},
	}
	for _, tc := range cases {
		t.Run(tc.tool+"/"+tc.reason+"/"+tc.field, func(t *testing.T) {
			decode := admissionCodecs[tc.tool].decode
			err := decode([]byte(tc.invalid))
			if err == nil || err.Code != CodeInvalidRequest || err.Details["reason"] != tc.reason {
				t.Fatalf("want %s, got %+v", tc.reason, err.Public())
			}
			field, _ := err.Details["field"].(string)
			if field != tc.field || !strings.Contains(err.Message, tc.hint) || strings.Contains(err.Message, "PRIVATE") {
				t.Fatalf("field=%q message=%q, want %q + %q", field, err.Message, tc.field, tc.hint)
			}
			if err := admissionCodecs[tc.tool].roundTrip([]byte(tc.valid)); err != nil {
				t.Fatalf("corrected request rejected: %v", err)
			}
		})
	}
}

func TestArgumentStablePrimary(t *testing.T) {
	for _, tc := range []struct{ tool, reason, field, a, b string }{
		{"observe", "null_not_allowed", "full", `{"reference":"O1","image":null,"full":null}`, `{"full":null,"image":null,"reference":"O1"}`},
		{"act", "invalid_enum", "kind", `{"reference":"O1","image":null,"kind":"bad","PRIVATE":1}`, `{"PRIVATE":1,"kind":"bad","image":null,"reference":"O1"}`},
		{"app", "missing_field", "kind", `{"target":42,"query":null}`, `{"query":null,"target":42}`},
	} {
		var message string
		for range 10 {
			for _, raw := range []string{tc.a, tc.b} {
				err := admissionCodecs[tc.tool].decode([]byte(raw))
				if err == nil || err.Details["reason"] != tc.reason || err.Details["field"] != tc.field || message != "" && message != err.Message {
					t.Fatalf("%s: %+v", tc.tool, err.Public())
				}
				message = err.Message
			}
		}
	}
}

func BenchmarkToolArguments(b *testing.B) {
	for _, tc := range []struct{ tool, name, raw string }{
		{"act", "valid", `{"reference":"O1","kind":"key","key":"A"}`},
		{"app", "valid", `{"kind":"find","query":["ok"]}`},
		{"act", "multiple", `{"reference":"O1","kind":"bad","extra":false,"image":null}`},
		{"app", "multiple", `{"kind":"find","query":[null],"extraneous":1}`},
	} {
		b.Run(tc.tool+"/"+tc.name, func(b *testing.B) {
			body := []byte(tc.raw)
			decode := admissionCodecs[tc.tool].decode
			b.ReportAllocs()
			for b.Loop() {
				decode(body)
			}
		})
	}
}
