package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// ---------------------------------------------------------------- schema

// testAppSchemaShape pins the published app schema to the flat contract: one
// root object, exactly the nine catalogued members, kind required, a property-
// level string|array anyOf on query only, and no other conditional applicators
// at any depth. Branch admission stays in the strict server-side DecodeApp.
func testAppSchemaShape(t *testing.T, raw json.RawMessage) {
	t.Helper()
	var schema struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             []string                   `json:"required"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("decode app schema: %v", err)
	}
	if schema.Type != "object" {
		t.Fatalf("app schema type = %q, want object", schema.Type)
	}
	wantProperties := []string{
		"kind", "query", "reference", "scope", "app",
		"target", "restore_foreground", "allow_borrowed", "allow_stop_playback",
	}
	if len(schema.Properties) != len(wantProperties) {
		t.Fatalf("app properties = %d, want %d", len(schema.Properties), len(wantProperties))
	}
	for _, name := range wantProperties {
		if _, ok := schema.Properties[name]; !ok {
			t.Fatalf("app schema lacks property %q", name)
		}
	}
	if _, ok := schema.Properties["observation_id"]; ok {
		t.Fatal("app schema still publishes the retired observation_id member")
	}
	if !reflect.DeepEqual(schema.Required, []string{"kind"}) {
		t.Fatalf("app required = %v, want [kind]", schema.Required)
	}
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatalf("app additionalProperties = %v, want false", schema.AdditionalProperties)
	}
	requireNoConditionalApplicators(t, raw)
	testAppQuerySchema(t, schema.Properties["query"])
	var kind struct {
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(schema.Properties["kind"], &kind); err != nil {
		t.Fatalf("kind schema: %v", err)
	}
	if !reflect.DeepEqual(kind.Enum, protocol.AppKinds) {
		t.Fatalf("kind enum = %v, want %v", kind.Enum, protocol.AppKinds)
	}
	var target struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if err := json.Unmarshal(schema.Properties["target"], &target); err != nil {
		t.Fatalf("target schema: %v", err)
	}
	if target.Type != "object" || len(target.Properties) != 2 {
		t.Fatalf("target schema = %+v, want a flat two-member object", target)
	}
	if target.AdditionalProperties == nil || *target.AdditionalProperties {
		t.Fatalf("target additionalProperties = %v, want false", target.AdditionalProperties)
	}
	var taskID struct {
		Type    string `json:"type"`
		Minimum int    `json:"minimum"`
	}
	if err := json.Unmarshal(target.Properties["task_id"], &taskID); err != nil ||
		taskID.Type != "integer" || taskID.Minimum != 1 {
		t.Fatalf("target.task_id schema = %+v %v", taskID, err)
	}
	var app struct {
		Type    string `json:"type"`
		Pattern string `json:"pattern"`
	}
	if err := json.Unmarshal(target.Properties["app"], &app); err != nil ||
		app.Type != "string" || app.Pattern == "" {
		t.Fatalf("target.app schema = %+v %v", app, err)
	}
	for _, property := range []string{"restore_foreground", "allow_borrowed", "allow_stop_playback"} {
		var option struct {
			Type    string `json:"type"`
			Default *bool  `json:"default"`
		}
		if err := json.Unmarshal(schema.Properties[property], &option); err != nil {
			t.Fatalf("%s schema: %v", property, err)
		}
		if option.Type != "boolean" || option.Default == nil || *option.Default {
			t.Fatalf("%s schema = %+v, want boolean default false", property, option)
		}
	}
	var scope struct {
		Enum    []string `json:"enum"`
		Default string   `json:"default"`
	}
	if err := json.Unmarshal(schema.Properties["scope"], &scope); err != nil ||
		scope.Default != protocol.AppScopeSession || !reflect.DeepEqual(scope.Enum, []string{protocol.AppScopeSession, protocol.AppScopePrimary}) {
		t.Fatalf("scope schema = %+v %v", scope, err)
	}
}

// testAppQuerySchema pins app.properties.query to the two-branch property-level
// anyOf (scalar string or 1..16 non-empty string array, without raw Unicode
// whitespace regex patterns).
func testAppQuerySchema(t *testing.T, raw json.RawMessage) {
	t.Helper()
	var query map[string]any
	if err := json.Unmarshal(raw, &query); err != nil {
		t.Fatalf("decode app.query schema: %v", err)
	}
	if len(query) != 2 {
		t.Fatalf("app.query keys = %v, want only [anyOf description]", query)
	}
	if _, ok := query["description"].(string); !ok {
		t.Fatalf("app.query description = %#v, want string", query["description"])
	}
	branches, ok := query["anyOf"].([]any)
	if !ok || len(branches) != 2 {
		t.Fatalf("app.query.anyOf = %#v, want 2 branches", query["anyOf"])
	}
	scalar, ok := branches[0].(map[string]any)
	if !ok || len(scalar) != 2 || scalar["type"] != "string" || scalar["maxLength"] != float64(protocol.MaxQueryRunes) {
		t.Fatalf("app.query scalar branch = %#v, want {type:string,maxLength:%d}", branches[0], protocol.MaxQueryRunes)
	}
	array, ok := branches[1].(map[string]any)
	if !ok || len(array) != 4 || array["type"] != "array" ||
		array["minItems"] != float64(1) || array["maxItems"] != float64(protocol.MaxAppQueryTerms) {
		t.Fatalf("app.query array branch = %#v, want {type:array,minItems:1,maxItems:%d,items:...}", branches[1], protocol.MaxAppQueryTerms)
	}
	items, ok := array["items"].(map[string]any)
	if !ok || len(items) != 3 || items["type"] != "string" ||
		items["minLength"] != float64(1) || items["maxLength"] != float64(protocol.MaxQueryRunes) {
		t.Fatalf("app.query array items = %#v, want {type:string,minLength:1,maxLength:%d} without pattern", array["items"], protocol.MaxQueryRunes)
	}
}

// requireNoConditionalApplicators walks the whole app schema and rejects every
// applicator except the single property-level anyOf key directly on
// $.properties.query. The server-side strict decoder stays the only kind-matrix
// authority, and neither query itself nor query.anyOf[*] may carry any other
// conditional applicator.
func requireNoConditionalApplicators(t *testing.T, raw json.RawMessage) {
	t.Helper()
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode app schema tree: %v", err)
	}
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch typed := node.(type) {
		case map[string]any:
			for key, child := range typed {
				if key == "properties" {
					if props, ok := child.(map[string]any); ok {
						for propName, propValue := range props {
							walk(propValue, path+".properties."+propName)
						}
					}
					continue
				}
				switch key {
				case "allOf", "if", "then", "else", "not", "oneOf", "anyOf":
					if path == "$.properties.query" && key == "anyOf" {
						walk(child, path+".anyOf")
						continue
					}
					t.Fatalf("app schema publishes %q at %s", key, path)
				}
				walk(child, path+"."+key)
			}
		case []any:
			for _, child := range typed {
				walk(child, path+"[]")
			}
		}
	}
	walk(value, "$")
}

// ---------------------------------------------------------------- admission

func TestAppStrictAdmission(t *testing.T) {
	cases := []struct{ name, body string }{
		{"missing kind", `{}`},
		{"null kind", `{"kind":null}`},
		{"unknown kind", `{"kind":"launch"}`},
		{"kind case variant", `{"kind":"Find"}`},
		{"duplicate kind", `{"kind":"find","kind":"find"}`},
		{"trailing value", `{"kind":"find"} {"kind":"find"}`},
		{"member case variant", `{"kind":"find","Query":"x"}`},
		{"unknown member", `{"kind":"find","extra":true}`},
		{"find null reference", `{"kind":"find","reference":null}`},
		{"find null query", `{"kind":"find","query":null}`},
		{"find wrong query type", `{"kind":"find","query":1}`},
		{"find mixed terms", `{"kind":"find","query":["设置",1]}`},
		{"find repeated query", `{"kind":"find","query":["x"],"query":["y"]}`},
		{"find oversized terms", `{"kind":"find","query":[` + strings.Repeat(`"`+strings.Repeat("😀", 256)+`",`, 8) + `"x"]}`},
		{"list array query", `{"kind":"list","reference":"O1","query":["x"]}`},
		{"find null target", `{"kind":"find","target":null}`},
		{"find target null selector", `{"kind":"find","target":{"task_id":null}}`},
		{"find target unknown member", `{"kind":"find","target":{"task_id":1,"pid":7}}`},
		{"find target wrong type", `{"kind":"find","target":{"task_id":"1"}}`},
		{"list missing reference", `{"kind":"list"}`},
		{"list empty reference", `{"kind":"list","reference":""}`},
		{"list bad scope", `{"kind":"list","reference":"O1","scope":"virtual"}`},
		{"list null scope", `{"kind":"list","reference":"O1","scope":null}`},
		{"list target unknown member", `{"kind":"list","reference":"O1","target":{"app":"com.example","pid":1}}`},
		{"retired observation_id", `{"kind":"open","observation_id":"O1","target":{"app":"com.example"}}`},
		{"open missing reference", `{"kind":"open","target":{"app":"com.example"}}`},
		{"open missing target", `{"kind":"open","reference":"O1"}`},
		{"open target task", `{"kind":"open","reference":"O1","target":{"task_id":1}}`},
		{"open bad package", `{"kind":"open","reference":"O1","target":{"app":"not a package"}}`},
		{"claim missing target", `{"kind":"claim","reference":"O1"}`},
		{"claim null target", `{"kind":"claim","reference":"O1","target":null}`},
		{"claim empty target", `{"kind":"claim","reference":"O1","target":{}}`},
		{"claim target both", `{"kind":"claim","reference":"O1","target":{"task_id":1,"app":"com.example"}}`},
		{"claim target zero", `{"kind":"claim","reference":"O1","target":{"task_id":0}}`},
		{"claim target negative", `{"kind":"claim","reference":"O1","target":{"task_id":-1}}`},
		{"claim target string", `{"kind":"claim","reference":"O1","target":{"task_id":"1"}}`},
		{"claim target unknown member", `{"kind":"claim","reference":"O1","target":{"task_id":1,"pid":7}}`},
		{"kill missing reference", `{"kind":"kill","target":{"app":"com.example"}}`},
		{"kill missing target", `{"kind":"kill","reference":"O1"}`},
		{"kill target both", `{"kind":"kill","reference":"O1","target":{"task_id":1,"app":"com.example"}}`},
		{"kill target zero", `{"kind":"kill","reference":"O1","target":{"task_id":0}}`},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
			execution := adapter.run(context.Background(), testDefinitionByName(t, "app"), []byte(testCase.body))
			if !execution.admission || execution.result == nil || execution.result.Error == nil ||
				execution.result.Error.Code != protocol.CodeInvalidRequest {
				t.Fatalf("%s was not rejected as invalid_request: %+v", testCase.name, execution.result)
			}
			if execution.result.OperationID != "" {
				t.Fatalf("%s allocated an operation ID", testCase.name)
			}
			if execution.result.App != nil {
				t.Fatalf("%s synthesized app metadata for an adapter rejection", testCase.name)
			}
			if fake.totalRequests() != 0 {
				t.Fatalf("%s called the service", testCase.name)
			}
			if !execution.isError("app") {
				t.Fatalf("%s reported success", testCase.name)
			}
		})
	}
}

func TestAppFindArrayForwarding(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("app", func(w http.ResponseWriter, r *http.Request, body string) {
		const response = `{"operation_id":%q,"app":{"kind":"find","items":[],"total":0,"truncated":false,"captured_at":"2026-11-12T03:00:00+08:00"}}`
		writeTestJSON(w, http.StatusOK, fmt.Sprintf(response, testOperationHeader(r)))
	})
	a := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	const body = `{"kind":"find","query":["设置"," Settings ","设置"]}`
	out := a.handle(context.Background(), testDefinitionByName(t, "app"), []byte(body))
	if requests := fake.requestsFor("app"); out.IsError || len(requests) != 1 || requests[0].Body != body {
		t.Fatalf("array forwarding: error=%t requests=%+v", out.IsError, requests)
	}
}

func TestAppEveryKindIsAdmitted(t *testing.T) {
	cases := []struct {
		name string
		body string
		kind string
	}{
		{"find", `{"kind":"find"}`, protocol.AppKindFind},
		{"find query", `{"kind":"find","query":"设置"}`, protocol.AppKindFind},
		{"list", `{"kind":"list","reference":"O1"}`, protocol.AppKindList},
		{"list primary filter", `{"kind":"list","reference":"O1","scope":"primary","app":"com.example"}`, protocol.AppKindList},
		{"open", `{"kind":"open","reference":"O1","target":{"app":"com.example"}}`, protocol.AppKindOpen},
		{"claim task", `{"kind":"claim","reference":"O1","target":{"task_id":43}}`, protocol.AppKindClaim},
		{"claim app", `{"kind":"claim","reference":"O1","target":{"app":"com.example"}}`, protocol.AppKindClaim},
		{"handoff", `{"kind":"handoff","reference":"O1","target":{"task_id":43},"restore_foreground":true}`, protocol.AppKindHandoff},
		{"close", `{"kind":"close","reference":"O1","target":{"task_id":43},"allow_borrowed":true}`, protocol.AppKindClose},
		{"kill", `{"kind":"kill","reference":"O1","target":{"task_id":43},"allow_stop_playback":true}`, protocol.AppKindKill},
		{"kill app", `{"kind":"kill","reference":"O1","target":{"app":"com.example"}}`, protocol.AppKindKill},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			prepared, apiErr := prepareCall(nil, testDefinitionByName(t, "app"), []byte(testCase.body))
			if apiErr != nil {
				t.Fatalf("admission rejected %s: %s", testCase.body, apiErr.Code)
			}
			if prepared.readOnly {
				t.Fatal("app was admitted as read-only")
			}
			if prepared.kind != testCase.kind {
				t.Fatalf("prepared kind = %q, want %q", prepared.kind, testCase.kind)
			}
			expectedQuery := testCase.kind == protocol.AppKindFind || testCase.kind == protocol.AppKindList
			if prepared.appQuery() != expectedQuery {
				t.Fatalf("query classification mismatch for %q", testCase.kind)
			}
			if prepared.appMutation() == expectedQuery {
				t.Fatalf("mutation classification mismatch for %q", testCase.kind)
			}
			if prepared.endsOnCancel() == expectedQuery {
				t.Fatalf("cancel policy mismatch for %q", testCase.kind)
			}
		})
	}
}

// TestAppBranchTolerance proves the declared-member tolerance: a branch may
// carry members effective for another branch, including a target selector and
// options, without changing the selected branch. The protocol decoder keeps the
// members out of the normalized request; this test pins MCP admission only.
func TestAppBranchTolerance(t *testing.T) {
	cases := []struct {
		name string
		body string
		kind string
	}{
		{"find reference", `{"kind":"find","reference":"O1"}`, protocol.AppKindFind},
		{"find target task", `{"kind":"find","target":{"task_id":1}}`, protocol.AppKindFind},
		{"find invalid target ignored", `{"kind":"find","target":{"task_id":-1}}`, protocol.AppKindFind},
		{"find both selectors ignored", `{"kind":"find","target":{"task_id":1,"app":"com.example"}}`, protocol.AppKindFind},
		{"find scope and app", `{"kind":"find","scope":"primary","app":"com.example"}`, protocol.AppKindFind},
		{"find options", `{"kind":"find","restore_foreground":true,"allow_borrowed":true,"allow_stop_playback":true}`, protocol.AppKindFind},
		{"list target", `{"kind":"list","reference":"O1","target":{"task_id":1}}`, protocol.AppKindList},
		{"list query", `{"kind":"list","reference":"O1","query":"x"}`, protocol.AppKindList},
		{"list options", `{"kind":"list","reference":"O1","restore_foreground":true,"allow_borrowed":true,"allow_stop_playback":true}`, protocol.AppKindList},
		{"open top-level app", `{"kind":"open","reference":"O1","app":"com.example","target":{"app":"com.example"}}`, protocol.AppKindOpen},
		{"open query and options", `{"kind":"open","reference":"O1","target":{"app":"com.example"},"query":"x","allow_borrowed":true}`, protocol.AppKindOpen},
		{"claim app", `{"kind":"claim","reference":"O1","target":{"task_id":1},"app":"com.example"}`, protocol.AppKindClaim},
		{"claim options", `{"kind":"claim","reference":"O1","target":{"task_id":1},"restore_foreground":true,"allow_borrowed":true}`, protocol.AppKindClaim},
		{"handoff allow", `{"kind":"handoff","reference":"O1","target":{"task_id":1},"allow_borrowed":true}`, protocol.AppKindHandoff},
		{"handoff stop playback", `{"kind":"handoff","reference":"O1","target":{"task_id":1},"allow_stop_playback":true}`, protocol.AppKindHandoff},
		{"close restore", `{"kind":"close","reference":"O1","target":{"task_id":1},"restore_foreground":true}`, protocol.AppKindClose},
		{"close stop playback", `{"kind":"close","reference":"O1","target":{"task_id":1},"allow_stop_playback":true}`, protocol.AppKindClose},
		{"kill allow borrowed", `{"kind":"kill","reference":"O1","target":{"task_id":1},"allow_borrowed":true}`, protocol.AppKindKill},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			prepared, apiErr := prepareCall(nil, testDefinitionByName(t, "app"), []byte(testCase.body))
			if apiErr != nil {
				t.Fatalf("tolerant admission rejected %s: %s", testCase.body, apiErr.Code)
			}
			if prepared.kind != testCase.kind {
				t.Fatalf("prepared kind = %q, want %q", prepared.kind, testCase.kind)
			}
		})
	}
}

// TestAppListMissingReference proves the named 422 for a list without its
// effective reference and that only the existing field detail is published.
func TestAppListMissingReference(t *testing.T) {
	for _, body := range []string{`{"kind":"list"}`, `{"kind":"list","reference":""}`} {
		execution := (&adapter{}).run(context.Background(), testDefinitionByName(t, "app"), []byte(body))
		if !execution.admission || execution.result == nil || execution.result.Error == nil {
			t.Fatalf("%s was not rejected at admission", body)
		}
		errorValue := execution.result.Error
		if errorValue.Code != protocol.CodeInvalidRequest {
			t.Fatalf("code = %q, want invalid_request", errorValue.Code)
		}
		for _, fragment := range []string{"list", "reference"} {
			if !strings.Contains(errorValue.Message, fragment) {
				t.Errorf("message %q does not name %q", errorValue.Message, fragment)
			}
		}
		if field, ok := errorValue.Details["field"].(string); !ok || field != "reference" {
			t.Fatalf("details.field = %#v, want reference", errorValue.Details["field"])
		}
		if len(errorValue.Details) != 1 {
			t.Fatalf("details = %#v, want only field", errorValue.Details)
		}
	}
}

// ---------------------------------------------------------------- 7 kinds x 3 modes

type appModeFixture struct {
	name      string
	arguments string
	service   string // one %q for the adapter-allocated operation ID
	isError   bool
	query     bool
	typed     []string
}

func appModeFixtures() []appModeFixture {
	return []appModeFixture{
		{
			name:      "find",
			arguments: `{"kind":"find"}`,
			query:     true,
			service: `{"operation_id":%q,"app":{"kind":"find",` +
				`"items":[{"name":"设置","package":"com.android.settings"}],` +
				`"total":1,"truncated":false,"captured_at":"2026-11-12T03:00:00+08:00"}}`,
			typed: []string{
				"app find total=1 truncated=false at=03:00:00",
				"app_items v1 kind=find count=1",
			},
		},
		{
			name:      "list",
			arguments: `{"kind":"list","reference":"O1"}`,
			query:     true,
			service: `{"operation_id":%q,"app":{"kind":"list","display_id":12,` +
				`"items":[{"task_id":42,"package":"com.example","ownership":"borrowed","origin_display":0}],` +
				`"total":1,"truncated":false,"captured_at":"2026-11-12T03:00:01+08:00",` +
				`"foreground":{"state":"present","package":"com.example","task_id":42}}}`,
			typed: []string{
				"app list display=12 total=1 truncated=false fg=com.example#42 at=03:00:01",
				"app_items v1 kind=list count=1",
			},
		},
		{
			name:      "open",
			arguments: `{"kind":"open","reference":"O1","target":{"app":"com.example"}}`,
			service: `{"operation_id":%q,"outcome":"executed","app":{"kind":"open",` +
				`"package":"com.example","task_id":42,"display_id":12,"ownership":"owned",` +
				`"reused":false,"state_preserved":false}}`,
			typed: []string{
				"app open pkg=com.example task=42 display=12 ownership=owned reused=false state_preserved=false",
			},
		},
		{
			name:      "claim",
			arguments: `{"kind":"claim","reference":"O1","target":{"task_id":43}}`,
			service: `{"operation_id":%q,"outcome":"executed","app":{"kind":"claim",` +
				`"package":"com.example","task_id":43,"source_display_id":0,"display_id":12,` +
				`"ownership":"borrowed","state_preserved":true}}`,
			typed: []string{
				"app claim pkg=com.example task=43 src_display=0 display=12 ownership=borrowed state_preserved=true",
			},
		},
		{
			name:      "handoff",
			arguments: `{"kind":"handoff","reference":"O1","target":{"task_id":43}}`,
			service: `{"operation_id":%q,"outcome":"executed","app":{"kind":"handoff",` +
				`"package":"com.example","task_id":43,"source_display_id":12,"display_id":0,` +
				`"ownership":"shared","state_preserved":null,"foreground_restore":"not_requested"}}`,
			typed: []string{
				"app handoff pkg=com.example task=43 src_display=12 display=0 ownership=shared state_preserved=null fg_restore=not_requested",
			},
		},
		{
			name:      "close",
			arguments: `{"kind":"close","reference":"O1","target":{"app":"com.example"}}`,
			service: `{"operation_id":%q,"outcome":"executed","app":{"kind":"close","display_id":12,` +
				`"tasks":[{"task_id":42,"outcome":"executed","recents_cleaned":true},` +
				`{"task_id":43,"outcome":"executed","recents_cleaned":false}],"complete":false}}`,
			typed: []string{
				"app close display=12 complete=false",
				"app_tasks v1 count=2",
			},
		},
		{
			name:      "kill",
			arguments: `{"kind":"kill","reference":"O1","target":{"task_id":42}}`,
			service: `{"operation_id":%q,"outcome":"executed","app":{"kind":"kill",` +
				`"package":"com.example","android_user_id":0,"source_task_id":42,` +
				`"target_task_ids":[42,43],"display_id":12,"remaining_task_ids":[],` +
				`"target_pids":[1234,1235],"killed_pids":[1234,1235],` +
				`"remaining_pids":[],"restarted":false,"package_state":"stopped_at_check"}}`,
			typed: []string{
				"app kill pkg=com.example user=0 src_task=42 target_tasks=[42,43] display=12 remaining_tasks=[] target_pids=[1234,1235] killed_pids=[1234,1235] remaining_pids=[] restarted=false package_state=stopped_at_check",
			},
		},
		{
			name:      "kill package target",
			arguments: `{"kind":"kill","reference":"O1","target":{"app":"com.example"}}`,
			service: `{"operation_id":%q,"outcome":"executed","app":{"kind":"kill",` +
				`"package":"com.example","android_user_id":0,"target_task_ids":[],` +
				`"display_id":12,"target_pids":[],"killed_pids":[],` +
				`"remaining_pids":[4321],"restarted":null,"package_state":"still_present"}}`,
			typed: []string{
				"app kill pkg=com.example user=0 target_tasks=[] display=12 target_pids=[] killed_pids=[] remaining_pids=[4321] restarted=null package_state=still_present",
			},
		},
		{
			name:      "kill uncertain",
			arguments: `{"kind":"kill","reference":"O1","target":{"task_id":42}}`,
			service: `{"operation_id":%q,"outcome":"uncertain","app":{"kind":"kill",` +
				`"package":"com.example","android_user_id":0,"source_task_id":42,` +
				`"target_task_ids":[42],"display_id":12,` +
				`"target_pids":[1234],"killed_pids":[1234],"restarted":null,` +
				`"package_state":"unknown"},` +
				`"error":{"code":"kill_unconfirmed","message":"进程终止未确认"}}`,
			isError: true,
			typed: []string{
				"app kill pkg=com.example user=0 src_task=42 target_tasks=[42] display=12 target_pids=[1234] killed_pids=[1234] restarted=null package_state=unknown",
			},
		},
		{
			name:      "kill not executed",
			arguments: `{"kind":"kill","reference":"O1","target":{"task_id":42}}`,
			service: `{"operation_id":%q,"outcome":"not_executed","app":{"kind":"kill",` +
				`"package":"com.example","android_user_id":0,"target_task_ids":[42],` +
				`"display_id":12,"target_pids":[1234]},` +
				`"error":{"code":"control_revoked","message":"包级强停未派发"}}`,
			isError: true,
			typed: []string{
				"app kill pkg=com.example user=0 target_tasks=[42] display=12 target_pids=[1234]",
				"outcome=not_executed",
			},
		},
		{
			name:      "claim not executed",
			arguments: `{"kind":"claim","reference":"O1","target":{"task_id":43}}`,
			service: `{"operation_id":%q,"outcome":"not_executed","app":{"kind":"claim",` +
				`"package":"com.example","task_id":43,"source_display_id":0},` +
				`"error":{"code":"window_action_not_supported_on_primary_display","message":"主屏不支持该操作"}}`,
			isError: true,
			typed:   []string{"app claim pkg=com.example task=43 src_display=0", "outcome=not_executed"},
		},
		{
			name:      "find read failure",
			arguments: `{"kind":"find"}`,
			query:     true,
			service: `{"operation_id":%q,"app":{"kind":"find","items":[],"total":0},` +
				`"error":{"code":"device_unavailable","message":"应用清单读取失败"}}`,
			isError: true,
			typed:   []string{"app find total=0"},
		},
		{
			name:      "close partial",
			arguments: `{"kind":"close","reference":"O1","target":{"app":"com.example"}}`,
			service: `{"operation_id":%q,"outcome":"uncertain","app":{"kind":"close","display_id":12,` +
				`"tasks":[{"task_id":42,"outcome":"executed","recents_cleaned":true},` +
				`{"task_id":43,"outcome":"uncertain","recents_cleaned":false,` +
				`"error":{"code":"task_remove_unconfirmed","message":"关闭未确认"}}],"complete":false},` +
				`"error":{"code":"task_remove_unconfirmed","message":"部分任务的关闭结果未确认"}}`,
			isError: true,
			typed: []string{
				"app close display=12 complete=false",
				"app_tasks v1 count=2",
			},
		},
	}
}

func TestAppResultParityAcrossModes(t *testing.T) {
	for _, fixture := range appModeFixtures() {
		fixture := fixture
		t.Run(fixture.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			fake.setHandler("app", func(writer http.ResponseWriter, request *http.Request, body string) {
				writeTestJSON(writer, http.StatusOK, fmt.Sprintf(fixture.service, testOperationHeader(request)))
			})
			adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
			for _, mode := range []ResultMode{ResultModeText, ResultModeStructured, ResultModeBoth} {
				mode := mode
				t.Run(mode.String(), func(t *testing.T) {
					// The expectation is hand-written from the public contract and
					// only the adapter-allocated P is substituted; it is never a
					// marshal of the projection under test.
					out := adapter.handle(context.Background(), testDefinitionByName(t, "app"), []byte(fixture.arguments), mode)
					requests := fake.requestsFor("app")
					if len(requests) == 0 {
						t.Fatal("app did not reach the service")
					}
					operation := requests[len(requests)-1].OperationID
					if !strings.HasPrefix(operation, "P") {
						t.Fatalf("app did not allocate a P: %q", operation)
					}
					expectedRaw := []byte(fmt.Sprintf(fixture.service, operation))
					expected, err := decodeResultJSON(expectedRaw)
					if err != nil {
						t.Fatal(err)
					}
					expectedText := expectedResultV4(t, expectedRaw, fixture.isError)
					if out.IsError != fixture.isError {
						t.Fatalf("IsError = %v, want %v\n%s", out.IsError, fixture.isError, testTextContent(t, out))
					}
					if mode == ResultModeText {
						if out.StructuredContent != nil {
							t.Fatal("text mode emitted structuredContent")
						}
						decoded, flag, err := decodeResultText(t, testTextContent(t, out))
						if err != nil {
							t.Fatalf("decode text: %v\n%s", err, testTextContent(t, out))
						}
						if flag != fixture.isError || !sameJSONValue(decoded, expectedText) {
							t.Fatalf("text facts differ from the hand-written expectation\nwant=%#v\ngot=%#v\n%s",
								expectedText, decoded, testTextContent(t, out))
						}
						if fixture.query {
							if _, ok := decoded["outcome"]; ok {
								t.Fatalf("query text carried an outcome: %s", testTextContent(t, out))
							}
						}
					} else {
						if out.StructuredContent == nil {
							t.Fatal("structured mode omitted structuredContent")
						}
						actual, err := decodeResultJSON([]byte(testStructuredJSON(t, out)))
						if err != nil || !reflect.DeepEqual(actual, expected) {
							t.Fatalf("structuredContent differs from the hand-written expectation err=%v\nwant=%#v\ngot=%#v",
								err, expected, actual)
						}
						if fixture.query {
							if _, ok := actual.(map[string]any)["outcome"]; ok {
								t.Fatal("query structuredContent carried an outcome")
							}
						}
						if mode == ResultModeBoth {
							decoded, flag, err := decodeResultText(t, testTextContent(t, out))
							if err != nil || flag != fixture.isError || !sameJSONValue(decoded, expectedText) {
								t.Fatalf("both-mode text differs from structuredContent err=%v\nwant=%#v\ngot=%#v",
									err, expectedText, decoded)
							}
						}
					}
					if mode != ResultModeStructured {
						text := testTextContent(t, out)
						for _, want := range fixture.typed {
							if strings.HasSuffix(want, "=") {
								requireTestContains(t, text, want)
								continue
							}
							requireTestContains(t, text, want+"\n")
						}
						requireTestNotContains(t, text, `json v1 path="/app`)
					}
				})
			}
		})
	}
}

// ---------------------------------------------------------------- IsError

func TestAppIsErrorByKindAndOutcome(t *testing.T) {
	app := func(kind string) *protocol.Result {
		return &protocol.Result{App: &protocol.AppView{Kind: kind}}
	}
	cases := []struct {
		name   string
		result *protocol.Result
		want   bool
	}{
		{"find collection", &protocol.Result{App: &protocol.AppView{Kind: protocol.AppKindFind, Items: []protocol.AppItem{}}}, false},
		{"find no collection no summary", app(protocol.AppKindFind), true},
		{"find read error", &protocol.Result{App: &protocol.AppView{Kind: protocol.AppKindFind}, Error: &protocol.Error{Code: "device_unavailable"}}, true},
		{"find summary", &protocol.Result{OperationState: "finished", App: &protocol.AppView{Kind: protocol.AppKindFind}}, false},
		{"list collection", &protocol.Result{App: &protocol.AppView{Kind: protocol.AppKindList, TaskItems: []protocol.AppTaskItem{}}}, false},
		{"list no collection no summary", app(protocol.AppKindList), true},
		{"list summary", &protocol.Result{OperationState: "finished", App: &protocol.AppView{Kind: protocol.AppKindList}}, false},
		{"open executed", &protocol.Result{Outcome: "executed", App: app(protocol.AppKindOpen).App}, false},
		{"open uncertain", &protocol.Result{Outcome: "uncertain", App: app(protocol.AppKindOpen).App}, true},
		{"open not executed", &protocol.Result{Outcome: "not_executed", App: app(protocol.AppKindOpen).App}, true},
		{"claim executed", &protocol.Result{Outcome: "executed", App: app(protocol.AppKindClaim).App}, false},
		{"handoff executed", &protocol.Result{Outcome: "executed", App: app(protocol.AppKindHandoff).App}, false},
		{"handoff foreground restore unconfirmed", &protocol.Result{Outcome: "executed", App: &protocol.AppView{
			Kind: protocol.AppKindHandoff, ForegroundRestore: protocol.ForegroundRestoreUnconfirmed,
		}}, false},
		{"close executed recents unconfirmed", &protocol.Result{Outcome: "executed", App: &protocol.AppView{Kind: protocol.AppKindClose, Complete: rmfPtr(false)}}, false},
		{"open executed post observation failed", &protocol.Result{
			Outcome: "executed", App: app(protocol.AppKindOpen).App,
			Observation: &protocol.Observation{Status: "failed", Error: &protocol.Error{Code: protocol.CodeHierarchyFailed}},
		}, false},
		{"kill executed", &protocol.Result{Outcome: "executed", App: app(protocol.AppKindKill).App}, false},
		{"kill uncertain", &protocol.Result{Outcome: "uncertain", App: app(protocol.AppKindKill).App}, true},
		{"missing app", &protocol.Result{Error: &protocol.Error{Code: "device_unavailable"}}, true},
		{"nil result", nil, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			execution := &execution{result: testCase.result}
			if got := execution.isError("app"); got != testCase.want {
				t.Fatalf("isError = %v, want %v", got, testCase.want)
			}
		})
	}
}

// A cancelled query is always an error even when the service already delivered
// a complete collection.
func TestAppCancelledQueryKnownResultStaysError(t *testing.T) {
	execution := &execution{
		result: &protocol.Result{App: &protocol.AppView{
			Kind: protocol.AppKindFind, Items: []protocol.AppItem{},
		}},
	}
	if execution.isError("app") {
		t.Fatal("uncancelled empty find should not be an error")
	}
	execution.cancelled = true
	if !projectExecution(execution, "app", ResultModeBoth).IsError {
		t.Fatal("projection dropped the cancellation IsError override")
	}
}

// ---------------------------------------------------------------- cancellation

func TestCancellationAppQueryDoesNotEnd(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("app", fake.blockTestUntilStopped)
	adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resultChannel := make(chan *execution, 1)
	go func() {
		resultChannel <- adapter.run(ctx, testDefinitionByName(t, "app"), []byte(`{"kind":"find"}`))
	}()
	appRequests := fake.waitFor(t, "app", 1, mcpTestTimeout)
	operation := appRequests[0].OperationID
	cancel()

	var execution *execution
	select {
	case execution = <-resultChannel:
	case <-time.After(mcpTestTimeout):
		t.Fatal("cancelled app query did not return")
	}
	if fake.requestCount("end") != 0 {
		t.Fatal("cancelled app query issued an end")
	}
	if !execution.cancelled || !execution.isError("app") {
		t.Fatal("cancelled query was not an error")
	}
	if execution.result.OperationID != operation {
		t.Fatalf("operation_id = %q, want %q", execution.result.OperationID, operation)
	}
	if execution.result.Outcome != "" {
		t.Fatalf("cancelled query synthesized outcome %q", execution.result.Outcome)
	}
	if execution.result.Recovery != nil {
		t.Fatalf("cancelled query kept recovery %#v", execution.result.Recovery)
	}
	if execution.result.App == nil || execution.result.App.Kind != protocol.AppKindFind ||
		execution.result.App.Items != nil || execution.result.App.TaskItems != nil {
		t.Fatalf("query call metadata = %#v", execution.result.App)
	}
	if execution.result.Error == nil || execution.result.Error.Code != "call_cancelled" ||
		execution.result.Error.Message != cancellationQueryMessage {
		t.Fatalf("cancellation error = %#v", execution.result.Error)
	}
	text := testTextContent(t, projectExecution(execution, "app", ResultModeBoth))
	for _, want := range []string{
		"app find",
		"error call_cancelled",
		"查询已取消；未发起 end",
		`"mcp.cancelled":true`,
		`"mcp.cancellation":"查询已取消；未发起 end"`,
	} {
		requireTestContains(t, text, want)
	}
	for _, unwanted := range []string{"outcome=", "recovery ", "app_items", "total="} {
		requireTestNotContains(t, text, unwanted)
	}
}

// A known service result keeps its business fields and its original error, but
// a cancelled query must not copy the original recovery or invent an outcome.
func TestCancellationAppQueryKeepsKnownFacts(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("end", testEndHandler())
	adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	ready := make(chan struct{})
	release := make(chan struct{})
	var source *protocol.Result
	call := &preparedCall{
		kind: protocol.AppKindList,
		run: func(ctx context.Context, operationID string) (*client.Response, error) {
			close(ready)
			<-release
			source = &protocol.Result{
				OperationID: operationID,
				Outcome:     "not_executed",
				App: &protocol.AppView{
					Kind:      protocol.AppKindList,
					DisplayID: rmfPtr(12),
					TaskItems: []protocol.AppTaskItem{
						{TaskID: 42, Package: "com.example", Ownership: protocol.TaskOwnershipOwned},
					},
					Total: 1, HasTotal: true, Truncated: rmfPtr(false),
					CapturedAt: "2026-11-12T03:00:00+08:00",
				},
				Error: &protocol.Error{
					Code: "device_unavailable", Message: "任务清单读取失败",
					Details: map[string]any{"phase": "inventory"},
				},
				Recovery: &protocol.Recovery{Entry: protocol.RecoveryEntryRetry, Reference: protocol.RecoveryReferenceNone},
			}
			return &client.Response{Result: source}, nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	resultChannel := make(chan *execution, 1)
	go func() { resultChannel <- adapter.invoke(ctx, call, "P42") }()
	<-ready
	cancel()
	close(release)
	var execution *execution
	select {
	case execution = <-resultChannel:
	case <-time.After(mcpTestTimeout):
		t.Fatal("cancelled list did not return")
	}
	if fake.requestCount("end") != 0 {
		t.Fatal("cancelled list issued an end")
	}
	if execution.result.Error == nil || execution.result.Error.Code != "device_unavailable" ||
		execution.result.Error.Message != "任务清单读取失败" {
		t.Fatalf("known service error was replaced: %#v", execution.result.Error)
	}
	if len(execution.result.App.TaskItems) != 1 || execution.result.App.TaskItems[0].TaskID != 42 {
		t.Fatalf("known collection was lost: %#v", execution.result.App)
	}
	if execution.result.Outcome != "" {
		t.Fatalf("cancelled query kept outcome %q", execution.result.Outcome)
	}
	canonical, err := canonicalResult(execution)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(canonical, &value); err != nil {
		t.Fatal(err)
	}
	if _, ok := value["outcome"]; ok {
		t.Fatalf("canonical cancelled query kept outcome: %s", canonical)
	}
	if _, ok := value["recovery"]; ok {
		t.Fatalf("canonical cancelled query kept recovery: %s", canonical)
	}
	details := value["error"].(map[string]any)["details"].(map[string]any)
	if details["phase"] != "inventory" || details["mcp.cancelled"] != true ||
		details["mcp.cancellation"] != cancellationQueryMessage {
		t.Fatalf("cancellation details = %#v", details)
	}
	items := value["app"].(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("canonical collection = %#v", items)
	}
	diagnostic := testTextContent(t, projectExecution(execution, "app", ResultModeStructured))
	requireTestContains(t, diagnostic, "app.kind=list\n")
	requireTestContains(t, diagnostic, `"mcp.cancellation"`)
	requireTestNotContains(t, diagnostic, "app.items")
	requireTestNotContains(t, diagnostic, "app.display_id")
	if source == nil || source.Outcome != "not_executed" || source.Recovery == nil ||
		source.Error == nil || source.Error.Code != "device_unavailable" {
		t.Fatalf("cancellation mutated the service result: %#v", source)
	}
}

func TestCancellationAppMutationKeepsBoundedEnd(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("app", fake.blockTestUntilStopped)
	fake.setHandler("end", testEndHandler())
	adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resultChannel := make(chan *execution, 1)
	go func() {
		resultChannel <- adapter.run(ctx, testDefinitionByName(t, "app"),
			[]byte(`{"kind":"close","reference":"O1","target":{"task_id":42}}`))
	}()
	appRequests := fake.waitFor(t, "app", 1, mcpTestTimeout)
	operation := appRequests[0].OperationID
	cancel()
	var execution *execution
	select {
	case execution = <-resultChannel:
	case <-time.After(mcpTestTimeout):
		t.Fatal("cancelled close did not return")
	}
	endRequests := fake.waitFor(t, "end", 1, mcpTestTimeout)
	if !strings.Contains(endRequests[0].Body, fmt.Sprintf("%q", operation)) {
		t.Fatalf("end body %s does not reference %s", endRequests[0].Body, operation)
	}
	// Cancellation must never be blocked by the borrowed protection: the
	// bounded end is issued with allow_borrowed=true.
	if !strings.Contains(endRequests[0].Body, `"allow_borrowed":true`) {
		t.Fatalf("cancellation end body lacks allow_borrowed: %s", endRequests[0].Body)
	}
	if !execution.cancelled || !execution.isError("app") {
		t.Fatal("cancelled mutation must be an error")
	}
	if execution.result.App == nil || execution.result.App.Kind != protocol.AppKindClose ||
		execution.result.App.Tasks != nil {
		t.Fatalf("mutation call metadata = %#v", execution.result.App)
	}
	if execution.result.Error == nil || execution.result.Error.Code != "call_cancelled" ||
		!strings.Contains(execution.result.Error.Message, "有界 end("+operation+")") {
		t.Fatalf("cancellation error = %#v", execution.result.Error)
	}
	if execution.result.Session == nil || execution.result.Session.State != "ended" {
		t.Fatalf("end session facts were not merged: %#v", execution.result.Session)
	}
	if execution.result.Cleanup == nil || execution.result.Cleanup.State != protocol.CleanupPending {
		t.Fatalf("end cleanup facts were not merged: %#v", execution.result.Cleanup)
	}
	text := testTextContent(t, projectExecution(execution, "app", ResultModeBoth))
	for _, want := range []string{"app close", "有界 end", "不证明", `"mcp.cancelled":true`} {
		requireTestContains(t, text, want)
	}
	requireTestNotContains(t, text, cancellationQueryMessage)
}

// ---------------------------------------------------------------- transport metadata

// TestEndToolPassesAllowBorrowed proves the MCP end tool forwards the optional
// borrowed override to the device service.
func TestEndToolPassesAllowBorrowed(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("end", testEndHandler())
	adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	defer cancel()
	execution := adapter.run(ctx, testDefinitionByName(t, "end"),
		[]byte(`{"reference":"O1","allow_borrowed":true}`))
	if execution.isError("end") {
		t.Fatalf("end with allow_borrowed failed: %#v", execution.result.Error)
	}
	requests := fake.waitFor(t, "end", 1, mcpTestTimeout)
	if !strings.Contains(requests[0].Body, `"allow_borrowed":true`) {
		t.Fatalf("end body dropped allow_borrowed: %s", requests[0].Body)
	}
}

func TestAppTransportFailureKeepsKindOnly(t *testing.T) {
	cases := []struct {
		name string
		body string
		kind string
	}{
		{"close", `{"kind":"close","reference":"O1","target":{"task_id":42}}`, protocol.AppKindClose},
		{"find", `{"kind":"find"}`, protocol.AppKindFind},
		{"list", `{"kind":"list","reference":"O1"}`, protocol.AppKindList},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			fake.setHandler("app", func(writer http.ResponseWriter, request *http.Request, body string) {
				writer.WriteHeader(http.StatusBadGateway)
			})
			adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
			execution := adapter.run(context.Background(), testDefinitionByName(t, "app"), []byte(testCase.body))
			if execution.result.App == nil || execution.result.App.Kind != testCase.kind {
				t.Fatalf("transport failure did not keep kind metadata: %#v", execution.result.App)
			}
			if execution.result.App.Tasks != nil || execution.result.App.Complete != nil ||
				execution.result.App.DisplayID != nil || execution.result.App.TaskID != nil ||
				execution.result.App.Items != nil || execution.result.App.TaskItems != nil {
				t.Fatalf("adapter invented device facts: %#v", execution.result.App)
			}
			if execution.result.Error == nil || !execution.isError("app") {
				t.Fatal("transport failure was not an error")
			}
			canonical, err := canonicalResult(execution)
			if err != nil {
				t.Fatal(err)
			}
			var value map[string]any
			if err := json.Unmarshal(canonical, &value); err != nil {
				t.Fatal(err)
			}
			appValue, ok := value["app"].(map[string]any)
			if !ok || len(appValue) != 1 || appValue["kind"] != testCase.kind {
				t.Fatalf("adapter call metadata = %#v, want only kind", value["app"])
			}
		})
	}
}

// ---------------------------------------------------------------- repeated P summary

func TestAppQuerySummaryKeepsKindWithoutOutcome(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("app", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, `{"operation_id":"P1","operation_state":"finished","phase":"query_cancelled","app":{"kind":"list"}}`)
	})
	adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	for _, mode := range []ResultMode{ResultModeText, ResultModeStructured, ResultModeBoth} {
		execution := adapter.run(context.Background(), testDefinitionByName(t, "app"), []byte(`{"kind":"list","reference":"P1"}`))
		if execution.isError("app") {
			t.Fatalf("%s: no-error query summary became an error", mode)
		}
		out := projectExecution(execution, "app", mode)
		if out.IsError {
			t.Fatalf("%s: projection marked the summary as an error", mode)
		}
		if mode != ResultModeStructured {
			text := testTextContent(t, out)
			for _, want := range []string{"state=finished", "phase=query_cancelled", "app list"} {
				requireTestContains(t, text, want)
			}
			for _, unwanted := range []string{"outcome=", "app.items", "app.total"} {
				requireTestNotContains(t, text, unwanted)
			}
		}
		if mode != ResultModeText {
			var structuredValue map[string]any
			if err := json.Unmarshal([]byte(testStructuredJSON(t, out)), &structuredValue); err != nil {
				t.Fatal(err)
			}
			appValue, ok := structuredValue["app"].(map[string]any)
			if !ok || len(appValue) != 1 || appValue["kind"] != protocol.AppKindList {
				t.Fatalf("%s: query summary fabricated app facts: %#v", mode, structuredValue["app"])
			}
		}
	}
}

// ---------------------------------------------------------------- text classification

func appExpectedFieldKinds() map[string]resultV4FieldKind {
	return map[string]resultV4FieldKind{
		"app.kind":               v4Token,
		"app.ownership":          v4Token,
		"app.foreground_restore": v4Token,
		"app.captured_at":        v4Token,
		"app.package":            v4String,
		"app.task_id":            v4Literal,
		"app.android_user_id":    v4Literal,
		"app.source_task_id":     v4Literal,
		"app.target_task_ids":    v4JSON,
		"app.remaining_task_ids": v4JSON,
		"app.package_state":      v4Token,
		"app.display_id":         v4Literal,
		"app.source_display_id":  v4Literal,
		"app.total":              v4Literal,
		"app.reused":             v4Literal,
		"app.state_preserved":    v4Literal,
		"app.complete":           v4Literal,
		"app.truncated":          v4Literal,
		"app.restarted":          v4Literal,
		"app.items":              v4Block,
		"app.tasks":              v4Block,
		"app.foreground":         v4Object,
		"app.target_pids":        v4JSON,
		"app.killed_pids":        v4JSON,
		"app.remaining_pids":     v4JSON,
	}
}

// appFieldClassificationProblem is the known-field gate: every declared app
// path must exist with its exact result v4 classification. The reverse-control
// test removes app.tasks and expects this gate to fail.
func appFieldClassificationProblem(table map[string]resultV4FieldKind) string {
	for path, want := range appExpectedFieldKinds() {
		got, ok := table[path]
		if !ok {
			return path + " is not classified"
		}
		if got != want {
			return fmt.Sprintf("%s is %s, want %s", path, v4KindName(got), v4KindName(want))
		}
	}
	return ""
}

func TestAppFieldClassification(t *testing.T) {
	if problem := appFieldClassificationProblem(v4ResultFields); problem != "" {
		t.Fatalf("app field classification: %s", problem)
	}
	text, err := encodeResultText([]byte(`{"app":{"kind":"close","display_id":12,`+
		`"tasks":[{"task_id":42,"outcome":"executed","recents_cleaned":true}],"complete":false}}`), false, "")
	if err != nil {
		t.Fatal(err)
	}
	requireTestContains(t, text, "app_tasks v1 count=1\n#42 executed recents_cleaned=true\nend app_tasks\n")
	requireTestNotContains(t, text, `json v1 path="/app/tasks"`)

	// Reverse control: deleting the block classification must break the
	// known-field gate rather than silently falling back to json v1.
	if problem := func() string {
		table := make(map[string]resultV4FieldKind, len(v4ResultFields))
		for path, kind := range v4ResultFields {
			table[path] = kind
		}
		delete(table, "app.tasks")
		return appFieldClassificationProblem(table)
	}(); !strings.Contains(problem, "app.tasks") {
		t.Fatalf("known-field gate did not detect the removed classification: %q", problem)
	}
}

// ---------------------------------------------------------------- diagnostic whitelist

func TestAppDiagnosticOnlyCarriesKind(t *testing.T) {
	raw := []byte(`{"operation_id":"P9","outcome":"uncertain","app":{"kind":"close","display_id":12,` +
		`"tasks":[{"task_id":42,"outcome":"executed","recents_cleaned":true}],"complete":false},` +
		`"error":{"code":"task_remove_unconfirmed","message":"关闭未确认"},` +
		`"recovery":{"entry":"observe","reference":"P","input_state":"retired"}}`)
	text, err := encodeResultDiagnostic(raw)
	if err != nil {
		t.Fatal(err)
	}
	requireTestContains(t, text, "diagnostic v1 is_error=true\n")
	requireTestContains(t, text, "app.kind=close\n")
	requireTestContains(t, text, "operation_id=P9\n")
	requireTestContains(t, text, "outcome=uncertain\n")
	requireTestContains(t, text, "error.code=task_remove_unconfirmed\n")
	requireTestContains(t, text, "recovery.entry=observe\n")
	requireTestNotContains(t, text, "app.display_id")
	requireTestNotContains(t, text, "app.tasks")
	requireTestNotContains(t, text, "app.complete")
}
