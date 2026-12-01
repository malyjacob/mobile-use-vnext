package android

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

// u2Launcher starts and stops the one long-lived uiautomator process this
// project owns.
//
// A second transport (04) replaces the implementation and supplies its own
// process carrier; the lifecycle in EnsureU2/StopU2 stays one code path.
type u2Launcher interface {
	// Start launches one server process for the given fixed device JAR path.
	Start(ctx context.Context, remoteJarPath string) (u2Handle, error)
	// StopRemote kills only this project's known server process pattern. It
	// reports only what the clean-up command proved.
	StopRemote(ctx context.Context, timeout time.Duration) error
}

// u2Handle is one started uiautomator process.
//
// Endpoint is where its JSON-RPC answers; a second backend may publish a
// dynamic loopback port together with a bearer token. ExitStatus separates
// "already ended" from "proved it cannot become ready while still running".
// Stop releases the local handle and reaps it.
type u2Handle interface {
	Endpoint() (baseURL, bearerToken string)
	ExitStatus() (exited, failedFast bool, err error)
	Stop(killAfter time.Duration)
}

// adbU2Launcher runs the fixed JAR as a long-lived adb shell app_process.
type adbU2Launcher struct {
	device *Device
}

// Start launches the server shell for one fixed device JAR path.
func (l *adbU2Launcher) Start(ctx context.Context, remoteJarPath string) (u2Handle, error) {
	if l == nil || l.device == nil {
		return nil, errNilDevice
	}
	exe, err := l.device.exePath()
	if err != nil {
		return nil, err
	}
	return l.device.startServerProcess(ctx, exe, remoteJarPath)
}

// StopRemote kills only this project's known u2 app_process pattern. pkill
// exits 1 when no process matched, which is the expected idle case.
func (l *adbU2Launcher) StopRemote(ctx context.Context, timeout time.Duration) error {
	if l == nil || l.device == nil {
		return errNilDevice
	}
	command := "pkill -f '" + u2ProcessPattern + "'"
	result, err := l.device.shellWith(ctx, timeout, command)
	if err != nil {
		return err
	}
	if result.ExitCode != 0 && result.ExitCode != 1 {
		return exitDetail(result.ExitCode)
	}
	return nil
}

// launcher returns the configured u2 process launcher. New always installs the
// ADB implementation; the fallback exists so a Device built outside New still
// reaches a real transport instead of a nil interface.
func (d *Device) launcher() u2Launcher {
	if d == nil {
		return nil
	}
	if d.u2 != nil {
		return d.u2
	}
	return &adbU2Launcher{device: d}
}

// serverProcess is the local adb shell that keeps one u2 app_process alive.
//
// The device process is the child of the device shell; the local adb process
// must stay running for the server's lifetime. Killing the local process closes
// the ADB shell channel and the device-side app_process sees EOF and exits.
type serverProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *boundedBuffer
	stderr *boundedBuffer
	// base is the JSON-RPC base URL captured at start. The ADB backend serves
	// one fixed host port for the whole process lifetime; a second backend may
	// publish a dynamic one here.
	base string

	done chan struct{}
	err  error

	mu     sync.Mutex
	closed bool
}

// startServerProcess launches the server shell. The returned process is owned
// by the Device and must be released by StopU2 (or the handle's Stop).
//
// The server must outlive the preparation call that started it: the caller's
// context is deliberately not attached to the process, because StopU2 owns the
// explicit lifetime.
func (d *Device) startServerProcess(_ context.Context, exe, remoteJarPath string) (*serverProcess, error) {
	command := "CLASSPATH=" + remoteJarPath + " app_process / " + u2MainClass
	runCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(runCtx, exe, d.adbArgs("shell", command)...)
	if len(d.testEnv) > 0 {
		cmd.Env = append(os.Environ(), d.testEnv...)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, newErr(CodeAvailability, "the server shell could not be started", nil)
	}
	outBuf := &boundedBuffer{limit: 64 << 10}
	errBuf := &boundedBuffer{limit: 64 << 10}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		_ = stdin.Close()
		return nil, execFailure(err, false)
	}
	process := &serverProcess{
		cmd: cmd, stdin: stdin, stdout: outBuf, stderr: errBuf,
		base: d.endpoint(),
		done: make(chan struct{}),
	}
	go func() {
		process.err = cmd.Wait()
		cancel()
		close(process.done)
	}()
	return process, nil
}

// String redacts the argv; only the process identity is ever logged.
func (p *serverProcess) String() string { return "u2-server-process" }

// Endpoint reports the JSON-RPC base URL this process serves. The ADB backend
// needs no bearer token.
func (p *serverProcess) Endpoint() (string, string) {
	if p == nil {
		return "", ""
	}
	return p.base, ""
}

// ExitStatus reports whether the process already ended and whether its startup
// diagnostics prove it cannot become ready: the documented "already registered"
// message or a bounded-output overflow. The exit error is readable only after
// the process ended.
func (p *serverProcess) ExitStatus() (exited, failedFast bool, err error) {
	if p == nil {
		return true, false, nil
	}
	select {
	case <-p.done:
		exited, err = true, p.err
	default:
	}
	diagnostics, overflow := p.stdout.snapshot()
	failedFast = overflow || bytes.Contains(diagnostics, []byte("already registered"))
	return exited, failedFast, err
}

// Stop closes stdin first so the device shell gets EOF and returns as soon as
// the local adb process exits. A process that does not exit within the bounded
// killAfter window is killed, then reaped.
func (p *serverProcess) Stop(killAfter time.Duration) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	stdin := p.stdin
	p.mu.Unlock()

	if stdin != nil {
		_ = stdin.Close()
	}
	select {
	case <-p.done:
		return
	case <-time.After(killAfter):
	}
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
	}
}

// waitReady polls the handle's endpoint until the server answers, the process
// proves it cannot start, or the deadline passes. Startup diagnostics are read
// only through the handle's locked snapshot and are never logged.
//
// A Shizuku handle owns a dynamic loopback port and bearer; that endpoint is
// the only address polled. The ADB backend keeps its static fallback.
func (d *Device) waitReady(ctx context.Context, handle u2Handle, deadline time.Duration) error {
	end := time.Now().Add(deadline)
	for {
		base, bearer := "", ""
		if handle != nil {
			base, bearer = handle.Endpoint()
		}
		if d.backend == backendShizuku {
			if base == "" {
				return newErr(CodeServerStart, "the u2 server published no endpoint", nil)
			}
			if _, err := d.shizukuSessionFor(ctx); err != nil {
				return err
			}
		} else if base == "" {
			base = d.endpoint()
		}
		if d.ping(ctx, d.client, base, bearer) {
			return nil
		}
		if handle != nil {
			if exited, failedFast, _ := handle.ExitStatus(); exited || failedFast {
				return newErr(CodeServerStart, "the u2 server exited during startup", nil)
			}
		}
		if time.Now().After(end) {
			return newErr(CodeServerStart, "the u2 server did not become ready in time", nil)
		}
		select {
		case <-ctx.Done():
			return contextError(ctx)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// EnsureU2 verifies the local JAR hash, stops any old u2 app_process, copies
// the fixed JAR when needed, starts the server and waits for /ping readiness.
// A started server must be stopped explicitly by StopU2.
func (d *Device) EnsureU2(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	if d.backend == backendShizuku {
		return d.ensureShizukuU2(ctx)
	}
	if err := contextError(ctx); err != nil {
		return err
	}
	started := time.Now()
	if _, err := verifyLocalJar(d.localJarPath); err != nil {
		d.logEvent(eventlog.Warn, "android.u2.artifact_rejected", eventlog.Str("code", CodeOf(err)))
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.server != nil {
		if exited, _, _ := d.server.ExitStatus(); !exited {
			if base, bearer := d.server.Endpoint(); d.ping(ctx, d.client, base, bearer) {
				d.logEvent(eventlog.Debug, "android.u2.ready", eventlog.Duration("ms", time.Since(started)))
				return nil
			}
			// A running shell whose endpoint does not answer is torn down and
			// restarted; the pinned client behaves the same and never retries
			// individual calls.
			d.stopServerLocked(ctx, 2*time.Second)
		} else {
			d.server = nil
		}
	}

	// Any old server (for example the Python service's) would keep serving old
	// code even after the JAR is replaced, so it is stopped before the push.
	if err := d.launcher().StopRemote(ctx, 3*time.Second); err != nil {
		return err
	}

	if err := d.ensurePinnedArtifact(ctx, u2Artifact(d.localJarPath, d.remoteJarPath)); err != nil {
		return err
	}

	handle, err := d.launcher().Start(ctx, d.remoteJarPath)
	if err != nil {
		return err
	}
	d.server = handle
	readyDeadline := 30 * time.Second
	if d.timeout > readyDeadline {
		readyDeadline = d.timeout
	}
	if err := d.waitReady(ctx, handle, readyDeadline); err != nil {
		handle.Stop(2 * time.Second)
		d.server = nil
		_ = d.launcher().StopRemote(ctx, 2*time.Second)
		d.logEvent(eventlog.Warn, "android.u2.start_failed",
			eventlog.Str("code", CodeOf(err)),
			eventlog.Duration("ms", time.Since(started)))
		return err
	}
	d.logEvent(eventlog.Info, "android.u2.started",
		eventlog.Int("count", 1),
		eventlog.Duration("ms", time.Since(started)))
	return nil
}

// StopU2 stops only this project's known u2 app_process pattern and waits
// (bounded) until the RPC port stops answering. The local handle, the device
// process and the port are separate facts: this call reports the first one, and
// a device check confirms the other two.
func (d *Device) StopU2(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	if d.backend == backendShizuku {
		return d.stopShizukuU2(ctx)
	}
	d.mu.Lock()
	stopped := d.stopServerLocked(ctx, 3*time.Second)
	remoteErr := d.launcher().StopRemote(ctx, 3*time.Second)
	d.mu.Unlock()
	if stopped {
		d.logEvent(eventlog.Info, "android.u2.stopped", eventlog.Int("count", 1))
	}
	if remoteErr != nil {
		return remoteErr
	}
	return nil
}

// stopServerLocked releases the local handle and waits (bounded) for its
// endpoint to stop answering. The caller holds mu. The bool reports whether a
// local handle was processed; it is not proof that the device process ended.
func (d *Device) stopServerLocked(ctx context.Context, killAfter time.Duration) bool {
	if d.server == nil {
		return false
	}
	base, bearer := d.server.Endpoint()
	d.server.Stop(killAfter)
	d.server = nil
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !d.ping(ctx, d.client, base, bearer) {
			return true
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(200 * time.Millisecond):
		}
	}
	return true
}
