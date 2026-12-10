package mcp

import (
	"context"
	"encoding/json"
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

// baselineDiscoveryBytes caps the instructions plus the complete tools/list
// JSON. toolsListByteBudget caps the tool array independently. The current
// values keep a small maintenance margin over the act post-action burst
// contract, which added one schema member and one description paragraph.
const baselineDiscoveryBytes = 26000
const toolsListByteBudget = 21000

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
	for _, required := range []string{
		"start({})", "status({})", "can_start=false", "30-min session", ">=20 min", "read-only call that passes an explicit O/P", "Call end",
		"blank/black screen (fg=none)", "keepalive(reference, duration_minutes=30..60)",
		"Core loop:", "Never use shell to run am start", "Prefer {ref}",
		"Images on demand:", "image=false by default", "snap(O)", "watch",
		"Keep full=false by default", "node=\"n<ref>\"", "Human-in-the-loop escape:", "app(handoff, restore_foreground=true)",
		"never send explicit null",
		"~15 min input window", "ready O", "session.origin",
		"n<ref>", "l,t,r,b", "center x,y", "@ matches nearest ancestor", "- is unknown",
		"!tap/!text/!swipe", "independently", "base=_72 is display shorthand only", "observe(full=true)",
		"hint=snap", "hint=wait_for", "change=matched_base",
		"recovery entry=... ref=...", "not_executed", "pre-claim", "status(P)", "act(text)", "partial", "device_busy", "blocking_operation_id",
	} {
		if !strings.Contains(instructions, required) {
			t.Errorf("server instructions lack %q", required)
		}
	}
	for _, retired := range []string{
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
		"allow_ancestor_fallback",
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

// actOperationPropertySchema decodes one act operation member schema so a test
// can assert published enum and default values instead of description prose.
func actOperationPropertySchema(t *testing.T, member string) map[string]any {
	t.Helper()
	var schema struct {
		Properties map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(testDefinitionByName(t, "act").schema, &schema); err != nil {
		t.Fatalf("decode act schema: %v", err)
	}
	operation, ok := schema.Properties["operation"]
	if !ok {
		t.Fatal("act schema has no operation member")
	}
	properties, ok := operation["properties"].(map[string]any)
	if !ok {
		t.Fatal("act operation schema has no properties")
	}
	property, ok := properties[member].(map[string]any)
	if !ok {
		t.Fatalf("act operation has no %s member", member)
	}
	return property
}

// TestActAmountSchemaPublishesFourTiers pins the closed four-tier travel amount
// contract: the exact enum order, the page default and every tier's relative distance.
func TestActAmountSchemaPublishesFourTiers(t *testing.T) {
	property := actOperationPropertySchema(t, "amount")
	enum, ok := property["enum"].([]any)
	if !ok {
		t.Fatal("amount enum missing")
	}
	want := []string{"step", "half", "page", "full"}
	if len(enum) != len(want) {
		t.Fatalf("amount enum = %v, want %v", enum, want)
	}
	for index, value := range enum {
		if value != want[index] {
			t.Fatalf("amount enum = %v, want %v", enum, want)
		}
	}
	if property["default"] != "page" {
		t.Fatalf("amount default = %v, want page", property["default"])
	}
	description, ok := property["description"].(string)
	if !ok {
		t.Fatal("amount description missing")
	}
	for _, required := range []string{
		"step (~15%)",
		"half (~30%)",
		"page (~60%, default)",
		"full (~85%)",
	} {
		if !strings.Contains(description, required) {
			t.Errorf("amount description lacks %q", required)
		}
	}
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

// TestAppDescriptionPublishesBranchMatrix pins the published seven-branch
// matrix row by row and the caller-oriented lifecycle rules.
func TestAppDescriptionPublishesBranchMatrix(t *testing.T) {
	description := testDefinitionByName(t, "app").description
	rows := []string{
		"find | - | query | No (no session needed; no lease renewal)",
		"list | reference (active O/P) | scope, app | No (renews the referenced active session lease)",
		"open | reference, target.app | - | Yes",
		"claim | reference, target | - | Yes",
		"handoff | reference, target | restore_foreground | Yes",
		"close | reference, target | allow_borrowed | Yes",
		"kill | reference, target | allow_stop_playback | Yes",
	}
	for _, row := range rows {
		if got := strings.Count(description, row); got != 1 {
			t.Errorf("app description carries matrix row %q %d times, want 1", row, got)
		}
		if !strings.Contains(description, "\n"+row+"\n") {
			t.Errorf("app description does not keep matrix row %q on its own line", row)
		}
	}
	for _, fragment := range []string{
		"Primary-display sessions only allow find/list/open",
		"softly owned",
		"primary foreground",
		"open_refused_primary_foreground",
		"target takes either task_id or app",
		"kill force-stops the whole package",
		"retry_parameter",
	} {
		if !strings.Contains(description, fragment) {
			t.Errorf("app description lacks %q", fragment)
		}
	}
}

// TestEndSchemaPublishesAllowBorrowed pins the optional boolean override and the
// closed object shape.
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

// TestToolDescriptionsAreCallerOriented checks the concise English caller rules
// for each tool independently of ServerInstructions, and guards against
// implementation jargon leaking back in.
func TestToolDescriptionsAreCallerOriented(t *testing.T) {
	required := map[string][]string{
		"start": {
			"{}", "screen size", "O...", "obs", "blank/black screen (fg=none)", "app(find) + app(open)", "does not reset the 30-min lease", "delta", "base", "Call end",
		},
		"status": {
			"Read-only", "without renewing any lease", "renews that session lease", "does not consume O", "can_start", "O...", "P...", "diagnose",
		},
		"observe": {
			"active session", "Keep full=false by default", "full=true", "delta base", "wait_ms", "wait_for", "snap",
		},
		"snap": {
			"read-only screenshot", "hint=snap", "Does not read the UI tree", "consume O", "renews the active session lease", "act(image=true)", "watch", "omits the image",
		},
		"watch": {
			"Read-only burst", "2-12", "0.5, 1, or 2 fps", "contact sheet", "active session O or P",
			"No tree read", "O consumption/publication", "renews the active session lease", "Defaults: 1 fps, 6 frames", "snap", "omits the image",
		},
		"wait_for": {
			"instead of polling with observe", "timeout_s is 1-40s", "min 2s if stable=true", "query", "absent_query", "case-insensitively", "3 consecutive", "Keep full=false by default", "trigger=timeout", "~35s",
		},
		"act": {
			"Prefer {ref}", "Leave image=false by default", "do not enable on every act",
			"Pre-claim rejections do not consume O", "once claimed, O is consumed",
			"button/input/scroll imply tap/text/swipe", "!action means missing capability", "@ inherits parent geometry", "change=matched_base",
			"never send null",
			"tap / long_press", "bubble=true", "Omit bubble for {x,y}", "ambiguous_point",
			"auto_submit=true", "submit_ref=\"enter_key\"", "do not send a separate ENTER", "auto_submit=false", "clearing (text=\"\")", "submit_ref=\"n<ref>\"", "no ENTER fallback",
			"scroll:", "container + direction", "no duration_ms", "down reveals lower content", "axis_mismatch",
			"swipe:", "HOME/APP_SWITCH require primary mode",
			"modifiers:", "CTRL/ALT/SHIFT/META", "META requires primary mode",
			"outcome=not_executed", "executable=true", "target_center", "inspect(reference=same O, node=ref)",
			"target_changed", "newly returned O",
			"partial (text_submit_not_executed)", "observe(active session P)", "instead of resending",
		},
		"inspect": {
			"Read-only", "Always prefer narrowing", "avoid calling without filters", "often still readable after O expires", "untruncated text", "node and query are mutually exclusive",
			"content_unavailable", "inspection_too_large",
		},
		"keepalive": {
			"duration_minutes (5-120, default 30)", "Call proactively", "may shorten it", "does not extend O's 15 min input window",
			"session_ended/session_expired", "reference_has_no_session",
		},
		"end": {
			"Revokes control immediately", "cleanup", "recovery", "not guaranteed to be undone",
			"end_refused_borrowed", "allow_borrowed=true",
		},
		"app": {
			"instead of shell", "no session needed", "Primary-display sessions only allow find/list/open", "target.app (not top-level app",
			"handoff", "login, CAPTCHA", "kill force-stops the whole package",
			"retry_parameter", "allow_borrowed", "allow_stop_playback",
		},
		"notify": {
			"no session or reference needed", "app(handoff)", "saved and queued only", "do not resend when pending",
		},
		"shell": {
			"non-chroot", "Do NOT use shell to bypass app or act", "Does not consume or publish O", "NOT bound to the virtual display", "default to display 0", "-d <display_id>", "observe",
			"timeout_s", "Non-zero exit codes still count as completed", "shell_pending/device_busy",
		},
		"diagnose": {
			"Read-only", "never alters state", "troubleshooting repeated errors", "current active session", "coverage=record_unavailable", "status",
		},
	}
	if len(required) != len(toolCatalog) {
		t.Fatalf("description expectations cover %d tools, want %d", len(required), len(toolCatalog))
	}
	for _, definition := range toolCatalog {
		t.Run(definition.name, func(t *testing.T) {
			fragments, declared := required[definition.name]
			if !declared {
				t.Fatal("no description expectations")
			}
			for _, fragment := range fragments {
				requireTestContains(t, definition.description, fragment)
			}
			for _, forbidden := range []string{
				"allow_ancestor_fallback", "server instructions", "账本", "base=_72", "两格缩进",
				"3×3", "3x3", "50%/25%/75%", "ImageContent", "422", "leaf task", "result v4", "app_items v1", "app_tasks v1",
			} {
				requireTestNotContains(t, definition.description, forbidden)
			}
		})
	}
}

// TestActDescriptionKeepsCallerRecovery also keeps the internal selector
// vocabulary out of the local recovery guidance.
func TestActDescriptionKeepsCallerRecovery(t *testing.T) {
	description := testDefinitionByName(t, "act").description
	for _, forbidden := range []string{"落点", "绑定", "同 Display", "3×3", "3x3", "50%/25%/75%", "deepest hit", "422"} {
		requireTestNotContains(t, description, forbidden)
	}
}

func TestKeepaliveDescriptionKeepsCallerContract(t *testing.T) {
	description := testDefinitionByName(t, "keepalive").description
	for _, forbidden := range []string{
		"max(现有截止时间", "历史去重", "同一可识别 P 重试", "P 记录仍有界保留", "actionable_until",
	} {
		requireTestNotContains(t, description, forbidden)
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
	expected := map[string][]string{"inspect": {"query"}, "wait_for": {"query", "absent_query"}}
	matched := 0
	for _, tool := range list.Tools {
		fields, ok := expected[tool.Name]
		if !ok {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				MinLength int `json:"minLength"`
				MaxLength int `json:"maxLength"`
			} `json:"properties"`
		}
		encoded, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(encoded, &schema); err != nil {
			t.Fatal(err)
		}
		for _, field := range fields {
			got := schema.Properties[field]
			if got.MinLength != 1 || got.MaxLength != protocol.MaxQueryRunes {
				t.Errorf("%s.%s: minLength=%d maxLength=%d", tool.Name, field, got.MinLength, got.MaxLength)
			}
			matched++
		}
	}
	if matched != 3 {
		t.Errorf("checked %d live query fields, want 3", matched)
	}
}

// TestDiscoveryByteBudget measures the live in-memory SDK discovery the same way
// the baseline was measured and proves the slimmed English discovery stays within budget.
func TestDiscoveryByteBudget(t *testing.T) {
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
	t.Logf("discovery bytes: instructions=%d tools_list=%d descriptions=%d schemas=%d total=%d baseline=%d",
		len(instructions), len(toolsJSON), descriptions, schemas, total, baselineDiscoveryBytes)
	if len(toolsJSON) > toolsListByteBudget {
		t.Errorf("tools/list bytes = %d, want <= %d", len(toolsJSON), toolsListByteBudget)
	}
	if total >= baselineDiscoveryBytes {
		t.Fatalf("discovery total = %d, want < %d", total, baselineDiscoveryBytes)
	}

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
