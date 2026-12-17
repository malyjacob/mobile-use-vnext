package mcp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

// Keep a content baseline alongside the description-free structural baseline.
// This covers the instructions and annotations absent from the release fingerprint.
func TestDiscoveryContent(t *testing.T) {
	wire, err := json.Marshal(CatalogSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%x", sha256.Sum256(append([]byte(ServerInstructions()), wire...)))
	const want = "d1b5774dd1e6513ac136e4c29739e1269ef6a05aecda40849d41281f918b23ee"
	if got != want {
		t.Fatalf("discovery content digest = %s, want %s", got, want)
	}
}

func TestPublishedSchemas(t *testing.T) {
	for _, def := range toolCatalog {
		t.Run(def.name, func(t *testing.T) {
			var schema jsonschema.Schema
			if err := json.Unmarshal(def.schema, &schema); err != nil {
				t.Fatal(err)
			}
			rs, err := schema.Resolve(nil)
			if err != nil {
				t.Fatal(err)
			}
			// Compare validation with actual adapter admission. The flat app shape and
			// cross-field conditions deliberately leave some decisions to the decoder.
			check := func(body string, shape, admit bool) {
				t.Helper()
				var instance any
				if err := json.Unmarshal([]byte(body), &instance); err != nil {
					t.Fatal(err)
				}
				if err := rs.Validate(instance); (err == nil) != shape {
					t.Errorf("shape(%s) want %t, error %v", body, shape, err)
				}
				if _, apiErr := prepareCall(nil, def, []byte(body)); (apiErr == nil) != admit {
					t.Errorf("decode(%s) want %t", body, admit)
				}
			}
			switch def.name {
			case "act":
				act := func(op, extra string, shape, admit bool) {
					t.Helper()
					check(`{"reference":"O1","operation":`+op+extra+"}", shape, admit)
				}
				for _, op := range []string{
					`{"type":"tap","target":{"ref":"n1"}}`,
					`{"type":"long_press","target":{"x":1,"y":1}}`,
					`{"type":"text","text":"a","target":{"ref":"n1"}}`,
					`{"type":"text","text":"","auto_submit":false,"target":{"ref":"n1"}}`,
					`{"type":"text","text":"a","auto_submit":true,"target":{"ref":"n1"},"submit_ref":"n2"}`,
					`{"type":"swipe","from":{"x":0,"y":0},"to":{"x":5,"y":5}}`,
					`{"type":"scroll","container":{"ref":"n1"},"direction":"down"}`,
					`{"type":"key","key":"BACK"}`,
					`{"type":"double_tap","target":{"x":1,"y":1}}`,
					`{"type":"pinch","target":{"x":1,"y":1},"direction":"expand"}`,
				} {
					act(op, "", true, true)
					act(op, `,"image":false,"watch":{}`, true, true)
					act(op, `,"image":true,"watch":{}`, false, false)
				}
				for _, op := range []string{
					`{"type":"tap"}`,
					`{"type":"tap","target":{"ref":"n2","x":1,"y":2}}`,
					`{"type":"long_press","target":{"x":1,"y":2},"bubble":false}`,
					`{"type":"text","text":"a","target":{"ref":"n1"},"submit_ref":"n2"}`,
					`{"type":"text","text":"","auto_submit":false,"target":{"ref":"n1"},"submit_ref":"n2"}`,
					`{"type":"key","key":"HOME","modifiers":["CTRL"]}`,
					`{"type":"key","key":"A","modifiers":["CTRL","CTRL"]}`,
					`{"type":"scroll","container":{"ref":"n1"},"direction":"down","amount":"normal"}`,
					`{"type":"pinch","target":{"x":1,"y":1},"direction":"expand","amount":"full"}`,
					`{"type":"double_tap","target":{"ref":"n1"}}`,
					`{"type":"swipe","from":{"x":0,"y":0},"to":{"x":5,"y":5},"duration_ms":49}`,
				} {
					act(op, "", false, false)
				}
				act(`{"type":"swipe","from":{"x":0,"y":0},"to":{"x":0,"y":0}}`, "", true, false)
			case "app":
				check(`{"kind":"find","query":""}`, true, true)
				check(`{"kind":"find","query":["微信","WeChat","com.tencent.mm"]}`, true, true)
				check(`{"kind":"list","reference":"O1","query":["x"]}`, true, false)
				for _, n := range []int{16, 17} {
					check(`{"kind":"find","query":[`+strings.Repeat(`"x",`, n-1)+`"x"]}`, n == 16, n == 16)
				}
				for _, n := range []int{256, 257} {
					check(`{"kind":"find","query":["`+strings.Repeat("😀", n)+`"]}`, n == 256, n == 256)
				}
				for _, query := range []string{`[]`, `[""]`, `["\t\u3000"]`, `["x",null]`, `[["x"]]`, `[1]`} {
					check(`{"kind":"find","query":`+query+`}`, false, false)
				}
				for _, body := range []string{
					`{"kind":"find","scope":"primary"}`, `{"kind":"list","reference":"P1","app":"com.example"}`,
					`{"kind":"open","reference":"O1","target":{"app":"com.example"}}`,
					`{"kind":"claim","reference":"O1","target":{"task_id":1}}`,
					`{"kind":"handoff","reference":"O1","target":{"task_id":1},"restore_foreground":true}`,
					`{"kind":"close","reference":"O1","target":{"task_id":1}}`,
					`{"kind":"kill","reference":"O1","target":{"app":"com.example"}}`,
				} {
					check(body, true, true)
				}
				check(`{"kind":"list"}`, true, false)
				check(`{"kind":"open","reference":"O1","app":"com.example"}`, true, false)
				check(`{"kind":"claim","reference":"O1","target":{"app":"com.example","task_id":1}}`, true, false)
			case "wait_for":
				check(`{"reference":"O1","timeout_s":1,"stable":true}`, true, false)
				check(`{"reference":"O1","timeout_s":2,"query":"ready","absent_query":"busy","stable":true}`, true, true)
			}
		})
	}
}
