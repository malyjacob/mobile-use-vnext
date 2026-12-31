package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// compatibilityProtocolVersion is the newest handshake-era protocol version.
// A client pinned to it takes the legacy initialize path instead of
// server/discover, so the same server instructions must appear there too.
const compatibilityProtocolVersion = "2025-11-25"

// TestServerInstructionsAreCallerOriented checks that the concise English
// caller guide covers workflow, O/P references, non-obvious tree cues, and
// cross-tool recovery while dropping encoder/decoder specs and implementation noise.
func TestServerInstructionsAreCallerOriented(t *testing.T) {
	instructions := ServerInstructions()
	if instructions == "" {
		t.Fatal("ServerInstructions is empty")
	}
	if got := strings.Count(instructions, callerGuide); got != 1 {
		t.Fatalf("callerGuide occurrences = %d, want 1", got)
	}
	// A decision must be explained where the caller needs it. A keyword
	// elsewhere in the guide or the optional Skill cannot fill that gap.
	sections := strings.Split(instructions, "\n# ")
	want := [][]string{
		{"Decide from current evidence", "latest result already proves", "what the user authorized", "windows must stay open",
			"Reuse sufficient evidence directly", "fresh observation", "even on error"},
		{"Session, mode, and references", "status({})", "start({})", "can_start=true", "30-minute session", "origin `P`",
			"fg=none", "`owned` vs `borrowed`", "shares the user's screen", "never send explicit `null`",
			"Never reuse an older `O`", "claimed `O` is consumed even on failure", "static rejection preserves `O`",
			"never grants input", ">=20 min", "FIFO (6 items, 45s)", "capture once admitted"},
		{"Read the tree and pick evidence", "fg=package#task", "screen=WxH@display_id",
			"omitted role implies `text` if quoted first, else `view`", "Only `root` and `scroll` show `bounds`",
			"`@` inherits nearest bounded ancestor", "`tap_confidence`", "tree v8 delta base=O1",
			"apply independently to the named full `O`—never stack deltas", "Keep `full=false` unless that full is missing",
			"`updates` replaces own fields with full-node defaults", "`children <ref>` sets final child order",
			"`[]` clears", "`refs` reuses nodes", "`rest` keeps unlisted original children",
			"Check `end tree` and `end result`", "Keep `image=false` by default", "`act(watch={fps,frames})`",
			"motion starting at action confirmation", "without rotating", "crop=[l,t,r,b]", "full screen when absent"},
		{"Act, verify, and recover", "Explore with plain `act`", "`wait_for` at the top level",
			"starts after confirmed execution, default 5s", "may predate the action", "share `target`/`state`",
			"unique` counts targets before state", "stable=true` cannot prove readiness", "omit `submit`", "submit=\"n...\"", "submit=\"enter_key\"", "multiline editors usually insert a newline",
			"never submit again after automatic success", "omitted on `ok`+`executed` without `state`", "`tree_change`",
			"`unchanged`/`detail_only`/`matched_base`", "`visual_change` alone never justify repeating an action",
			"Read `error.message` and `note` lines", "recovery <action> [tool(args)] [message]", "Never repeat an `executed` action",
			"partial`/`uncertain`", "unknown `P` cannot rule out dispatch", "Stop input after STOP, revocation, or expiry",
			"dispatched commands may still take effect"},
		{"Involve the user and finish safely", "never request credentials", "When the user is following chat", "`notify`",
			"`queued` != delivered/read; do not resend or poll", "app(handoff, restore_foreground=true)", "verify the move",
			"wait for confirmation", "virtual observations cannot see the primary screen",
			"claim back only if automation must continue", "Before `end`, return all `borrowed` tasks",
			"`owned` virtual window", "cleanup can drop owned windows", "Report only verified facts"},
	}
	if len(sections) != len(want) {
		t.Fatalf("workflow sections = %d, want %d", len(sections), len(want))
	}
	for i, fragments := range want {
		for _, fragment := range fragments {
			if !strings.Contains(sections[i], fragment) {
				t.Errorf("instructions section %d lacks %q", i+1, fragment)
			}
		}
	}
	for _, fragment := range []string{"omit `submit`", "submit=\"n...\"", "submit=\"enter_key\""} {
		requireTestContains(t, sections[3], fragment)
	}
	for _, retired := range []string{
		"base=_", "~ updates fields", "keeps the baseline grade",
		"center x,y",
		"result v4 <ok|err>",
		"json v1",
		"tap,long_press,text,swipe",
		"两格缩进",
		"首列恢复角色",
		"compact 净体",
		"3×3",
		"3x3",
		"50%/25%/75%",
		"ImageContent",
		"422",
		"result v3",
		"floor(l+", "floor(t+",
		"suspected_decorated_prefix", "focus_unconfirmed",
		"text_readback_mismatch", "text_readback_unavailable", "text_focus_conflict", "text_enter_newline",
		"end_refused_borrowed", "allow_borrowed=true", "retry_parameter", "recovery entry=",
	} {
		if strings.Contains(instructions, retired) {
			t.Errorf("server instructions retain retired implementation wording %q", retired)
		}
	}
}

func TestAppDescriptionExamples(t *testing.T) {
	def := testDefinitionByName(t, "app")
	examples := regexp.MustCompile(`(?m)^\{[^\n]+\}$`).FindAllString(def.description, -1)
	if len(examples) != 2 {
		t.Fatalf("expected find and open examples, got %d", len(examples))
	}
	for i, kind := range []string{"find", "open"} {
		body := []byte(examples[i])
		call, err := prepareCall(nil, def, body)
		if err != nil || call.kind != kind {
			t.Errorf("example %d must prepare app %s", i+1, kind)
		}
	}
	find, err := protocol.DecodeApp([]byte(examples[0]))
	if err != nil || len(find.QueryTerms) != 2 {
		t.Error("first example must show array lookup")
	}
	open, err := protocol.DecodeApp([]byte(examples[1]))
	if err != nil || open.Kind != "open" {
		t.Error("second example must show app open")
	}
}

// extractEmbeddedJSONObjects walks a prose description and returns each
// complete top-level JSON object using the real encoding/json decoder. The
// offset advance skips nested braces inside an already decoded example.
func extractEmbeddedJSONObjects(text string) []string {
	var objects []string
	for index := 0; index < len(text); index++ {
		if text[index] != '{' {
			continue
		}
		decoder := json.NewDecoder(strings.NewReader(text[index:]))
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			continue
		}
		offset := int(decoder.InputOffset())
		if offset <= 0 || !strings.HasPrefix(string(raw), "{") {
			continue
		}
		objects = append(objects, string(raw))
		index += offset - 1
	}
	return objects
}

// TestDescriptionEmbeddedJSONExamples pins the request examples that stay
// visible inside the status and wait_for descriptions to the real adapter
// admission and protocol decoders.
func TestDescriptionEmbeddedJSONExamples(t *testing.T) {
	status := testDefinitionByName(t, "status")
	statusObjects := extractEmbeddedJSONObjects(status.description)
	if len(statusObjects) < 3 {
		t.Fatalf("status examples = %d, want at least 3", len(statusObjects))
	}
	required := map[string]bool{`{"reference":"O1"}`: false, `{"reference":"P1"}`: false}
	for _, object := range statusObjects {
		if _, tracked := required[object]; tracked {
			required[object] = true
		}
		if _, apiErr := prepareCall(nil, status, []byte(object)); apiErr != nil {
			t.Errorf("status example %s rejected by prepareCall: %s", object, apiErr.Code)
		}
		if _, apiErr := protocol.DecodeStatus([]byte(object)); apiErr != nil {
			t.Errorf("status example %s rejected by DecodeStatus: %s", object, apiErr.Code)
		}
	}
	for object, seen := range required {
		if !seen {
			t.Errorf("status description lacks JSON example %s", object)
		}
	}

	waitFor := testDefinitionByName(t, "wait_for")
	waitObjects := extractEmbeddedJSONObjects(waitFor.description)
	if len(waitObjects) == 0 {
		t.Fatal("wait_for description lacks a JSON example")
	}
	matchedSync := false
	for _, object := range waitObjects {
		if _, apiErr := prepareCall(nil, waitFor, []byte(object)); apiErr != nil {
			t.Errorf("wait_for example %s rejected by prepareCall: %s", object, apiErr.Code)
		}
		request, apiErr := protocol.DecodeWaitFor([]byte(object))
		if apiErr != nil {
			t.Errorf("wait_for example %s rejected by DecodeWaitFor: %s", object, apiErr.Code)
			continue
		}
		if strings.Contains(object, `"Sync"`) {
			matchedSync = true
			if request.Target == nil || request.Target.Text != "Sync" || request.Until != "unique" || request.TimeoutSeconds != 5 {
				t.Errorf("wait_for Sync example decoded differently: %+v", request)
			}
		}
	}
	if !matchedSync {
		t.Error("wait_for description lacks the Sync target example")
	}
}

// TestActWaitInstructionExample checks the retained V5 signal-wait principle;
// the long inline act({...}) example now lives in the act description instead
// of the shared instructions.
func TestActWaitInstructionExample(t *testing.T) {
	guide := ServerInstructions()
	for _, fragment := range []string{
		"Explore with plain `act`",
		"`wait_for` at the top level",
		"starts after confirmed execution, default 5s",
		"may predate the action",
		"stable=true` cannot prove readiness",
	} {
		if !strings.Contains(guide, fragment) {
			t.Errorf("server instructions lack %q", fragment)
		}
	}
	if strings.Contains(guide, "act({") {
		t.Error("server instructions retain the inline act example")
	}
}

// TestSnapInstructionExamples checks the retained V5 image guidance: the
// whole-screen downscale and crop mapping principles stay in the guide while
// the concrete examples moved to tool descriptions and runtime notes.
func TestSnapInstructionExamples(t *testing.T) {
	guide := ServerInstructions()
	for _, fragment := range []string{
		"Still JPEGs may be downscaled",
		"scale JPEG `(x,y)` to `O.screen` pixels without rotating",
		"crop=[l,t,r,b]",
		"full screen when absent",
		"Keep `image=false` by default",
		"`act(watch={fps,frames})` only for motion starting at action confirmation",
	} {
		if !strings.Contains(guide, fragment) {
			t.Errorf("server instructions lack %q", fragment)
		}
	}
	if strings.Contains(guide, "snap({") {
		t.Error("server instructions retain inline snap examples")
	}
	for _, fragment := range []string{"target_changed", "stale_screen", "foreground_changed", "refresh with observe"} {
		requireTestContains(t, testDefinitionByName(t, "snap").description, fragment)
	}
}

// TestDiscoveryDropsResultV3AndObservationScreenPath is the anti-regression
// gate for the two retired spellings: observation.screen.display_id and
// result v3 must stay absent from discovery.
func TestDiscoveryDropsResultV3AndObservationScreenPath(t *testing.T) {
	if strings.Contains(ServerInstructions(), "result v3") {
		t.Error("server instructions still publish result v3")
	}
	if strings.Contains(ServerInstructions(), "observation.screen.display_id") {
		t.Error("server instructions still publish observation.screen.display_id")
	}
	for _, definition := range toolCatalog {
		for _, retired := range []string{"result v3", "observation.screen.display_id", "actionable_until"} {
			if strings.Contains(definition.description, retired) {
				t.Errorf("%s description retains retired wording %q", definition.name, retired)
			}
		}
	}
}

// TestDiscoveryOmitsObservationInternals scans every published description
// and input-schema description together with both discovery instruction paths.
// The sampling quality object and the observation internals remain in result
// JSON but their field names stay absent from the model-facing discovery
// surface; the concluded scroll effect is expected discovery copy.
func TestDiscoveryOmitsObservationInternals(t *testing.T) {
	catalog, err := json.Marshal(CatalogSnapshot())
	if err != nil {
		t.Fatalf("marshal catalog snapshot: %v", err)
	}
	discovery := strings.ToLower(string(catalog) + "\n" + ServerInstructions())
	for _, forbidden := range []string{
		"quality",
		"initialdelay", "initial delay", "initial_delay", "first-frame delay", "first frame delay",
		"观察质量",
		"unstable",
		"内容位移状态",
		"默认中心", "default_center", "carrier_node", "center_span", "exact → near", "shifted", "tier",
		"观察采样状态",
	} {
		if strings.Contains(discovery, forbidden) {
			t.Errorf("discovery surface contains %q", forbidden)
		}
	}

}

// TestServerInstructionsKeepContractBoundary keeps retired request and recovery spellings out.
func TestServerInstructionsKeepContractBoundary(t *testing.T) {
	instructions := ServerInstructions()
	for _, forbidden := range []string{
		"allow_ancestor_fallback", "absent_query", "query_mode", "inspect(node=", "inspect(query=", "wait.matched",
		"observation.actionable_until",
		"recovery entry=",
		"recovery.entry=observe",
		"recovery.reference=P",
	} {
		if strings.Contains(instructions, forbidden) {
			t.Errorf("server instructions publish forbidden wording %q", forbidden)
		}
	}
}

var retiredActDetailKeys = []string{
	"nearest_actionable_ref",
	"safe_point",
	"suggested_point",
	"suggested_carrier_ref",
	"occluding_ref",
	"occluding_refs",
	"ambiguous_refs",
	"owner_refs",
	"safe_carrier_ref",
}

// containsRetiredActDetailKey matches a complete retired key, not a substring
// of a current key such as no_safe_point.
func containsRetiredActDetailKey(text string) bool {
	for _, key := range retiredActDetailKeys {
		for offset := 0; offset < len(text); {
			index := strings.Index(text[offset:], key)
			if index < 0 {
				break
			}
			start := offset + index
			end := start + len(key)
			beforeBoundary := start == 0 || !isDetailKeyCharacter(text[start-1])
			afterBoundary := end == len(text) || !isDetailKeyCharacter(text[end])
			if beforeBoundary && afterBoundary {
				return true
			}
			offset = start + 1
		}
	}
	return false
}

func isDetailKeyCharacter(character byte) bool {
	return character == '_' ||
		character >= '0' && character <= '9' ||
		character >= 'A' && character <= 'Z' ||
		character >= 'a' && character <= 'z'
}

// TestActGuidanceDropsRetiredDetailKeys checks all descriptions, including
// nested input Schema fields, and the shared instructions.
func TestActGuidanceDropsRetiredDetailKeys(t *testing.T) {
	catalog, err := json.Marshal(CatalogSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	if containsRetiredActDetailKey(ServerInstructions() + "\n" + string(catalog)) {
		t.Fatal("discovery retains a retired act detail key")
	}
}

func TestStatusSchemaWaitMS(t *testing.T) {
	var schema struct {
		Properties map[string]map[string]any `json:"properties"`
		Required   []string                  `json:"required"`
		Additional *bool                     `json:"additionalProperties"`
	}
	if err := json.Unmarshal(testDefinitionByName(t, "status").schema, &schema); err != nil {
		t.Fatalf("decode status schema: %v", err)
	}
	prop, ok := schema.Properties["wait_ms"]
	if !ok {
		t.Fatal("status schema lacks wait_ms")
	}
	if prop["type"] != "integer" {
		t.Fatalf("wait_ms type = %v, want integer", prop["type"])
	}
	if prop["minimum"] != float64(0) || prop["maximum"] != float64(protocol.MaxStatusWaitMS) {
		t.Fatalf("wait_ms bounds = [%v, %v], want [0, %d]", prop["minimum"], prop["maximum"], protocol.MaxStatusWaitMS)
	}
	if prop["default"] != float64(0) {
		t.Fatalf("wait_ms default = %v, want 0", prop["default"])
	}
	desc, _ := prop["description"].(string)
	for _, want := range []string{"0 or omitted", "P reference", "O reference", "3000", "5000"} {
		if !strings.Contains(desc, want) {
			t.Errorf("wait_ms description %q lacks %q", desc, want)
		}
	}
	if len(schema.Required) != 0 {
		t.Fatalf("status required = %v, want empty", schema.Required)
	}
	if schema.Additional == nil || *schema.Additional {
		t.Fatal("status schema no longer rejects unknown members")
	}
}

func TestEndSchemaPublishesAllowBorrowed(t *testing.T) {
	var schema struct {
		Properties map[string]map[string]any `json:"properties"`
		Required   []string                  `json:"required"`
		Additional *bool                     `json:"additionalProperties"`
	}
	if err := json.Unmarshal(testDefinitionByName(t, "end").schema, &schema); err != nil {
		t.Fatalf("decode end schema: %v", err)
	}
	property, ok := schema.Properties["allow_borrowed"]
	if !ok {
		t.Fatal("end schema has no allow_borrowed member")
	}
	if property["type"] != "boolean" {
		t.Fatalf("allow_borrowed type = %v", property["type"])
	}
	if property["default"] != false {
		t.Fatalf("allow_borrowed default = %v", property["default"])
	}
	if description, _ := property["description"].(string); !strings.Contains(description, "borrowed") {
		t.Fatalf("allow_borrowed description = %q", description)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "reference" {
		t.Fatalf("end required = %v", schema.Required)
	}
	if schema.Additional == nil || *schema.Additional {
		t.Fatal("end schema no longer rejects unknown members")
	}
}

// TestToolDescriptionsExcludeTreeGuide proves the shared instructions are not
// duplicated inside any tool description and retired codec phrasing stays out.
func TestToolDescriptionsExcludeTreeGuide(t *testing.T) {
	for _, definition := range toolCatalog {
		if definition.description == "" {
			t.Fatalf("%s: empty description", definition.name)
		}
		if strings.Contains(definition.description, serverInstructions) {
			t.Errorf("%s: description repeats serverInstructions", definition.name)
		}
	}
}

// Keep high-cost mistakes visible even when the host hides nested fields.
// Queue limits and the full handoff workflow belong in the shared guide.
var descriptionDecisions = map[string][]string{
	"start": {"30-minute session", "check status({}) if unsure", "resolve blocking_code first",
		"fg=none", "open or claim a task via app", "origin P instead of restarting"},
	"status": {"preserves O", "can_start and blocking_code", "no lease renewal",
		"observation_state and input_state", "finished op can be uncertain",
		"unknown P cannot rule out dispatch", "Active-session O/P renews the lease",
		"Use observe for a live tree or diagnose for recurring trouble"},
	"observe": {"fresh UI tree", "inspect for same-O detail", "snap for image alone",
		"active-session O or P", "P forces full", "new ready O replaces the old one",
		"Keep full=false unless the full base is missing", "wait_ms delays one capture"},
	"snap": {"one live screenshot once admitted", "renews lease, preserves O", "replay/status omits image",
		"image=true on a planned act, observe, or wait_for", "4-integer region [l,t,r,b)",
		"node ref (mutually exclusive)", "Only node accepts strict (even false)",
		"strict=true checks identity/position once", "Failed snap publishes no O",
		"on target_changed, stale_screen, or foreground_changed, refresh with observe"},
	"wait_for": {"Wait for an in-progress change", "timeout_s 1-40", ">=2 with stable=true",
		"P forces full", "attach wait_for to act", "same compact target/state as inspect",
		"First match ends the wait", "stable=true needs 3 equal content summaries",
		"trigger=elapsed", "Read trigger, condition, matches/unknown", "up to 20 refs",
		"final tree even on timeout"},
	"act": {"static refusal preserves O", "claimed O is consumed even on failure",
		"wait_for at the top level", "watch={fps,frames}", "motion from action confirmation",
		"bubble (default true) and assume_action (default false) are ref-only",
		"independent evidence the target itself responds", "never use routinely or to bypass a safety error", "Verify the effect before retrying.", "never force coordinates through blockers",
		"Omit submit (default) to leave drafts unsent",
		"pass submit=\"n...\" for one authorized visible button click (no ENTER fallback)",
		"submit=\"enter_key\" only for single-line Enter-submit fields (multiline editors usually insert a newline)",
		"never re-submit after automatic success", "follow error.message and note lines"},
	"inspect": {"stored details of a retained O", "without refreshing the screen", "preserves O",
		"active-session read renews lease", "detailed-only nodes",
		"whole detailed tree (128 KiB limit)", "match n2 hit n9",
		"Up to 5 blocks share 32 KiB", "check matches vs total and truncated"},
	"keepalive": {"Reset the active session deadline", "duration_minutes 5-120 from now",
		"may shorten lease", "Does not extend O's ~15-min input window",
		"revive an ended session", ">=20 min"},
	"end": {"after protecting user work", "keep it open if automation must resume after user help",
		"return borrowed tasks", "hand off any owned window", "cleanup can drop owned tasks",
		"allow_borrowed=false protects borrowed tasks",
		"explicit authorization to remove all remaining borrowed tasks",
		"Acceptance revokes control immediately"},
	"app": {"Find apps or manage tasks by kind", "array query is find-only",
		"Primary mode allows only find, list, and open", "no session/renewal",
		"truncated=true is a prefix only", "active O/P (preserves O, renews lease)",
		"scope=session|primary", "consume ready O, return fresh tree",
		"pick target.task_id preferred or target.app except open",
		"state_preserved checks task component only, not in-app page or top-Activity resets",
		"check ownership (can be borrowed)",
		"removing borrowed tasks needs explicit authorization",
		"interrupting playback/FGS needs explicit authorization"},
	"notify": {"Queue one one-way phone alert", "title + message", "no session/renewal",
		"Prefer chat if the user is active there", "alert once", "Never request credentials",
		"state=queued confirms queuing only", "do not resend or poll"},
	"shell": {"authorized non-UI shell command", "active-session O or P", "no O consumption/publication",
		"observe if screen may change", "Never bypass app or act",
		"Not bound to virtual display by default", "Increase timeout_s beyond 60s",
		"check termination, exit_code, and truncation"},
	"diagnose": {"current session", "last ended session", "retained records", "Explicit O/P", "renews only its live session", "detail adds performance", "last 8 completions", "8 cross-session schedule entries", "Events are representative", "stats.coverage", "truncated", "Missing records do not rule out execution"},
	"watch": {"Sample future frames once admitted", "renews lease, preserves O", "no tree",
		"replay/status omits image", "For motion starting at action confirmation attach watch to act",
		"for final appearance use snap or image=true", "Span is (frames-1)/fps"},
}

func missingDecisions(name, description string) []string {
	var missing []string
	for _, fragment := range descriptionDecisions[name] {
		if !strings.Contains(description, fragment) {
			missing = append(missing, fragment)
		}
	}
	return missing
}

func TestDescriptionCounterexamples(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"snap", "on target_changed, stale_screen, or foreground_changed, refresh with observe", "on target_changed, stale_screen, or foreground_changed, reuse the old ref"},
		{"notify", "state=queued confirms queuing only", "state=queued confirms delivery"},
		{"act", "never use routinely or to bypass a safety error", "use on every tap"},
		{"act", "submit=\"n...\" for one authorized visible button click (no ENTER fallback)", "submit=\"n...\" falls back to ENTER"},
		{"act", "submit=\"enter_key\" only for single-line Enter-submit fields (multiline editors usually insert a newline)", "submit=\"enter_key\" works on all editors"},
	} {
		d := testDefinitionByName(t, tc.name).description
		if len(missingDecisions(tc.name, d)) != 0 || len(missingDecisions(tc.name, strings.Replace(d, tc.before, tc.after, 1))) == 0 {
			t.Errorf("%s guard failed to distinguish changed advice for %q", tc.name, tc.before)
		}
	}
}

func TestToolDescriptionsAreCallerOriented(t *testing.T) {
	required := descriptionDecisions
	if len(required) != len(toolCatalog) {
		t.Fatalf("description expectations cover %d tools, want %d", len(required), len(toolCatalog))
	}
	for _, definition := range toolCatalog {
		t.Run(definition.name, func(t *testing.T) {
			_, declared := required[definition.name]
			if !declared {
				t.Fatal("no description expectations")
			}
			for _, fragment := range missingDecisions(definition.name, definition.description) {
				t.Errorf("description lacks %q", fragment)
			}
			for _, forbidden := range []string{
				"hint=snap", "hint=wait_for", "allow_ancestor_fallback", "server instructions", "账本", "base=_72", "两格缩进",
				"3×3", "3x3", "50%/25%/75%", "ImageContent", "422", "leaf task", "result v4", "app_items v1", "app_tasks v1",
				"Android node identity", "exact read",
				"move the cursor", "cursor restoration", "restoration blocks submission",
				"selection restoration",
			} {
				requireTestNotContains(t, definition.description, forbidden)
			}
		})
	}
}

func TestLiveQuerySchemaMinimum(t *testing.T) {
	session := connectTestInMemory(t, newTestMCPServer(t, newTestDeviceService(t)))
	ctx, cancel := testCallContext(t)
	defer cancel()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var shared []byte
	matched := 0
	for _, tool := range list.Tools {
		if tool.Name != "wait_for" && tool.Name != "inspect" && tool.Name != "act" {
			continue
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		encoded, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(encoded, &schema); err != nil {
			t.Fatal(err)
		}
		if tool.Name == "act" {
			encoded := schema.Properties["wait_for"]
			schema.Properties = nil
			if err := json.Unmarshal(encoded, &schema); err != nil {
				t.Fatal(err)
			}
			var timeout struct{ Default int }
			if err := json.Unmarshal(schema.Properties["timeout_s"], &timeout); err != nil || timeout.Default != protocol.DefaultActWaitTimeoutSeconds {
				t.Errorf("act.wait_for.timeout_s default = %d, err = %v", timeout.Default, err)
			}
		}
		var nested struct {
			Properties map[string]struct {
				MinLength int `json:"minLength"`
				MaxLength int `json:"maxLength"`
			} `json:"properties"`
		}
		for name, field := range map[string]string{"target": "text", "state": "value"} {
			if err := json.Unmarshal(schema.Properties[name], &nested); err != nil {
				t.Fatal(err)
			}
			wantMin := 0
			if name == "target" {
				wantMin = 1
			}
			got := nested.Properties[field]
			if got.MinLength != wantMin || got.MaxLength != protocol.MaxQueryRunes {
				t.Errorf("%s.%s.%s: minLength=%d maxLength=%d", tool.Name, name, field, got.MinLength, got.MaxLength)
			}
		}
		pair, err := json.Marshal([]json.RawMessage{schema.Properties["target"], schema.Properties["state"]})
		if err != nil {
			t.Fatal(err)
		}
		if shared != nil && !sameResultJSON(pair, shared) {
			t.Error("inspect, act.wait_for and wait_for disagree on target or state schema")
		}
		shared = pair
		matched++
	}
	if matched != 3 {
		t.Errorf("checked %d live query tools, want 3", matched)
	}
}

// Report the SDK payload independently of host-specific prompt formatting.
func TestDiscoveryFootprint(t *testing.T) {
	fake := newTestDeviceService(t)
	session := connectTestInMemory(t, newTestMCPServer(t, fake))

	initialize := session.InitializeResult()
	if initialize == nil {
		t.Fatal("initialize result missing")
	}
	instructions := initialize.Instructions

	ctx, cancel := testCallContext(t)
	defer cancel()
	catalog, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	toolsJSON, err := json.Marshal(catalog.Tools)
	if err != nil {
		t.Fatalf("marshal tools/list: %v", err)
	}
	descriptions := 0
	schemas := 0
	for _, tool := range catalog.Tools {
		descriptions += len(tool.Description)
		encoded, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("%s: marshal schema: %v", tool.Name, err)
		}
		schemas += len(encoded)
		if tool.Name == "act" || tool.Name == "app" {
			t.Logf("%s discovery bytes: description=%d schema=%d", tool.Name, len(tool.Description), len(encoded))
		}
	}
	total := len(instructions) + len(toolsJSON)
	t.Logf("discovery bytes: instructions=%d tools_list=%d descriptions=%d schemas=%d total=%d",
		len(instructions), len(toolsJSON), descriptions, schemas, total)

	if got := strings.Count(instructions, callerGuide); got != 1 {
		t.Fatalf("live instructions contain the caller guide %d times, want 1", got)
	}
	if len(catalog.Tools) != len(toolCatalog) {
		t.Fatalf("live tools = %d, want %d", len(catalog.Tools), len(toolCatalog))
	}
	// The SDK publishes tools sorted by name. Compare that deterministic order
	// with the source catalog names so a rename, add or removal fails here too.
	wantNames := make([]string, 0, len(toolCatalog))
	for _, definition := range toolCatalog {
		wantNames = append(wantNames, definition.name)
	}
	sort.Strings(wantNames)
	for index, tool := range catalog.Tools {
		if tool.Name != wantNames[index] {
			t.Fatalf("live tool %d = %q, want %q", index, tool.Name, wantNames[index])
		}
		source := testDefinitionByName(t, tool.Name)
		if tool.Description != source.description {
			t.Fatalf("%s: live description differs from the source catalog", tool.Name)
		}
		if tool.Description == "" {
			t.Fatalf("%s: empty live description", tool.Name)
		}
		if strings.Contains(tool.Description, serverInstructions) {
			t.Fatalf("%s: live description repeats serverInstructions", tool.Name)
		}
	}
}

// TestServerInstructionsDiscovery proves the live server/discover result carries
// the source instructions unchanged.
func TestServerInstructionsDiscovery(t *testing.T) {
	fake := newTestDeviceService(t)
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	result := session.InitializeResult()
	if result == nil {
		t.Fatal("initialize result missing")
	}
	if result.Instructions == "" {
		t.Fatal("server/discover instructions are empty")
	}
	if result.Instructions != ServerInstructions() {
		t.Fatal("live discovery instructions differ from the source accessor")
	}
}

// TestServerInstructionsCompatibilityInitialize proves the legacy initialize
// handshake returns the same instructions as server/discover.
func TestServerInstructionsCompatibilityInitialize(t *testing.T) {
	fake := newTestDeviceService(t)
	server := newTestMCPServer(t, fake)
	session := connectTestInMemoryWithOptions(t, server, &sdk.ClientSessionOptions{
		ProtocolVersion: compatibilityProtocolVersion,
	})
	result := session.InitializeResult()
	if result == nil {
		t.Fatal("initialize result missing")
	}
	if result.ProtocolVersion != compatibilityProtocolVersion {
		t.Fatalf("negotiated protocol = %q, want %q", result.ProtocolVersion, compatibilityProtocolVersion)
	}
	if result.Instructions == "" {
		t.Fatal("compatibility initialize instructions are empty")
	}
	if result.Instructions != ServerInstructions() {
		t.Fatal("compatibility initialize instructions differ from the source accessor")
	}
}

// connectTestInMemoryWithOptions is connectTestInMemory with explicit client
// session options, used to force the compatibility initialize handshake.
func connectTestInMemoryWithOptions(t *testing.T, server *sdk.Server, options *sdk.ClientSessionOptions) *sdk.ClientSession {
	t.Helper()
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, serverTransport) }()
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1"}, nil).
		Connect(ctx, clientTransport, options)
	if err != nil {
		cancel()
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("server did not stop")
		}
	})
	return session
}
