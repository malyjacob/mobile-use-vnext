package mcp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func readMobileUseSkill(t *testing.T) string {
	t.Helper()
	skillPath := filepath.Join("..", "..", "skills", "mobile-use", "SKILL.md")
	raw, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read skill %s: %v", skillPath, err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

// TestMobileUseSkillSync guards skills/mobile-use/SKILL.md against catalog
// drift, missing playbooks and retired contract terms.
func TestMobileUseSkillSync(t *testing.T) {
	content := readMobileUseSkill(t)
	if r, bad := containsDisallowedCJK(content); bad {
		t.Fatalf("SKILL.md contains disallowed CJK/fullwidth rune U+%04X", r)
	}

	// Verify standard Skill YAML frontmatter.
	if !strings.HasPrefix(content, "---\n") {
		t.Fatal("SKILL.md must begin with YAML frontmatter")
	}
	rest := content[len("---\n"):]
	endIdx := strings.Index(rest, "\n---\n")
	if endIdx < 0 {
		t.Fatal("SKILL.md YAML frontmatter is not closed")
	}
	frontmatter := rest[:endIdx]
	if !strings.Contains(frontmatter, "name: mobile-use") {
		t.Errorf("frontmatter missing name: mobile-use")
	}
	_, description, ok := strings.Cut(frontmatter, "description:")
	if !ok {
		t.Fatal("frontmatter missing description")
	}
	description, _, _ = strings.Cut(description, "\n")
	for _, topic := range []string{"Android", "screenshot", "node", "region"} {
		if !strings.Contains(description, topic) {
			t.Errorf("Skill description lacks %q", topic)
		}
	}

	// Match whole tools, including the playbook's inline app(claim) notation.
	for _, tool := range CatalogSnapshot() {
		pattern := regexp.MustCompile("`" + regexp.QuoteMeta(tool.Name) + "(?:\\([^`\n]*\\))?`")
		if !pattern.MatchString(content) {
			t.Errorf("missing skill coverage for %s", tool.Name)
		}
	}
	for _, missing := range skillOmissions(content) {
		t.Error(missing)
	}
	checkSkillExamples(t, content)
	if size := len([]byte(content)); size > 6000 {
		t.Errorf("SKILL.md is %d bytes, want <= 6000", size)
	} else {
		t.Logf("SKILL.md bytes = %d", size)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(content))); got != "3c00dc37156d926c5af58e5f5703d4f5b7f94f6e58990644ba96aa9f25b13d76" {
		t.Errorf("skill digest %s", got)
	}

	// Guard against retired contract spellings and internal implementation jargon.
	lower := strings.ToLower(content)
	for _, forbidden := range []string{
		"initialdelay", "initial delay", "initial_delay", "first-frame delay", "first frame delay",
		"keeps the named full baseline", "base=_", "hint=snap", "hint=wait_for", "visual=", " change=matched_base",
		"observation_id", "absent_query", "query_mode", "inspect(node=", "inspect(query=", "`matched`",
		"press_enter",
		"allow_ancestor_fallback",
		"actionable_until",
		"result v3",
		"default_center",
		"carrier_node",
		"center_span",
		"tier 1",
		"tier 5",
		"deepest hit",
		"observation.screen.display_id",
		"imagecontent",
		"android node identity",
		"exact read",
	} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("SKILL.md contains retired or internal term %q", forbidden)
		}
	}
}

// Keep the recovery table useful on its own. A reminder deep in an example
// cannot compensate for removing the next step from the first screen.
func skillOmissions(content string) []string {
	sections := strings.Split(content, "\n## ")
	want := [][]string{
		{
			"Before every call ask", "What would prove the task is done?",
			"What did the user authorize?", "Which windows must stay open for the user?",
			"Read the latest result first", "`error.message` and `note` lines",
		},
		{
			"Quick Recovery Table", "| Evidence | Next Step | Never Assume |",
			"`snap` reports `target_changed` / `stale_screen` | Refresh with `observe`, then re-locate the object.",
			"Ready `O` proves position", "plain crop proves identity",
			"`foreground_changed` | Read any new `O` first", "Old labels can be replayed across windows",
			"`not_executed` | Check claim, new `O`, and `recovery`", "Every refusal preserves input rights",
			"`executed` + missing tree, still, or burst | Recover only missing evidence",
			"Repeating an executed action to get a picture is safe",
			"`partial` or `uncertain` | Check `status(P)` and current page",
			"complete only a proven missing, authorized step",
			"Field readback or ENTER newline warning | Verify full visible text and submission state on latest `O`",
			"never strip a prefix, blindly rewrite, or repeat ENTER after a newline",
			"Timeout, no match, or unchanged tree | Read the final frame",
			"`wait.condition`", "wait for a better signal if still loading",
			"Revocation, cancellation, or `end_refused_borrowed` | Stop device input on revocation",
			"hand off listed borrowed `task_ids` before retrying `end`",
			"Cancellation undid a dispatched command", "`retry_parameter` grants permission",
		},
		{
			"High-Risk Tradeoffs",
			"### 1. Card vs Corner Child (`inspect` / `act`)",
			"match n2 hit n9", "truncated=true", "no_safe_point",
			"`no_safe_trajectory`", "blocking_refs", "never force coordinates through a blocker",
			"### 2. Final Still vs Fleeting Burst (`snap` / `watch` / `act`)",
			"skip images", "image=true", "Only attach `watch` to `act` for motion starting right at action confirmation",
			"After `pinch`, check visual landmarks",
			"### 3. Waiting for Real Completion (`wait_for` / `act`)",
			"Wait for a unique destination control", "wait for the later signal and verify both on that same `O`",
			"### 4. Draft vs Search vs Consequential Submit (`act`)",
			"Omit `submit` for drafts and multi-field forms",
			"pass `submit=\"n...\"` (visible button ref) or `submit=\"enter_key\"` (single-line Enter-submit fields only; multiline editors usually insert a newline)",
			"never submit again after automatic success",
			"require independent evidence of the final content, destination, and receipt",
			"### 5. User Handoff, Notifications, and Session Closure (`start` / `app` / `notify` / `keepalive` / `end`)",
			"Check `status({})` before `start({})`",
			"If the user is active in chat, ask there even after `app(handoff)`",
			"send one concise `notify` only when they might miss a needed phone action",
			"confirm `app(handoff)` before telling the user a window is ready",
			"virtual observations cannot see the primary screen",
			"hand off any `owned` draft window plus every `borrowed` task",
			"handed off and later reclaimed",
			"before `end`",
		},
	}
	if len(sections) != len(want) {
		return []string{"expected the opening, Quick Recovery Table and High-Risk Tradeoffs"}
	}
	var missing []string
	for i, fragments := range want {
		for _, fragment := range fragments {
			if !strings.Contains(sections[i], fragment) {
				missing = append(missing, fmt.Sprintf("section %d missing %q", i, fragment))
			}
		}
	}
	return missing
}

func TestMobileUseSkillCounterexamples(t *testing.T) {
	content := readMobileUseSkill(t)
	if missing := skillOmissions(content); len(missing) != 0 {
		t.Fatalf("cannot mutate incomplete skill: %v", missing)
	}
	for _, tc := range []struct{ before, after string }{
		{"`snap` reports `target_changed` / `stale_screen` | Refresh with `observe`, then re-locate the object.",
			"`snap` reports `target_changed` / `stale_screen` | Use the old ref."},
		{"never strip a prefix, blindly rewrite, or repeat ENTER after a newline", "strip any prefix, blindly rewrite, or repeat ENTER after a newline"},
		{"Omit `submit` for drafts and multi-field forms", "Auto-submit drafts and multi-field forms"},
		{"never submit again after automatic success", "submit again after automatic success"},
	} {
		changed := strings.Replace(content, tc.before, tc.after, 1)
		if changed == content {
			t.Errorf("local skill lacks replacement target %q", tc.before)
			continue
		}
		if len(skillOmissions(changed)) == 0 {
			t.Errorf("local skill guard missed replacement of %q", tc.before)
		}
	}
}

// Inline calls name the tool directly. Fenced requests are attributed by their
// operation member or by unique admission across the fixed catalog. Route both
// formats through the actual MCP entry and the protocol decoder.
func checkSkillExamples(t *testing.T, content string) {
	t.Helper()
	inline := regexp.MustCompile(`\x60([a-z_]+)\((\{[^\x60\n]*\})\)\x60`).FindAllStringSubmatch(content, -1)
	fenced := regexp.MustCompile(`(?s)\x60{3}json\n(.*?)\n\x60{3}`).FindAllStringSubmatch(content, -1)
	if len(inline) != strings.Count(content, "({") || len(fenced) != strings.Count(content, "```json") {
		t.Fatal("unattributed Skill example")
	}
	decoders := map[string]func([]byte) error{
		"start": func(body []byte) error {
			if _, apiErr := protocol.DecodeStart(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"status": func(body []byte) error {
			if _, apiErr := protocol.DecodeStatus(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"observe": func(body []byte) error {
			if _, apiErr := protocol.DecodeObserve(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"snap": func(body []byte) error {
			if _, apiErr := protocol.DecodeSnap(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"wait_for": func(body []byte) error {
			if _, apiErr := protocol.DecodeWaitFor(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"act": func(body []byte) error {
			if _, apiErr := protocol.DecodeAct(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"inspect": func(body []byte) error {
			if _, apiErr := protocol.DecodeInspect(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"keepalive": func(body []byte) error {
			if _, apiErr := protocol.DecodeKeepalive(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"end": func(body []byte) error {
			if _, apiErr := protocol.DecodeEnd(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"app": func(body []byte) error {
			if _, apiErr := protocol.DecodeApp(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"notify": func(body []byte) error {
			if _, apiErr := protocol.DecodeNotify(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"shell": func(body []byte) error {
			if _, apiErr := protocol.DecodeShell(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"diagnose": func(body []byte) error {
			if _, apiErr := protocol.DecodeDiagnose(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
		"watch": func(body []byte) error {
			if _, apiErr := protocol.DecodeWatch(body); apiErr != nil {
				return apiErr
			}
			return nil
		},
	}
	counts := map[string]int{}
	var find, open, actWait bool
	check := func(tool string, body []byte) {
		t.Helper()
		if _, apiErr := prepareCall(nil, testDefinitionByName(t, tool), body); apiErr != nil {
			t.Errorf("invalid %s example: %s", tool, apiErr.Code)
			return
		}
		decoder, ok := decoders[tool]
		if !ok {
			t.Fatalf("no protocol decoder for %s", tool)
		}
		if err := decoder(body); err != nil {
			t.Errorf("invalid %s example: %v", tool, err)
			return
		}
		counts[tool]++
		switch tool {
		case "act":
			act, _ := protocol.DecodeAct(body)
			actWait = actWait || (act.WaitFor != nil && act.Image)
		case "app":
			app, _ := protocol.DecodeApp(body)
			find = find || (app.Kind == "find" && len(app.QueryTerms) > 1)
			open = open || app.Kind == "open"
		}
	}
	for _, example := range inline {
		check(example[1], []byte(example[2]))
	}
	for _, example := range fenced {
		body := []byte(example[1])
		var object map[string]any
		if err := json.Unmarshal(body, &object); err != nil {
			t.Errorf("invalid fenced example JSON: %v", err)
			continue
		}
		tool := ""
		if _, err := protocol.DecodeAct(body); err == nil {
			tool = "act"
		} else {
			var matches []string
			for _, definition := range toolCatalog {
				if _, apiErr := prepareCall(nil, definition, body); apiErr == nil {
					matches = append(matches, definition.name)
				}
			}
			if len(matches) != 1 {
				t.Fatalf("fenced example matches %d tools: %v", len(matches), matches)
			}
			tool = matches[0]
		}
		check(tool, body)
	}
	if !find || !open || !actWait {
		t.Errorf("missing Skill examples: find=%t open=%t act wait_for with image=%t counts=%v", find, open, actWait, counts)
	}
}
