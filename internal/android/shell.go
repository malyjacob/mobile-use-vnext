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
// device copy by length; the command text never appears in a request or a log.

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
	// The root-scoped runner and run directory are a separate domain: a UID 0
	// process never reads, rewrites or removes the UID 2000 copies.
	rootShellRunnerPath = "/data/local/tmp/mobile-use-shell-runner-root.sh"
	rootShellRoot       = "/data/local/tmp/mobile-use-shell-root"
)

// shellScopeUID maps one managed-shell scope to the trusted device identity.
// The empty scope is the historical ledger default and means the shell domain.
func shellScopeUID(scope string) (int, bool) {
	switch scope {
	case "", device.ShellScopeShell:
		return shizukuShellUID, true
	case device.ShellScopeRoot:
		return shizukuRootUID, true
	default:
		return -1, false
	}
}

// ErrShellNotStarted means the runner directory exists but the command was
// provably never started. Its identity is shared with the device contract so
// the engine can classify the outcome without importing this package.
var ErrShellNotStarted = device.ErrShellNotStarted

// ErrShellStartUnconfirmed means the dispatch was issued but no start or finish
// evidence was readable within the bounded window.
var ErrShellStartUnconfirmed = device.ErrShellStartUnconfirmed

// rawRunnerScript is the fixed device-side script embedded at build time. It is
// normalized to canonical LF before hashing or installation because a Windows
// checkout may materialize the text file with CRLF.
//
//go:embed shellrunner.sh
var rawRunnerScript string

// runnerScript is the exact script bytes the service hashes and installs.
var runnerScript = normalizeRunnerScript(rawRunnerScript)

// normalizeRunnerScript removes carriage returns a Windows checkout can add to
// the embedded text file. Android /system/bin/sh rejects such bytes before it
// can read the first command.
func normalizeRunnerScript(script string) string {
	return strings.ReplaceAll(script, "\r", "")
}

// shellRunDir validates one service-generated runner id and returns its fixed
// device directory for the requested scope. Names are never derived from user
// input.
func shellRunDir(runID, scope string) (string, error) {
	if _, ok := shellScopeUID(scope); !ok {
		return "", newErr(CodeInvalidArgs, "invalid shell scope", nil)
	}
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
	if scope == device.ShellScopeRoot {
		return rootShellRoot + "/" + runID, nil
	}
	return defaultShellRoot + "/" + runID, nil
}

// shellPathsForScope resolves the fixed runner and run-directory roots of one
// scope and requires the current generation to have locked the matching UID.
// A cross-UID request is refused before any device work.
func (d *Device) shellPathsForScope(ctx context.Context, scope string) (string, string, error) {
	uid, ok := shellScopeUID(scope)
	if !ok {
		return "", "", newErr(CodeInvalidArgs, "invalid shell scope", nil)
	}
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return "", "", err
	}
	locked, hasUID := session.lockedUID()
	if !hasUID || locked != uid {
		return "", "", newErr(CodeAvailability,
			"the managed shell scope does not match the Shizuku identity", nil)
	}
	if uid == shizukuRootUID {
		return rootShellRunnerPath, rootShellRoot, nil
	}
	return defaultShellRunnerPath, defaultShellRoot, nil
}

// shellQuote wraps one device-side token in single quotes, escaping embedded
// quotes so the device shell receives it literally.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// errSignalESRCH marks a signal dispatch where kill reported no matching process
// group; the caller re-verifies liveness to distinguish an exit race from error.
var errSignalESRCH = errors.New("shell process group not found")

// EnsureShellRunner verifies or installs the fixed runner script for one
// scope. The device copy must match the embedded bytes; a stale copy is
// replaced, never trusted.
func (d *Device) EnsureShellRunner(ctx context.Context, scope string) error {
	if d == nil {
		return errNilDevice
	}
	runnerPath, _, err := d.shellPathsForScope(ctx, scope)
	if err != nil {
		return err
	}
	want := sha256Hex([]byte(runnerScript))
	if d.remoteHashOf(ctx, runnerPath) == want {
		return nil
	}
	if err := d.pushShizukuArtifactBytes(ctx, "shell_runner", []byte(runnerScript)); err != nil {
		if errors.Is(err, errArtifactCopy) {
			return newErr(CodeArtifact, "the shell runner could not be written", nil)
		}
		return err
	}
	if d.remoteHashOf(ctx, runnerPath) != want {
		return newErr(CodeArtifact, "the shell runner did not verify", nil)
	}
	d.logEventCtx(ctx, eventlog.Debug, "android.shell.runner_pushed", eventlog.Int("count", 1))
	return nil
}

// PrepareManagedShell creates the run directory and writes the exact command
// bytes. The caller must persist its ownership before calling this.
func (d *Device) PrepareManagedShell(ctx context.Context, runID string, command []byte, scope string) error {
	if d == nil {
		return errNilDevice
	}
	if len(command) == 0 {
		return newErr(CodeInvalidArgs, "empty shell command", nil)
	}
	if _, err := shellRunDir(runID, scope); err != nil {
		return err
	}
	if len(command) > shizukuShellRunnerLimit {
		return newErr(CodeInvalidArgs, "shell command exceeds upload limit", nil)
	}
	if _, _, err := d.shellPathsForScope(ctx, scope); err != nil {
		return err
	}
	if err := d.EnsureShellRunner(ctx, scope); err != nil {
		return err
	}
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

// StartManagedShell detaches the runner and waits for bounded start evidence.
// It returns ErrShellNotStarted when the runner provably never ran the command
// and ErrShellStartUnconfirmed when no conclusion is possible. The scope must
// match the identity locked by this generation.
func (d *Device) StartManagedShell(ctx context.Context, runID string, scope string, deadline time.Duration) (device.ShellStart, error) {
	if d == nil {
		return device.ShellStart{}, errNilDevice
	}
	if _, err := shellRunDir(runID, scope); err != nil {
		return device.ShellStart{}, err
	}
	if _, _, err := d.shellPathsForScope(ctx, scope); err != nil {
		return device.ShellStart{}, err
	}
	seconds := int(deadline / time.Second)
	if seconds <= 0 {
		seconds = 30
	}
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
	deadlineAt := time.Now().Add(ShellStartTimeout)
	for {
		snapshot, inspectErr := d.InspectManagedShell(ctx, runID, scope)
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

// InspectManagedShell reads bounded runner metadata. It never reads the
// output prefix; callers do that once after the run is final.
func (d *Device) InspectManagedShell(ctx context.Context, runID string, scope string) (device.ShellSnapshot, error) {
	if d == nil {
		return device.ShellSnapshot{}, errNilDevice
	}
	if _, err := shellRunDir(runID, scope); err != nil {
		return device.ShellSnapshot{}, err
	}
	if _, _, err := d.shellPathsForScope(ctx, scope); err != nil {
		return device.ShellSnapshot{}, err
	}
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
func (d *Device) ReadManagedShellOutput(ctx context.Context, runID string, scope string) ([]byte, error) {
	if d == nil {
		return nil, errNilDevice
	}
	if _, err := shellRunDir(runID, scope); err != nil {
		return nil, err
	}
	if _, _, err := d.shellPathsForScope(ctx, scope); err != nil {
		return nil, err
	}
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

// TerminateManagedShell stops the exact recorded process group and confirms
// its disappearance. It never signals a bare PID or a package name.
func (d *Device) TerminateManagedShell(ctx context.Context, runID string, scope string, reason string) (device.ShellTermination, error) {
	if d == nil {
		return device.ShellTermination{Unknown: true}, errNilDevice
	}
	if _, err := shellRunDir(runID, scope); err != nil {
		return device.ShellTermination{Unknown: true}, err
	}
	if _, _, err := d.shellPathsForScope(ctx, scope); err != nil {
		return device.ShellTermination{Unknown: true}, err
	}
	snapshot, inspectErr := d.InspectManagedShell(ctx, runID, scope)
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
	switch shellRunIdentityAlive(ctx, d, runID, scope, start) {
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
	if err := d.signalManagedShell(ctx, runID, "TERM", start.PGID, reason); err != nil {
		if errors.Is(err, errSignalESRCH) {
			if shellRunIdentityAlive(ctx, d, runID, scope, start) == device.ShellLivenessGone {
				return d.finishTermination(ctx, runID, scope, start, "TERM"), nil
			}
			return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "TERM"},
				newErr(CodeAvailability, "shell termination signal failed", nil)
		}
		return device.ShellTermination{Unknown: true, IdentityMatch: true}, err
	}
	if d.waitShellGone(ctx, runID, scope, start, ShellTermWait) == device.ShellLivenessGone {
		return d.finishTermination(ctx, runID, scope, start, "TERM"), nil
	}

	// Re-verify (boot_id, PGID/identity) before escalating to KILL. Unknown or
	// changed identity never receives SIGKILL.
	reSnap, reInspectErr := d.InspectManagedShell(ctx, runID, scope)
	if reInspectErr != nil {
		return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "TERM"}, nil
	}
	if !reSnap.HasStart || reSnap.Start != start {
		return device.ShellTermination{Unknown: true, IdentityMatch: false, Signal: "TERM"}, nil
	}
	recheck := reSnap.Liveness
	if recheck == "" {
		recheck = shellRunIdentityAlive(ctx, d, runID, scope, start)
	}
	switch recheck {
	case device.ShellLivenessGone:
		return d.finishTermination(ctx, runID, scope, start, "TERM"), nil
	case device.ShellLivenessAlive:
	default:
		return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "TERM"}, nil
	}

	if err := d.signalManagedShell(ctx, runID, "KILL", start.PGID, ""); err != nil {
		if errors.Is(err, errSignalESRCH) {
			if shellRunIdentityAlive(ctx, d, runID, scope, start) == device.ShellLivenessGone {
				return d.finishTermination(ctx, runID, scope, start, "KILL"), nil
			}
			return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "KILL"},
				newErr(CodeAvailability, "shell termination signal failed", nil)
		}
		return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "KILL"}, err
	}
	if d.waitShellGone(ctx, runID, scope, start, ShellKillWait) == device.ShellLivenessGone {
		return d.finishTermination(ctx, runID, scope, start, "KILL"), nil
	}
	return device.ShellTermination{Unknown: true, IdentityMatch: true, Signal: "KILL"}, nil
}

// signalManagedShell sends one exact signal through the authenticated bridge.
// The TERM reason is carried inside the signed request, never in a shell argv.
func (d *Device) signalManagedShell(ctx context.Context, runID string, sig string, pgid int, reason string) error {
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

func (d *Device) finishTermination(ctx context.Context, runID, scope string, start device.ShellStart, signal string) device.ShellTermination {
	result := device.ShellTermination{Confirmed: true, IdentityMatch: true, Signal: signal}
	snapshot, err := d.InspectManagedShell(ctx, runID, scope)
	if err == nil && snapshot.HasDone && snapshot.Done.ExitCode != nil {
		result.ExitCode = snapshot.Done.ExitCode
	}
	return result
}

func (d *Device) waitShellGone(ctx context.Context, runID, scope string, start device.ShellStart, timeout time.Duration) device.ShellLiveness {
	deadlineAt := time.Now().Add(timeout)
	for {
		state := shellRunIdentityAlive(ctx, d, runID, scope, start)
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
			return shellRunIdentityAlive(ctx, d, runID, scope, start)
		}
	}
}

// shellRunIdentityAlive probes tri-state liveness (alive/gone/unknown) of a
// managed shell process group through the authenticated bridge.
func shellRunIdentityAlive(ctx context.Context, d *Device, runID, scope string, start device.ShellStart) device.ShellLiveness {
	if d == nil {
		return device.ShellLivenessUnknown
	}
	if !start.HasIdentity || start.PID <= 0 || start.PGID <= 0 || !bootIDPattern.MatchString(start.BootID) {
		return device.ShellLivenessUnknown
	}
	if _, err := shellRunDir(runID, scope); err != nil {
		return device.ShellLivenessUnknown
	}
	if _, _, err := d.shellPathsForScope(ctx, scope); err != nil {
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

// RemoveManagedShell deletes one run directory. The name is re-validated.
func (d *Device) RemoveManagedShell(ctx context.Context, runID string, scope string) error {
	if d == nil {
		return errNilDevice
	}
	if _, err := shellRunDir(runID, scope); err != nil {
		return err
	}
	if _, _, err := d.shellPathsForScope(ctx, scope); err != nil {
		return err
	}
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
