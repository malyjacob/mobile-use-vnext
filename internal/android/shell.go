package android

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

// The managed shell runner is a fixed script plus one UUID-named directory per
// run. The service writes the user command as stdin bytes and verifies the
// device copy by length; the command text never appears in an argv or a log.

const (
	// ShellRunnerVersion is the device runner metadata protocol.
	ShellRunnerVersion = "1"
	// ShellOutputLimit is the retained output prefix. The device file is one
	// additional 4 KiB block so truncation can be proven.
	ShellOutputLimit = 65536
	// ShellStartTimeout bounds the wait for the runner's start metadata.
	ShellStartTimeout = 3 * time.Second
	// ShellTermWait is the bounded wait after TERM before KILL.
	ShellTermWait = 2 * time.Second
	// ShellKillWait is the bounded wait after KILL.
	ShellKillWait = 3 * time.Second

	defaultShellRunnerPath = "/data/local/tmp/mobile-use-shell-runner.sh"
	defaultShellRoot       = "/data/local/tmp/mobile-use-shell"
)

// ErrShellNotStarted means the runner directory exists but the command was
// provably never started. Its identity is shared with the device contract so
// the engine can classify the outcome without importing this package.
var ErrShellNotStarted = device.ErrShellNotStarted

// ErrShellStartUnconfirmed means the dispatch was issued but no start or finish
// evidence was readable within the bounded window.
var ErrShellStartUnconfirmed = device.ErrShellStartUnconfirmed

// runnerScript is the fixed device-side script embedded at build time.
//
//go:embed shellrunner.sh
var runnerScript string

// shellRunDir validates one service-generated runner id and returns its fixed
// device directory. Names are never derived from user input.
func shellRunDir(runID string) (string, error) {
	if len(runID) != 36 {
		return "", newErr(CodeInvalidArgs, "invalid shell run id", nil)
	}
	for i := 0; i < len(runID); i++ {
		c := runID[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return "", newErr(CodeInvalidArgs, "invalid shell run id", nil)
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return "", newErr(CodeInvalidArgs, "invalid shell run id", nil)
			}
		}
	}
	return defaultShellRoot + "/" + runID, nil
}

// runShellScript executes one management script through the device shell. The
// script is a service constant and contains no user text. Input bytes, when
// present, are stdin to that script.
func (d *Device) runShellScript(ctx context.Context, timeout time.Duration, script string, input []byte) (ShellResult, error) {
	if d == nil {
		return ShellResult{}, errNilDevice
	}
	exe, err := d.exePath()
	if err != nil {
		return ShellResult{}, err
	}
	return d.runInput(ctx, timeout, input, exe,
		d.adbArgs("shell", "sh -c "+shellQuote(script))...)
}

// errSignalESRCH marks a signal dispatch where kill reported no matching process
// group; the caller re-verifies liveness to distinguish an exit race from error.
var errSignalESRCH = errors.New("shell process group not found")

// EnsureShellRunner verifies or installs the fixed runner script. The device
// copy must match the embedded bytes; a stale copy is replaced, never trusted.
func (d *Device) EnsureShellRunner(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	want := sha256Hex([]byte(runnerScript))
	if d.remoteHashOf(ctx, defaultShellRunnerPath) == want {
		return nil
	}
	if d.backend == backendShizuku {
		if err := d.pushShizukuArtifactBytes(ctx, "shell_runner", []byte(runnerScript)); err != nil {
			if errors.Is(err, errArtifactCopy) {
				return newErr(CodeArtifact, "the shell runner could not be written", nil)
			}
			return err
		}
	} else {
		script := "umask 022; mkdir -p " + shellQuote(defaultShellRoot) +
			"; chmod 755 " + shellQuote(defaultShellRoot) +
			"; cat > " + shellQuote(defaultShellRunnerPath) +
			"; chmod 755 " + shellQuote(defaultShellRunnerPath)
		if result, err := d.runShellScript(ctx, 15*time.Second, script, []byte(runnerScript)); err != nil {
			return err
		} else if result.ExitCode != 0 {
			return newErr(CodeArtifact, "the shell runner could not be written", nil)
		}
	}
	if d.remoteHashOf(ctx, defaultShellRunnerPath) != want {
		return newErr(CodeArtifact, "the shell runner did not verify", nil)
	}
	d.logEvent(eventlog.Debug, "android.shell.runner_pushed", eventlog.Int("count", 1))
	return nil
}

// PrepareManagedShell creates the run directory and writes the exact command
// bytes. The caller must persist its ownership before calling this.
func (d *Device) PrepareManagedShell(ctx context.Context, runID string, command []byte) error {
	if d == nil {
		return errNilDevice
	}
	if len(command) == 0 {
		return newErr(CodeInvalidArgs, "empty shell command", nil)
	}
	dir, err := shellRunDir(runID)
	if err != nil {
		return err
	}
	if d.backend == backendShizuku && len(command) > shizukuShellRunnerLimit {
		return newErr(CodeInvalidArgs, "shell command exceeds upload limit", nil)
	}
	if err := d.EnsureShellRunner(ctx); err != nil {
		return err
	}
	if d.backend == backendShizuku {
		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			return err
		}
		reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
			Kind:      shizukuKindShellPrepare,
			Command:   runID,
			Size:      len(command),
			TimeoutMS: durationMillisecondsWithin(15*time.Second, shizukuCommandTimeoutMS),
		}, bytes.NewReader(command))
		if callErr != nil {
			_, err := shizukuCallError(ctx, delivered, callErr)
			return err
		}
		if reply.Status != shizukuStatusOK || reply.ExitCode == nil || *reply.ExitCode != 0 {
			return newErr(CodeArtifact, "the shell command could not be written", nil)
		}
		return nil
	}
	script := "umask 022; mkdir -p " + shellQuote(dir) +
		"; chmod 755 " + shellQuote(dir) +
		"; rm -f " + shellQuote(dir+"/command") + " " + shellQuote(dir+"/start") +
		" " + shellQuote(dir+"/done") + " " + shellQuote(dir+"/exit") +
		" " + shellQuote(dir+"/cmdpid") + " " + shellQuote(dir+"/stop") +
		" " + shellQuote(dir+"/reason") + " " + shellQuote(dir+"/output") +
		"; umask 077; cat > " + shellQuote(dir+"/command") +
		"; chmod 600 " + shellQuote(dir+"/command")
	result, err := d.runShellScript(ctx, 15*time.Second, script, command)
	if err != nil {
		return err
	}
	if result.ExitCode != 0 {
		return newErr(CodeArtifact, "the shell command could not be written", nil)
	}
	check, err := d.runShellScript(ctx, 8*time.Second,
		"wc -c < "+shellQuote(dir+"/command"), nil)
	if err != nil {
		return err
	}
	got, convErr := strconv.Atoi(strings.TrimSpace(string(check.Stdout)))
	if convErr != nil || got != len(command) {
		return newErr(CodeArtifact, "the device command copy did not verify", nil)
	}
	return nil
}

// StartManagedShell detaches the runner and waits for bounded start evidence.
// It returns ErrShellNotStarted when the runner provably never ran the command
// and ErrShellStartUnconfirmed when no conclusion is possible.
func (d *Device) StartManagedShell(ctx context.Context, runID string, root bool, deadline time.Duration) (device.ShellStart, error) {
	if d == nil {
		return device.ShellStart{}, errNilDevice
	}
	dir, err := shellRunDir(runID)
	if err != nil {
		return device.ShellStart{}, err
	}
	if d.backend == backendShizuku && root {
		return device.ShellStart{}, newErr(CodeRootDenied, "the Shizuku backend does not support root shell", nil)
	}
	seconds := int(deadline / time.Second)
	if seconds <= 0 {
		seconds = 30
	}
	if d.backend == backendShizuku {
		if seconds > 86400 {
			seconds = 86400
		}
		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			return device.ShellStart{}, err
		}
		reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
			Kind:      shizukuKindShellStart,
			Command:   runID + " " + strconv.Itoa(seconds),
			TimeoutMS: durationMillisecondsWithin(10*time.Second, shizukuCommandTimeoutMS),
		}, nil)
		if callErr != nil {
			_, err := shizukuCallError(ctx, delivered, callErr)
			return device.ShellStart{}, err
		}
		if reply.Status == shizukuStatusRejected {
			return device.ShellStart{}, ErrShellNotStarted
		}
		if reply.Status != shizukuStatusOK || reply.ExitCode == nil || *reply.ExitCode != 0 {
			return device.ShellStart{}, newErr(CodeAvailability, "managed shell could not start", nil)
		}
	} else {
		inner := "setsid /system/bin/sh " + shellQuote(defaultShellRunnerPath) + " " +
			shellQuote(dir) + " " + strconv.Itoa(seconds) +
			" </dev/null >/dev/null 2>&1 &"
		script := inner
		if root {
			script = "su -c " + shellQuote(inner)
		}
		result, err := d.runShellScript(ctx, 10*time.Second, script, nil)
		if err != nil {
			return device.ShellStart{}, err
		}
		if result.ExitCode != 0 {
			if root {
				return device.ShellStart{}, newErr(CodeRootDenied, "root shell could not start", nil)
			}
			return device.ShellStart{}, newErr(CodeAvailability, "managed shell could not start", nil)
		}
	}
	deadlineAt := time.Now().Add(ShellStartTimeout)
	for {
		snapshot, inspectErr := d.InspectManagedShell(ctx, runID)
		if inspectErr != nil {
			return device.ShellStart{}, inspectErr
		}
		if snapshot.HasStart {
			return snapshot.Start, nil
		}
		if snapshot.HasDone {
			return device.ShellStart{}, ErrShellNotStarted
		}
		if time.Now().After(deadlineAt) {
			return device.ShellStart{}, ErrShellStartUnconfirmed
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return device.ShellStart{}, ctx.Err()
		}
	}
}

// procProbeSnippet emits boot_id, leader stat/errno state, and any live /proc
// entries sharing spgid so Go can perform safe tri-state liveness evaluation.
func procProbeSnippet(pidExpr, pgidExpr string) string {
	return "printf 'boot:'; cat /proc/sys/kernel/random/boot_id 2>/dev/null; printf '\\n'\n" +
		"_spid=" + pidExpr + "\n" +
		"_spgid=" + pgidExpr + "\n" +
		"if [ -n \"$_spid\" ] && [ -n \"$_spgid\" ]; then\n" +
		"  if [ -r \"/proc/$_spid/stat\" ]; then\n" +
		"    _ls=$(cat \"/proc/$_spid/stat\" 2>/dev/null)\n" +
		"    if [ -n \"$_ls\" ]; then\n" +
		"      printf 'leader:ok %s\\n' \"$_ls\"\n" +
		"    elif [ -d \"/proc/$_spid\" ]; then\n" +
		"      printf 'leader:eacces\\n'\n" +
		"    else\n" +
		"      printf 'leader:enoent\\n'\n" +
		"    fi\n" +
		"  elif [ -d \"/proc/$_spid\" ]; then\n" +
		"    printf 'leader:eacces\\n'\n" +
		"  else\n" +
		"    printf 'leader:enoent\\n'\n" +
		"  fi\n" +
		"  _myuid=$(id -u 2>/dev/null)\n" +
		"  for _f in /proc/[0-9]*/stat; do\n" +
		"    [ -e \"$_f\" ] || continue\n" +
		"    if [ ! -r \"$_f\" ]; then\n" +
		"      _pd=${_f%/stat}\n" +
		"      if [ -d \"$_pd\" ]; then\n" +
		"        _pu=$(stat -c '%u' \"$_pd\" 2>/dev/null)\n" +
		"        if [ -z \"$_pu\" ] || [ \"$_pu\" = \"$_myuid\" ]; then\n" +
		"          printf 'pgid_err:1\\n'\n" +
		"        fi\n" +
		"      fi\n" +
		"      continue\n" +
		"    fi\n" +
		"    IFS= read -r _line < \"$_f\" 2>/dev/null || {\n" +
		"      _pd=${_f%/stat}\n" +
		"      if [ -d \"$_pd\" ]; then\n" +
		"        _pu=$(stat -c '%u' \"$_pd\" 2>/dev/null)\n" +
		"        if [ -z \"$_pu\" ] || [ \"$_pu\" = \"$_myuid\" ]; then\n" +
		"          printf 'pgid_err:1\\n'\n" +
		"        fi\n" +
		"      fi\n" +
		"      continue\n" +
		"    }\n" +
		"    case \"$_line\" in *'('*')'*) ;; *) continue ;; esac\n" +
		"    _tail=${_line##*\\)}\n" +
		"    set -f\n" +
		"    set -- $_tail\n" +
		"    set +f\n" +
		"    if [ \"$#\" -ge 3 ] && [ \"$3\" = \"$_spgid\" ]; then\n" +
		"      printf 'pgid_stat:%s\\n' \"$_line\"\n" +
		"    fi\n" +
		"  done\n" +
		"fi\n"
}

// InspectManagedShell reads bounded runner metadata. It never reads the
// output prefix; callers do that once after the run is final.
func (d *Device) InspectManagedShell(ctx context.Context, runID string) (device.ShellSnapshot, error) {
	if d == nil {
		return device.ShellSnapshot{}, errNilDevice
	}
	dir, err := shellRunDir(runID)
	if err != nil {
		return device.ShellSnapshot{}, err
	}
	if d.backend == backendShizuku {
		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			return device.ShellSnapshot{}, err
		}
		reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
			Kind:      shizukuKindShellInspect,
			Command:   runID,
			TimeoutMS: durationMillisecondsWithin(8*time.Second, shizukuCommandTimeoutMS),
		}, nil)
		if callErr != nil {
			_, err := shizukuCallError(ctx, delivered, callErr)
			return device.ShellSnapshot{}, err
		}
		if reply.Status != shizukuStatusOK || reply.ExitCode == nil || *reply.ExitCode != 0 {
			return device.ShellSnapshot{}, newErr(CodeAvailability, "shell metadata could not be read", nil)
		}
		snapshot, err := parseShellSnapshot(string(reply.Stdout))
		if err != nil {
			return snapshot, err
		}
		return verifyShellDoneReceipt(snapshot), nil
	}
	script := "d=" + shellQuote(dir) + "\n" +
		"printf 'inspect_v2:1\\n'\n" +
		"if [ -e \"$d/start\" ] && [ ! -r \"$d/start\" ]; then printf 'read_err:start\\n'; fi\n" +
		"if [ -e \"$d/done\" ] && [ ! -r \"$d/done\" ]; then printf 'read_err:done\\n'; fi\n" +
		"printf 'version:'; cat \"$d/version\" 2>/dev/null; printf '\\n'\n" +
		"printf 'start:'; cat \"$d/start\" 2>/dev/null; printf '\\n'\n" +
		"printf 'done:'; cat \"$d/done\" 2>/dev/null; printf '\\n'\n" +
		"printf 'pid:'; cat \"$d/cmdpid\" 2>/dev/null; printf '\\n'\n" +
		"_st=$(cat \"$d/start\" 2>/dev/null)\n" +
		"_tag=''; _sp=''; _sg=''\n" +
		"if [ -n \"$_st\" ]; then\n" +
		"  IFS='\t' read -r _tag _sp _sg _sk _sb <<EOF\n$_st\nEOF\n" +
		"fi\n" +
		"if [ \"$_tag\" = 'start_v1' ]; then\n" +
		procProbeSnippet("\"$_sp\"", "\"$_sg\"") +
		"else\n" +
		"  printf 'boot:'; cat /proc/sys/kernel/random/boot_id 2>/dev/null; printf '\\n'\n" +
		"fi\n"
	result, err := d.runShellScript(ctx, 8*time.Second, script, nil)
	if err != nil {
		return device.ShellSnapshot{}, err
	}
	if result.ExitCode != 0 {
		return device.ShellSnapshot{}, newErr(CodeAvailability, "shell metadata could not be read", nil)
	}
	text := string(result.Stdout)
	if strings.Contains(text, "read_err:") {
		return device.ShellSnapshot{}, newErr(CodeAvailability, "shell metadata could not be read", nil)
	}
	snapshot, err := parseShellSnapshot(text)
	if err != nil {
		return snapshot, err
	}
	if snapshot.Liveness == "" && hasShellProbeMarkers(text) {
		if !snapshot.HasStart {
			snapshot.Liveness = device.ShellLivenessUnknown
			snapshot.Alive = false
		} else {
			snapshot.Liveness = evalShellProcProbe(snapshot.Start, text)
			snapshot.Alive = snapshot.Liveness == device.ShellLivenessAlive
		}
	}
	return verifyShellDoneReceipt(snapshot), nil
}

// Older version-1 runners can write a receipt before their group stops. An
// early natural exit can lack a start sample; keep its exit code unless there
// is a recorded group that still needs to be resolved.
func verifyShellDoneReceipt(snapshot device.ShellSnapshot) device.ShellSnapshot {
	if !snapshot.HasDone || snapshot.Liveness == device.ShellLivenessGone {
		return snapshot
	}
	if snapshot.HasStart || snapshot.Done.Reason == "timeout" || snapshot.Done.Reason == "cancelled" {
		snapshot.HasDone = false
		snapshot.Done = device.ShellDone{}
	}
	return snapshot
}

// ReadManagedShellOutput reads the bounded output prefix. The device file is
// capped at one block over the limit, so a truncation fact is provable.
func (d *Device) ReadManagedShellOutput(ctx context.Context, runID string) ([]byte, error) {
	if d == nil {
		return nil, errNilDevice
	}
	dir, err := shellRunDir(runID)
	if err != nil {
		return nil, err
	}
	if d.backend == backendShizuku {
		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			return nil, err
		}
		reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
			Kind:      shizukuKindShellReadOutput,
			Command:   runID,
			TimeoutMS: durationMillisecondsWithin(10*time.Second, shizukuCommandTimeoutMS),
		}, nil)
		if callErr != nil {
			_, err := shizukuCallError(ctx, delivered, callErr)
			return nil, err
		}
		if reply.Status != shizukuStatusOK || reply.ExitCode == nil || *reply.ExitCode != 0 {
			return nil, newErr(CodeAvailability, "shell output could not be read", nil)
		}
		return append([]byte(nil), reply.Stdout...), nil
	}
	exe, exeErr := d.exePath()
	if exeErr != nil {
		return nil, exeErr
	}
	result, runErr := d.run(ctx, 10*time.Second, exe,
		d.adbArgs("exec-out", "dd bs=4096 count=17 if="+shellQuote(dir+"/output")+" 2>/dev/null")...)
	if runErr != nil {
		return nil, runErr
	}
	if result.ExitCode != 0 {
		return nil, newErr(CodeAvailability, "shell output could not be read", nil)
	}
	return result.Stdout, nil
}

// TerminateManagedShell stops the exact recorded process group and confirms
// its disappearance. It never signals a bare PID or a package name.
func (d *Device) TerminateManagedShell(ctx context.Context, runID string, root bool, reason string) (device.ShellTermination, error) {
	if d == nil {
		return device.ShellTermination{Unknown: true}, errNilDevice
	}
	dir, err := shellRunDir(runID)
	if err != nil {
		return device.ShellTermination{Unknown: true}, err
	}
	if d.backend == backendShizuku && root {
		return device.ShellTermination{Unknown: true},
			newErr(CodeRootDenied, "the Shizuku backend does not support root shell", nil)
	}
	snapshot, inspectErr := d.InspectManagedShell(ctx, runID)
	if inspectErr != nil {
		return device.ShellTermination{Unknown: true}, inspectErr
	}
	if !snapshot.HasStart {
		if snapshot.HasDone {
			return device.ShellTermination{Confirmed: true, AlreadyGone: true}, nil
		}
		return device.ShellTermination{Unknown: true}, nil
	}
	start := snapshot.Start
	switch shellRunIdentityAlive(ctx, d, runID, start) {
	case device.ShellLivenessGone:
		result := device.ShellTermination{Confirmed: true, AlreadyGone: true, IdentityMatch: true}
		if snapshot.HasDone && snapshot.Done.ExitCode != nil {
			result.ExitCode = snapshot.Done.ExitCode
		}
		return result, nil
	case device.ShellLivenessUnknown:
		return device.ShellTermination{Unknown: true}, nil
	}

	reason = shellReason(reason)
	if err := d.signalManagedShell(ctx, runID, dir, root, "TERM", start.PGID, reason); err != nil {
		if errors.Is(err, errSignalESRCH) {
			if shellRunIdentityAlive(ctx, d, runID, start) == device.ShellLivenessGone {
				return d.finishTermination(ctx, runID, start, "TERM"), nil
			}
			return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "TERM"},
				newErr(CodeAvailability, "shell termination signal failed", nil)
		}
		return device.ShellTermination{Unknown: true, IdentityMatch: true}, err
	}
	if d.waitShellGone(ctx, runID, start, ShellTermWait) == device.ShellLivenessGone {
		return d.finishTermination(ctx, runID, start, "TERM"), nil
	}

	// Re-verify (boot_id, PGID/identity) before escalating to KILL. Unknown or
	// changed identity never receives SIGKILL.
	reSnap, reInspectErr := d.InspectManagedShell(ctx, runID)
	if reInspectErr != nil {
		return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "TERM"}, nil
	}
	if !reSnap.HasStart || reSnap.Start != start {
		return device.ShellTermination{Unknown: true, IdentityMatch: false, Signal: "TERM"}, nil
	}
	recheck := reSnap.Liveness
	if recheck == "" {
		recheck = shellRunIdentityAlive(ctx, d, runID, start)
	}
	switch recheck {
	case device.ShellLivenessGone:
		return d.finishTermination(ctx, runID, start, "TERM"), nil
	case device.ShellLivenessAlive:
	default:
		return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "TERM"}, nil
	}

	if err := d.signalManagedShell(ctx, runID, dir, root, "KILL", start.PGID, ""); err != nil {
		if errors.Is(err, errSignalESRCH) {
			if shellRunIdentityAlive(ctx, d, runID, start) == device.ShellLivenessGone {
				return d.finishTermination(ctx, runID, start, "KILL"), nil
			}
			return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "KILL"},
				newErr(CodeAvailability, "shell termination signal failed", nil)
		}
		return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "KILL"}, err
	}
	if d.waitShellGone(ctx, runID, start, ShellKillWait) == device.ShellLivenessGone {
		return d.finishTermination(ctx, runID, start, "KILL"), nil
	}
	return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "KILL"}, nil
}

func (d *Device) signalManagedShell(ctx context.Context, runID, dir string, root bool, sig string, pgid int, reason string) error {
	if d.backend == backendShizuku {
		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			return err
		}
		cmd := runID + " " + sig + " " + strconv.Itoa(pgid)
		if sig == "TERM" {
			cmd += " " + reason
		}
		reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
			Kind:      shizukuKindShellTerminate,
			Command:   cmd,
			TimeoutMS: durationMillisecondsWithin(8*time.Second, shizukuCommandTimeoutMS),
		}, nil)
		if callErr != nil {
			_, err := shizukuCallError(ctx, delivered, callErr)
			return err
		}
		if reply.Status == shizukuStatusOK && reply.ExitCode != nil {
			if *reply.ExitCode == 0 {
				return nil
			}
			if *reply.ExitCode == 3 {
				return errSignalESRCH
			}
		}
		return newErr(CodeAvailability, "shell termination signal failed", nil)
	}
	if sig == "TERM" {
		writeScript := "printf '%s\\n' " + shellQuote(reason) + " > " + shellQuote(dir+"/reason") +
			"; : > " + shellQuote(dir+"/stop")
		writeRes, err := d.runShellScript(ctx, 8*time.Second, writeScript, nil)
		if err != nil {
			return err
		}
		if writeRes.ExitCode != 0 {
			return newErr(CodeAvailability, "shell stop marker could not be written", nil)
		}
	}
	script := "kill -" + sig + " -" + strconv.Itoa(pgid) + " 2>/dev/null"
	if root {
		script = "su -c " + shellQuote(script)
	}
	result, runErr := d.runShellScript(ctx, 8*time.Second, script, nil)
	if runErr != nil {
		return runErr
	}
	if result.ExitCode != 0 {
		return errSignalESRCH
	}
	return nil
}

func (d *Device) finishTermination(ctx context.Context, runID string, start device.ShellStart, signal string) device.ShellTermination {
	result := device.ShellTermination{Confirmed: true, IdentityMatch: true, Signal: signal}
	snapshot, err := d.InspectManagedShell(ctx, runID)
	if err == nil && snapshot.HasDone && snapshot.Done.ExitCode != nil {
		result.ExitCode = snapshot.Done.ExitCode
	}
	return result
}

func (d *Device) waitShellGone(ctx context.Context, runID string, start device.ShellStart, timeout time.Duration) device.ShellLiveness {
	deadlineAt := time.Now().Add(timeout)
	for {
		state := shellRunIdentityAlive(ctx, d, runID, start)
		if state == device.ShellLivenessGone {
			return device.ShellLivenessGone
		}
		if time.Now().After(deadlineAt) || ctx.Err() != nil {
			return state
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return shellRunIdentityAlive(ctx, d, runID, start)
		}
	}
}

// shellIdentityAlive probes tri-state liveness (alive/gone/unknown) of a
// managed shell process group on the ADB backend.
func shellIdentityAlive(ctx context.Context, d *Device, start device.ShellStart) device.ShellLiveness {
	return shellRunIdentityAlive(ctx, d, "", start)
}

func shellRunIdentityAlive(ctx context.Context, d *Device, runID string, start device.ShellStart) device.ShellLiveness {
	if d == nil {
		return device.ShellLivenessUnknown
	}
	if !start.HasIdentity || start.PID <= 0 || start.PGID <= 0 || !bootIDPattern.MatchString(start.BootID) {
		return device.ShellLivenessUnknown
	}
	if d.backend == backendShizuku {
		if _, err := shellRunDir(runID); err != nil {
			return device.ShellLivenessUnknown
		}
		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			return device.ShellLivenessUnknown
		}
		cmd := runID + " " + strconv.Itoa(start.PID) + " " + strconv.Itoa(start.PGID) +
			" " + strconv.FormatUint(start.StartTicks, 10) + " " + strings.ToLower(start.BootID)
		reply, _, callErr := d.callShizuku(ctx, session, shizuku.Request{
			Kind:      shizukuKindShellTerminate,
			Command:   cmd,
			TimeoutMS: durationMillisecondsWithin(8*time.Second, shizukuCommandTimeoutMS),
		}, nil)
		if callErr != nil || reply.Status != shizukuStatusOK || reply.ExitCode == nil || *reply.ExitCode != 0 {
			return device.ShellLivenessUnknown
		}
		switch strings.TrimSpace(string(reply.Stdout)) {
		case string(device.ShellLivenessAlive):
			return device.ShellLivenessAlive
		case string(device.ShellLivenessGone):
			return device.ShellLivenessGone
		default:
			return device.ShellLivenessUnknown
		}
	}
	script := "printf 'probe_v2:1\\n'\n" + procProbeSnippet(strconv.Itoa(start.PID), strconv.Itoa(start.PGID))
	result, err := d.runShellScript(ctx, 8*time.Second, script, nil)
	if err != nil || result.ExitCode != 0 {
		return device.ShellLivenessUnknown
	}
	return evalShellProcProbe(start, string(result.Stdout))
}

func hasShellProbeMarkers(text string) bool {
	return strings.Contains(text, "inspect_v2:") ||
		strings.Contains(text, "probe_v2:") ||
		strings.Contains(text, "boot:")
}

func evalShellProcProbe(start device.ShellStart, text string) device.ShellLiveness {
	if !start.HasIdentity || start.PID <= 0 || start.PGID <= 0 || !bootIDPattern.MatchString(start.BootID) {
		return device.ShellLivenessUnknown
	}
	var (
		hasBoot              bool
		liveBoot             string
		leaderOK             bool
		leaderLine           string
		leaderEACCES         bool
		leaderENOENT         bool
		pgidLines            []string
		sawUnreadableSameUID bool
	)
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		switch {
		case strings.HasPrefix(line, "boot:"):
			hasBoot = true
			liveBoot = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "boot:")))
		case strings.HasPrefix(line, "leader:ok "):
			leaderOK = true
			leaderLine = strings.TrimPrefix(line, "leader:ok ")
		case line == "leader:eacces":
			leaderEACCES = true
		case line == "leader:enoent":
			leaderENOENT = true
		case strings.HasPrefix(line, "pgid_stat:"):
			pgidLines = append(pgidLines, strings.TrimPrefix(line, "pgid_stat:"))
		case strings.HasPrefix(line, "pgid_err:"):
			sawUnreadableSameUID = true
		}
	}
	if !hasBoot || !bootIDPattern.MatchString(liveBoot) {
		return device.ShellLivenessUnknown
	}
	if !strings.EqualFold(liveBoot, start.BootID) {
		return device.ShellLivenessGone
	}
	if leaderEACCES {
		return device.ShellLivenessUnknown
	}
	if leaderOK {
		pid, state, pgid, ticks, ok := parseProcStatFields(leaderLine)
		if !ok || pid != start.PID {
			return device.ShellLivenessUnknown
		}
		if state != 'Z' && state != 'X' {
			if start.StartTicks == 0 {
				return device.ShellLivenessUnknown
			}
			if ticks == start.StartTicks && pgid == start.PGID {
				return device.ShellLivenessAlive
			}
		}
	} else if !leaderENOENT {
		return device.ShellLivenessUnknown
	}
	for _, entry := range pgidLines {
		pid, state, pgid, ticks, ok := parseProcStatFields(entry)
		if !ok {
			sawUnreadableSameUID = true
			continue
		}
		if state == 'Z' || state == 'X' || pgid != start.PGID {
			continue
		}
		if start.StartTicks == 0 {
			return device.ShellLivenessUnknown
		}
		if pid == start.PID {
			if ticks != start.StartTicks {
				continue
			}
		} else if ticks < start.StartTicks {
			continue
		}
		return device.ShellLivenessAlive
	}
	if sawUnreadableSameUID {
		return device.ShellLivenessUnknown
	}
	return device.ShellLivenessGone
}

// RemoveManagedShell deletes one run directory. The name is re-validated.
func (d *Device) RemoveManagedShell(ctx context.Context, runID string, root bool) error {
	if d == nil {
		return errNilDevice
	}
	dir, err := shellRunDir(runID)
	if err != nil {
		return err
	}
	if d.backend == backendShizuku && root {
		return newErr(CodeRootDenied, "the Shizuku backend does not support root shell", nil)
	}
	if d.backend == backendShizuku {
		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			return err
		}
		reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
			Kind:      shizukuKindShellRemove,
			Command:   runID,
			TimeoutMS: durationMillisecondsWithin(8*time.Second, shizukuCommandTimeoutMS),
		}, nil)
		if callErr != nil {
			_, err := shizukuCallError(ctx, delivered, callErr)
			return err
		}
		if reply.Status != shizukuStatusOK || reply.ExitCode == nil || *reply.ExitCode != 0 {
			return newErr(CodeAvailability, "shell run directory could not be removed", nil)
		}
		return nil
	}
	script := "rm -rf " + shellQuote(dir)
	if root {
		script = "su -c " + shellQuote(script)
	}
	result, err := d.runShellScript(ctx, 8*time.Second, script, nil)
	if err != nil {
		return err
	}
	if result.ExitCode != 0 {
		return newErr(CodeAvailability, "shell run directory could not be removed", nil)
	}
	return nil
}

// RootAvailable probes the current device shell identity without changing it.
func (d *Device) RootAvailable(ctx context.Context) (bool, error) {
	if d == nil {
		return false, errNilDevice
	}
	if d.backend == backendShizuku {
		return false, nil
	}
	result, err := d.runShellScript(ctx, 5*time.Second, "su -c 'id -u'", nil)
	if err != nil {
		return false, err
	}
	if result.ExitCode != 0 {
		return false, nil
	}
	return strings.TrimSpace(string(result.Stdout)) == "0", nil
}

func shellReason(reason string) string {
	switch reason {
	case "timeout", "cancelled":
		return reason
	default:
		return "cancelled"
	}
}

// parseShellSnapshot parses the fixed metadata lines.
func parseShellSnapshot(text string) (device.ShellSnapshot, error) {
	var snapshot device.ShellSnapshot
	var hasLiveness bool
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "version:"):
			if strings.TrimSpace(strings.TrimPrefix(line, "version:")) != ShellRunnerVersion {
				return snapshot, newErr(CodeArtifact, "unsupported shell runner version", nil)
			}
		case strings.HasPrefix(line, "start:"):
			value := strings.TrimSpace(strings.TrimPrefix(line, "start:"))
			if value == "" {
				continue
			}
			start, ok := parseShellStart(value)
			if !ok {
				return snapshot, newErr(CodeArtifact, "invalid shell start metadata", nil)
			}
			snapshot.HasStart, snapshot.Start = true, start
		case strings.HasPrefix(line, "done:"):
			value := strings.TrimSpace(strings.TrimPrefix(line, "done:"))
			if value == "" {
				continue
			}
			done, ok := parseShellDone(value)
			if !ok {
				return snapshot, newErr(CodeArtifact, "invalid shell done metadata", nil)
			}
			snapshot.HasDone, snapshot.Done = true, done
		case strings.HasPrefix(line, "alive:"):
			snapshot.Alive = strings.TrimSpace(strings.TrimPrefix(line, "alive:")) == "1"
		case strings.HasPrefix(line, "liveness:"):
			hasLiveness = true
			switch strings.TrimSpace(strings.TrimPrefix(line, "liveness:")) {
			case string(device.ShellLivenessAlive):
				snapshot.Liveness = device.ShellLivenessAlive
			case string(device.ShellLivenessGone):
				snapshot.Liveness = device.ShellLivenessGone
			default:
				snapshot.Liveness = device.ShellLivenessUnknown
			}
		}
	}
	if hasLiveness {
		snapshot.Alive = snapshot.Liveness == device.ShellLivenessAlive
	}
	return snapshot, nil
}

func parseShellStart(value string) (device.ShellStart, bool) {
	parts := strings.Split(value, "\t")
	if len(parts) != 5 || parts[0] != "start_v1" {
		return device.ShellStart{}, false
	}
	pid, err1 := strconv.Atoi(parts[1])
	pgid, err2 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || pid <= 0 || pgid <= 0 {
		return device.ShellStart{}, false
	}
	// A command can finish before the runner reads /proc/<pid>/stat. The PID
	// remains valid identity evidence; an empty start tick is recorded as 0,
	// not treated as a malformed record.
	var ticks uint64
	if parts[3] != "" {
		parsed, err := strconv.ParseUint(parts[3], 10, 64)
		if err != nil {
			return device.ShellStart{}, false
		}
		ticks = parsed
	}
	return device.ShellStart{
		HasIdentity: true, PID: pid, PGID: pgid,
		StartTicks: ticks, BootID: parts[4],
	}, true
}

func parseShellDone(value string) (device.ShellDone, bool) {
	parts := strings.Split(value, "\t")
	if len(parts) != 5 || parts[0] != "done_v1" {
		return device.ShellDone{}, false
	}
	done := device.ShellDone{Reason: parts[1]}
	if parts[2] != "" && parts[2] != "-" {
		if code, err := strconv.Atoi(parts[2]); err == nil {
			done.ExitCode = &code
		}
	}
	if n, ok := shellBytes(parts[3]); ok {
		done.Bytes, done.HasBytes = n, true
	}
	if parts[4] == "0" || parts[4] == "1" {
		truncated := parts[4] == "1"
		done.Truncated = &truncated
	}
	return done, true
}

// shellBytes interprets the device byte counter. A missing or malformed count
// is unknown, never zero.
func shellBytes(value string) (int, bool) {
	if value == "" || value == "-" {
		return 0, false
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
