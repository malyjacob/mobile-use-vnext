package eventlog

import (
	"bytes"
	"strings"
	"testing"
)

func TestOverlapWarningWhitelist(t *testing.T) {
	var out bytes.Buffer
	l := New(&out, "test")
	l.Event(Info, "act.tap_plan", Int("relax_level", 3), Int("warning_count", 1), Str("refs", "n9"), Str("text", "private marker"), Int("x", 120))
	l.Close()
	got := out.String()
	if !strings.Contains(got, "relax_level=3") || !strings.Contains(got, "warning_count=1") {
		t.Fatal("bounded planning fields lost")
	}
	for _, secret := range []string{"n9", "private marker", "x=120"} {
		if strings.Contains(got, secret) {
			t.Fatal("non-whitelisted payload logged")
		}
	}
}
