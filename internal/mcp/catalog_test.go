package mcp

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestCatalogFingerprint(t *testing.T) {
	if count := ToolCount(); count != 14 {
		t.Fatalf("ToolCount() = %d, want 14", count)
	}
	fingerprint := CatalogFingerprint()
	if len(fingerprint) != 64 {
		t.Fatalf("fingerprint length = %d, want 64", len(fingerprint))
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		t.Fatalf("fingerprint is not hex: %v", err)
	}
	if again := CatalogFingerprint(); again != fingerprint {
		t.Fatalf("fingerprint is not deterministic: %s != %s", again, fingerprint)
	}
}

// TestCatalogSnapshotCarriesResultV4Discovery pins the published discovery
// surface to the caller-oriented English guide and proves retired terms stay absent.
func TestCatalogSnapshotCarriesResultV4Discovery(t *testing.T) {
	snapshot := CatalogSnapshot()
	if len(snapshot) != ToolCount() || len(snapshot) != 14 {
		t.Fatalf("catalog snapshot covers %d tools, want %d", len(snapshot), ToolCount())
	}

	instructions := ServerInstructions()
	for _, required := range []string{
		"start({})",
		"n<ref>",
		"!tap", "!text", "!swipe",
		"tree v8", "updates", "`[]` clears", "`rest` keeps unlisted original children",
		"refs", "matched_base", "visual_change", "never justify repeating an action",
		"FIFO (6 items, 45s)", "capture once admitted",
		"error.message", "`note` lines",
		"omit `submit`", "submit=\"n...\"", "submit=\"enter_key\"", "multiline editors usually insert a newline", "never submit again after automatic success",
		"recovery <action> [tool(args)] [message]",
		"app(handoff, restore_foreground=true)",
		"Stop input after STOP, revocation, or expiry",
		"return all `borrowed` tasks", "`owned` virtual window",
	} {
		if !strings.Contains(instructions, required) {
			t.Errorf("server instructions lack %q", required)
		}
	}
	for _, retired := range []string{
		"base=_", "~ updates fields", "keeps the baseline grade",
		"hint=snap", "hint=wait_for", "visual=", " change=matched_base",
		"recovery entry=",
		"result v3",
		"result v4 <ok|err>",
		"floor(l+", "floor(t+",
		"inspection.origin",
		"observation.screen.display_id",
		"observation.actionable_until",
		"连续 `observation.*` 字段",
	} {
		if strings.Contains(instructions, retired) {
			t.Errorf("server instructions retain retired wording %q", retired)
		}
	}

	for _, tool := range snapshot {
		if tool.Description == "" {
			t.Errorf("%s: empty catalog description", tool.Name)
		}
		if len(tool.Schema) == 0 {
			t.Errorf("%s: empty catalog schema", tool.Name)
		}
		for _, retired := range []string{"result v3", "observation.screen.display_id", "actionable_until"} {
			if strings.Contains(tool.Description, retired) {
				t.Errorf("%s: description retains retired wording %q", tool.Name, retired)
			}
		}
	}
}
