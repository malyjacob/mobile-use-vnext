package android

import (
	"strings"
	"testing"
)

// TestRunnerScriptIsCanonicalLF pins the device script bytes. The file is
// embedded from the working tree, and a Windows checkout materializes it with
// CRLF; Android /system/bin/sh then fails at the first command substitution.
// The service must normalize before hashing or installing the runner.
func TestRunnerScriptIsCanonicalLF(t *testing.T) {
	if strings.Contains(runnerScript, "\r") {
		t.Fatal("embedded shell runner contains carriage returns; Android sh will reject it")
	}
	if !strings.HasPrefix(runnerScript, "#!/system/bin/sh\n") {
		t.Fatalf("embedded shell runner header is not canonical LF: %q",
			strings.SplitN(runnerScript, "\n", 2)[0])
	}
	if got := normalizeRunnerScript("a\r\nb\rc\n"); got != "a\nbc\n" {
		t.Fatalf("normalizeRunnerScript = %q", got)
	}
}
