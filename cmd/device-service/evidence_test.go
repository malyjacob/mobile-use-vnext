package main

import "testing"

func TestEvidenceConfigurationMigrationShape(t *testing.T) {
	values, path := validConfigValues(t)
	cfg, err := writeAndLoad(t, path, values)
	if err != nil || cfg.Maintenance.EvidenceEnabled {
		t.Fatal("old configuration must default off")
	}
	for _, enabled := range []bool{true, false} {
		values["maintenance"] = map[string]any{"evidence_enabled": enabled}
		next, err := writeAndLoad(t, path, values)
		if err != nil || next.Maintenance.EvidenceEnabled != enabled {
			t.Fatal("maintenance configuration rejected")
		}
		if next.Tokens != cfg.Tokens || next.Shizuku != cfg.Shizuku || next.StateDir != cfg.StateDir {
			t.Fatal("maintenance flag changed private ownership")
		}
	}
	values["maintenance"] = map[string]any{"evidence_enabled": "true"}
	if _, err := writeAndLoad(t, path, values); err == nil {
		t.Fatal("string maintenance flag accepted")
	}
}
