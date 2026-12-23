package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

func parseEngineEvents(t *testing.T, raw string) []map[string]any {
	t.Helper()
	events, err := eventlog.ParseLines(raw)
	if err != nil {
		t.Fatalf("parse JSONL event log: %v\nraw:\n%s", err, raw)
	}
	return events
}

func filterEngineEvents(events []map[string]any, name string) []map[string]any {
	var out []map[string]any
	for _, ev := range events {
		if ev["event"] == name {
			out = append(out, ev)
		}
	}
	return out
}

func hasEventFields(ev map[string]any, want map[string]any) bool {
	for k, w := range want {
		got, ok := ev[k]
		if !ok {
			return false
		}
		switch wv := w.(type) {
		case int:
			gf, ok := got.(float64)
			if !ok || gf != float64(wv) {
				return false
			}
		case int64:
			gf, ok := got.(float64)
			if !ok || gf != float64(wv) {
				return false
			}
		default:
			if got != w {
				return false
			}
		}
	}
	return true
}

func findEngineEvent(events []map[string]any, name string, want map[string]any) map[string]any {
	for _, ev := range events {
		if ev["event"] == name && hasEventFields(ev, want) {
			return ev
		}
	}
	return nil
}
