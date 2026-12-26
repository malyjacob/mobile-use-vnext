package mcp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Keep a content baseline alongside the description-free structural baseline.
// This covers the instructions and annotations absent from the release fingerprint.
func TestDiscoveryContent(t *testing.T) {
	wire, err := json.Marshal(CatalogSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%x", sha256.Sum256(append([]byte(ServerInstructions()), wire...)))
	const want = "ed8dabf0c87b8a35dc81102179eea8850f5f5bf032e77bd0474a96fa1e103cb7"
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
			var example int
			check := func(body string, shape, admit bool) {
				t.Helper()
				example++
				var instance any
				if err := json.Unmarshal([]byte(body), &instance); err != nil {
					t.Fatal(err)
				}
				if err := rs.Validate(instance); (err == nil) != shape {
					t.Errorf("example %d: schema acceptance = %t, want %t", example, err == nil, shape)
				}
				if _, apiErr := prepareCall(nil, def, []byte(body)); (apiErr == nil) != admit {
					t.Errorf("example %d: decoder acceptance = %t, want %t", example, apiErr == nil, admit)
				}
			}
			switch def.name {
			case "start":
				check(`{}`, true, true)
				check(`{"reference":"O1"}`, false, false)
			case "status", "diagnose":
				check(`{}`, true, true)
				check(`{"reference":"P1"}`, true, true)
				check(`{"reference":"O1"}`, true, true)
				check(`{"reference":null}`, false, false)
			case "observe":
				check(`{"reference":"P1","wait_ms":10000,"image":true}`, true, true)
				check(`{"reference":"O1","wait_ms":10001}`, false, false)
				check(`{"full":true}`, false, false)
			case "snap":
				check(`{"reference":"P1"}`, true, true)
				for _, band := range []string{"top", "middle", "bottom"} {
					check(`{"reference":"P1","region":"`+band+`"}`, true, true)
				}
				check(`{"reference":"O1","node":"n1"}`, true, true)
				check(`{"reference":"O1","node":"n1","strict":true}`, true, true)
				check(`{"reference":"O1","node":"n1","strict":false}`, true, true)
				check(`{"reference":"O1","region":[0,0,20,30]}`, true, true)
				// Whether a rectangle fits the screen is checked later by the engine.
				check(`{"reference":"O1","region":[-1,0,20,30]}`, true, true)
				for _, region := range []string{`"center"`, `[0,0,20]`, `[0,0,20,30,40]`, `[0,0,20.5,30]`, `[0,0,null,30]`} {
					check(`{"reference":"O1","region":`+region+"}", false, false)
				}
				// These combinations fit the published shape but fail DecodeSnap.
				check(`{"reference":"P1","region":[0,0,20,30]}`, true, false)
				check(`{"reference":"P1","node":"n1"}`, true, false)
				check(`{"reference":"O1","node":"n1","region":"top"}`, true, false)
				check(`{"reference":"O1","strict":false}`, true, false)
			case "keepalive":
				check(`{"reference":"P1","duration_minutes":5}`, true, true)
				check(`{"reference":"O1","duration_minutes":120}`, true, true)
				check(`{"reference":"O1","duration_minutes":121}`, false, false)
			case "end":
				check(`{"reference":"O1","allow_borrowed":false}`, true, true)
				check(`{"allow_borrowed":true}`, false, false)
			case "notify":
				check(`{"title":"Check phone","message":"Please check the screen."}`, true, true)
				check(`{"title":"","message":"Please check the screen."}`, false, false)
				check(`{"title":"Check phone","message":""}`, false, false)
				check(`{"title":"   ","message":"Please check the screen."}`, true, false)
				check(`{"text":"legacy"}`, false, false)
			case "shell":
				check(`{"reference":"P1","command":"pwd","timeout_s":1}`, true, true)
				check(`{"reference":"O1","command":"pwd","timeout_s":901}`, false, false)
			case "watch":
				check(`{"reference":"O1","fps":0.5,"frames":12}`, true, true)
				check(`{"reference":"P1","fps":3}`, false, false)
				check(`{"reference":"P1","frames":1}`, false, false)
			case "act":
				type actSelector struct {
					Type                 string                     `json:"type"`
					MinProperties        *int                       `json:"minProperties"`
					AdditionalProperties *bool                      `json:"additionalProperties"`
					Properties           map[string]json.RawMessage `json:"properties"`
				}
				type actBranch struct {
					Properties struct {
						Type struct {
							Enum []string `json:"enum"`
						} `json:"type"`
						Target    actSelector `json:"target"`
						Container actSelector `json:"container"`
					} `json:"properties"`
				}
				var actSchema struct {
					Properties struct {
						Operation struct {
							AnyOf []actBranch `json:"anyOf"`
						} `json:"operation"`
					} `json:"properties"`
				}
				if err := json.Unmarshal(def.schema, &actSchema); err != nil {
					t.Fatalf("decode act schema: %v", err)
				}
				branches := actSchema.Properties.Operation.AnyOf
				if len(branches) != 7 {
					t.Fatalf("act operation branches = %d, want 7", len(branches))
				}
				for index, wantEnums := range [][]string{
					{"tap", "long_press"}, {"text"}, {"swipe"}, {"scroll"}, {"key"}, {"double_tap"}, {"pinch"},
				} {
					if got := branches[index].Properties.Type.Enum; !reflect.DeepEqual(got, wantEnums) {
						t.Errorf("act branch %d type enum = %v, want %v", index, got, wantEnums)
					}
				}
				checkSelector := func(name string, selector actSelector) {
					t.Helper()
					if selector.Type != "object" || selector.MinProperties == nil || *selector.MinProperties != 1 ||
						selector.AdditionalProperties == nil || *selector.AdditionalProperties {
						t.Errorf("%s selector shape = %+v", name, selector)
					}
					for _, property := range []string{"ref", "x", "y"} {
						if _, ok := selector.Properties[property]; !ok {
							t.Errorf("%s selector lacks %s", name, property)
						}
					}
					if len(selector.Properties) != 3 {
						t.Errorf("%s selector properties = %d, want 3", name, len(selector.Properties))
					}
				}
				checkSelector("tap/long_press target", branches[0].Properties.Target)
				checkSelector("text target", branches[1].Properties.Target)
				checkSelector("scroll container", branches[3].Properties.Container)
				for _, branch := range []struct {
					name     string
					selector actSelector
				}{
					{"double_tap target", branches[5].Properties.Target},
					{"pinch target", branches[6].Properties.Target},
				} {
					if branch.selector.AdditionalProperties == nil || *branch.selector.AdditionalProperties {
						t.Errorf("%s must stay closed", branch.name)
					}
					if _, ok := branch.selector.Properties["ref"]; ok {
						t.Errorf("%s must reject ref", branch.name)
					}
					for _, property := range []string{"x", "y"} {
						if _, ok := branch.selector.Properties[property]; !ok {
							t.Errorf("%s lacks %s", branch.name, property)
						}
					}
				}
				act := func(op, extra string, shape, admit bool) {
					t.Helper()
					check(`{"reference":"O1","operation":`+op+extra+"}", shape, admit)
				}
				for _, op := range []string{
					`{"type":"tap","target":{"ref":"n1"}}`,
					`{"type":"tap","target":{"x":1,"y":2}}`,
					`{"type":"tap","target":{"ref":"n1"},"bubble":false}`,
					`{"type":"long_press","target":{"ref":"n1"}}`,
					`{"type":"long_press","target":{"x":1,"y":2}}`,
					`{"type":"long_press","target":{"ref":"n1"},"bubble":false}`,
					`{"type":"text","text":"a","target":{"ref":"n1"}}`,
					`{"type":"text","text":"a","target":{"x":1,"y":2}}`,
					`{"type":"text","text":"","auto_submit":false,"target":{"ref":"n1"}}`,
					`{"type":"text","text":"a","auto_submit":true,"target":{"ref":"n1"},"submit_ref":"n2"}`,
					`{"type":"swipe","from":{"x":0,"y":0},"to":{"x":5,"y":5}}`,
					`{"type":"scroll","container":{"ref":"n1"},"direction":"down"}`,
					`{"type":"scroll","container":{"x":1,"y":2},"direction":"down"}`,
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
				// Single-layer {ref,x,y} selectors accept mixed or partial objects
				// by shape, then the strict protocol decoder rejects them.
				for _, op := range []string{
					`{"type":"tap","target":{"ref":"n1","x":1,"y":2}}`,
					`{"type":"tap","target":{"x":1}}`,
					`{"type":"tap","target":{"x":1},"bubble":false}`,
					`{"type":"long_press","target":{"ref":"n1","x":1,"y":2}}`,
					`{"type":"long_press","target":{"x":1}}`,
					`{"type":"long_press","target":{"x":1},"bubble":false}`,
					`{"type":"text","text":"a","target":{"ref":"n1","x":1,"y":2}}`,
					`{"type":"text","text":"a","target":{"x":1}}`,
					`{"type":"text","text":"a","target":{"y":2}}`,
					`{"type":"scroll","container":{"ref":"n1","x":1,"y":2},"direction":"down"}`,
					`{"type":"scroll","container":{"x":1},"direction":"down"}`,
				} {
					act(op, "", true, false)
				}
				const key = `{"type":"key","key":"BACK"}`
				act(`{"type":"key","key":"A","modifiers":["CTRL"]}`, "", true, true)
				act(`{"type":"key","key":"A","modifiers":["CTRL","ALT","SHIFT","META"]}`, "", true, true)
				act(`{"type":"text","text":"x","target":{"ref":"n1"},"auto_submit":true}`, "", true, true)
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
					`{"type":"tap","target":{}}`,
					`{"type":"tap","target":{"z":1}}`,
					`{"type":"tap","target":{"x":0,"y":1},"bubble":false}`,
					`{"type":"tap","target":{"ref":"n1","x":1,"y":2},"bubble":false}`,
					`{"type":"long_press","target":{}}`,
					`{"type":"long_press","target":{"z":1}}`,
					`{"type":"long_press","target":{"x":0,"y":1},"bubble":false}`,
					`{"type":"long_press","target":{"ref":"n1","x":1,"y":2},"bubble":false}`,
					`{"type":"text","text":"a","target":{}}`,
					`{"type":"text","text":"a","target":{"z":1}}`,
					`{"type":"text","text":"a","target":{"ref":"n1"},"bubble":false}`,
					`{"type":"text","text":"a","target":{"ref":"n1"},"submit_ref":"n2"}`,
					`{"type":"text","text":"","auto_submit":false,"target":{"ref":"n1"},"submit_ref":"n2"}`,
					`{"type":"scroll","container":{},"direction":"down"}`,
					`{"type":"scroll","container":{"z":1},"direction":"down"}`,
					`{"type":"scroll","container":{"ref":"n1"},"direction":"down","amount":"normal"}`,
					`{"type":"key","key":"HOME","modifiers":["CTRL"]}`,
					`{"type":"key","key":"APP_SWITCH","modifiers":["ALT"]}`,
					`{"type":"key","key":"A","modifiers":[]}`,
					`{"type":"key","key":"A","modifiers":["CTRL","ALT","SHIFT","META","CTRL"]}`,
					`{"type":"key","key":"A","modifiers":["CTRL","CTRL"]}`,
					`{"type":"pinch","target":{"x":1,"y":1},"direction":"expand","amount":"full"}`,
					`{"type":"pinch","target":{"ref":"n1"},"direction":"expand"}`,
					`{"type":"pinch","target":{"y":1},"direction":"expand"}`,
					`{"type":"double_tap","target":{"ref":"n1"}}`,
					`{"type":"double_tap","target":{"x":1}}`,
					`{"type":"swipe","from":{"ref":"n1"},"to":{"x":5,"y":5}}`,
					`{"type":"swipe","from":{"x":0,"y":0},"to":{"x":5,"y":5},"duration_ms":49}`,
				} {
					act(op, "", false, false)
				}
				act(`{"type":"swipe","from":{"x":0,"y":0},"to":{"x":0,"y":0}}`, "", true, false)
			case "app":
				check(`{"action":"find","query":"Mail"}`, false, false)
				check(`{"kind":"find","action":"find"}`, false, false)
				check(`{"kind":"find","query":""}`, true, true)
				check(`{"kind":"find","query":" "}`, true, true)
				check(`{"kind":"find","query":["Mail","Email","com.example.mail"]}`, true, true)
				check(`{"kind":"find","query":["设置","Settings"]}`, true, true)
				check(`{"kind":"list","reference":"O1","query":["x"]}`, true, false)
				check(`{"kind":"list","reference":"O1","query":"x"}`, true, true)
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
				check(`{"kind":"open","reference":"O1","target":{"task_id":1}}`, true, false)
				check(`{"kind":"claim","reference":"O1","target":{"app":"com.example","task_id":1}}`, true, false)
				for _, kind := range []string{"handoff", "close", "kill"} {
					check(`{"kind":"`+kind+`","reference":"O1","target":{}}`, true, false)
				}
			case "wait_for", "inspect":
				prefix := `{"reference":"O1"`
				if def.name == "wait_for" {
					check(`{"reference":"O1","target":{"role":"input"}}`, false, false)
					check(`{"reference":"P1","timeout_s":1,"image":true}`, true, true)
					check(`{"reference":"O1","timeout_s":40,"target":{"text":"Loading"},"until":"absent"}`, true, true)
					check(`{"reference":"O1","timeout_s":41}`, false, false)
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
			default:
				t.Fatalf("missing admission cases for %s", def.name)
			}
		})
	}
}

func TestWaitEntrySchemas(t *testing.T) {
	properties := func(raw []byte) map[string]json.RawMessage {
		t.Helper()
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		return schema.Properties
	}
	standalone := properties(testDefinitionByName(t, "wait_for").schema)
	act := properties(testDefinitionByName(t, "act").schema)
	inline := properties(act["wait_for"])
	for _, field := range []string{"until", "stable"} {
		if standalone[field] == nil || !sameResultJSON(standalone[field], inline[field]) {
			t.Errorf("act.wait_for and wait_for disagree on %s", field)
		}
	}
	for _, field := range []string{"reference", "image"} {
		if inline[field] != nil || standalone[field] == nil || act[field] == nil {
			t.Errorf("%s must appear on the two roots only", field)
		}
	}
	if inline["full"] == nil || standalone["full"] == nil || act["full"] != nil {
		t.Error("full belongs inside each wait")
	}
}

func TestQueuedStatusDiscoveryAliases(t *testing.T) {
	out := projectExecution(&execution{result: &protocol.Result{
		OperationID: "P1", OperationState: "running", Phase: "queued",
	}}, "status", ResultModeBoth)
	if !strings.HasPrefix(testTextContent(t, out), "result v4 ok op=P1 state=running phase=queued\n") {
		t.Error("queued status must use state in the v4 header")
	}
	fields := testStructuredObject(t, out)
	if _, alias := fields["state"]; alias || fields["operation_state"] != "running" || fields["phase"] != "queued" {
		t.Error("queued status must use operation_state in structured results")
	}
}
