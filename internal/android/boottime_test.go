package android

import "testing"

func TestBootMillis(t *testing.T) {
	if got := bootMillis(12345678901); got != 12345 {
		t.Fatalf("boot time %dms, want 12345ms", got)
	}
}
