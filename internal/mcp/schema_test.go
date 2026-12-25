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
		{"Decide what would finish", "already prove?", "user authorized?", "prove completion", "missing evidence", "no required sequence"},
		{"Enter or resume", "status({})", "start({})", "can_start=false", "30-minute session", "at least 20 minutes",
			"blank/black screen (fg=none)", "Claim always", "keepalive", "shorten", "15 minutes",
			"ready O", "session.origin", "never send explicit null", "Do not reuse an older O", "Never grants input",
			"Static rejection", "operation.type", "target.action", "Never bypass them", "FIFO (6 items, 45s", "cache miss", "once admitted", "readOnlyHint"},
		{"Locate the target", "match n2 hit n9", "Omit both ref and target", "ambiguous positions", "standalone wait_for",
			"Only root and scroll show bounds l,t,r,b", "@ matches", "unknown geometry", "tap_confidence", "declared", "inferred",
			"Keep full=false by default", "full O named by base", "updates", "rest - n12 n13", "direct refs", "end tree", "end result",
			"independently", "observe(full=true)", "refs n12", "n11 n14 n20", "empty delta against O1"},
		{"Choose evidence", "plain act", "wait_for alongside operation", "defaults to 5 seconds", "Standalone wait_for requires",
			"first match", "may predate the action", "same O", "until=\"unique\"", "until=\"absent\"", "before state", "Unknown differs from false",
			"trigger=elapsed", "three consecutive", "sparse or stable tree", "act(image=true)", "act(watch={fps,frames})", "wait_for(image=true)", "observe(image=true)",
			"skip watch", "cannot fill a gap", "image=false by default", "image.crop", "floor(l+", "floor(t+", "Do not rotate", "sheet coordinates"},
		{"Separate execution", "operation_id and operation_state", "omit outcome=executed", "Warning refs belong to the request O",
			"wait.trigger", "wait.condition", "trigger=timeout", "condition=met", "without repeating the action", "matched_base", "visual_change"},
		{"Recover only", "not_executed", "partial", "uncertain", "Never repeat an executed action", "unknown P", "recovery.reference", "placeholders",
			"target_changed", "stale_screen", "foreground_changed", "stop using", "device_busy", "blocking_operation_id", "It can be absent",
			"queue_full", "queue_timeout", "phase=queued", "text state=running", "structured operation_state=running",
			"text_focus_conflict", "text_readback_mismatch", "text_readback_unavailable", "focus_unconfirmed", "suspected_decorated_prefix", "length_changed", "strict=true"},
		{"Involve the user", "app(handoff, restore_foreground=true)", "proactively send one concise notify", "following the conversation",
			"owned window", "end_refused_borrowed", "allow_borrowed=true", "all remaining borrowed", "cleanup are independent"},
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
	for _, fragment := range []string{"auto_submit=false", "auto_submit=true"} {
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
}

func TestActWaitInstructionExample(t *testing.T) {
	example := regexp.MustCompile(`act\((\{[^\n]*?\})\)`).FindStringSubmatch(ServerInstructions())
	if example == nil {
		t.Fatal("missing act.wait_for example")
	}
	act, err := protocol.DecodeAct([]byte(example[1]))
	if err != nil || act.WaitFor == nil || act.WaitFor.Target == nil || act.WaitFor.TimeoutSeconds != nil {
		t.Fatal("expected an act target wait using the default timeout")
	}
}

// Exercise the actual snap arguments offered to callers, including the O/P
// distinction. A matching discovery digest alone cannot detect missing advice.
func TestSnapInstructionExamples(t *testing.T) {
	guide := ServerInstructions()
	examples := regexp.MustCompile(`snap\((\{[^{}\n]*\})\)`).FindAllStringSubmatch(guide, -1)
	var node, strictNode, rect, band bool
	for _, example := range examples {
		if _, err := prepareCall(nil, testDefinitionByName(t, "snap"), []byte(example[1])); err != nil {
			t.Errorf("snap example refused: %s", err.Code)
			continue
		}
		req, err := protocol.DecodeSnap([]byte(example[1]))
		if err != nil {
			t.Errorf("invalid snap example %s: %s", example[1], err.Code)
			continue
		}
		switch {
		case req.Node != nil && req.Strict == nil:
			node = true
		case req.Node != nil && req.Strict != nil && *req.Strict:
			strictNode = true
		case req.Region != nil && req.Region.Rect != nil:
			b := req.Region.Rect
			if b.Left < 0 || b.Top < 0 || b.Right <= b.Left || b.Bottom <= b.Top {
				t.Errorf("invalid example rectangle: %v", *b)
			}
			rect = true
		case req.Region != nil && req.Region.Preset != "" && req.Reference[0] == 'P':
			band = true
		}
	}
	if !node || !strictNode || !rect || !band {
		t.Errorf("missing snap examples: node=%t, strict=%t, rectangle=%t, P band=%t", node, strictNode, rect, band)
	}
	for _, field := range []string{"image.crop", "target_changed", "stale_screen"} {
		if !strings.Contains(guide, field) {
			t.Errorf("server instructions lack %q", field)
		}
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
	"start":   {"can_start=false", "fg=none", "primary", "creation succeeded", "observe", "origin P"},
	"status":  {"can_start", "observation_state", "input_state", "phase=queued", "text state=running", "structured operation_state=running", "uncertain", "unknown P", "preserves O"},
	"observe": {"inspect", "snap", "image=true", "wait_ms", "named full base", "P forces a full tree"},
	"snap": {"one screenshot", "once admitted", "original position", "visual_change=unchanged", "fine details", "leaves O unchanged", "image=true",
		"Only node allows strict, even when false", "After target_changed or stale_screen, use observe and locate the target again",
		"On foreground_changed, use observe", "no replacement O", "Replay and status(P) omit the image"},
	"wait_for": {"target", "state", "unique", "three consecutive", "trigger=elapsed", "condition=met", "empty delta",
		"first sample", "timeout", "matches and unknown", "20 refs", "target_total", "unknown_total", "Stability cannot prove readiness",
		"image=true", "standalone call requires", "include wait_for in act", "35 seconds"},
	"act": {"ready O", "image=true", "watch={fps,frames}", "tree_change nor visual_change proves success or failure",
		"no_safe_point", "no_safe_trajectory", "blocking_refs", "Only a ref accepts bubble", "declared and inferred", "through a blocker",
		"auto_submit=false", "submit_ref requires explicit auto_submit=true", "no fallback to ENTER", "Never submit again after a successful automatic submission",
		"text_input.write", "text_input.submit", "text_focus_conflict", "text_readback_mismatch", "text_readback_unavailable", "focus_unconfirmed",
		"suspected_decorated_prefix", "length_changed", "Never strip a prefix", "submit=not_executed", "duplicate is possible",
		"target_changed", "foreground_changed", "pre-claim", "without repeating", "Missing effect", "duration_ms", "page",
		"one to four distinct modifiers", "HOME and APP_SWITCH forbid modifiers", "META shortcuts require primary", "pinch", "midpoint",
		"act_watch", "wait_for alongside operation", "wait.trigger", "wait.condition", "defaults to 5 seconds", "full inside wait_for",
		"confirmed execution", "may predate the action", "Omit wait_for and image=true with watch", "image=false", "state or until", "text for match"},
	"inspect": {"retained O", "node", "ref", "target", "match n2 hit n9", "state", "compact tree", "inspection_too_large", "content_unavailable",
		"Omit both ref and target", "128 KiB", "five independent blocks", "32 KiB", "truncated"},
	"keepalive": {"duration_minutes", "shorten", "from now", "input window", "cannot be revived"},
	"end":       {"owned", "editable", "end_refused_borrowed", "retry_parameter", "allow_borrowed=true", "all remaining borrowed", "revokes control", "pending cleanup"},
	"app": {"Choose kind", "find(query?)", "Mail", "truncated=true", "once admitted", "type checks", "array query is accepted only for find",
		"list(reference, scope?, app?)", "open(reference, target.app)", "open_refused_primary_foreground", "claim(reference, target)",
		"handoff(reference, target, restore_foreground?)", "close(reference, target, allow_borrowed?)", "kill(reference, target, allow_stop_playback?)",
		"owned windows", "borrowed", "best effort", "entire package even by task_id", "explicit authorization"},
	"notify":   {"one-way", "following chat", "Alert once", "Supply both title and message", "saved=true with state=queued confirms queuing only", "Do not resend or poll status", "Never request credentials"},
	"shell":    {"am start", "act", "virtual display", "timeout_s", "exit_code", "truncation", "shell_pending", "observe"},
	"diagnose": {"schedule", "8 recent", "truncated", "coverage=record_unavailable", "status", "user help"},
	"watch":    {"once admitted", "attach watch to act", "skip watch", "offsets", "dropped frames", "leaves O unchanged", "no tree", "Replay and status(P) omit the image"},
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
		{"snap", "use observe and locate the target again", "use the old ref"},
		{"notify", "confirms queuing only", "confirms delivery"},
		{"act", "submit_ref requires explicit auto_submit=true", "submit_ref is always allowed"},
		{"act", "Omit wait_for and image=true with watch", "Combine wait_for and watch"},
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
