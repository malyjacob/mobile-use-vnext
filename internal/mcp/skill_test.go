package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const skillMaxBytes = 16384

// TestMobileUseSkillSync guards skills/mobile-use/SKILL.md against catalog
// drift, missing playbooks, retired contract terms, and unbounded bloat.
func TestMobileUseSkillSync(t *testing.T) {
	skillPath := filepath.Join("..", "..", "skills", "mobile-use", "SKILL.md")
	raw, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read skill %s: %v", skillPath, err)
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if len(raw) > skillMaxBytes {
		t.Fatalf("skill size = %d bytes, want <= %d", len(raw), skillMaxBytes)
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
	if !strings.Contains(frontmatter, "description:") {
		t.Errorf("frontmatter missing description")
	}

	// Every registered tool in the single-source catalog must be covered.
	for _, tool := range CatalogSnapshot() {
		needle := "`" + tool.Name + "`"
		if !strings.Contains(content, needle) {
			t.Errorf("SKILL.md does not cover registered tool %s", needle)
		}
	}

	// Core behavioral postures for all 7 observed pitfalls + key boundaries.
	for _, required := range []string{
		"fg=none",
		"image=false",
		"image=true",
		"node=\"n<ref>\"",
		"full=false",
		"am start",
		"keepalive",
		"handoff",
		"restore_foreground=true",
		"notify",
		"claim",
		"Never send explicit `null`",
		"\"auto_submit\": false",
		"target.app",
		"end_refused_borrowed",
	} {
		if !strings.Contains(content, required) {
			t.Errorf("SKILL.md missing required guidance fragment %q", required)
		}
	}

	// Guard against retired contract spellings and internal implementation jargon.
	lower := strings.ToLower(content)
	for _, forbidden := range []string{
		"observation_id",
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
	} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("SKILL.md contains retired or internal term %q", forbidden)
		}
	}
}
