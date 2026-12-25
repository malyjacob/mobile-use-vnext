package mcp

import (
	"crypto/sha256"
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
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(content))); got != "8cee35bedc79f62b7d016bc0839a6b6bc8e9915f00560494752b625128b46092" {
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
			"What would prove", "What did the user authorize?", "What must stay available?",
			"`target_changed` or `stale_screen` | Refresh with `observe`", "Even a ready O",
			"`foreground_changed` | Read any new O", "`not_executed`", "`recovery`",
			"Recover just the missing evidence", "Stop if a repeat could duplicate it",
			"Never strip a prefix", "Read the final frame", "Stop on revocation", "after cancellation",
		},
		{
			"fg=none", "target.app", "array means OR", "truncated", "open_refused_primary_foreground",
			"target.task_id", "borrowed", "ready O", "A P never grants input", "bounded FIFO",
		},
		{
			"separate child", "Omit both `ref` and `target`", "match n2 hit n9", "five separate blocks",
			"Ava returns", "independently", "`updates`", "`rest - n12`", "observe(full=true)",
			"`tap_confidence`", "`native`", "`declared`", "`inferred`",
			"no_safe_point", "no_safe_trajectory", "blocking_refs", "ambiguous_point",
			"Warning refs belong to the request O", "missing effect means movement is unknown",
		},
		{
			"`target_changed` or `stale_screen`, get a fresh observation", "cannot confirm identity",
			"strict=false", "image.crop", "crop=[", "pixel center", "round down", "Do not rotate",
			"Skip `watch`", "image=true", "Use standalone `watch`", "dropped frames", "missed flash",
			"tree_change", "matched_base", "visual_change=major", "Never repeat a gesture based only",
		},
		{
			"plain `act`", "Standalone `wait_for`", "without tapping Search again", "wait.trigger",
			"first match", "defaults to 5 seconds", "delays five seconds", "sparse or stable tree",
			"real reply", "sort order", "issue number", "^Colou?r$", "distinct from false",
			"until=\"absent\"", "until=\"unique\"", "exactly one target before", "same returned O",
			"switch could still be a replacement", "loading ever started", "three consecutive",
			"trigger=elapsed", "trigger=timeout", "condition=met", "`wait.condition`", "`matches`", "`unknown`", "empty delta",
		},
		{
			"auto_submit=false", "`submit_ref` requires explicit `auto_submit=true`", "never falls back to ENTER",
			"Never submit again after a successful automatic submission", "Keep drafts unsent",
			"text_input.write", "text_input.submit", "text_focus_conflict", "text_readback_mismatch",
			"text_readback_unavailable", "focus_unconfirmed", "`outcome=uncertain`", "outcome=partial",
			"suspected_decorated_prefix", "length_changed", "strict=true", "entire visible query and destination",
		},
		{
			"unknown P cannot rule out dispatch", "phase=queued", "`schedule`", "`coverage`", "`truncated`",
			"`shell` only for authorized non-UI", "UI input in `act`",
		},
		{
			"keepalive", "can shorten", "restore_foreground=true", "Verify the move", "following chat",
			"proactively send one", "`queued` means saved and queued only", "Do not resend or poll `status`",
			"cannot show progress on the primary display", "only if more automation is needed", "refresh with `observe`",
		},
		{
			"`owned` virtual draft", "any risk to unsaved work", "end_refused_borrowed", "session stays active",
			"grants no permission", "allow_borrowed=true", "**all** remaining borrowed tasks",
			"Check the end P only if cleanup matters", "cannot confirm old cleanup",
		},
	}
	if len(sections) != len(want) {
		return []string{"expected the opening and eight sections"}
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
		{"Refresh with `observe`.", "Use the old ref."},
		{"`queued` means saved and queued only", "`queued` means delivered"},
		{"`submit_ref` requires explicit `auto_submit=true`", "`submit_ref` is always allowed"},
	} {
		changed := strings.Replace(content, tc.before, tc.after, 1)
		if len(skillOmissions(changed)) == 0 {
			t.Errorf("local skill guard missed replacement of %q", tc.before)
		}
	}
}

// Inline calls name the tool directly. Each fenced request follows a sentence
// ending in its tool name. Route both formats through the actual MCP entry.
func checkSkillExamples(t *testing.T, content string) {
	t.Helper()
	inline := regexp.MustCompile(`\x60([a-z_]+)\((\{[^\x60\n]*\})\)\x60`).FindAllStringSubmatch(content, -1)
	fenced := regexp.MustCompile(`(?s)\x60([a-z_]+)\x60\.\n\n\x60{3}json\n(.*?)\n\x60{3}`).FindAllStringSubmatch(content, -1)
	if len(inline) != strings.Count(content, "({") || len(fenced) != strings.Count(content, "```json") {
		t.Fatal("unattributed Skill example")
	}
	counts := map[string]int{}
	var burst, search, find, open bool
	var node, strictNode, rect, band bool
	for _, example := range append(inline, fenced...) {
		tool, body := example[1], []byte(example[2])
		_, apiErr := prepareCall(nil, testDefinitionByName(t, tool), body)
		if apiErr != nil {
			t.Errorf("invalid %s example: %s", tool, apiErr.Code)
			continue
		}
		counts[tool]++
		switch tool {
		case "act":
			act, _ := protocol.DecodeAct(body)
			burst = burst || act.Watch != nil
			w := act.WaitFor
			search = search || (w != nil && w.Target != nil && w.Until == "unique" && w.TimeoutSeconds == nil && act.Image)
		case "app":
			app, _ := protocol.DecodeApp(body)
			find = find || (app.Kind == "find" && len(app.QueryTerms) > 1)
			open = open || app.Kind == "open"
		case "snap":
			snap, _ := protocol.DecodeSnap(body)
			node = node || (snap.Node != nil && snap.Strict == nil)
			strictNode = strictNode || (snap.Strict != nil && *snap.Strict)
			if region := snap.Region; region != nil {
				rect = rect || (region.Rect != nil && region.Rect.InScreen(1080, 2400))
				band = band || (region.Preset != "" && snap.Reference[0] == 'P')
			}
		}
	}
	if !node || !strictNode || !rect || !band {
		t.Errorf("missing Skill snap examples: node=%t strict=%t rectangle=%t P band=%t", node, strictNode, rect, band)
	}
	if !burst || !search || !find || !open || counts["inspect"] < 2 || counts["wait_for"] < 4 {
		t.Errorf("missing Skill examples: watch=%t wait_for with image=%t find=%t open=%t counts=%v", burst, search, find, open, counts)
	}
}
