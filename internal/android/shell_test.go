package android

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

const (
	shellFakeCfgEnv = "MOBILE_USE_SHELL_FAKE_CFG"
	shellFakeBootID = "11111111-2222-4333-8444-555555555555"
	shellFakeOtherB = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
)

func init() {
	if cfgPath := os.Getenv(shellFakeCfgEnv); cfgPath != "" {
		os.Exit(runShellFakeADB(cfgPath))
	}
}

type fakeShellADBConfig struct {
	LogFile            string   `json:"log_file"`
	BootID             string   `json:"boot_id"`
	BootIDAfterTerm    string   `json:"boot_id_after_term,omitempty"`
	StatMode           string   `json:"stat_mode"`
	StatModeAfterTerm  string   `json:"stat_mode_after_term,omitempty"`
	StatModeAfterKill  string   `json:"stat_mode_after_kill,omitempty"`
	StatLine           string   `json:"stat_line"`
	ChildStatLines     []string `json:"child_stat_lines,omitempty"`
	ProcUnreadableSame bool     `json:"proc_unreadable_same,omitempty"`
	HasStart           bool     `json:"has_start"`
	StartLine          string   `json:"start_line"`
	HasDone            bool     `json:"has_done"`
	DoneLine           string   `json:"done_line"`
	TermExit           int      `json:"term_exit"`
	KillExit           int      `json:"kill_exit"`
}

func runShellFakeADB(cfgPath string) int {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return 2
	}
	var cfg fakeShellADBConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return 2
	}
	args := os.Args[1:]
	if len(args) < 4 || args[0] != "-s" || args[2] != "shell" {
		return 2
	}
	cmd := strings.Join(args[3:], " ")

	logData := ""
	if cfg.LogFile != "" {
		b, _ := os.ReadFile(cfg.LogFile)
		logData = string(b)
	}
	appendLog := func(entry string) {
		if cfg.LogFile == "" {
			return
		}
		f, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err == nil {
			_, _ = f.WriteString(entry + "\n")
			_ = f.Close()
		}
	}

	termSent := strings.Contains(logData, "kill_term\n")
	killSent := strings.Contains(logData, "kill_kill\n")

	bootID := cfg.BootID
	if termSent && cfg.BootIDAfterTerm != "" {
		bootID = cfg.BootIDAfterTerm
	}
	statMode := cfg.StatMode
	if termSent && cfg.StatModeAfterTerm != "" {
		statMode = cfg.StatModeAfterTerm
	}
	if killSent && cfg.StatModeAfterKill != "" {
		statMode = cfg.StatModeAfterKill
	}

	switch {
	case strings.Contains(cmd, "kill -TERM"):
		appendLog("kill_term")
		return cfg.TermExit
	case strings.Contains(cmd, "kill -KILL"):
		appendLog("kill_kill")
		return cfg.KillExit
	case strings.Contains(cmd, "/reason") && strings.Contains(cmd, "/stop"):
		appendLog("write_stop")
		return 0
	case strings.Contains(cmd, "probe_v2:") || strings.Contains(cmd, "inspect_v2:"):
		appendLog("probe")
		switch statMode {
		case "transport_err":
			_, _ = os.Stderr.WriteString("adb: device offline\n")
			return 1
		case "nonzero_exit":
			_, _ = os.Stderr.WriteString("shell read failed\n")
			return 2
		}
		var out strings.Builder
		if strings.Contains(cmd, "inspect_v2:") {
			out.WriteString("version:1\n")
			if cfg.HasStart {
				out.WriteString("start:" + cfg.StartLine + "\n")
			} else {
				out.WriteString("start:\n")
			}
			if cfg.HasDone {
				out.WriteString("done:" + cfg.DoneLine + "\n")
			} else {
				out.WriteString("done:\n")
			}
			if cfg.HasStart {
				out.WriteString("pid:123\n")
			} else {
				out.WriteString("pid:\n")
			}
		}
		out.WriteString("boot:" + bootID + "\n")
		switch statMode {
		case "ok":
			if cfg.StatLine != "" {
				out.WriteString("leader:ok " + cfg.StatLine + "\n")
			} else {
				out.WriteString("leader:enoent\n")
			}
		case "eacces":
			out.WriteString("leader:eacces\n")
		case "enoent":
			out.WriteString("leader:enoent\n")
		}
		for _, child := range cfg.ChildStatLines {
			out.WriteString("pgid_stat:" + child + "\n")
		}
		if cfg.ProcUnreadableSame {
			out.WriteString("pgid_err:1\n")
		}
		_, _ = os.Stdout.WriteString(out.String())
		return 0
	case strings.Contains(cmd, "awk ") && strings.Contains(cmd, "$22"):
		appendLog("legacy_identity")
		switch statMode {
		case "transport_err":
			_, _ = os.Stderr.WriteString("adb: device offline\n")
			return 1
		case "nonzero_exit":
			_, _ = os.Stderr.WriteString("shell read failed\n")
			return 2
		case "eacces", "enoent":
			_, _ = os.Stdout.WriteString("gone\n")
			return 0
		case "ok":
			fields := strings.Fields(cfg.StatLine)
			if len(fields) >= 22 {
				_, _ = os.Stdout.WriteString(fields[21] + "\n")
			}
			return 0
		}
		_, _ = os.Stdout.WriteString("gone\n")
		return 0
	case strings.Contains(cmd, "version:"):
		appendLog("legacy_inspect")
		var out strings.Builder
		out.WriteString("version:1\n")
		if cfg.HasStart {
			out.WriteString("start:" + cfg.StartLine + "\n")
		} else {
			out.WriteString("start:\n")
		}
		if cfg.HasDone {
			out.WriteString("done:" + cfg.DoneLine + "\n")
		} else {
			out.WriteString("done:\n")
		}
		if cfg.HasStart {
			out.WriteString("pid:123\n")
		} else {
			out.WriteString("pid:\n")
		}
		if cfg.HasStart && (statMode == "ok" || statMode == "eacces") {
			out.WriteString("alive:1\n")
		} else {
			out.WriteString("alive:0\n")
		}
		_, _ = os.Stdout.WriteString(out.String())
		return 0
	}
	return 0
}

func newShellFakeDevice(t *testing.T, cfg fakeShellADBConfig) (*Device, string) {
	t.Helper()
	dir := t.TempDir()
	if cfg.LogFile == "" {
		cfg.LogFile = filepath.Join(dir, "calls.log")
	}
	cfgPath := filepath.Join(dir, "cfg.json")
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal cfg: %v", err)
	}
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		t.Fatalf("write cfg: %v", err)
	}
	d, err := New(Config{
		AdbPath: fakeADB(t, "shell"),
		Serial:  "127.0.0.1:5555",
		Timeout: 5 * time.Second,
	}, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	d.testEnv = []string{shellFakeCfgEnv + "=" + cfgPath}
	return d, cfg.LogFile
}

func statLineWithPGID(pid int, comm string, state string, pgid int, ticks uint64) string {
	return strconv.Itoa(pid) + " (" + comm + ") " + state + " 1 " + strconv.Itoa(pgid) + " " +
		strconv.Itoa(pgid) + " 0 -1 4194624 1234 0 0 0 10 20 0 0 20 0 8 0 " +
		strconv.FormatUint(ticks, 10) + " 12345678 4096"
}

const testRunID = "0f0e0d0c-0b0a-4908-8706-050403020100"

func TestShellRunDirValidation(t *testing.T) {
	if _, err := shellRunDir(testRunID); err != nil {
		t.Fatalf("valid id rejected: %v", err)
	}
	for _, bad := range []string{
		"", "../x", "R" + strings.Repeat("a", 32),
		"0F0E0D0C-0B0A-4908-8706-050403020100",
		"0f0e0d0c-0b0a-4908-8706-05040302010g",
	} {
		if _, err := shellRunDir(bad); err == nil {
			t.Fatalf("invalid id accepted: %q", bad)
		}
	}
}

func TestParseShellStart(t *testing.T) {
	start, ok := parseShellStart("start_v1\t123\t123\t456\tboot")
	if !ok || !start.HasIdentity || start.PID != 123 || start.PGID != 123 ||
		start.StartTicks != 456 || start.BootID != "boot" {
		t.Fatalf("start=%+v ok=%v", start, ok)
	}
	// A command can exit before /proc/<pid>/stat is read; the empty tick is
	// valid because the PID still identifies the recorded process.
	fast, ok := parseShellStart("start_v1\t123\t123\t\tboot")
	if !ok || !fast.HasIdentity || fast.PID != 123 || fast.StartTicks != 0 {
		t.Fatalf("fast start=%+v ok=%v", fast, ok)
	}
	for _, bad := range []string{
		"", "start_v1\t0\t0\t0\tboot", "start_v1\tx\t1\t1\tboot",
		"start_v1\t1\t1\tx\tboot", "start_v2\t1\t1\t1\tboot",
	} {
		if _, ok := parseShellStart(bad); ok {
			t.Fatalf("malformed start accepted: %q", bad)
		}
	}
}

func TestParseShellDoneTriState(t *testing.T) {
	done, ok := parseShellDone("done_v1\texited\t7\t69632\t1")
	if !ok || done.Reason != "exited" || done.ExitCode == nil || *done.ExitCode != 7 ||
		!done.HasBytes || done.Bytes != 69632 || done.Truncated == nil || !*done.Truncated {
		t.Fatalf("done=%+v ok=%v", done, ok)
	}
	done, ok = parseShellDone("done_v1\ttimeout\t-\t-\t-")
	if !ok || done.ExitCode != nil || done.HasBytes || done.Truncated != nil {
		t.Fatalf("unknown fields must stay nil: %+v", done)
	}
	done, ok = parseShellDone("done_v1\texited\t0\t0\t0")
	if !ok || done.ExitCode == nil || *done.ExitCode != 0 || done.Truncated == nil || *done.Truncated {
		t.Fatalf("zero/empty must be explicit: %+v", done)
	}
}

func TestParseShellSnapshot(t *testing.T) {
	snapshot, err := parseShellSnapshot("version:1\n" +
		"start:start_v1\t123\t123\t456\tboot\n" +
		"done:done_v1\texited\t0\t3\t0\n" +
		"pid:123\nalive:1\n")
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.HasStart || !snapshot.HasDone || !snapshot.Alive ||
		snapshot.Done.ExitCode == nil || *snapshot.Done.ExitCode != 0 {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	if _, err := parseShellSnapshot("version:2\n"); err == nil {
		t.Fatal("unsupported runner version accepted")
	}
}

func TestPrepareAndStartManagedShell(t *testing.T) {
	d := newStubDevice(t, "shell")
	ctx := context.Background()
	command := []byte("id\n")
	if err := d.PrepareManagedShell(ctx, testRunID, command); err != nil {
		t.Fatalf("PrepareManagedShell: %v", err)
	}
	start, err := d.StartManagedShell(ctx, testRunID, false, 30)
	if err != nil {
		t.Fatalf("StartManagedShell: %v", err)
	}
	if !start.HasIdentity || start.PID != 123 || start.StartTicks != 456 {
		t.Fatalf("start=%+v", start)
	}
	snapshot, err := d.InspectManagedShell(ctx, testRunID)
	if err != nil {
		t.Fatalf("InspectManagedShell: %v", err)
	}
	if !snapshot.HasStart || !snapshot.Alive {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	output, err := d.ReadManagedShellOutput(ctx, testRunID)
	if err != nil {
		t.Fatalf("ReadManagedShellOutput: %v", err)
	}
	if string(output) != "hi\n" {
		t.Fatalf("output=%q", output)
	}
}

func TestRootAvailable(t *testing.T) {
	d := newStubDevice(t, "shell")
	available, err := d.RootAvailable(context.Background())
	if err != nil {
		t.Fatalf("RootAvailable: %v", err)
	}
	if !available {
		t.Fatal("root should be reported available")
	}
}

func TestShellSnapshotIdentityFields(t *testing.T) {
	var snapshot device.ShellSnapshot
	if snapshot.HasStart {
		t.Fatal("zero snapshot must not claim a start")
	}
}

func TestShellIdentityAliveTriState(t *testing.T) {
	baseStart := device.ShellStart{
		HasIdentity: true,
		PID:         123,
		PGID:        123,
		StartTicks:  456,
		BootID:      shellFakeBootID,
	}
	cases := []struct {
		name  string
		cfg   fakeShellADBConfig
		start device.ShellStart
		want  device.ShellLiveness
	}{
		{
			name: "transport error returns unknown",
			cfg: fakeShellADBConfig{
				BootID:   shellFakeBootID,
				StatMode: "transport_err",
			},
			start: baseStart,
			want:  device.ShellLivenessUnknown,
		},
		{
			name: "nonzero exit returns unknown",
			cfg: fakeShellADBConfig{
				BootID:   shellFakeBootID,
				StatMode: "nonzero_exit",
			},
			start: baseStart,
			want:  device.ShellLivenessUnknown,
		},
		{
			name: "EACCES on proc stat returns unknown",
			cfg: fakeShellADBConfig{
				BootID:   shellFakeBootID,
				StatMode: "eacces",
			},
			start: baseStart,
			want:  device.ShellLivenessUnknown,
		},
		{
			name: "space in comm is alive",
			cfg: fakeShellADBConfig{
				BootID:   shellFakeBootID,
				StatMode: "ok",
				StatLine: statLineWithPGID(123, "my worker", "S", 123, 456),
			},
			start: baseStart,
			want:  device.ShellLivenessAlive,
		},
		{
			name: "dead leader with live child sharing PGID is alive",
			cfg: fakeShellADBConfig{
				BootID:         shellFakeBootID,
				StatMode:       "enoent",
				ChildStatLines: []string{statLineWithPGID(124, "child worker", "S", 123, 500)},
			},
			start: baseStart,
			want:  device.ShellLivenessAlive,
		},
		{
			name: "boot_id mismatch returns gone",
			cfg: fakeShellADBConfig{
				BootID:   shellFakeOtherB,
				StatMode: "ok",
				StatLine: statLineWithPGID(123, "sh", "S", 123, 456),
			},
			start: baseStart,
			want:  device.ShellLivenessGone,
		},
		{
			name: "zero StartTicks with live leader is unknown not wildcard alive",
			cfg: fakeShellADBConfig{
				BootID:   shellFakeBootID,
				StatMode: "ok",
				StatLine: statLineWithPGID(123, "sh", "S", 123, 999),
			},
			start: device.ShellStart{
				HasIdentity: true,
				PID:         123,
				PGID:        123,
				StartTicks:  0,
				BootID:      shellFakeBootID,
			},
			want: device.ShellLivenessUnknown,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := newShellFakeDevice(t, tc.cfg)
			got := any(shellIdentityAlive(t.Context(), d, tc.start))
			if got != tc.want {
				t.Fatalf("shellIdentityAlive() = %v (%T), want %q", got, got, tc.want)
			}
		})
	}
}

func TestTerminateManagedShellKillSignalAndReverify(t *testing.T) {
	startLine := "start_v1\t123\t123\t456\t" + shellFakeBootID
	liveStat := statLineWithPGID(123, "sh", "S", 123, 456)

	t.Run("reports KILL signal when KILL was needed", func(t *testing.T) {
		d, logFile := newShellFakeDevice(t, fakeShellADBConfig{
			BootID:            shellFakeBootID,
			StatMode:          "ok",
			StatModeAfterKill: "enoent",
			StatLine:          liveStat,
			HasStart:          true,
			StartLine:         startLine,
		})
		term, err := d.TerminateManagedShell(t.Context(), testRunID, false, "cancelled")
		if err != nil {
			t.Fatalf("TerminateManagedShell: %v", err)
		}
		if !term.Confirmed || !term.IdentityMatch || term.Unknown || term.Signal != "KILL" {
			t.Fatalf("term=%+v, want Confirmed=true IdentityMatch=true Unknown=false Signal=KILL", term)
		}
		logBytes, _ := os.ReadFile(logFile)
		if !strings.Contains(string(logBytes), "kill_kill\n") {
			t.Fatalf("expected kill_kill in log, got:\n%s", string(logBytes))
		}
	})

	t.Run("refuses KILL when identity becomes EACCES unknown during ShellTermWait", func(t *testing.T) {
		d, logFile := newShellFakeDevice(t, fakeShellADBConfig{
			BootID:            shellFakeBootID,
			StatMode:          "ok",
			StatModeAfterTerm: "eacces",
			StatLine:          liveStat,
			HasStart:          true,
			StartLine:         startLine,
		})
		term, err := d.TerminateManagedShell(t.Context(), testRunID, false, "cancelled")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if term.Confirmed || !term.Unknown {
			t.Fatalf("term=%+v, want Confirmed=false Unknown=true", term)
		}
		logBytes, _ := os.ReadFile(logFile)
		if strings.Contains(string(logBytes), "kill_kill\n") {
			t.Fatalf("must not send KILL when identity is unknown, log:\n%s", string(logBytes))
		}
	})

	t.Run("refuses KILL on transport error during ShellTermWait", func(t *testing.T) {
		d, logFile := newShellFakeDevice(t, fakeShellADBConfig{
			BootID:            shellFakeBootID,
			StatMode:          "ok",
			StatModeAfterTerm: "transport_err",
			StatLine:          liveStat,
			HasStart:          true,
			StartLine:         startLine,
		})
		term, err := d.TerminateManagedShell(t.Context(), testRunID, false, "cancelled")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if term.Confirmed || !term.Unknown {
			t.Fatalf("term=%+v, want Confirmed=false Unknown=true", term)
		}
		logBytes, _ := os.ReadFile(logFile)
		if strings.Contains(string(logBytes), "kill_kill\n") {
			t.Fatalf("must not send KILL on transport error, log:\n%s", string(logBytes))
		}
	})

	t.Run("refuses KILL when boot_id mismatches during ShellTermWait", func(t *testing.T) {
		d, logFile := newShellFakeDevice(t, fakeShellADBConfig{
			BootID:          shellFakeBootID,
			BootIDAfterTerm: shellFakeOtherB,
			StatMode:        "ok",
			StatLine:        liveStat,
			HasStart:        true,
			StartLine:       startLine,
		})
		term, err := d.TerminateManagedShell(t.Context(), testRunID, false, "cancelled")
		if err != nil {
			t.Fatalf("TerminateManagedShell: %v", err)
		}
		if !term.Confirmed || term.Unknown {
			t.Fatalf("term=%+v, want Confirmed=true Unknown=false on boot_id change", term)
		}
		logBytes, _ := os.ReadFile(logFile)
		if strings.Contains(string(logBytes), "kill_kill\n") {
			t.Fatalf("must not send KILL after boot_id mismatch, log:\n%s", string(logBytes))
		}
	})
}

func TestInspectManagedShellRequiresGoneGroupForDoneReceipt(t *testing.T) {
	for _, reason := range []string{"timeout", "cancelled", "exited"} {
		for _, mode := range []string{"ok", "eacces", "enoent"} {
			t.Run(reason+"/"+mode, func(t *testing.T) {
				exitCode := ""
				if reason == "exited" {
					exitCode = "7"
				}
				d, _ := newShellFakeDevice(t, fakeShellADBConfig{
					BootID:    shellFakeBootID,
					StatMode:  mode,
					StatLine:  statLineWithPGID(123, "sh", "S", 123, 456),
					HasStart:  true,
					StartLine: "start_v1\t123\t123\t456\t" + shellFakeBootID,
					HasDone:   true,
					DoneLine:  "done_v1\t" + reason + "\t" + exitCode + "\t0\t0",
				})
				snapshot, err := d.InspectManagedShell(t.Context(), testRunID)
				if err != nil {
					t.Fatal(err)
				}
				if snapshot.HasDone != (mode == "enoent") {
					t.Fatalf("HasDone=%v with group liveness %s", snapshot.HasDone, snapshot.Liveness)
				}
			})
		}
	}
}

func TestInspectManagedShellTriState(t *testing.T) {
	startLine := "start_v1\t123\t123\t456\t" + shellFakeBootID
	cases := []struct {
		name      string
		cfg       fakeShellADBConfig
		wantLive  device.ShellLiveness
		wantAlive bool
	}{
		{
			name: "alive with space in comm",
			cfg: fakeShellADBConfig{
				BootID:    shellFakeBootID,
				StatMode:  "ok",
				StatLine:  statLineWithPGID(123, "my worker", "S", 123, 456),
				HasStart:  true,
				StartLine: startLine,
			},
			wantLive:  device.ShellLivenessAlive,
			wantAlive: true,
		},
		{
			name: "alive via live child sharing PGID",
			cfg: fakeShellADBConfig{
				BootID:         shellFakeBootID,
				StatMode:       "enoent",
				ChildStatLines: []string{statLineWithPGID(124, "child proc", "S", 123, 500)},
				HasStart:       true,
				StartLine:      startLine,
			},
			wantLive:  device.ShellLivenessAlive,
			wantAlive: true,
		},
		{
			name: "gone on ENOENT",
			cfg: fakeShellADBConfig{
				BootID:    shellFakeBootID,
				StatMode:  "enoent",
				HasStart:  true,
				StartLine: startLine,
			},
			wantLive:  device.ShellLivenessGone,
			wantAlive: false,
		},
		{
			name: "gone on boot_id mismatch even when PID exists",
			cfg: fakeShellADBConfig{
				BootID:    shellFakeOtherB,
				StatMode:  "ok",
				StatLine:  statLineWithPGID(123, "sh", "S", 123, 456),
				HasStart:  true,
				StartLine: startLine,
			},
			wantLive:  device.ShellLivenessGone,
			wantAlive: false,
		},
		{
			name: "unknown on EACCES",
			cfg: fakeShellADBConfig{
				BootID:    shellFakeBootID,
				StatMode:  "eacces",
				HasStart:  true,
				StartLine: startLine,
			},
			wantLive:  device.ShellLivenessUnknown,
			wantAlive: false,
		},
		{
			name: "unknown when start is missing",
			cfg: fakeShellADBConfig{
				BootID:   shellFakeBootID,
				StatMode: "enoent",
				HasStart: false,
			},
			wantLive:  device.ShellLivenessUnknown,
			wantAlive: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := newShellFakeDevice(t, tc.cfg)
			snap, err := d.InspectManagedShell(t.Context(), testRunID)
			if err != nil {
				t.Fatalf("InspectManagedShell: %v", err)
			}
			if snap.Liveness != tc.wantLive || snap.Alive != tc.wantAlive {
				t.Fatalf("Liveness=%q Alive=%v, want Liveness=%q Alive=%v",
					snap.Liveness, snap.Alive, tc.wantLive, tc.wantAlive)
			}
		})
	}
}
