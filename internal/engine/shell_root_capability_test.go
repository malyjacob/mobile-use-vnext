package engine

import (
	"context"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestShellRootCapabilityAllowsRootRequest proves that a root generation admits
// root=true and dispatches it into the root workspace domain.
func TestShellRootCapabilityAllowsRootRequest(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.device.setShellDone(exitedDone(0, 0, false))
	if !h.engine.SetDeviceGenerationReadyWithCapabilities(2, true, nil) {
		t.Fatal("root generation was not published")
	}
	result, apiErr := h.engine.Shell(context.Background(), "agent", "Psh", &protocol.ShellRequest{
		Reference: first.Observation.ID, Command: "id", Root: true,
	})
	if apiErr != nil {
		t.Fatalf("Shell: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted || result.Error != nil {
		t.Fatalf("result=%+v", result)
	}
	prepare, start, _, _, _, _ := h.device.shellCalls()
	if prepare != 1 || start != 1 {
		t.Fatalf("prepare=%d start=%d want one each", prepare, start)
	}
	h.device.shell.mu.Lock()
	scopes := append([]string(nil), h.device.shell.startScopes...)
	h.device.shell.mu.Unlock()
	if len(scopes) != 1 || scopes[0] != device.ShellScopeRoot {
		t.Fatalf("start scopes=%v want [root]", scopes)
	}
}

// TestShellRootWorkspaceIsFrozenForNonRootRequest proves that a root generation
// uses the root workspace even when the caller did not ask for root.
func TestShellRootWorkspaceIsFrozenForNonRootRequest(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.device.setShellDone(exitedDone(0, 0, false))
	var persistedDir string
	h.device.shell.mu.Lock()
	h.device.shell.prepareHook = func() {
		h.store.mu.Lock()
		if h.store.record != nil && h.store.record.Shell != nil {
			persistedDir = h.store.record.Shell.Dir
		}
		h.store.mu.Unlock()
	}
	h.device.shell.mu.Unlock()
	if !h.engine.SetDeviceGenerationReadyWithCapabilities(2, true, nil) {
		t.Fatal("root generation was not published")
	}
	result, apiErr := h.engine.Shell(context.Background(), "agent", "Psh",
		shellRequestFor(first.Observation, "id"))
	if apiErr != nil {
		t.Fatalf("Shell: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("result=%+v", result)
	}
	h.device.shell.mu.Lock()
	scopes := append([]string(nil), h.device.shell.startScopes...)
	h.device.shell.mu.Unlock()
	if len(scopes) != 1 || scopes[0] != device.ShellScopeRoot {
		t.Fatalf("start scopes=%v want [root] even for root=false", scopes)
	}
	if persistedDir != device.ShellScopeRoot {
		t.Fatalf("persisted shell dir=%q want root even for root=false", persistedDir)
	}
}

// TestShellNonRootGenerationUsesShellWorkspace keeps the shell domain selection
// for a generation without the root capability.
func TestShellNonRootGenerationUsesShellWorkspace(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.device.setShellDone(exitedDone(0, 0, false))
	if !h.engine.SetDeviceGenerationReadyWithCapabilities(2, false, nil) {
		t.Fatal("shell generation was not published")
	}
	if _, apiErr := h.engine.Shell(context.Background(), "agent", "Psh",
		shellRequestFor(first.Observation, "id")); apiErr != nil {
		t.Fatalf("Shell: %v", apiErr)
	}
	h.device.shell.mu.Lock()
	scopes := append([]string(nil), h.device.shell.startScopes...)
	h.device.shell.mu.Unlock()
	if len(scopes) != 1 || scopes[0] != device.ShellScopeShell {
		t.Fatalf("start scopes=%v want [shell]", scopes)
	}
}

// TestShellRootDeniedByExplicitNonRootCapability repeats the pre-dispatch
// rejection after a newer generation explicitly published rootAvailable=false.
func TestShellRootDeniedByExplicitNonRootCapability(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	if !h.engine.SetDeviceGenerationReadyWithCapabilities(2, false, nil) {
		t.Fatal("shell generation was not published")
	}
	result, _ := h.engine.Shell(context.Background(), "agent", "Psh", &protocol.ShellRequest{
		Reference: first.Observation.ID, Command: "id", Root: true,
	})
	if result.Outcome != OutcomeNotExecuted || result.Error == nil ||
		result.Error.Code != protocol.CodeRootUnavailable {
		t.Fatalf("result=%+v", result)
	}
	prepare, start, _, _, _, _ := h.device.shellCalls()
	if prepare != 0 || start != 0 {
		t.Fatalf("root denial dispatched: prepare=%d start=%d", prepare, start)
	}
	h.engine.mu.Lock()
	status := h.engine.observations[first.Observation.ID].Status
	h.engine.mu.Unlock()
	if status != ObservationReady {
		t.Fatalf("root denial consumed O: %s", status)
	}
}
