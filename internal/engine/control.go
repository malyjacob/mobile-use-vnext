package engine

import (
	"context"
	"strconv"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// SyncApp accepts one control App heartbeat, records its local facts, processes
// command results and stop intent, and returns the next control view and at
// most one display command. It never performs device I/O.
func (e *Engine) SyncApp(ctx context.Context, req *protocol.AppSyncRequest) (*protocol.AppSyncResponse, *protocol.APIError) {
	if req.ContractVersion != protocol.ContractVersion {
		return nil, protocol.NewError(409, protocol.CodeContractMismatch,
			"控制端与服务的普通契约版本不匹配")
	}
	if !ValidateUUID(req.AppInstanceID) {
		return nil, protocol.Invalid("app_instance_id 必须是 UUID")
	}
	if req.SelectedMode != "virtual" && req.SelectedMode != "primary" {
		return nil, protocol.Invalid("selected_mode 必须是 virtual 或 primary")
	}
	if req.ModeGeneration == "" || len(req.ModeGeneration) > 64 {
		return nil, protocol.Invalid("mode_generation 无效")
	}
	if req.InputGeneration != "" && !ValidateUUID(req.InputGeneration) {
		return nil, protocol.Invalid("input_generation 无效")
	}
	if req.Install != nil && !req.Install.Valid() {
		return nil, protocol.Invalid("install 无效").WithDetail("field", "install")
	}
	if req.PrimaryDisplay != nil {
		if err := req.PrimaryDisplay.Validate(); err != nil || req.PrimaryDisplay.DisplayID != 0 {
			return nil, protocol.Invalid("primary_display 描述无效")
		}
	}
	if req.Display != nil {
		if err := req.Display.Validate(); err != nil || req.Display.DisplayID == 0 {
			return nil, protocol.Invalid("display 描述无效")
		}
		if req.Display.DisplayID == 0 {
			return nil, protocol.Invalid("虚拟显示不能是主屏")
		}
	}
	if lost := req.DisplayLost; lost != nil && (lost.CreateCommandID == "" || len(lost.CreateCommandID) > 64 ||
		lost.Generation == "" || len(lost.Generation) > 64 || lost.DisplayID < 0) {
		return nil, protocol.Invalid("invalid display_lost identity")
	}
	if req.StopPending != nil {
		if req.StopPending.Seq <= 0 || len(req.StopPending.Reason) > 64 {
			return nil, protocol.Invalid("stop_pending 无效")
		}
	}
	for _, result := range req.CommandResults {
		if result.CommandID == "" || len(result.CommandID) > 64 {
			return nil, protocol.Invalid("command_results 无效")
		}
		if result.ErrorCode != nil && len(*result.ErrorCode) > 64 {
			return nil, protocol.Invalid("command_results 错误码无效")
		}
	}
	if len(req.MessageAcks) > maxMessageAcks {
		return nil, protocol.Invalid("message_acks 超过长度上限").WithDetail("limit", maxMessageAcks)
	}
	for _, id := range req.MessageAcks {
		if !validMessageID(id) {
			return nil, protocol.Invalid("message_acks 无效")
		}
	}

	var revoked *sessionState
	var instanceRevoked *sessionState
	var instanceCleanup *cleanupState
	var lostSession *sessionState
	var lostCleanup *cleanupState
	var needRecovery bool
	var messagesChanged bool

	e.mu.Lock()
	now := time.Now()
	prevApp := e.app
	prevStale := e.controlStaleLogged || (!prevApp.LastSync.IsZero() && now.Sub(prevApp.LastSync) > e.cfg.AppFreshness)
	instanceChanged := e.app.InstanceID != "" && e.app.InstanceID != req.AppInstanceID
	// Installation is only a follow-up to an established handshake. A delayed
	// beat from another App must not take over or revoke the current session.
	// An explicit STOP still takes the normal control path below.
	if req.Install != nil && instanceChanged && req.StopPending == nil {
		response := &protocol.AppSyncResponse{
			ContractVersion: protocol.ContractVersion, ServiceInstanceID: e.cfg.ServiceInstanceID,
			Control: e.controlViewLocked(now),
			Install: e.installAckLocked(req, false),
		}
		e.mu.Unlock()
		return response, nil
	}
	// The calibration decision uses facts from before this beat mutates the
	// control state: only an already handshaked same App instance may carry a
	// sample, and only a beat that starts idle and carries no STOP may end it.
	handshaked := !instanceChanged && e.app.InstanceID == req.AppInstanceID &&
		e.app.ContractMatched
	beatStop := req.StopPending != nil
	wasIdle := e.calibrationIdleLocked(now, beatStop)
	installReady := req.Install != nil && handshaked && wasIdle && e.installReadyLocked(now)
	if instanceChanged {
		instanceRevoked, instanceCleanup = e.onAppInstanceChangedLocked(req.AppInstanceID, now)
	}
	e.app = appState{
		InstanceID:      req.AppInstanceID,
		Version:         req.AppVersion,
		Mode:            req.SelectedMode,
		ModeGeneration:  req.ModeGeneration,
		ModeReady:       req.ModeReady,
		StopReady:       req.StopReady,
		Notifications:   req.NotificationsEnabled,
		Background:      req.BackgroundRunning,
		Power:           req.PowerInteractive,
		Keyguard:        req.KeyguardLocked,
		Primary:         appDisplayToDevice(req.PrimaryDisplay),
		Display:         appDisplayToDevice(req.Display),
		DisplayRaw:      req.Display,
		LastSync:        now,
		StopPending:     req.StopPending,
		ContractMatched: true,
		InputGeneration: req.InputGeneration,
	}
	e.controlStaleLogged = false
	e.logControlAppChangeLocked(prevApp, prevStale, instanceChanged)
	if req.Display != nil && e.session != nil && e.session.State == SessionStarting &&
		e.session.AppInstanceID == req.AppInstanceID && req.Display.Generation == e.session.CreateCommand {
		e.session.Display = *e.app.Display
		e.session.lastAppGeometry = *e.app.Display
		if e.log != nil {
			e.log.Event(eventlog.Debug, "control.display_reported",
				eventlog.Int("display_id", e.app.Display.ID),
				eventlog.Str("command_id", e.session.CreateCommand))
		}
	}
	session := e.session
	var revokedCleanup *cleanupState
	wasStarting := session != nil && session.State == SessionStarting
	if req.StopPending != nil {
		accepted, stopped, stoppedCleanup := e.bindStopLocked(req.AppInstanceID, req.StopPending.Seq, req.StopPending.Reason, now)
		if accepted {
			revoked = stopped
			revokedCleanup = stoppedCleanup
		}
	}
	if lost := req.DisplayLost; lost != nil {
		state := "display_lost_unmatched"
		if session != nil && session.Mode == "virtual" &&
			session.AppInstanceID == req.AppInstanceID && e.app.InstanceID == req.AppInstanceID &&
			(session.CreateCommand == lost.CreateCommandID || session.Display.Generation == lost.Generation) &&
			(wasStarting || lost.DisplayID == 0 || session.Display.ID == lost.DisplayID) {
			switch {
			case session == revoked:
				// STOP owns the terminal state. Keep loss as cleanup evidence.
				session.DisplayLost = true
				state = "display_lost_after_stop"
			case session.State == SessionStarting || session.State == SessionActive:
				session.DisplayLost = true
				lostSession = e.revokeSessionLocked("display_lost", now)
				lostCleanup = e.beginCleanupLocked(lostSession, "display_lost")
				state = "display_lost"
			}
		}
		if e.log != nil {
			e.log.Event(eventlog.Debug, "control.display_reported",
				eventlog.Str("state", state), eventlog.Int("display_id", lost.DisplayID))
		}
	}
	// A geometry change reported by the heartbeat updates the idle session
	// display immediately; during an ordinary work position it is deferred to
	// the release so it cannot disturb a read or overwrite a fresher frame.
	e.applyAppDisplayGeometryLocked(req)
	e.acceptCommandResultsLocked(req)
	if e.recovering && !e.recoveryLoading && e.recovery == nil && e.blockedReason == "" {
		ready, _ := e.appReadyLocked(now)
		if ready && e.cleanup == nil {
			e.recovering = false
		}
	}
	needRecovery = e.recovery != nil
	messagesChanged = e.ackMessagesLocked(req.MessageAcks)
	if req.HasUTCOffset {
		// A legal integer that fails the idle, handshake, interval or range gate
		// is silently ignored; the rest of the beat is still applied.
		e.acceptUTCOffsetLocked(req.UTCOffsetMinutes, handshaked, wasIdle, beatStop, now)
	}
	var install *protocol.AppInstallAck
	if req.Install != nil {
		install = e.installAckLocked(req, installReady && e.calibrationIdleLocked(now, beatStop) && e.installReadyLocked(now))
	}
	view := e.controlViewLocked(now)
	commands := e.pendingCommandsLocked(now)
	messages := e.deliveryMessagesLocked()
	previewHUD := e.previewHudSnapshotLocked(now)
	previewContent := e.syncPreviewLocked(req)
	response := &protocol.AppSyncResponse{
		ContractVersion:   protocol.ContractVersion,
		ServiceInstanceID: e.cfg.ServiceInstanceID,
		Control:           view,
		Commands:          commands,
		Messages:          messages,
		PreviewHUD:        previewHUD,
		PreviewContent:    previewContent,
		Install:           install,
	}
	if req.StopPending != nil && e.stopBoundary != nil &&
		e.stopBoundary.AppInstanceID == req.AppInstanceID &&
		e.stopBoundary.Seq >= req.StopPending.Seq {
		state := "accepted"
		if e.stopBoundary.Seq > req.StopPending.Seq {
			state = "duplicate"
		}
		response.Stop = &protocol.AppStopAck{Seq: req.StopPending.Seq, State: state}
	}
	e.broadcastAppLocked()
	e.mu.Unlock()

	if revoked != nil {
		e.launchPreparedCleanup(revoked, "user_stop", revokedCleanup)
	}
	if lostCleanup != nil {
		e.launchPreparedCleanup(lostSession, "display_lost", lostCleanup)
	}
	if instanceRevoked != nil {
		e.launchPreparedCleanup(instanceRevoked, "app_restarted", instanceCleanup)
	}
	if needRecovery {
		e.wg.Add(1)
		go func() { defer e.wg.Done(); e.driveRecovery(context.Background()) }()
	}
	if messagesChanged {
		// Releasing acknowledged messages happens outside the state lock and
		// never blocks the heartbeat's control facts.
		e.persistMessages()
	}
	e.persistAsync()
	return response, nil
}

// applyAppDisplayGeometryLocked folds the App-reported screen geometry of one
// active-session heartbeat into the session. Only a real Width/Height/Rotation
// change against the last reported App geometry is accepted: a stale in-flight
// heartbeat therefore never rolls a fresh published frame back. While the work
// position is held the change is kept pending and applied on release.
func (e *Engine) applyAppDisplayGeometryLocked(req *protocol.AppSyncRequest) {
	session := e.session
	if session == nil || session.State != SessionActive ||
		session.AppInstanceID != req.AppInstanceID || session.Mode != req.SelectedMode ||
		session.ModeGeneration != req.ModeGeneration {
		return
	}
	var reported *device.Display
	if req.SelectedMode == "primary" {
		reported = e.app.Primary
	} else {
		reported = e.app.Display
	}
	if reported == nil || reported.Width <= 0 || reported.Height <= 0 ||
		reported.Rotation < 0 || reported.Rotation > 3 {
		return
	}
	if reported.ID != session.Display.ID || reported.Generation != session.Display.Generation {
		return
	}
	if sameScreenGeometry(session.lastAppGeometry, *reported) {
		return
	}
	session.lastAppGeometry = *reported
	if e.work == nil {
		changed := !sameScreenGeometry(session.Display, *reported)
		if changed {
			e.preemptPreviewLocked()
		}
		session.Display.Width = reported.Width
		session.Display.Height = reported.Height
		session.Display.Rotation = reported.Rotation
		session.pendingAppGeometry = nil
		if changed {
			session.hudEvents = nil
			e.logDisplayGeometryChangedLocked(session.Display, "app")
		}
		return
	}
	pending := *reported
	session.pendingAppGeometry = &pending
}

// applyPendingAppGeometryLocked applies one deferred App-reported geometry
// after the work position was released. The caller holds e.mu.
func (e *Engine) applyPendingAppGeometryLocked() {
	session := e.session
	if session == nil || session.State != SessionActive || session.pendingAppGeometry == nil {
		return
	}
	pending := session.pendingAppGeometry
	changed := !sameScreenGeometry(session.Display, *pending)
	session.Display.Width = pending.Width
	session.Display.Height = pending.Height
	session.Display.Rotation = pending.Rotation
	session.pendingAppGeometry = nil
	if changed {
		session.hudEvents = nil
		e.logDisplayGeometryChangedLocked(session.Display, "app")
	}
}

func boolPtrEqual(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (e *Engine) logControlAppChangeLocked(prev appState, prevStale, instanceChanged bool) {
	if e == nil || e.log == nil {
		return
	}
	reason := ""
	switch {
	case prev.LastSync.IsZero():
		reason = "first_sync"
	case instanceChanged:
		reason = "instance_changed"
	case prevStale:
		reason = "stale_recovered"
	case prev.Mode != e.app.Mode || prev.StopReady != e.app.StopReady ||
		!boolPtrEqual(prev.Keyguard, e.app.Keyguard) || !boolPtrEqual(prev.Power, e.app.Power):
		reason = "state_changed"
	default:
		return
	}
	level := eventlog.Info
	if !e.app.StopReady || (e.app.Keyguard != nil && *e.app.Keyguard) || (e.app.Power != nil && !*e.app.Power) {
		level = eventlog.Warn
	}
	fields := []eventlog.Field{
		eventlog.Str("app_instance", e.app.InstanceID),
		eventlog.Str("mode", e.app.Mode),
		eventlog.Bool("stop_ready", e.app.StopReady),
		eventlog.Str("reason", reason),
	}
	if e.app.Keyguard != nil {
		fields = append(fields, eventlog.Bool("locked", *e.app.Keyguard))
	}
	if e.app.Power != nil {
		fields = append(fields, eventlog.Bool("interactive", *e.app.Power))
	}
	e.log.Event(level, "control.app.changed", fields...)
}

func (e *Engine) logDisplayGeometryChangedLocked(display device.Display, source string) {
	if e == nil || e.log == nil {
		return
	}
	e.log.Event(eventlog.Info, "display.geometry_changed",
		eventlog.Int("display_id", display.ID),
		eventlog.Int("width", display.Width),
		eventlog.Int("height", display.Height),
		eventlog.Int("rotation", display.Rotation),
		eventlog.Str("source", source))
}

func appDisplayToDevice(display *protocol.AppDisplay) *device.Display {
	if display == nil {
		return nil
	}
	return &device.Display{
		ID: display.DisplayID, Width: display.Width, Height: display.Height,
		Rotation: display.Rotation, Density: display.Density, Generation: display.Generation,
	}
}

// onAppInstanceChangedLocked discards old-instance commands and revokes a
// session whose physical owner disappeared. The original responsibility stays
// in the ledger and recovery, never silently rebound to the new instance.
func (e *Engine) onAppInstanceChangedLocked(newInstance string, now time.Time) (*sessionState, *cleanupState) {
	retained := e.commands[:0]
	for _, command := range e.commands {
		if command.AppInstance == newInstance {
			retained = append(retained, command)
		}
	}
	e.commands = retained
	if e.session != nil && e.session.State != SessionEnded &&
		e.session.AppInstanceID != "" && e.session.AppInstanceID != newInstance {
		session := e.revokeSessionLocked("app_restarted", now)
		// Retire in the same transition so an unrelated snapshot cannot drop
		// the old session before its closure chain is created.
		return session, e.beginCleanupLocked(session, "app_restarted")
	}
	return nil, nil
}

func (e *Engine) acceptCommandResultsLocked(req *protocol.AppSyncRequest) {
	for _, result := range req.CommandResults {
		for i, command := range e.commands {
			if command.Command.ID != result.CommandID {
				continue
			}
			if command.AppInstance != "" && command.AppInstance != req.AppInstanceID {
				continue
			}
			ok := result.OK
			command.Result = &ok
			if result.ErrorCode != nil {
				command.ErrorCode = *result.ErrorCode
			}
			if command.Kind == "create_display" && e.session != nil &&
				e.session.CreateCommand == command.Command.ID {
				value := result.OK
				e.session.CreateResult = &value
				if e.session.CreateDispatched == nil && result.Dispatched != nil {
					e.session.CreateDispatched = new(*result.Dispatched)
				}
				if result.ErrorCode != nil {
					e.session.CreateError = *result.ErrorCode
				}
				if e.log != nil {
					e.log.Event(eventlog.Debug, "control.create_result",
						eventlog.Str("command_id", command.Command.ID),
						eventlog.Bool("available", result.OK))
				}
			}
			// Any acknowledgement closes this delivery, including ok=false
			// without an optional error code. It must never be re-executed.
			e.commands = append(e.commands[:i], e.commands[i+1:]...)
			break
		}
	}
}

func (e *Engine) pendingCommandsLocked(now time.Time) []protocol.AppCommand {
	out := []protocol.AppCommand{}
	retained := e.commands[:0]
	for _, command := range e.commands {
		if command.AppInstance != e.app.InstanceID {
			continue
		}
		ttl := e.cfg.CleanupTimeout
		if command.Kind == "create_display" {
			ttl = e.cfg.StartTimeout
			if e.session == nil || e.session.State != SessionStarting ||
				e.session.AppInstanceID != e.app.InstanceID || e.session.CreateCommand != command.Command.ID {
				continue
			}
		}
		if now.Sub(command.RequestedAt) >= ttl {
			continue
		}
		retained = append(retained, command)
		if len(out) > 0 || !command.DeliveredAt.IsZero() || (command.Kind == "create_display" && !command.Ready) {
			continue
		}
		command.DeliveredAt = now
		if command.Kind == "create_display" {
			e.session.CreateDelivered = true
		}
		out = append(out, command.Command)
		if e.log != nil {
			e.log.Event(eventlog.Debug, "control.command_delivered",
				eventlog.Str("command_id", command.Command.ID), eventlog.Str("kind", command.Kind))
		}
	}
	e.commands = retained
	return out
}

// controlActivityComparable is the value-semantic fingerprint of one bounded
// activity. Presence flags are explicit: comparing *int/*bool pointers would
// compare addresses and could miss a real value change (or report a false one).
type controlActivityComparable struct {
	action, target, role, direction, amount, key, submitTarget string
	hasTextLen                                                 bool
	textLen                                                    int
	hasAutoSubmit                                              bool
	autoSubmit                                                 bool
	hasCommandLen                                              bool
	commandLen                                                 int
	hasTimeoutSec                                              bool
	timeoutSec                                                 int
	hasCount                                                   bool
	count                                                      int
	hasWithImage                                               bool
	withImage                                                  bool
}

func controlActivityFingerprint(activity controlActivity) controlActivityComparable {
	fingerprint := controlActivityComparable{
		action: activity.Action, target: activity.Target, role: activity.TargetRole,
		direction: activity.Direction, amount: activity.Amount, key: activity.Key,
		submitTarget: activity.SubmitTarget,
	}
	if activity.TextLen != nil {
		fingerprint.hasTextLen, fingerprint.textLen = true, *activity.TextLen
	}
	if activity.AutoSubmit != nil {
		fingerprint.hasAutoSubmit, fingerprint.autoSubmit = true, *activity.AutoSubmit
	}
	if activity.CommandLen != nil {
		fingerprint.hasCommandLen, fingerprint.commandLen = true, *activity.CommandLen
	}
	if activity.TimeoutSec != nil {
		fingerprint.hasTimeoutSec, fingerprint.timeoutSec = true, *activity.TimeoutSec
	}
	if activity.Count != nil {
		fingerprint.hasCount, fingerprint.count = true, *activity.Count
	}
	if activity.WithImage != nil {
		fingerprint.hasWithImage, fingerprint.withImage = true, *activity.WithImage
	}
	return fingerprint
}

// controlLastWorkComparable is the value-semantic fingerprint of the session's
// last finished operation.
type controlLastWorkComparable struct {
	present                  bool
	op, kind, appKind, phase string
	activity                 controlActivityComparable
	status, detail           string
	hasExitCode              bool
	exitCode                 int
	finishedAt               string
}

func controlLastWorkFingerprint(last *protocol.ControlLastWork) controlLastWorkComparable {
	if last == nil {
		return controlLastWorkComparable{}
	}
	fingerprint := controlLastWorkComparable{
		present: true, op: last.OperationID, kind: last.Kind, appKind: last.AppKind,
		phase: last.Phase, activity: controlActivityFingerprint(controlActivity{
			Action: last.Action, Target: last.Target, TargetRole: string(last.TargetRole),
			Direction: last.Direction, Amount: last.Amount, Key: last.Key,
			TextLen: last.TextLen, AutoSubmit: last.AutoSubmit,
			SubmitTarget: last.SubmitTarget, CommandLen: last.CommandLen,
			TimeoutSec: last.TimeoutSec, Count: last.Count, WithImage: last.WithImage,
		}),
		status: last.Status, detail: last.Detail, finishedAt: last.FinishedAt,
	}
	if last.ExitCode != nil {
		fingerprint.hasExitCode, fingerprint.exitCode = true, *last.ExitCode
	}
	return fingerprint
}

// controlComparable is the revision fingerprint of actual control facts.
type controlComparable struct {
	availability                               string
	reason                                     string
	sessOrigin, sessAgent, sessMode, sessState string
	sessExpires, sessEnded, sessReason         string
	workOp, workKind, workAppKind, workPhase   string
	workActivity                               controlActivityComparable
	lastWork                                   controlLastWorkComparable
	cleanupState, cleanupExec, cleanupTasks    string
	cleanupRecents, cleanupDisplay             string
}

func (e *Engine) controlViewLocked(now time.Time) protocol.ControlView {
	availability, reason := e.availabilityLocked(now)
	view := protocol.ControlView{
		Availability: protocol.Availability{State: availability, Reason: reason},
	}
	if e.session != nil {
		switch {
		case e.session.State == SessionEnded && e.cleanup != nil &&
			e.cleanup.State == protocol.CleanupComplete:
			// The completed old session no longer occupies the control view.
		default:
			view.Session = &protocol.ControlSession{
				Origin: e.session.Origin, Agent: e.session.Agent, Mode: e.session.Mode,
				State: e.session.State, StartedAt: formatTimeUTC(e.session.StartedAt),
			}
			switch e.session.State {
			case SessionStarting, SessionActive:
				view.Session.ExpiresAt = formatTimeUTC(e.effectiveSessionExpiryLocked())
			case SessionEnded:
				view.Session.EndedAt = formatTimeUTC(e.session.EndedAt)
				view.Session.Reason = e.session.Reason
			}
		}
	}
	if e.work != nil {
		kind, appKind := e.work.Kind, ""
		if kind == WorkAppQuery || kind == WorkAppAction {
			kind = appTool
			if op := e.operations[e.work.OperationID]; op != nil {
				appKind = op.AppKind
			}
		}
		work := &protocol.ControlWork{
			OperationID: e.work.OperationID, Kind: kind, AppKind: appKind,
			Phase: e.work.Phase,
		}
		applyControlActivity(work, e.work.Activity)
		view.Work = work
	}
	if view.Session != nil && e.session != nil && e.session.LastWork != nil {
		last := e.session.LastWork
		projected := &protocol.ControlLastWork{
			ControlWork: protocol.ControlWork{
				OperationID: last.OperationID, Kind: last.Kind, AppKind: last.AppKind,
				Phase: last.Phase,
			},
			Status: last.Status, Detail: last.Detail,
			ExitCode: cloneControlInt(last.ExitCode), FinishedAt: formatTimeUTC(last.FinishedAt),
		}
		applyControlActivity(&projected.ControlWork, last.Activity)
		view.LastWork = projected
	}
	if e.cleanup != nil && view.Session != nil && view.Session.State == SessionEnded {
		view.Cleanup = &protocol.ControlCleanup{
			State: e.cleanup.State, Execution: e.cleanup.Execution,
			Tasks: e.cleanup.Tasks, Recents: e.cleanup.Recents, Display: e.cleanup.Display,
		}
	}
	fingerprint := controlComparable{
		availability: availability, reason: reason,
		cleanupState: cleanupStateOf(view.Cleanup), cleanupExec: cleanupExecOf(view.Cleanup),
		cleanupTasks: cleanupTasksOf(view.Cleanup), cleanupRecents: cleanupRecentsOf(view.Cleanup),
		cleanupDisplay: cleanupDisplayOf(view.Cleanup),
	}
	if view.Session != nil {
		fingerprint.sessOrigin = view.Session.Origin
		fingerprint.sessAgent = view.Session.Agent
		fingerprint.sessMode = view.Session.Mode
		fingerprint.sessState = view.Session.State
		fingerprint.sessExpires = view.Session.ExpiresAt
		fingerprint.sessEnded = view.Session.EndedAt
		fingerprint.sessReason = view.Session.Reason
	}
	if view.Work != nil {
		fingerprint.workOp = view.Work.OperationID
		fingerprint.workKind = view.Work.Kind
		fingerprint.workAppKind = view.Work.AppKind
		fingerprint.workPhase = view.Work.Phase
		fingerprint.workActivity = controlActivityFingerprint(controlActivity{
			Action: view.Work.Action, Target: view.Work.Target,
			TargetRole: string(view.Work.TargetRole), Direction: view.Work.Direction,
			Amount: view.Work.Amount, Key: view.Work.Key, TextLen: view.Work.TextLen,
			AutoSubmit: view.Work.AutoSubmit, SubmitTarget: view.Work.SubmitTarget,
			CommandLen: view.Work.CommandLen, TimeoutSec: view.Work.TimeoutSec,
			Count: view.Work.Count, WithImage: view.Work.WithImage,
		})
	}
	fingerprint.lastWork = controlLastWorkFingerprint(view.LastWork)
	if e.lastFingerprint == nil || *e.lastFingerprint != fingerprint {
		e.controlRev++
		e.lastFingerprint = &fingerprint
	}
	view.Revision = e.controlRev
	return view
}

func cleanupStateOf(c *protocol.ControlCleanup) string {
	if c == nil {
		return ""
	}
	return c.State
}
func cleanupExecOf(c *protocol.ControlCleanup) string {
	if c == nil {
		return ""
	}
	return c.Execution
}
func cleanupTasksOf(c *protocol.ControlCleanup) string {
	if c == nil {
		return ""
	}
	return c.Tasks
}
func cleanupRecentsOf(c *protocol.ControlCleanup) string {
	if c == nil {
		return ""
	}
	return c.Recents
}
func cleanupDisplayOf(c *protocol.ControlCleanup) string {
	if c == nil {
		return ""
	}
	return c.Display
}

// bindStopLocked records one minimal stop boundary and revokes the original
// session, if any. The same critical section retires the session so any
// durable snapshot taken after the boundary already carries the ended session
// and its UI window. It performs no I/O and never waits for physical cleanup.
func (e *Engine) bindStopLocked(appInstance string, seq int64, reason string, now time.Time) (bool, *sessionState, *cleanupState) {
	if appInstance == "" || seq <= 0 {
		return false, nil, nil
	}
	if e.stopBoundary != nil && e.stopBoundary.AppInstanceID == appInstance &&
		seq <= e.stopBoundary.Seq {
		return false, nil, nil
	}
	if highest := e.stopSeqByApp[appInstance]; seq <= highest {
		return false, nil, nil
	}
	e.stopSeqByApp[appInstance] = seq
	e.stopEventSeq++
	e.stopReadsLocked(now)
	session := e.session
	var cleanup *cleanupState
	if session != nil && session.State != SessionEnded {
		session.StoppedByUser = true
		session = e.revokeSessionLocked(reason, now)
		// Retiring here closes the window between revoke and the closure chain:
		// a concurrent snapshot can never observe an ended session that is
		// neither in the active record nor in the retired list. The cleanup
		// reason stays the fixed public enum; the request text only describes
		// the revoked session and never reaches logs or the ledger.
		cleanup = e.beginCleanupLocked(session, "user_stop")
	} else {
		session = nil
	}
	e.stopBoundary = &stopBoundaryState{
		AppInstanceID: appInstance, Seq: seq, AcceptedAt: now,
	}
	if session != nil {
		e.stopBoundary.State = "revoked"
	} else {
		e.stopBoundary.State = "recorded"
	}
	if e.log != nil {
		level := eventlog.Info
		fields := []eventlog.Field{
			eventlog.Str("app_instance", appInstance),
			eventlog.Int64("stop_seq", seq),
			eventlog.Str("state", e.stopBoundary.State),
			eventlog.Str("reason", reason),
		}
		if session != nil {
			level = eventlog.Warn
			fields = append(fields, eventlog.Str("origin", session.Origin))
		}
		e.log.Event(level, "control.stop", fields...)
	}
	if e.current != nil && e.current.Status == ObservationReady {
		e.current.Status = ObservationRetired
		e.current.RetiredAt = now
	}
	e.broadcastAppLocked()
	return true, session, cleanup
}

// Stop is the minimal independent stop carrier. It never waits for ordinary
// work, the ledger writer or physical cleanup.
func (e *Engine) Stop(ctx context.Context, req *protocol.ControlStopRequest) (*protocol.ControlStopResponse, *protocol.APIError) {
	if !ValidateUUID(req.AppInstanceID) {
		return nil, protocol.Invalid("app_instance_id 必须是 UUID")
	}
	if req.StopSeq <= 0 {
		return nil, protocol.Invalid("stop_seq 无效")
	}
	if req.Reason == "" || len(req.Reason) > 64 {
		req.Reason = "user_stop"
	}
	now := time.Now()
	e.mu.Lock()
	accepted, session, cleanup := e.bindStopLocked(req.AppInstanceID, req.StopSeq, req.Reason, now)
	state := "duplicate"
	if accepted {
		if e.stopBoundary != nil {
			state = e.stopBoundary.State
		}
	}
	response := &protocol.ControlStopResponse{
		ContractVersion: protocol.ContractVersion, ServiceInstanceID: e.cfg.ServiceInstanceID,
		Accepted: true, StopSeq: req.StopSeq, State: state,
	}
	e.mu.Unlock()
	if accepted && session != nil {
		e.launchPreparedCleanup(session, "user_stop", cleanup)
	}
	e.persistAsync()
	return response, nil
}

// StartRecovery loads the durable ledger and establishes the startup barrier.
// The service stays recovering until old ownership is resolved and the paired
// App facts are valid.
func (e *Engine) StartRecovery(ctx context.Context) error {
	e.loadMessages()
	e.mu.Lock()
	e.recovering, e.recoveryLoading = true, true
	e.broadcastStatusLocked()
	e.mu.Unlock()
	record, err := e.store.Load()
	if err != nil {
		e.mu.Lock()
		e.blockedReason = "ledger_corrupt"
		e.recovering, e.recoveryLoading = false, false
		e.broadcastStatusLocked()
		e.mu.Unlock()
		if e.log != nil {
			e.log.Event(eventlog.Error, "ledger.load_failed", eventlog.Str("code", "ledger_corrupt"))
		}
		return nil
	}
	e.mu.Lock()
	e.recovering, e.recoveryLoading = true, false
	e.recovery = record
	if record != nil {
		e.droppedUnconfirmed = record.DroppedUnconfirmed
	}
	// The visible O/P prefix must not collide with any identity an older
	// generation left in the ledger. This runs in the same critical section as
	// the restore, before the recovering barrier is lifted and before any O/P
	// is allocated.
	e.avoidLedgerInstanceTagsLocked(record)
	e.restoreRecoveryLocked(record)
	if record != nil && record.Stop != nil {
		e.stopBoundary = &stopBoundaryState{
			AppInstanceID: record.Stop.AppInstanceID, Seq: record.Stop.Seq,
			AcceptedAt: record.Stop.AcceptedAt, State: "recorded",
		}
		e.stopSeqByApp[record.Stop.AppInstanceID] = record.Stop.Seq
	}
	e.broadcastStatusLocked()
	e.mu.Unlock()
	if record == nil {
		return nil
	}
	e.driveRecovery(ctx)
	return nil
}

// shortTagFromOperationReference extracts the 4-digit instance tag of one
// visible operation identity ("P" + 4 digits + "_" + sequence). Anything else,
// in particular an older full-UUID identity, yields no tag.
func shortTagFromOperationReference(reference string) (int, bool) {
	if len(reference) < 7 || reference[0] != 'P' || reference[5] != '_' {
		return 0, false
	}
	tag := 0
	for index := 1; index < 5; index++ {
		character := reference[index]
		if character < '0' || character > '9' {
			return 0, false
		}
		tag = tag*10 + int(character-'0')
	}
	if tag < shortInstanceTagMin || tag > shortInstanceTagMax {
		return 0, false
	}
	return tag, true
}

// avoidLedgerInstanceTagsLocked keeps this process's 4-digit O/P prefix
// distinct from the identities an older generation already used. It runs once,
// inside the startup recovery critical section, before the recovering barrier
// is lifted and before any O/P is allocated, so the prefix never changes later.
// The comparison set is every older service instance identity plus the session
// origin of the main record and of every retired record.
func (e *Engine) avoidLedgerInstanceTagsLocked(record *Ledger) {
	if record == nil {
		return
	}
	if e.nextObservation != 0 || e.nextOperation != 0 {
		return
	}
	taken := make(map[int]struct{}, 8)
	collect := func(item *Ledger) {
		if item == nil {
			return
		}
		if identity := item.ServiceInstanceID; identity != "" && identity != e.cfg.ServiceInstanceID {
			taken[deriveShortInstanceTag(identity)] = struct{}{}
		}
		if item.Session != nil {
			if tag, ok := shortTagFromOperationReference(item.Session.Origin); ok {
				taken[tag] = struct{}{}
			}
		}
	}
	collect(record)
	for _, retired := range record.Retired {
		collect(retired.Record)
	}
	if len(taken) == 0 {
		return
	}
	tag, err := strconv.Atoi(e.instanceTagLocked())
	if err != nil {
		return
	}
	for step := 0; step < shortInstanceTagSpan; step++ {
		if _, used := taken[tag]; !used {
			e.shortInstanceTag = strconv.Itoa(tag)
			return
		}
		tag = (tag-shortInstanceTagMin+1)%shortInstanceTagSpan + shortInstanceTagMin
	}
}

// driveRecovery resolves the durable old ownership. It only reads device
// evidence and issues a precise close through the paired App when needed.
func (e *Engine) driveRecovery(ctx context.Context) {
	e.mu.Lock()
	record := e.recovery
	generation := device.TransportGenerationOf(ctx)
	if record == nil || e.recoveryRunning || e.recoveryLoading || e.shuttingDown ||
		(generation != 0 && generation != e.deviceGeneration) {
		e.mu.Unlock()
		return
	}
	ready, _ := e.appReadyLocked(time.Now())
	if !ready || !e.deviceReady {
		e.recoveryReason = "control_sync_pending"
		e.mu.Unlock()
		return
	}
	e.recoveryRunning = true
	reason := e.recoveryReason
	e.mu.Unlock()
	if e.log != nil {
		fields := []eventlog.Field{}
		if reason != "" {
			fields = append(fields, eventlog.Str("reason", reason))
		}
		e.log.EventCtx(ctx, eventlog.Info, "recovery.start", fields...)
	}
	defer func() { e.mu.Lock(); e.recoveryRunning = false; e.broadcastAppLocked(); e.mu.Unlock() }()

	e.recoveryRetire(ctx, record)
}

func (e *Engine) setRecoveryReason(reason string) {
	e.mu.Lock()
	e.recoveryReason = reason
	e.mu.Unlock()
}

func (e *Engine) finishRecovery(record *Ledger, app appState, displayID int, reason string) {
	e.mu.Lock()
	ready, _ := e.appReadyLocked(time.Now())
	if e.recovery != record || !ready || !e.deviceReady || e.shuttingDown ||
		e.app.InstanceID != app.InstanceID || e.app.ModeGeneration != app.ModeGeneration || e.app.Display != nil {
		e.recoveryReason = "control_sync_pending"
		e.mu.Unlock()
		return
	}
	e.recovery = nil
	e.ui, e.legacyUI = nil, nil
	e.uiCheckpointReady = false
	e.recovering = false
	e.recoveryReason = ""
	execution, recents := protocol.CleanupNotApplicable, protocol.CleanupNotApplicable
	if record.UI != nil && record.UI.State != uiStateMayDispatch {
		execution = protocol.CleanupConfirmed
	}
	if record.Cleanup != nil {
		if record.Cleanup.Execution != "" {
			execution = record.Cleanup.Execution
		}
		if record.Cleanup.Recents != "" {
			recents = record.Cleanup.Recents
		}
	}
	tasks, display := protocol.CleanupNotApplicable, protocol.CleanupNotApplicable
	if displayID > 0 {
		tasks, display = protocol.CleanupConfirmed, protocol.CleanupConfirmed
	}
	e.cleanup = &cleanupState{
		State: protocol.CleanupComplete, Execution: execution,
		Tasks: tasks, Recents: recents, Display: display, Reason: reason, StartedAt: time.Now(),
	}
	if e.session != nil {
		e.lastSession, e.session = e.session, nil
	}
	e.commands = nil
	e.broadcastAppLocked()
	e.mu.Unlock()
	if e.log != nil {
		e.log.Event(eventlog.Info, "recovery.complete", eventlog.Str("reason", reason))
	}
	e.persistAsync()
}

func unresolvedCleanupFact(state string) bool {
	return state == protocol.CleanupPending || state == protocol.CleanupUnconfirmed
}

func (e *Engine) restoreRecoveryLocked(record *Ledger) {
	if record == nil {
		return
	}
	if s := record.Session; s != nil {
		e.nextSession++
		e.session = &sessionState{Origin: s.Origin, Agent: s.Agent, Mode: s.Mode, State: SessionEnded,
			StartedAt: s.StartedAt, EndedAt: time.Now(), Reason: "service_restarted", Epoch: e.nextSession,
			AppInstanceID: s.AppInstanceID, ModeGeneration: s.ModeGeneration, CleanupStarted: true,
			Display: device.Display{ID: s.DisplayID, SFID: s.SFID, Width: s.Width, Height: s.Height, Density: s.Density, Rotation: s.Rotation, Generation: s.DisplayGeneration}}
		if len(record.Tasks) > 0 {
			e.session.Tasks = tasksFromLedger(record.Tasks)
		}
		e.operations[s.Origin] = &operationState{diag: diagOperation{registration: e.nextRegistrationLocked(), epoch: e.session.Epoch, origin: s.Origin, sealed: true}, ID: s.Origin, Agent: s.Agent, Kind: "start", State: OperationFinished,
			SessionOrigin: s.Origin, Outcome: OutcomeUncertain, Phase: "service_restarted", CreatedAt: s.StartedAt, FinishedAt: time.Now()}
	}
	if c := record.PendingClose; c != nil && c.DisplayID > 0 && c.AppInstanceID != "" && c.DisplayGeneration != "" {
		id := c.DisplayID
		e.commands = append(e.commands, &appCommand{Command: protocol.AppCommand{ID: c.ID, Kind: "close_display",
			TargetAppInstanceID: c.AppInstanceID, TargetDisplayID: &id, TargetGeneration: c.DisplayGeneration},
			Kind: "close_display", AppInstance: c.AppInstanceID, RequestedAt: c.RequestedAt})
	}
	// The runner identity is restored for barrier resolution only: it never
	// revives a session and never grants new input authority.
	e.shell = shellStateFromLedger(record.Shell)
	// The durable closure progress is restored so recovery can still tell a
	// shell-caused execution uncertainty (promotable by exact-chain release
	// evidence) from a sticky UI-input one. No chain is restarted.
	if c := record.Cleanup; c != nil {
		e.cleanup = &cleanupState{
			State: c.State, Execution: c.Execution, Tasks: c.Tasks,
			Recents: c.Recents, Display: c.Display, Reason: c.Reason,
			ExecReason: c.ExecReason, StartedAt: c.StartedAt,
			checkedTaskIDs:        append([]int(nil), c.CheckedTaskIDs...),
			needsExecutionRecheck: c.ExecutionRecheckRequired,
		}
	}
	e.restoreUIRecoveryLocked(record)
	if len(record.TaskTransfers) > 0 {
		e.transfers = nil
		for _, transfer := range record.TaskTransfers {
			copy := transfer
			e.transfers = append(e.transfers, &transferState{record: copy, durable: true})
		}
	}
}

// enqueueCancelCreateCommand requests release of the original create attempt.
func (e *Engine) enqueueCancelCreateCommand(createCommand, appInstance string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.enqueueCancelCreateCommandLocked(createCommand, appInstance, time.Now())
}

func (e *Engine) enqueueCancelCreateCommandLocked(createCommand, appInstance string, now time.Time) {
	if createCommand == "" || appInstance == "" {
		return
	}
	for _, pending := range e.commands {
		if pending.Kind == "cancel_create" && pending.Command.TargetCreateCommandID == createCommand &&
			pending.AppInstance == appInstance {
			return
		}
	}
	e.commands = append(e.commands, &appCommand{
		Command: protocol.AppCommand{ID: NewUUID(), Kind: "cancel_create", TargetAppInstanceID: appInstance,
			TargetCreateCommandID: createCommand},
		RequestedAt: now, Kind: "cancel_create", AppInstance: appInstance, Ready: true,
	})
	e.broadcastAppLocked()
}

// enqueueCloseCommand adds one precise close command for the original display.
func (e *Engine) enqueueCloseCommand(displayID int, generation, appInstance string) {
	id := NewUUID()
	e.mu.Lock()
	defer e.mu.Unlock()
	if displayID <= 0 || appInstance == "" || generation == "" {
		return
	}
	for _, pending := range e.commands {
		if pending.Kind == "close_display" && pending.Command.TargetDisplayID != nil &&
			*pending.Command.TargetDisplayID == displayID && pending.Command.TargetGeneration == generation &&
			pending.AppInstance == appInstance && pending.DeliveredAt.IsZero() {
			return
		}
	}
	e.commands = append(e.commands, &appCommand{
		Command: protocol.AppCommand{
			ID: id, Kind: "close_display", TargetAppInstanceID: appInstance,
			TargetDisplayID: &displayID, TargetGeneration: generation,
		},
		RequestedAt: time.Now(), Kind: "close_display", AppInstance: appInstance,
	})
	e.broadcastAppLocked()
}

// ledgerRecordLocked snapshots the minimal durable ownership facts.
func (e *Engine) ledgerRecordLocked() *Ledger {
	e.trimRetiredLocked()
	record := &Ledger{DroppedUnconfirmed: e.droppedUnconfirmed, Format: ledgerFormat, Version: ledgerVersion, ServiceInstanceID: e.cfg.ServiceInstanceID, UpdatedAt: time.Now(), AppInstanceID: e.app.InstanceID}
	if e.recovery != nil {
		return CloneLedger(e.recovery)
	}
	if e.session != nil && e.session.State != SessionEnded {
		record.Session = ledgerSessionOf(e.session)
		record.Tasks = ledgerTasksOf(e.session.Tasks)
		record.Shell = e.shell.ledger()
		if e.ui != nil {
			v := e.ui.record
			// The active session-level anchor is the durable fact that covers
			// every ordinary dispatch of this session. An unrelated snapshot
			// (app, shell, task transfer, keepalive) must project that anchor
			// instead of the in-memory terminal state of the last window, or a
			// crash would stop seeing an input that may still have been sent.
			// An unknown end is always written as it is.
			if e.session.UIAnchorDurable && v.State != uiStateUnknown {
				v.State = uiStateMayDispatch
			}
			record.UI = &v
		}
		if e.legacyUI != nil {
			v := *e.legacyUI
			record.LegacyUI = &v
		}
		for _, command := range e.commands {
			if command.Kind == "create_display" && command.Command.ID == e.session.CreateCommand {
				record.PendingCreate = &LedgerCommand{ID: command.Command.ID, Kind: command.Kind, AppInstanceID: command.AppInstance, RequestedAt: command.RequestedAt}
			}
		}
	}
	for _, r := range e.retired {
		record.Retired = append(record.Retired, r.ledger())
	}
	for _, transfer := range e.transfers {
		if transfer == nil {
			continue
		}
		record.TaskTransfers = append(record.TaskTransfers, transfer.record)
	}
	if e.stopBoundary != nil {
		record.Stop = &LedgerStop{AppInstanceID: e.stopBoundary.AppInstanceID, Seq: e.stopBoundary.Seq, AcceptedAt: e.stopBoundary.AcceptedAt}
	}
	return record
}

// persistLockRetry bounds one cancellable wait for the persistence slot.
const persistLockRetry = 10 * time.Millisecond

// lockPersist acquires the single persistence slot while staying responsive to
// ctx cancellation. STOP or a work deadline must never queue behind an
// in-flight snapshot write.
func (e *Engine) lockPersist(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for {
		if e.persistMu.TryLock() {
			return nil
		}
		timer := time.NewTimer(persistLockRetry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// persistSync durably records the current ownership before a new side effect.
func (e *Engine) persistSync(ctx context.Context) error {
	if err := e.lockPersist(ctx); err != nil {
		return err
	}
	defer e.persistMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.Lock()
	record := e.ledgerRecordLocked()
	e.mu.Unlock()
	saveCtx, cancel := context.WithTimeout(ctx, e.cfg.LedgerTimeout)
	defer cancel()
	if _, err := e.store.Save(saveCtx, record); err != nil {
		e.mu.Lock()
		e.ledgerUnsafe = true
		e.broadcastStatusLocked()
		e.mu.Unlock()
		if e.log != nil {
			e.log.Event(eventlog.Error, "ledger.save_failed", eventlog.Str("code", "ledger_unavailable"))
		}
		return err
	}
	e.mu.Lock()
	e.ledgerUnsafe = false
	e.broadcastStatusLocked()
	e.mu.Unlock()
	return nil
}

// persistAsync records progress without blocking STOP or delivery.
func (e *Engine) persistAsync() {
	e.persistScheduleMu.Lock()
	e.persistRequested = true
	if e.persistRunning {
		e.persistScheduleMu.Unlock()
		return
	}
	e.persistRunning = true
	e.wg.Add(1)
	e.persistScheduleMu.Unlock()
	go func() {
		defer e.wg.Done()
		for {
			e.persistScheduleMu.Lock()
			e.persistRequested = false
			e.persistScheduleMu.Unlock()
			_ = e.persistSync(context.Background())
			e.persistScheduleMu.Lock()
			if !e.persistRequested {
				e.persistRunning = false
				e.persistScheduleMu.Unlock()
				e.mu.Lock()
				e.broadcastStatusLocked()
				e.mu.Unlock()
				return
			}
			e.persistScheduleMu.Unlock()
		}
	}()
}

// calibrationIdleLocked reports whether this control beat is eligible to carry
// one UTC-offset sample: no starting or active session, no current work
// position or still-blocking managed shell, and no STOP or shutdown in the beat.
// The caller holds e.mu.
func (e *Engine) calibrationIdleLocked(now time.Time, beatStop bool) bool {
	if e.shuttingDown || beatStop {
		return false
	}
	if e.session != nil && e.session.State != SessionEnded {
		return false
	}
	if e.work != nil {
		return false
	}
	if e.shellBarrierLocked(e.shell, now) {
		return false
	}
	if e.stopPendingLocked() {
		return false
	}
	return true
}

// acceptUTCOffsetLocked stores one legal calibration sample that passed every
// gate twice (before and after the beat's own mutations). A failed gate is not
// an error: the sample is dropped and the cached offset keeps its last value.
// The caller holds e.mu.
func (e *Engine) acceptUTCOffsetLocked(offsetMinutes int, handshaked, wasIdle, beatStop bool, now time.Time) bool {
	if !handshaked || !wasIdle || !e.calibrationIdleLocked(now, beatStop) {
		return false
	}
	if offsetMinutes < protocol.MinUTCOffsetMinutes || offsetMinutes > protocol.MaxUTCOffsetMinutes {
		return false
	}
	if !e.utcOffsetAcceptedAt.IsZero() && now.Sub(e.utcOffsetAcceptedAt) < calibrationInterval {
		return false
	}
	e.utcOffsetMinutes = offsetMinutes
	e.utcOffsetValid = true
	e.utcOffsetAcceptedAt = now
	return true
}
