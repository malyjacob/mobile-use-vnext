package mcp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode"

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
	const want = "18e876e2f11f795a0d80d5dd286df68e6c92531628c4dd040cfac4db7c1e5d5b"
	if got != want {
		t.Fatalf("discovery content digest = %s, want %s", got, want)
	}
}

// containsDisallowedCJK reports the first Han or CJK/fullwidth punctuation
// rune found in text, without flagging English typographic punctuation such as
// en/em dashes, curly quotes, or section signs.
func containsDisallowedCJK(text string) (rune, bool) {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) {
			return r, true
		}
	}
	return 0, false
}

// TestDiscoveryCatalogStyleGuards enforces catalog-wide JSON Schema dialect
// consistency (no array-typed "type", no "const") and English-only discovery
// prose across instructions, tool descriptions, and schemas.
func TestDiscoveryCatalogStyleGuards(t *testing.T) {
	if r, bad := containsDisallowedCJK(ServerInstructions()); bad {
		t.Fatalf("server instructions contain disallowed CJK/fullwidth rune U+%04X", r)
	}
	var walkSchema func(tool string, node any, path string)
	walkSchema = func(tool string, node any, path string) {
		switch typed := node.(type) {
		case map[string]any:
			for key, child := range typed {
				if key == "properties" {
					if props, ok := child.(map[string]any); ok {
						for propName, propVal := range props {
							walkSchema(tool, propVal, path+".properties."+propName)
						}
					}
					continue
				}
				if key == "type" {
					if _, isString := child.(string); !isString {
						t.Errorf("%s schema at %s uses non-string type %#v", tool, path, child)
					}
				}
				if key == "const" {
					t.Errorf("%s schema at %s uses forbidden const keyword", tool, path)
				}
				walkSchema(tool, child, path+"."+key)
			}
		case []any:
			for _, child := range typed {
				walkSchema(tool, child, path+"[]")
			}
		}
	}
	for _, tool := range CatalogSnapshot() {
		if r, bad := containsDisallowedCJK(tool.Description); bad {
			t.Errorf("%s description contains disallowed CJK/fullwidth rune U+%04X", tool.Name, r)
		}
		if r, bad := containsDisallowedCJK(string(tool.Schema)); bad {
			t.Errorf("%s schema contains disallowed CJK/fullwidth rune U+%04X", tool.Name, r)
		}
		var tree any
		if err := json.Unmarshal(tool.Schema, &tree); err != nil {
			t.Fatalf("%s schema decode: %v", tool.Name, err)
		}
		walkSchema(tool.Name, tree, "$")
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
					act(op, `,"wait_for":{}`, true, true)
					act(op, `,"wait_for":{"stable":true,"timeout_s":2}`, true, true)
					act(op, `,"wait_for":{"target":{"role":"input","action":"text"},"state":{"focused":false,"value":""},"until":"unique","full":true},"image":true`, true, true)
					act(op, `,"watch":{},"wait_for":{},"image":false`, false, false)
				}
				const key = `{"type":"key","key":"BACK"}`
				act(key, `,"wait_for":{"timeout_s":1,"stable":false}`, true, true)
				act(key, `,"wait_for":{"timeout_s":40,"target":{"text":"Loading"},"until":"absent"}`, true, true)
				act(key, `,"wait_for":{"target":{"text":"[","match":"regex"}}`, true, false)
				act(key, `,"wait_for":{"timeout_s":2,"timeout_s":2}`, true, false)
				act(key, `,"wait_for":{},"full":true`, false, false)
				act(`{"type":"key","key":"BACK","wait_for":{}}`, "", false, false)
				for _, options := range []string{
					`null`, `{"timeout_s":null}`, `{"Timeout_s":3}`, `{"timeout_s":"1"}`, `{"timeout_s":0}`, `{"timeout_s":41}`,
					`{"timeout_s":1,"stable":true}`, `{"image":false}`, `{"reference":"O1"}`, `{"target":{"ref":"n2"}}`,
					`{"target":{}}`, `{"state":{"focused":false}}`, `{"until":"exists"}`, `{"target":{"match":"regex"}}`,
				} {
					act(key, `,"wait_for":`+options, false, false)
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
				check(`{"kind":"find","query":" "}`, true, true)
				check(`{"kind":"find","query":["Mail","Email","com.example.mail"]}`, true, true)
				check(`{"kind":"find","query":["设置","Settings"]}`, true, true)
				check(`{"kind":"list","reference":"O1","query":["x"]}`, true, false)
				for _, n := range []int{16, 17} {
					check(`{"kind":"find","query":[`+strings.Repeat(`"x",`, n-1)+`"x"]}`, n == 16, n == 16)
				}
				for _, n := range []int{256, 257} {
					check(`{"kind":"find","query":"`+strings.Repeat("😀", n)+`"}`, n == 256, n == 256)
					check(`{"kind":"find","query":["`+strings.Repeat("😀", n)+`"]}`, n == 256, n == 256)
				}
				// Whitespace-only array items match minLength:1 in Schema and are rejected by DecodeApp.
				check(`{"kind":"find","query":["\t\u3000"]}`, true, false)
				for _, query := range []string{`[]`, `[""]`, `["x",null]`, `[["x"]]`, `[1]`, `1`, `true`, `{}`} {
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
			case "wait_for", "inspect":
				prefix := `{"reference":"O1"`
				if def.name == "wait_for" {
					check(`{"reference":"O1","target":{"role":"input"}}`, false, false)
					check(`{"reference":"O1","timeout_s":1,"stable":true}`, true, false)
					prefix += `,"timeout_s":2`
					check(prefix+`,"ref":"n1"}`, false, false)
					check(prefix+`,"until":"absent"}`, false, false)
					check(prefix+`,"target":{"role":"switch"},"until":"unique","state":{"checked":false},"stable":true}`, true, true)
				} else {
					check(prefix+`,"ref":"n2"}`, true, true)
					check(prefix+`,"ref":"n0"}`, false, false)
					check(prefix+`,"ref":"n2","target":{"role":"view"}}`, false, false)
				}
				check(prefix+"}", true, true)
				check(prefix+`,"target":{"text":"Ready|Download","role":"button","action":"tap","match":"regex"}}`, true, true)
				check(prefix+`,"target":{"action":"text"},"state":{"value":"","focused":false}}`, true, true)
				check(prefix+`,"target":{"text":" "}}`, true, false)
				check(prefix+`,"target":{"text":"^","match":"regex"}}`, true, false)
				for _, field := range []string{
					`"query":"ready"`, `"absent_query":"busy"`, `"query_mode":"regex"`, `"node":"n1"`,
					`"state":{"checked":false}`, `"target":{}`, `"target":{"ref":"n3"}`, `"target":{"match":"exact"}`,
					`"target":{"text":"a","match":"literal"}`, `"target":{"role":"root"}`,
					`"target":{"action":"text","match":"exact"}`, `"target":{"resource":"id"}`,
					`"target":{"text":"a"},"state":{}`, `"target":{"role":"text"},"state":{"checked":null}`,
				} {
					check(prefix+","+field+"}", false, false)
				}
			}
		})
	}
}
