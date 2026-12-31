package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Controlled sub-reason enumerations recorded on operationState.rec when the
// wire error code alone cannot distinguish two branches in the recovery tables.
// Every value is a closed internal constant; no raw error string, tree, image,
// user text, command or credential is ever stored here.
const (
	// Start failure sub-reasons (start.md).
	startReasonPrimaryDisplayMissing = "primary_display_missing"
	startReasonLogicalSizeFailed     = "logical_size_failed"
	startReasonPreCreateLedgerFailed = "pre_create_ledger_failed"
	startReasonCreateNotDispatched   = "create_not_dispatched"
	startReasonFirstObsControlUI     = "first_obs_control_ui"
	startReasonFirstObsEnded         = "first_obs_ended"

	// Image error sub-sources (observe.md / snap.md / watch.md).
	imgErrOutputBudget  = "output_budget"
	imgErrSourceLimit   = "source_limit"
	imgErrPathConfirmed = "path_confirmed"

	// Snap selection kinds (snap.md).
	snapKindFull       = "full"
	snapKindPreset     = "preset"
	snapKindRect       = "rect"
	snapKindNode       = "node"
	snapKindStrictNode = "strict_node"

	// Snap failure sub-reasons (snap.md).
	snapReasonDecoratedStrict = "decorated_strict"
	snapReasonMissingBounds   = "missing_bounds"
	snapReasonGeometryChanged = "geometry_changed"
	snapReasonDisplayConflict = "display_conflict"
	snapReasonOutputTooLarge  = "output_too_large"

	// Watch failure sub-reasons (watch.md).
	watchReasonGeometryChanged          = "geometry_changed"
	watchReasonSingleFrameTimeout       = "single_frame_timeout"
	watchReasonOutputTooLargeShrinkable = "output_too_large_shrinkable"
)

// opRecoveryRecord stores only bounded scalar, enum and validated-ID facts on
// operationState so first responses, duplicate P replays, status(P) and frozen
// terminals can recompute recovery from live engine state without storing trees,
// images, candidates or raw strings.
type opRecoveryRecord struct {
	RequestRef                     string
	ActAction                      string
	OrigSessionEpoch               int64
	ImageRequested                 bool
	HasPublishedObs                bool
	PublishedObsID                 string
	ObsErrorCode                   string
	ImageErrorCode                 string
	ImageErrorSource               string
	WaitEmptyTree                  bool
	WaitHadValidSample             bool
	FIFOTimedOut                   bool
	SnapSelectionKind              string
	SnapFailureReason              string
	WatchFailureReason             string
	StartFailureReason             string
	ActStaticSubmitFailed          bool
	ActKeyForegroundUnknown        bool
	AppTargetControlUI             bool
	AppListDeviceBarrier           bool
	AppMoveDispatched              bool
	AppMoveNotDispatched           bool
	AppCloseCapacityLimit          bool
	Dispatched                     bool
	BlockingOpID                   string
	StoppedByUser                  bool
	SessionEndedNonStop            bool
	RequestClosedProvenNotAdmitted bool
	EndHadPriorSession             bool
}

// statusWaitMeta passes bounded wait execution facts from status(wait_ms>0)
// into the pure status recovery planner.
type statusWaitMeta struct {
	Waited    bool
	WaitMS    int
	Elapsed   time.Duration
	Exhausted bool
	Changed   bool
}

// recoveryFacts is the complete, side-effect-free input of planRecovery. It is
// snapshotted once under e.mu using only O(1) memory reads and never reads the
// device, ledger, disk or clock directly.
type recoveryFacts struct {
	// View context.
	Tool                string
	OrigTool            string // original op.Kind even when Tool=="status"
	AppKind             string
	ActAction           string
	Replay              bool
	ViaStatus           bool
	StatusView          string // "self", "operation", "observation"
	StatusWaited        bool
	StatusWaitMS        int
	StatusElapsed       time.Duration
	StatusWaitExhausted bool
	StatusChanged       bool

	// Operation identity and terminal facts.
	OpID                     string
	OpFound                  bool
	OpState                  string
	Phase                    string
	Outcome                  string
	ErrorCode                string
	ErrorReason              string
	ErrorStage               string
	Claimed                  bool
	Dispatched               bool
	RequestClosed            bool
	RequestClosedNotAdmitted bool
	DeliveredNewO            string
	DeliveredNewOEffective   bool
	DeliveredImage           bool
	DeliveredReadOnlyImage   bool
	HasObservation           bool

	// Persisted bounded operation facts.
	Rec                 opRecoveryRecord
	Warnings            []string
	TextInputWrite      string
	TextInputSubmit     string
	TextFocusDispatch   string
	TextWriteDispatch   string
	TextSubmitDispatch  string
	WaitCondition       string
	WaitRequested       bool
	ActWatchRequested   bool
	ActWatchFailed      bool
	AppCloseIncomplete  bool
	AppKillHasRemaining bool

	// Live engine state snapshot.
	Agent                  string
	CanStart               bool
	BlockingCode           string
	SessionExists          bool
	SessionOwnAgent        bool
	SessionActive          bool
	SessionStarting        bool
	SessionStartOpID       string
	SessionStartOpRunning  bool
	OrigSessionLive        bool
	OrigSessionEnded       bool
	OrigSessionReason      string
	OrigSessionStop        bool
	OrigSessionHadSession  bool
	LiveUserStop           bool
	ObserveTargetP         string
	SnapTargetRef          string
	HasCurrentEffectiveO   bool
	CurrentEffectiveOID    string
	CurrentOIsNewerOrSame  bool
	RequestOEffective      bool
	AnyInFlightWorkOrClaim bool
	BlockingWorkOpID       string
	ClaimingOpID           string
	CleanupState           string
	CleanupPendingOpID     string
	ImageCapUnavailable    bool

	// Live readiness and blocker breakdown.
	LiveLedgerCorrupt      bool
	LiveLedgerUnavailable  bool
	LiveLedgerAdvancing    bool
	LiveRecovering         bool
	LiveControlSyncPending bool
	LiveDeviceUnavailable  bool
	LiveDeviceInitializing bool
	LiveDeviceLocked       bool
	LiveDeviceNotAwake     bool
	LiveModeNotSelected    bool
	LiveStopUnavailable    bool
	LiveControlUnavailable bool
	LiveVirtualControlUI   bool
	LiveShellPending       bool
	LiveWorkBusy           bool
	LiveManualExecAuth     bool

	// status(O) facts.
	ObsFound          bool
	ObsState          string
	ObsSessionActive  bool
	ObsSessionEnded   bool
	ObsSessionReason  string
	ObsSessionStop    bool
	ObsCleanupPending bool
	ObsCleanupOpID    string

	// inspect facts (no op).
	InspectScope string // "tree", "target", "ref"
}

// isUserStopReason reports session end reasons that represent a confirmed user
// STOP or active mode switch revocation.
func isUserStopReason(reason string) bool {
	switch reason {
	case "user_stop", "mode_switch", "mode_changed", "user_mode_switch":
		return true
	}
	return false
}

// isKnownNonStopReason reports session end reasons that must never be
// misclassified as user STOP.
func isKnownNonStopReason(reason string) bool {
	switch reason {
	case "lease_expired", "client_end", "display_lost", "device_disconnected",
		"transport_lost", "service_shutdown", "app_restarted",
		"ledger_unavailable", "display_helper_failed", "display_create_unconfirmed",
		"primary_unavailable", "control_ui_on_virtual_display", "stale_screen",
		"display_unavailable", "service_restarted":
		return true
	}
	return false
}

// isEffectiveObsLocked verifies all conditions of an effective O in contract.md:
// live active session, same agent, epoch, display ID and generation, e.current,
// ready, before input deadline and not revoked. The caller holds e.mu.
func (e *Engine) isEffectiveObsLocked(obs *observationState, agent string, now time.Time) bool {
	if obs == nil || e.session == nil || e.current == nil || e.current != obs {
		return false
	}
	s := e.session
	if s.State != SessionActive || s.Agent != agent || !e.liveSessionBeforeDeadlineLocked(s, now) {
		return false
	}
	if e.shuttingDown || e.app.StopPending != nil || e.stopPendingLocked() {
		return false
	}
	if s.AppInstanceID != e.app.InstanceID || s.Mode != e.app.Mode || s.ModeGeneration != e.app.ModeGeneration {
		return false
	}
	if obs.Agent != agent || obs.SessionEpoch != s.Epoch || obs.Origin != s.Origin {
		return false
	}
	if obs.DisplayID != s.Display.ID || obs.DisplayGeneration != s.Display.Generation {
		return false
	}
	if obs.Status != ObservationReady || !now.Before(obs.ActionableUntil) {
		return false
	}
	return true
}

// resolvableSessionOpLocked returns a valid resolvable P ID for the given live
// active session and agent, preferring session.Origin and falling back to
// fallbackOpID only when that operation is still retained and bound to the same
// session and agent. The caller holds e.mu.
func (e *Engine) resolvableSessionOpLocked(session *sessionState, agent, fallbackOpID string) string {
	if session == nil || session.Agent != agent {
		return ""
	}
	if protocol.ValidOperationReference(session.Origin) {
		if op := e.operations[session.Origin]; op != nil && op.Agent == agent && op.SessionOrigin == session.Origin {
			return session.Origin
		}
	}
	if protocol.ValidOperationReference(fallbackOpID) {
		if op := e.operations[fallbackOpID]; op != nil && op.Agent == agent && op.SessionOrigin == session.Origin {
			return fallbackOpID
		}
	}
	return ""
}

// resolvableSnapRefLocked returns a valid resolvable reference for F(s):
// preferring session.Origin, then fallbackOpID, then a still-retained
// same-session request O. The caller holds e.mu.
func (e *Engine) resolvableSnapRefLocked(session *sessionState, agent, fallbackOpID, requestRef string) string {
	if p := e.resolvableSessionOpLocked(session, agent, fallbackOpID); p != "" {
		return p
	}
	if session != nil && protocol.ValidObservationReference(requestRef) {
		if obs := e.observations[requestRef]; obs != nil && obs.Agent == agent && obs.SessionEpoch == session.Epoch && obs.Origin == session.Origin {
			return requestRef
		}
	}
	return ""
}

// resolvableCleanupOpLocked returns a valid P ID owned by agent that still
// resolves to the session's pending cleanup. The caller holds e.mu.
func (e *Engine) resolvableCleanupOpLocked(session *sessionState, agent, preferredOpID string) string {
	if session == nil || session.Agent != agent {
		return ""
	}
	if protocol.ValidOperationReference(preferredOpID) {
		if op := e.operations[preferredOpID]; op != nil && op.Agent == agent &&
			(op.SessionOrigin == session.Origin || op.Kind == "end") {
			return preferredOpID
		}
	}
	if protocol.ValidOperationReference(session.Origin) {
		if op := e.operations[session.Origin]; op != nil && op.Agent == agent && op.SessionOrigin == session.Origin {
			return session.Origin
		}
	}
	return ""
}

// liveBlockingWorkOpLocked returns the running work operation ID only when it
// is proven to belong to agent and is still actively running. The caller holds e.mu.
func (e *Engine) liveBlockingWorkOpLocked(agent, excludeOpID string, now time.Time) string {
	if e.work == nil || workBeyondHandover(e.work, now) {
		return ""
	}
	if e.work.Agent != agent || e.work.OperationID == "" || e.work.OperationID == excludeOpID {
		return ""
	}
	op := e.operations[e.work.OperationID]
	if op == nil || op.Agent != agent || op.State != OperationRunning {
		return ""
	}
	if !protocol.ValidOperationReference(op.ID) {
		return ""
	}
	return op.ID
}

// claimingRunningOpLocked returns the claiming P ID for an observation only
// when agent, observation record, claim link, and running operation state are
// all proven. The caller holds e.mu.
func (e *Engine) claimingRunningOpLocked(agent, obsID string) string {
	if !protocol.ValidObservationReference(obsID) {
		return ""
	}
	obs := e.observations[obsID]
	if obs == nil || obs.Agent != agent || obs.Status != ObservationClaimed {
		return ""
	}
	if !protocol.ValidOperationReference(obs.ClaimedBy) {
		return ""
	}
	claimer := e.operations[obs.ClaimedBy]
	if claimer == nil || claimer.Agent != agent || claimer.State != OperationRunning {
		return ""
	}
	if claimer.SessionOrigin != "" && obs.Origin != "" && claimer.SessionOrigin != obs.Origin {
		return ""
	}
	return claimer.ID
}

// fillLiveFactsLocked populates the live engine snapshot portion of f.
// The caller holds e.mu.
func (e *Engine) fillLiveFactsLocked(f *recoveryFacts, agent string, now time.Time) {
	f.Agent = agent
	canStart, blocking := e.canStartLocked(now)
	f.CanStart = canStart
	f.BlockingCode = blocking

	f.LiveUserStop = e.app.StopPending != nil || e.stopPendingLocked()
	f.LiveLedgerCorrupt = e.blockedReason == "ledger_corrupt"
	f.LiveLedgerUnavailable = e.blockedReason == "ledger_unavailable" || e.ledgerUnsafe ||
		(e.ui != nil && e.ui.record.State != uiStateMayDispatch && !e.ui.durable)
	e.persistScheduleMu.Lock()
	persistAdvancing := e.persistRunning || e.persistRequested
	e.persistScheduleMu.Unlock()
	f.LiveLedgerAdvancing = persistAdvancing ||
		(e.ui != nil && e.ui.saving) || e.recoveryRunning
	f.LiveRecovering = e.recovering || e.recovery != nil
	f.LiveControlSyncPending = e.app.LastSync.IsZero()
	f.LiveDeviceUnavailable = !e.deviceReady || e.deviceDisconnectedLocked()
	f.LiveDeviceInitializing = f.LiveDeviceUnavailable && (e.recoveryLoading || e.recoveryRunning)
	f.LiveControlUnavailable = !f.LiveControlSyncPending && !e.appFreshLocked(now)
	if !f.LiveControlSyncPending && !f.LiveControlUnavailable {
		f.LiveStopUnavailable = !e.app.Background || !e.app.Notifications || !e.app.StopReady
		f.LiveModeNotSelected = !e.app.ModeReady || (e.app.Mode != "virtual" && e.app.Mode != "primary")
		f.LiveDeviceNotAwake = e.app.Power != nil && !*e.app.Power
		f.LiveDeviceLocked = e.app.Keyguard != nil && *e.app.Keyguard
	}
	f.LiveShellPending = e.session != nil && e.session.State != SessionEnded && e.shellBarrierLocked(e.shell, now)
	f.LiveWorkBusy = e.install.held || e.readFIFO.busy() || (e.work != nil && !workBeyondHandover(e.work, now))
	f.ImageCapUnavailable = e.imaging == nil

	if e.session != nil && e.session.State != SessionEnded {
		f.SessionExists = true
		f.SessionOwnAgent = e.session.Agent == agent
		f.SessionStarting = e.session.State == SessionStarting
		f.SessionActive = e.session.State == SessionActive && e.liveSessionBeforeDeadlineLocked(e.session, now)
		if f.SessionOwnAgent {
			if op := e.operations[e.session.Origin]; op != nil && op.Agent == agent {
				if protocol.ValidOperationReference(op.ID) {
					f.SessionStartOpID = op.ID
				}
				f.SessionStartOpRunning = op.State == OperationRunning
			}
			if f.SessionActive {
				f.ObserveTargetP = e.resolvableSessionOpLocked(e.session, agent, f.OpID)
				f.SnapTargetRef = e.resolvableSnapRefLocked(e.session, agent, f.OpID, f.Rec.RequestRef)
				if e.isEffectiveObsLocked(e.current, agent, now) {
					f.HasCurrentEffectiveO = true
					f.CurrentEffectiveOID = e.current.ID
				}
			}
		}
	}
	f.AnyInFlightWorkOrClaim = (e.work != nil && !workBeyondHandover(e.work, now)) ||
		e.readFIFO.busy() || (e.current != nil && e.current.Status == ObservationClaimed)
	f.BlockingWorkOpID = e.liveBlockingWorkOpLocked(agent, f.OpID, now)
}

// snapshotOperationFactsLocked builds recoveryFacts for one operation's first
// response, duplicate P replay, or status(P) view. The caller holds e.mu.
func (e *Engine) snapshotOperationFactsLocked(op *operationState, result *protocol.Result,
	now time.Time, replay, viaStatus bool, waitMeta statusWaitMeta) recoveryFacts {
	f := recoveryFacts{
		Replay:              replay,
		ViaStatus:           viaStatus,
		StatusWaited:        waitMeta.Waited,
		StatusWaitMS:        waitMeta.WaitMS,
		StatusElapsed:       waitMeta.Elapsed,
		StatusWaitExhausted: waitMeta.Exhausted,
		StatusChanged:       waitMeta.Changed,
	}
	if viaStatus {
		f.Tool = "status"
		f.StatusView = "operation"
	}
	if op == nil {
		return f
	}
	if !viaStatus {
		f.Tool = op.Kind
	}
	f.OrigTool = op.Kind
	f.OpFound = true
	f.OpID = op.ID
	f.AppKind = op.AppKind
	f.ActAction = op.ActAction
	if f.ActAction == "" {
		f.ActAction = op.rec.ActAction
	}
	f.OpState = op.State
	f.Phase = op.Phase
	f.Outcome = op.Outcome
	f.Claimed = op.Claimed
	f.Dispatched = op.rec.Dispatched
	f.Rec = op.rec
	f.WaitRequested = op.ActWaitRequested
	f.ActWatchRequested = op.ActWatchRequested
	if op.ActWatch != nil && op.ActWatch.Status == protocol.ActWatchFailed {
		f.ActWatchFailed = true
	}
	if op.Error != nil {
		f.ErrorCode = op.Error.Code
		if op.Error.Details != nil {
			if reason, ok := op.Error.Details["reason"].(string); ok {
				f.ErrorReason = reason
			}
			if stage, ok := op.Error.Details["stage"].(string); ok {
				f.ErrorStage = stage
			}
		}
	} else if op.Kind == WorkShell && op.rec.ObsErrorCode == protocol.CodeShellOutput {
		f.ErrorCode = protocol.CodeShellOutput
	} else if result != nil && result.Shell != nil && result.Shell.OutputError != nil && result.Shell.OutputError.Code == protocol.CodeShellOutput {
		f.ErrorCode = protocol.CodeShellOutput
	}
	if len(op.Warnings) > 0 {
		f.Warnings = make([]string, 0, len(op.Warnings))
		for _, w := range op.Warnings {
			if w.Code != "" {
				f.Warnings = append(f.Warnings, w.Code)
			}
		}
	}
	if op.TextInput != nil {
		f.TextInputWrite = op.TextInput.Write
		f.TextInputSubmit = op.TextInput.Submit
	}
	if op.TextStage != nil {
		f.TextFocusDispatch, f.TextWriteDispatch, f.TextSubmitDispatch = textStageSnapshotLocked(op)
	}
	if op.Wait != nil {
		f.WaitCondition = op.Wait.Condition
	}
	if op.App != nil {
		if op.AppKind == protocol.AppKindClose {
			if op.App.Complete != nil && !*op.App.Complete {
				f.AppCloseIncomplete = true
			}
			for _, t := range op.App.Tasks {
				if t.Outcome == OutcomeUncertain || t.Error != nil {
					f.AppCloseIncomplete = true
					break
				}
			}
		}
		if op.AppKind == protocol.AppKindKill {
			if len(op.App.RemainingTaskIDs) > 0 || len(op.App.RemainingPIDs) > 0 {
				f.AppKillHasRemaining = true
			}
		}
	}

	// Copy first-response delivery facts (never set on replay).
	if !replay && result != nil {
		if result.RequestClosed != nil && *result.RequestClosed {
			f.RequestClosed = true
		}
		if result.Error != nil && f.ErrorCode == "" {
			f.ErrorCode = result.Error.Code
			if result.Error.Details != nil {
				if reason, ok := result.Error.Details["reason"].(string); ok {
					f.ErrorReason = reason
				}
				if stage, ok := result.Error.Details["stage"].(string); ok {
					f.ErrorStage = stage
				}
			}
		}
		if result.Observation != nil {
			if result.Observation.ID != "" && result.Observation.Status != "failed" {
				f.HasObservation = true
				f.DeliveredNewO = result.Observation.ID
				if obs := e.observations[result.Observation.ID]; obs != nil {
					f.DeliveredNewOEffective = e.isEffectiveObsLocked(obs, op.Agent, now)
				}
				if result.Observation.Image != nil {
					if result.Observation.Image.Error != nil {
						if f.Rec.ImageErrorCode == "" {
							f.Rec.ImageErrorCode = result.Observation.Image.Error.Code
						}
					} else {
						f.DeliveredImage = true
					}
				}
			} else {
				if result.Observation.Error != nil && f.Rec.ObsErrorCode == "" {
					f.Rec.ObsErrorCode = result.Observation.Error.Code
				}
				if result.Observation.Image != nil {
					if result.Observation.Image.Error != nil {
						if f.Rec.ImageErrorCode == "" {
							f.Rec.ImageErrorCode = result.Observation.Image.Error.Code
						}
					} else {
						f.DeliveredImage = true
						f.DeliveredReadOnlyImage = true
					}
				}
			}
		}
		if result.Image != nil {
			f.DeliveredImage = true
			if !f.HasObservation && op.Kind == "act" && op.ActWatchRequested {
				f.DeliveredReadOnlyImage = true
			}
		}
	} else if result != nil {
		if result.RequestClosed != nil && *result.RequestClosed {
			f.RequestClosed = true
		}
	}

	e.fillLiveFactsLocked(&f, op.Agent, now)

	// Re-verify blocking work ID from op's own recorded error detail if live
	// scan didn't already supply one.
	if f.BlockingWorkOpID == "" && f.Rec.BlockingOpID != "" {
		if bop := e.operations[f.Rec.BlockingOpID]; bop != nil && bop.Agent == op.Agent &&
			bop.State == OperationRunning && protocol.ValidOperationReference(bop.ID) && bop.ID != op.ID {
			f.BlockingWorkOpID = bop.ID
		}
	}
	if f.BlockingWorkOpID == "" && op.Error != nil && op.Error.Details != nil {
		if bid, ok := op.Error.Details["blocking_operation_id"].(string); ok && bid != "" && bid != op.ID {
			if bop := e.operations[bid]; bop != nil && bop.Agent == op.Agent &&
				bop.State == OperationRunning && protocol.ValidOperationReference(bop.ID) {
				f.BlockingWorkOpID = bop.ID
			}
		}
	}

	// Verify claiming P if this op referenced an O.
	if f.Rec.RequestRef != "" {
		f.ClaimingOpID = e.claimingRunningOpLocked(op.Agent, f.Rec.RequestRef)
		if obs := e.observations[f.Rec.RequestRef]; obs != nil {
			f.RequestOEffective = e.isEffectiveObsLocked(obs, op.Agent, now)
		}
	}

	// Check original session continuity, STOP attribution, and cleanup facts.
	var origSession *sessionState
	if op.SessionOrigin != "" {
		f.OrigSessionHadSession = true
		origSession = e.sessionByOriginLocked(op.SessionOrigin)
	}
	if origSession != nil {
		f.OrigSessionReason = origSession.Reason
		if origSession.State == SessionEnded {
			f.OrigSessionEnded = true
		}
		if origSession == e.session && origSession.State == SessionActive &&
			origSession.Agent == op.Agent && e.liveSessionBeforeDeadlineLocked(origSession, now) &&
			origSession.AppInstanceID == e.app.InstanceID &&
			origSession.Mode == e.app.Mode && origSession.ModeGeneration == e.app.ModeGeneration &&
			(op.rec.OrigSessionEpoch == 0 || op.rec.OrigSessionEpoch == origSession.Epoch) &&
			(op.TextStage == nil || textBindingMatchesLocked(op, origSession)) {
			f.OrigSessionLive = true
			f.ObserveTargetP = e.resolvableSessionOpLocked(origSession, op.Agent, op.ID)
			f.SnapTargetRef = e.resolvableSnapRefLocked(origSession, op.Agent, op.ID, f.Rec.RequestRef)
		}
		cleanup := e.cleanupForSessionLocked(origSession)
		if cleanup != nil {
			f.CleanupState = cleanup.State
			if cleanup.State == protocol.CleanupPending {
				f.CleanupPendingOpID = e.resolvableCleanupOpLocked(origSession, op.Agent, op.ID)
			}
		}
		// Classify confirmed user STOP vs known non-STOP.
		if origSession.StoppedByUser || isUserStopReason(origSession.Reason) {
			f.OrigSessionStop = true
		} else if origSession == e.session && origSession.State != SessionEnded &&
			origSession.AppInstanceID == e.app.InstanceID &&
			(origSession.Mode != e.app.Mode || origSession.ModeGeneration != e.app.ModeGeneration) {
			// Active mode switch while session has not yet finished revoking.
			f.OrigSessionStop = true
		}
	} else if op.SessionSnapshot != nil {
		f.OrigSessionHadSession = true
		f.OrigSessionReason = op.SessionSnapshot.Reason
		if op.SessionSnapshot.State == SessionEnded {
			f.OrigSessionEnded = true
		}
		if isUserStopReason(op.SessionSnapshot.Reason) {
			f.OrigSessionStop = true
		}
		if op.CleanupSnapshot != nil {
			f.CleanupState = op.CleanupSnapshot.State
		}
	}
	if op.rec.StoppedByUser {
		f.OrigSessionStop = true
	}
	// Indistinguishable control_revoked (not proven lease/disconnect/client_end/etc.)
	// must be treated as STOP per contract.md §组合顺序 step 2.
	if !f.OrigSessionStop && !op.rec.SessionEndedNonStop && !isKnownNonStopReason(f.OrigSessionReason) {
		if f.ErrorCode == protocol.CodeStopped || f.Rec.ObsErrorCode == protocol.CodeStopped {
			f.OrigSessionStop = true
		}
	}
	// Live user STOP pending while the original session is the active session.
	if f.LiveUserStop && origSession != nil && origSession == e.session && origSession.Agent == op.Agent {
		f.OrigSessionStop = true
	}

	// Determine whether current effective O is the same as or newer than this
	// operation's published/referenced O (used for replay/V verification).
	if f.HasCurrentEffectiveO && f.OrigSessionLive && e.current != nil {
		if f.Rec.PublishedObsID != "" {
			if e.current.ID == f.Rec.PublishedObsID {
				f.CurrentOIsNewerOrSame = true
			} else if pubObs := e.observations[f.Rec.PublishedObsID]; pubObs != nil &&
				pubObs.SessionEpoch == e.current.SessionEpoch && e.current.Revision >= pubObs.Revision {
				f.CurrentOIsNewerOrSame = true
			}
		}
		if !f.CurrentOIsNewerOrSame && f.Rec.RequestRef != "" && protocol.ValidObservationReference(f.Rec.RequestRef) {
			if reqObs := e.observations[f.Rec.RequestRef]; reqObs != nil &&
				reqObs.SessionEpoch == e.current.SessionEpoch && e.current.Revision > reqObs.Revision {
				f.CurrentOIsNewerOrSame = true
			}
		}
		if !f.CurrentOIsNewerOrSame {
			refTime := op.FinishedAt
			if refTime.IsZero() {
				refTime = op.CreatedAt
			}
			if !refTime.IsZero() && e.current.CapturedAt.After(refTime) {
				f.CurrentOIsNewerOrSame = true
			}
		}
	}

	return f
}

// projectFirstResponseRecoveryLocked computes recovery for one operation's
// first response without mutating op. The caller holds e.mu.
func (e *Engine) projectFirstResponseRecoveryLocked(op *operationState, result *protocol.Result, now time.Time) *protocol.Recovery {
	if op == nil {
		return nil
	}
	f := e.snapshotOperationFactsLocked(op, result, now, false, false, statusWaitMeta{})
	return planRecovery(f)
}

// projectReplayRecoveryLocked computes recovery for duplicate P or status(P)
// from op's persisted bounded facts plus live engine state. The caller holds e.mu.
func (e *Engine) projectReplayRecoveryLocked(op *operationState, result *protocol.Result, now time.Time, viaStatus bool, waitMeta statusWaitMeta) *protocol.Recovery {
	if op == nil {
		return nil
	}
	f := e.snapshotOperationFactsLocked(op, result, now, true, viaStatus, waitMeta)
	return planRecovery(f)
}

// recordOpRecoveryFacts updates bounded recovery facts on op under e.mu.
func (e *Engine) recordOpRecoveryFacts(op *operationState, fn func(*opRecoveryRecord)) {
	if op == nil || fn == nil {
		return
	}
	e.mu.Lock()
	fn(&op.rec)
	e.mu.Unlock()
}

// projectResultRecovery computes and attaches the first-response recovery to
// result under one short state lock.
func (e *Engine) projectResultRecovery(op *operationState, result *protocol.Result) {
	if op == nil || result == nil {
		return
	}
	e.mu.Lock()
	result.Recovery = e.projectFirstResponseRecoveryLocked(op, result, time.Now())
	e.mu.Unlock()
}

// planOperationRecoveryForStatus projects a finished operation's tool-specific
// recovery inside status(P) Rule 7, substituting wait_ms>0 restrictions.
func planOperationRecoveryForStatus(f recoveryFacts, origTool string) *protocol.Recovery {
	tf := f
	tf.Tool = origTool
	r := planToolRecovery(tf)
	if r == nil {
		return nil
	}
	if f.StatusWaited && isWaitingStatusRecovery(r) {
		return recC(msgStatusReplayWaitReplaced)
	}
	return finalizeRecovery(f, r)
}
