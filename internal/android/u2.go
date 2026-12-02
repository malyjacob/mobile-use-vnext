package android

import (
	"context"
	"time"
)

// u2Launcher starts and stops the one long-lived uiautomator process this
// project owns.
//
// The bridge implementation supplies its own process carrier; the lifecycle in
// EnsureU2/StopU2 stays one code path.
type u2Launcher interface {
	// Start launches one server process for the given fixed device JAR path.
	Start(ctx context.Context, remoteJarPath string) (u2Handle, error)
	// StopRemote kills only this project's known server process pattern. It
	// reports only what the clean-up command proved.
	StopRemote(ctx context.Context, timeout time.Duration) error
}

// u2Handle is one started uiautomator process.
//
// Endpoint is where its JSON-RPC answers; the Shizuku backend publishes a
// dynamic loopback port together with a bearer token. ExitStatus separates
// "already ended" from "proved it cannot become ready while still running".
// Stop requests the same-generation stop and reaps the local handle.
type u2Handle interface {
	Endpoint() (baseURL, bearerToken string)
	ExitStatus() (exited, failedFast bool, err error)
	Stop(killAfter time.Duration)
}

// launcher returns the configured u2 process launcher. NewShizuku always
// installs the bridge implementation; the fallback keeps a Device built outside
// it working.
func (d *Device) launcher() u2Launcher {
	if d == nil {
		return nil
	}
	if d.u2 != nil {
		return d.u2
	}
	return &shizukuU2Launcher{device: d}
}

// EnsureU2 verifies the local JAR hash, stops any old u2 app_process, copies
// the fixed JAR when needed, starts the server and waits for /ping readiness.
// A started server must be stopped explicitly by StopU2.
func (d *Device) EnsureU2(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	return d.ensureShizukuU2(ctx)
}

// StopU2 stops only this project's known u2 app_process pattern and waits
// (bounded) until the RPC port stops answering. The local handle, the device
// process and the port are separate facts: this call reports the first one, and
// a device check confirms the other two.
func (d *Device) StopU2(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	return d.stopShizukuU2(ctx)
}
