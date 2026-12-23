package eventlog

import (
	"bytes"
	"strings"
	"testing"
)

func TestOverlapWarningWhitelist(t *testing.T) {
	var out bytes.Buffer
	l := New(&out, "test")
	l.Event(Info, "act.tap_plan",
		Int("relax_level", 3),
		Int("warning_count", 1),
		Str("refs", "n9"),
		Str("text", "private marker"),
		Int("x", 120),
	)
	l.Close()

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	ev := events[0]
	if ev["relax_level"] != float64(3) || ev["warning_count"] != float64(1) {
		t.Fatalf("bounded planning fields lost: %#v", ev)
	}
	got := out.String()
	for _, secret := range []string{"n9", "private marker", `"x":`} {
		if strings.Contains(got, secret) {
			t.Fatalf("non-whitelisted payload %q logged: %s", secret, got)
		}
	}
	if l.RejectedKeys() != 3 {
		t.Fatalf("RejectedKeys() = %d, want 3", l.RejectedKeys())
	}
}
