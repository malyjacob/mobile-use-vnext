package engine

import (
	"context"
	"sync"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// fakeShellHooks is the controllable managed-runner behavior of the engine
// fake. It is a separate value so the base fake stays readable.
type fakeShellHooks struct {
	mu sync.Mutex

	prepareErr   error
	prepareCalls int
	commands     [][]byte
	prepareHook  func()

	startErr      error
	start         device.ShellStart
	startCalls    int
	startScopes   []string
	startDeadline []time.Duration

	inspectErr   error
	inspectCalls int
	// inspectHook runs before one InspectManagedShell snapshot is built, outside
	// the fake lock, so a test can deliver a late receipt or hold the read. The
	// call number starts at 1.
	inspectHook func(call int)
	hasStart    bool
	startInfo   device.ShellStart
	alive       bool
	liveness    device.ShellLiveness
	hasDone     bool
	done        device.ShellDone

	output        []byte
	outputErr     error
	readCalls     int
	inspectScopes []string

	terminate        device.ShellTermination
	terminateErr     error
	terminateCalls   int
	terminateReasons []string
	terminateGate    <-chan struct{}

	removeErr   error
	removeCalls int
	runIDs      []string
}

// defaultStartIdentity is a stable runner identity for the common case.
func defaultShellStart() device.ShellStart {
	return device.ShellStart{
		HasIdentity: true, PID: 4242, PGID: 4242, StartTicks: 99, BootID: "boot-test",
	}
}

func (f *fakeDevice) PrepareManagedShell(ctx context.Context, runID string, command []byte, scope string) error {
	f.shell.mu.Lock()
	f.shell.prepareCalls++
	f.shell.commands = append(f.shell.commands, append([]byte(nil), command...))
	f.shell.runIDs = append(f.shell.runIDs, runID)
	err := f.shell.prepareErr
	hook := f.shell.prepareHook
	f.shell.mu.Unlock()
	if hook != nil {
		hook()
	}
	return err
}

func (f *fakeDevice) StartManagedShell(ctx context.Context, runID string, scope string,
	deadline time.Duration) (device.ShellStart, error) {
	f.shell.mu.Lock()
	defer f.shell.mu.Unlock()
	f.shell.startCalls++
	f.shell.startScopes = append(f.shell.startScopes, scope)
	f.shell.startDeadline = append(f.shell.startDeadline, deadline)
	if f.shell.startErr != nil {
		return device.ShellStart{}, f.shell.startErr
	}
	start := f.shell.start
	if !start.HasIdentity {
		start = defaultShellStart()
	}
	f.shell.hasStart = true
	f.shell.startInfo = start
	f.shell.alive = true
	return start, nil
}

func (f *fakeDevice) InspectManagedShell(ctx context.Context, runID string, scope string) (device.ShellSnapshot, error) {
	f.shell.mu.Lock()
	hook := f.shell.inspectHook
	f.shell.inspectCalls++
	call := f.shell.inspectCalls
	f.shell.inspectScopes = append(f.shell.inspectScopes, scope)
	f.shell.mu.Unlock()
	if hook != nil {
		hook(call)
	}
	f.shell.mu.Lock()
	if f.shell.inspectErr != nil {
		err := f.shell.inspectErr
		f.shell.mu.Unlock()
		return device.ShellSnapshot{}, err
	}
	alive := f.shell.alive && f.shell.hasStart
	liveness := f.shell.liveness
	if liveness == "" {
		if alive {
			liveness = device.ShellLivenessAlive
		} else {
			liveness = device.ShellLivenessGone
		}
	}
	snapshot := device.ShellSnapshot{
		HasStart: f.shell.hasStart, Start: f.shell.startInfo,
		HasDone: f.shell.hasDone, Done: f.shell.done,
		Alive:    alive,
		Liveness: liveness,
	}
	f.shell.mu.Unlock()
	return snapshot, nil
}

func (f *fakeDevice) ReadManagedShellOutput(ctx context.Context, runID string, scope string) ([]byte, error) {
	f.shell.mu.Lock()
	defer f.shell.mu.Unlock()
	f.shell.readCalls++
	if f.shell.outputErr != nil {
		return nil, f.shell.outputErr
	}
	return append([]byte(nil), f.shell.output...), nil
}

func (f *fakeDevice) TerminateManagedShell(ctx context.Context, runID string, scope string,
	reason string) (device.ShellTermination, error) {
	f.shell.mu.Lock()
	f.shell.terminateCalls++
	f.shell.terminateReasons = append(f.shell.terminateReasons, reason)
	gate := f.shell.terminateGate
	f.shell.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return device.ShellTermination{Unknown: true}, ctx.Err()
		}
	}
	f.shell.mu.Lock()
	defer f.shell.mu.Unlock()
	if f.shell.terminateErr != nil {
		return device.ShellTermination{Unknown: true}, f.shell.terminateErr
	}
	return f.shell.terminate, nil
}

func (f *fakeDevice) RemoveManagedShell(ctx context.Context, runID string, scope string) error {
	f.shell.mu.Lock()
	defer f.shell.mu.Unlock()
	f.shell.removeCalls++
	return f.shell.removeErr
}

// ---------------------------------------------------------------- helpers

func (f *fakeDevice) setShellDone(done device.ShellDone) {
	f.shell.mu.Lock()
	defer f.shell.mu.Unlock()
	f.shell.hasDone, f.shell.done = true, done
}

func (f *fakeDevice) shellCalls() (prepare, start, inspect, read, terminate, remove int) {
	f.shell.mu.Lock()
	defer f.shell.mu.Unlock()
	return f.shell.prepareCalls, f.shell.startCalls, f.shell.inspectCalls,
		f.shell.readCalls, f.shell.terminateCalls, f.shell.removeCalls
}

func (f *fakeDevice) lastShellCommand() []byte {
	f.shell.mu.Lock()
	defer f.shell.mu.Unlock()
	if len(f.shell.commands) == 0 {
		return nil
	}
	return append([]byte(nil), f.shell.commands[len(f.shell.commands)-1]...)
}

func exitedDone(code int, bytes int, truncated bool) device.ShellDone {
	return device.ShellDone{
		Reason: terminationExited, ExitCode: &code,
		Bytes: bytes, HasBytes: true, Truncated: &truncated,
	}
}
