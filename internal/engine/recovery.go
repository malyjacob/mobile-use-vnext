package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// This file is the single source of every tool-result recovery projection.
// Every engine path supplies bounded facts snapshotted under e.mu to
// planRecovery, which is pure, total and O(1). Access-layer errors are planned
// by protocol.AccessRecovery instead.

// Shared controlled English message constants (contract.md, status.md, observe.md).
const (
	// Common admission (contract.md).
	msgFIFOWaitTimeout          = "Allow the current device work to finish before trying again."
	msgObsClaimedNoEvidence     = "Check the operation that claimed this observation before sending input."
	msgDeviceLocked             = "Ask the user to unlock the device."
	msgDeviceNotInteractive     = "Ask the user to wake the device."
	msgModeNotSelected          = "Ask the user to select a mode in the control app."
	msgStopUnavailable          = "Ask the user to restore the stop controls in the control app."
	msgControlUnavailable       = "Ask the user to check that the control app is running."
	msgLedgerCorrupt            = "Ask the user to check the service's recovery storage."
	msgExecAuthManual           = "Ask the user to check Shizuku and the control app's authorization."
	msgVirtualControlUI         = "Ask the user to move the control app off the virtual display."
	msgDeliveryUnavailable      = "Allow the current response to finish before requesting more data."
	msgStatusMissingRefFallback = "Check the intended session and reference before continuing."

	// Status (status.md).
	msgStatusOtherSession        = "Wait for the other session to finish before starting a new one."
	msgStatusWorkWaited          = "Allow the current work to finish before checking again."
	msgStatusRecoveryWaited      = "Allow service recovery to finish before checking again."
	msgStatusControlSyncUser     = "Ask the user to open the control app and check its service."
	msgStatusDeviceInitWaited    = "Allow the device connection to finish."
	msgStatusLedgerAdvancing     = "Allow storage recovery to finish."
	msgStatusLedgerUser          = "Ask the user to check storage availability and the control app's service."
	msgStatusShortWaitTransition = "Check device readiness again after the current transition."
	msgStatusUnknownOp           = "Verify the reference and the operation's effect before repeating it."
	msgStatusRunningWaited       = "Allow the operation to finish before checking again."
	msgStatusCleanupWaited       = "Check later if cleanup confirmation is needed."
	msgStatusVerifyPrevEffect    = "Verify the previous effect before attempting it again."
	msgStatusReplayWaitReplaced  = "Check readiness again after the current work or transition finishes."
	msgStatusObsNotFound         = "Check the intended session and observation reference."

	// Observe / shared image missing (observe.md).
	msgObserveCrossSession      = "This captures the current session, which may differ from the original one."
	msgReadOnlyImage            = "Inspect the returned image. Obtain a ready observation before sending input."
	msgTreeVisualInspect        = "Inspect the screen visually. Input requires a ready observation."
	msgImageBudgetSmallerRegion = "Use snap with a smaller region if visual evidence is needed."

	// Access contract mismatch (transport.md).
	msgContractMismatch = "Ask the user to update the client and service to matching contract versions."
)

// Internal reference-kind markers kept for operationState.Reference only.
const (
	opRefO = "O"
	opRefP = "P"
)

// planRecovery maps one bounded recoveryFacts snapshot to its single recovery
// projection, or nil when recovery should be omitted.
//
// It is a variable only so reverse-control tests can prove that the engine
// derives the projection here and nowhere else. Production never reassigns it.
var planRecovery = planRecoveryFor

func planRecoveryFor(f recoveryFacts) *protocol.Recovery {
	if f.Tool == "diagnose" {
		return nil
	}
	if f.Tool == "status" {
		return finalizeRecovery(f, planStatusRecovery(f))
	}
	if f.Tool == "inspect" {
		return finalizeRecovery(f, planInspectRecovery(f))
	}
	return finalizeRecovery(f, planToolRecovery(f))
}

// planToolRecovery dispatches to the owning tool's pure planner. It is called
// directly for first responses / duplicate P and indirectly by status(P) Rule 7.
func planToolRecovery(f recoveryFacts) *protocol.Recovery {
	if f.Tool == "diagnose" {
		return nil
	}
	if f.ErrorCode == protocol.CodeContractMismatch {
		return recU(msgContractMismatch)
	}
	switch f.Tool {
	case "start":
		return planStartRecovery(f)
	case "keepalive":
		return planKeepaliveRecovery(f)
	case "end":
		return planEndRecovery(f)
	case "notify":
		return planNotifyRecovery(f)
	case "shell":
		return planShellRecovery(f)
	case "observe":
		return planObserveRecovery(f)
	case "inspect":
		return planInspectRecovery(f)
	case "wait_for":
		return planWaitForRecovery(f)
	case WorkSnap:
		return planSnapRecovery(f)
	case WorkWatch:
		return planWatchRecovery(f)
	case "act":
		return planActRecovery(f)
	case appTool:
		return planAppRecovery(f)
	default:
		return nil
	}
}

// finalizeRecovery enforces contract.md's closed validity, image-capability,
// and status anti-loop invariants in one place.
func finalizeRecovery(f recoveryFacts, r *protocol.Recovery) *protocol.Recovery {
	if r == nil {
		return nil
	}
	// Never emit snap when image capability is known unavailable.
	if r.Call != nil && r.Call.Tool == "snap" && f.ImageCapUnavailable {
		if f.LiveDeviceUnavailable {
			return recW(f, "")
		}
		return nil
	}
	// Enforce status anti-loop rules (status.md §等待算法 item 6).
	if f.ViaStatus || f.Tool == "status" {
		if f.StatusWaited && isWaitingStatusRecovery(r) {
			return recC(msgStatusReplayWaitReplaced)
		}
		if r.Call != nil && r.Call.Tool == "status" {
			if f.StatusView == "self" && r.Call.Arguments.Reference == "" && r.Call.Arguments.WaitMS == nil {
				// Forbid immediate S -> S.
				if r.Message != "" {
					return recC(r.Message)
				}
				return recC(msgStatusMissingRefFallback)
			}
			if f.StatusView == "operation" && f.OpID != "" &&
				r.Call.Arguments.Reference == f.OpID && r.Call.Arguments.WaitMS == nil {
				// Forbid P(x) -> P(x).
				if r.Message != "" {
					return recC(r.Message)
				}
				return recC(msgStatusMissingRefFallback)
			}
		}
	}
	if !protocol.ValidRecovery(r) {
		return nil
	}
	return r
}

// isWaitingStatusRecovery reports whether r is a W or B(x) waiting status call.
func isWaitingStatusRecovery(r *protocol.Recovery) bool {
	return r != nil && r.Action == protocol.RecoveryActionCheck &&
		r.Call != nil && r.Call.Tool == "status" && r.Call.Arguments.WaitMS != nil
}

// --- Safe controlled constructors ---

func recT() *protocol.Recovery {
	return protocol.RecoveryStop("")
}

func recC(msg string) *protocol.Recovery {
	return protocol.RecoveryCheckMessage(msg)
}

func recR(msg string) *protocol.Recovery {
	return protocol.RecoveryRevise(msg)
}

func recU(msg string) *protocol.Recovery {
	return protocol.RecoveryUser(msg)
}

func recS(f recoveryFacts, msg string) *protocol.Recovery {
	if (f.ViaStatus || f.Tool == "status") && f.StatusView == "self" {
		if msg != "" {
			return recC(msg)
		}
		return recC(msgStatusMissingRefFallback)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), msg)
}

func recW(f recoveryFacts, msg string) *protocol.Recovery {
	if (f.ViaStatus || f.Tool == "status") && f.StatusWaited {
		if msg != "" {
			return recC(msg)
		}
		return recC(msgStatusReplayWaitReplaced)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), msg)
}

func recP(f recoveryFacts, opID, msg string) *protocol.Recovery {
	if !protocol.ValidOperationReference(opID) {
		return recC(msgStatusUnknownOp)
	}
	if (f.ViaStatus || f.Tool == "status") && f.StatusView == "operation" && f.OpID == opID {
		if msg != "" {
			return recC(msg)
		}
		return recC(msgStatusMissingRefFallback)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOp(opID), msg)
}

func recB(f recoveryFacts, opID, msg string) *protocol.Recovery {
	if !protocol.ValidOperationReference(opID) {
		return recC(msgStatusUnknownOp)
	}
	if (f.ViaStatus || f.Tool == "status") && f.StatusWaited {
		if msg != "" {
			return recC(msg)
		}
		return recC(msgStatusReplayWaitReplaced)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait(opID), msg)
}

func recO(f recoveryFacts, opID, msg string) *protocol.Recovery {
	if f.OrigSessionStop {
		return recT()
	}
	if !protocol.ValidOperationReference(opID) {
		return missingRefFallback(f)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(opID), msg)
}

func recF(f recoveryFacts, ref, msg string) *protocol.Recovery {
	if f.OrigSessionStop {
		return recT()
	}
	if f.ImageCapUnavailable {
		if f.LiveDeviceUnavailable {
			return recW(f, "")
		}
		return nil
	}
	if !protocol.ValidReferenceID(ref) {
		return missingRefFallback(f)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallSnap(ref), msg)
}

func recL(f recoveryFacts, opID, msg string) *protocol.Recovery {
	if f.OrigSessionStop {
		return recT()
	}
	if !protocol.ValidOperationReference(opID) {
		return missingRefFallback(f)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallAppList(opID, protocol.AppScopeSession), msg)
}

func recLP(f recoveryFacts, opID, msg string) *protocol.Recovery {
	if f.OrigSessionStop {
		return recT()
	}
	if !protocol.ValidOperationReference(opID) {
		return missingRefFallback(f)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallAppList(opID, protocol.AppScopePrimary), msg)
}

func recFind(msg string) *protocol.Recovery {
	return protocol.RecoveryCheckCall(protocol.RecoveryCallAppFind(), msg)
}

// missingRefFallback applies contract.md line 41: O/F/L/LP without a valid
// resolvable reference degrades to S, or on status to the fixed C message.
func missingRefFallback(f recoveryFacts) *protocol.Recovery {
	if f.ViaStatus || f.Tool == "status" {
		return recC(msgStatusMissingRefFallback)
	}
	return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), "")
}

// --- Shared decision tables (contract.md & observe.md) ---

// planCommonStop checks contract.md §组合顺序 step 2.
func planCommonStop(f recoveryFacts) *protocol.Recovery {
	if f.OrigSessionStop {
		return recT()
	}
	return nil
}

// planCommonAdmission implements contract.md §共用准入表.
// inputTool indicates whether observation_expired / retired / no_ready should
// emit O(s) (true for act and mutating app tools).
func planCommonAdmission(f recoveryFacts, inputTool bool) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	code := f.ErrorCode
	if code == "" {
		return nil
	}
	// FIFO wait timeout takes precedence over general device_busy.
	if code == protocol.CodeDeviceBusy && (f.Rec.FIFOTimedOut || f.ErrorReason == "queue_timeout") {
		return recC(msgFIFOWaitTimeout)
	}
	switch code {
	case protocol.CodeDeviceBusy:
		if f.BlockingWorkOpID != "" {
			return recB(f, f.BlockingWorkOpID, "")
		}
		return recW(f, "")

	case protocol.CodeSessionExpired, protocol.CodeSessionEnded, protocol.CodeSessionNotFound:
		return recS(f, "")

	case protocol.CodeObservationGone, protocol.CodeOperationUnknown, protocol.CodeOperationNotFound,
		protocol.CodeRequestClosed, protocol.CodeReferenceNoSession:
		return recS(f, "")

	case protocol.CodeObservationExpired, protocol.CodeObservationRetired, protocol.CodeNoReadyObservation:
		if inputTool {
			return recO(f, f.ObserveTargetP, "")
		}
		return recS(f, "")

	case protocol.CodeObservationClaimed:
		if f.ClaimingOpID != "" {
			return recB(f, f.ClaimingOpID, "")
		}
		return recC(msgObsClaimedNoEvidence)

	case protocol.CodeDeviceLocked:
		return recU(msgDeviceLocked)
	case protocol.CodeDeviceNotAwake:
		return recU(msgDeviceNotInteractive)
	case protocol.CodeModeNotSelected:
		return recU(msgModeNotSelected)
	case protocol.CodeStopUnavailable:
		return recU(msgStopUnavailable)
	case protocol.CodeControlUnavailable:
		return recU(msgControlUnavailable)
	case "ledger_corrupt":
		return recU(msgLedgerCorrupt)
	case protocol.CodeControlUI:
		return recU(msgVirtualControlUI)
	case protocol.CodeDeliveryUnavailable:
		return recC(msgDeliveryUnavailable)
	case protocol.CodeDeviceUnavailable:
		if f.LiveManualExecAuth {
			return recU(msgExecAuthManual)
		}
		return recW(f, "")
	case "ledger_unavailable", protocol.CodeRecovering, "recovery_pending",
		"control_sync_pending", "shell_pending":
		return recW(f, "")
	}
	return nil
}

// planImageMissing implements observe.md §共用图片缺失表 for operations that
// requested an image, published a new O, and have no higher-priority issue.
func planImageMissing(f recoveryFacts) *protocol.Recovery {
	if !f.Rec.ImageRequested || f.Rec.ImageErrorCode == "" {
		return nil
	}
	// On replay or when no new O was published, do not invent o.
	if f.Replay || f.DeliveredNewO == "" {
		if f.Rec.ObsErrorCode == protocol.CodeDisplayUnavailable {
			return recS(f, "")
		}
		return nil
	}
	switch f.Rec.ImageErrorCode {
	case protocol.CodeImageStale:
		return recF(f, f.DeliveredNewO, "")
	case protocol.CodeImageCapture:
		if f.Rec.ImageErrorSource == imgErrPathConfirmed {
			return recF(f, f.DeliveredNewO, "")
		}
		return nil
	case protocol.CodeImageTooLarge:
		if f.Rec.ImageErrorSource == imgErrOutputBudget {
			return recR(msgImageBudgetSmallerRegion)
		}
		return nil
	case protocol.CodeImageEncode:
		return nil
	case protocol.CodeDisplayUnavailable:
		return recS(f, "")
	}
	return nil
}

// isSessionEndCode reports the wire codes stating the original session is over,
// expired or revoked.
func isSessionEndCode(code string) bool {
	switch code {
	case protocol.CodeSessionEnded, protocol.CodeSessionExpired, protocol.CodeStopped:
		return true
	}
	return false
}

// referenceKind classifies an admitted reference by its first byte.
func referenceKind(reference string) string {
	if len(reference) == 0 {
		return ""
	}
	switch reference[0] {
	case 'O':
		return opRefO
	case 'P':
		return opRefP
	}
	return ""
}

// hasWarning reports whether f.Warnings contains code.
func hasWarning(f recoveryFacts, code string) bool {
	for _, w := range f.Warnings {
		if w == code {
			return true
		}
	}
	return false
}

// isActToolTargetObsRef returns true if f represents a session-producing tool
// eligible for status(P) Rule 8 (normal completion expected to deliver O).
func isObsDeliveringOperation(tool, appKind string) bool {
	switch tool {
	case "start", "observe", "wait_for", "act":
		return true
	case appTool:
		switch appKind {
		case protocol.AppKindOpen, protocol.AppKindClaim, protocol.AppKindHandoff,
			protocol.AppKindClose, protocol.AppKindKill:
			return true
		}
	}
	return false
}
