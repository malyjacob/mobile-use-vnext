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

// TestMobileUseSkillSync guards skills/mobile-use/SKILL.md against catalog
// drift, missing playbooks and retired contract terms.
func TestMobileUseSkillSync(t *testing.T) {
	skillPath := filepath.Join("..", "..", "skills", "mobile-use", "SKILL.md")
	raw, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read skill %s: %v", skillPath, err)
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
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
	for _, required := range []string{
		"fg=none", "image=true", "auto_submit=false", "auto_submit=true", "restore_foreground=true",
		"end_refused_borrowed", "target.app", "keepalive", "any risk to unsaved work",
		"Skip `watch`", "use standalone `watch`", "following chat", "proactively send one",
		"independently", "Ava returns", "`updates`", "`rest - n12`", "Card and child", "match n2 hit n9", "five separate blocks",
		"until=\"absent\"", "until=\"unique\"", "exactly one target before", "same returned O",
		"trigger=elapsed", "trigger=timeout", "`wait.condition`", "`matches`", "`unknown`", "empty delta",
		"plain `act`", "standalone `wait_for`", "without tapping Search again", "wait.trigger", "first match",
		"defaults to 5 seconds", "delays five seconds", "original switch", "loading ever started",
		"array of OR terms", "bounded FIFO", "no_safe_point", "no_safe_trajectory", "blocking_refs",
		"tree_change", "matched_base", "visual_change", "major",
		"image.crop", "crop=[", "strict", "target_changed", "stale_screen",
		"Never repeat an action based only on these signals",
		"sparse or stable tree", "text_focus_conflict", "text_readback_mismatch", "text_readback_unavailable", "focus_unconfirmed", "`outcome=uncertain`",
		"suspected_decorated_prefix", "length_changed", "Keep drafts unsent", "strict=true",
		"successful automatic submission", "`schedule`", "`tap_confidence`", "`native`", "`declared`", "`inferred`",
	} {
		requireTestContains(t, content, required)
	}
	examples := regexp.MustCompile("(?s)```json\\n(.*?)\\n```").FindAllStringSubmatch(content, -1)
	var burst, search bool
	for _, example := range examples {
		act, err := protocol.DecodeAct([]byte(example[1]))
		if err != nil {
			t.Errorf("invalid act example: %s", err.Code)
			continue
		}
		burst = burst || act.Watch != nil
		w := act.WaitFor
		search = search || (w != nil && w.Target != nil && w.Until == "unique" && w.TimeoutSeconds == nil && act.Image)
	}
	if !burst || !search {
		t.Fatalf("missing act example: watch=%t wait_for with image=%t", burst, search)
	}
	examplesByTool := regexp.MustCompile(`(inspect|wait_for)\((\{[^\n\x60]*\})\)`).FindAllStringSubmatch(content, -1)
	counts := map[string]int{}
	for _, example := range examplesByTool {
		tool := example[1]
		if _, apiErr := prepareCall(nil, testDefinitionByName(t, tool), []byte(example[2])); apiErr != nil {
			t.Errorf("invalid %s example %s", tool, example[2])
		}
		counts[tool]++
	}
	if counts["inspect"] < 2 || counts["wait_for"] < 4 {
		t.Errorf("skill examples missing: %v", counts)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(content))); got != "cbe37232d89c98d86d723af9ddadef7a3a40c3bdf2a05d6d9fe81b19aeac64e2" {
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
