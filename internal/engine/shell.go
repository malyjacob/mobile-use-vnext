package engine

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Managed shell lifecycle states (Ledger.Shell.State).
const (
	ShellPreparing   = "preparing"
	ShellDispatched  = "dispatched"
	ShellRunning     = "running"
	ShellTerminating = "terminating"
	ShellConfirmed   = "confirmed"
	ShellAborted     = "aborted"
	// ShellUnknown is the bounded close-out state: the execution deadline and
	// the termination-confirmation budget both expired without proof that the
	// exact chain is gone. It opens the barrier and keeps the honest end fact.
	ShellUnknown = "unknown"
)

// Managed shell termination tokens. They are the public `termination` values
// and the runner's own end reasons.
const (
	terminationNotStarted = "not_started"
	terminationExited     = "exited"
	terminationTimeout    = "timeout"
	terminationCancelled  = "cancelled"
	terminationUnknown    = "unknown"
)

// shellPollInterval is the bounded spacing of runner metadata reads.
const shellPollInterval = 200 * time.Millisecond

// legacyShellDeadlineFallback is the execution budget used only for a restored
// record that has no recorded deadline. New records always persist one.
const legacyShellDeadlineFallback = 30 * time.Second

// shellStartAllowance bounds the dispatch-to-start path: Prepare (30s) plus
// Start (23s). The persisted execution bound is lowered once start evidence is
// observed.
const shellStartAllowance = 53 * time.Second

// shellState is the engine-owned identity of one managed runner. It survives
// the ordinary work slot only while the chain is unresolved; a closed-out
// chain keeps its identity in the orphan slot instead.
type shellState struct {
	RunnerID    string
	Dir         string
	OperationID string
	Agent       string
	Origin      string
	Epoch       int64

	AppInstanceID     string
	ModeGeneration    string
	DisplayID         int
	DisplayGeneration string
	Root              bool

	State        string
	Phase        string
	CommandRunes int

	StartedAt  time.Time
	DeadlineAt time.Time

	Start    device.ShellStart
	HasStart bool
	Done     device.ShellDone
	HasDone  bool

	Termination string
	ExitCode    *int
	OutputBytes int
	Truncated   *bool
	ConfirmedAt time.Time

	// orphanTried bounds the closure chain to one more exact termination
	// attempt for a chain that was already closed out in this process. It is
	// process-local: a restart starts a new bounded cleanup budget.
	orphanTried bool
}

// settled reports whether this run no longer keeps the admission barrier.
// A closed-out unknown chain is settled: the barrier is gone while the end fact
// stays unproven.
func (s *shellState) settled() bool {
	return s == nil || s.State == ShellConfirmed || s.State == ShellAborted || s.State == ShellUnknown
}

// provenGone reports whether the chain's end is proven: confirmed gone or
// provably never started. A closed-out unknown chain is neither, so every
// physical fact that needs "nothing can still run" must use this predicate.
func (s *shellState) provenGone() bool {
	return s == nil || s.State == ShellConfirmed || s.State == ShellAborted
}

func (s *shellState) ledger() *LedgerShell {
	if s == nil {
		return nil
	}
	record := &LedgerShell{
		RunnerID: s.RunnerID, Dir: s.Dir, OperationID: s.OperationID, Agent: s.Agent,
		Origin: s.Origin, Epoch: s.Epoch, AppInstanceID: s.AppInstanceID,
		ModeGeneration: s.ModeGeneration, DisplayID: s.DisplayID,
		DisplayGeneration: s.DisplayGeneration, Root: s.Root,
		State: s.State, Phase: s.Phase, CommandRunes: s.CommandRunes,
		StartedAt: s.StartedAt, DeadlineAt: s.DeadlineAt,
		Termination: s.Termination, ExitCode: s.ExitCode,
		OutputBytes: s.OutputBytes, Truncated: s.Truncated,
		ConfirmedAt: s.ConfirmedAt,
	}
	if s.HasStart {
		record.StartPID = s.Start.PID
		record.StartPGID = s.Start.PGID
		record.StartTicks = s.Start.StartTicks
		record.BootID = s.Start.BootID
	}
	return record
}

func shellStateFromLedger(record *LedgerShell) *shellState {
	if record == nil {
		return nil
	}
	run := &shellState{
		RunnerID: record.RunnerID, Dir: record.Dir, OperationID: record.OperationID,
		Agent: record.Agent, Origin: record.Origin, Epoch: record.Epoch, AppInstanceID: record.AppInstanceID,
		ModeGeneration: record.ModeGeneration, DisplayID: record.DisplayID,
		DisplayGeneration: record.DisplayGeneration, Root: record.Root,
		State: record.State, Phase: record.Phase, CommandRunes: record.CommandRunes,
		StartedAt: record.StartedAt, DeadlineAt: record.DeadlineAt,
		Termination: record.Termination, ExitCode: record.ExitCode,
		OutputBytes: record.OutputBytes, Truncated: record.Truncated,
		ConfirmedAt: record.ConfirmedAt,
	}
	if record.StartPID > 0 {
		run.HasStart = true
		run.Start = device.ShellStart{
			HasIdentity: true, PID: record.StartPID, PGID: record.StartPGID,
			StartTicks: record.StartTicks, BootID: record.BootID,
		}
	}
	if run.State == "" {
		run.State = ShellDispatched
	}
	return run
}

// shellBarrierLimit is the latest instant an unresolved managed chain may keep
// the ordinary work position closed: its execution deadline plus the
// termination-confirmation budget and a small dispatch margin. A record with no
// recorded time bound has no barrier left.
func (e *Engine) shellBarrierLimit(run *shellState) time.Time {
	if run == nil {
		return time.Time{}
	}
	base := run.DeadlineAt
	if base.IsZero() {
		base = run.StartedAt.Add(legacyShellDeadlineFallback)
	}
	return base.Add(e.cfg.ShellConfirmTimeout + 3*time.Second)
}

// shellBarrierLocked reports whether this run still closes ordinary admission.
// The bound is a time fact, so no unresolved chain can block forever.
func (e *Engine) shellBarrierLocked(run *shellState, now time.Time) bool {
	if run == nil || run.settled() {
		return false
	}
	return now.Before(e.shellBarrierLimit(run))
}

// shellUnprovenLocked reports a managed chain that may still be running. It
// keeps the cleanup execution fact unconfirmed even after the barrier opened.
func (e *Engine) shellUnprovenLocked() bool {
	if e.shell != nil && !e.shell.provenGone() {
		return true
	}
	return e.shellOrphan != nil && !e.shellOrphan.provenGone()
}

// closeOutUnresolvedShell ends the bounded wait for an unresolved chain. The
// exact identity moves to the single orphan slot so the closure chain may try
// one more termination; the barrier opens and no physical fact is claimed. The
// caller must not hold e.mu.
func (e *Engine) closeOutUnresolvedShell(run *shellState) {
	if run == nil {
		return
	}
	e.mu.Lock()
	if run.settled() {
		e.mu.Unlock()
		return
	}
	e.noteShellTerminalLocked(run)
	run.State, run.Phase = ShellUnknown, "unconfirmed"
	run.Termination, run.ExitCode = terminationUnknown, nil
	run.ConfirmedAt = time.Now()
	if e.shell == run {
		e.shell = nil
	}
	e.shellOrphan = run
	e.markShellChainUnconfirmedLocked(run)
	e.refreshExecutionUnknownLocked()
	e.broadcastAppLocked()
	e.mu.Unlock()
	e.persistAsync()
	e.logShell("shell.barrier_released", run,
		eventlog.Str("phase", "unconfirmed"),
		eventlog.Str("termination", terminationUnknown))
}

// shellDirScope maps the generation capability to the device workspace scope.
// A root generation always uses the root domain even when the caller did not
// ask for root privileges.
func shellDirScope(rootAvailable bool) string {
	if rootAvailable {
		return device.ShellScopeRoot
	}
	return device.ShellScopeShell
}

// settleShellWorkLocked clears the temporary protection of one shell work slot
// exactly once. A settlement instant at or past the work deadline is recorded
// as that deadline, so a late receipt and the housekeeping clock settle the
// same way no matter which one gets the state lock first. When renew is set,
// the original session is still active at that instant and the instant is
// inside the effective expiry (the protection itself may be the only remaining
// window), the ordinary lease is raised to the instant plus
// ActivityLeaseDuration. The caller holds e.mu.
func (e *Engine) settleShellWorkLocked(work *workState, settleAt time.Time, renew bool) {
	if work == nil || work.Kind != WorkShell || work.Settled {
		return
	}
	if renew && !work.Revoked && !work.Deadline.IsZero() && !settleAt.Before(work.Deadline) {
		settleAt = work.Deadline
	}
	valid := renew && !work.Revoked && e.session != nil && e.session.State == SessionActive &&
		e.session.Origin == work.SessionOrigin && e.session.Epoch == work.SessionEpoch &&
		!settleAt.After(e.effectiveSessionExpiryLocked())
	work.Settled = true
	work.ProtectionUntil = time.Time{}
	if valid {
		if next := settleAt.Add(e.cfg.ActivityLeaseDuration); next.After(e.session.ExpiresAt) {
			e.session.ExpiresAt = next
		}
	}
}

// settleShellWork is the early settlement of a terminal path, before any
// bounded physical confirmation. Only dispatched work may renew the lease. The
// settlement instant is taken under the same lock that clears the protection.
func (e *Engine) settleShellWork(work *workState) {
	e.mu.Lock()
	now := time.Now()
	renew := work != nil && work.Dispatched
	e.settleShellWorkLocked(work, now, renew)
	e.mu.Unlock()
}

// settleShellWorkOnExit is the safety net on every Shell return: an early
// rejection lifts protection without ever extending an undelivered work slot.
func (e *Engine) settleShellWorkOnExit(work *workState) {
	e.mu.Lock()
	now := time.Now()
	renew := work != nil && work.Dispatched
	e.settleShellWorkLocked(work, now, renew)
	e.mu.Unlock()
}

// shellWorkStoppedLocked distinguishes a real STOP/end/session-generation
// revocation from a plain work-deadline expiry of a still-live session. The
// caller holds e.mu.
func (e *Engine) shellWorkStoppedLocked(work *workState, now time.Time) bool {
	if work == nil {
		return true
	}
	if work.Revoked || e.shuttingDown {
		return true
	}
	if e.session == nil || e.session.State == SessionEnded ||
		e.session.Origin != work.SessionOrigin || e.session.Epoch != work.SessionEpoch {
		return true
	}
	if work.Settled {
		// The clock already settled this slot while the session stayed live.
		return false
	}
	if e.work != work || e.deviceDisconnectedLocked() {
		return true
	}
	if work.Ctx != nil {
		err := work.Ctx.Err()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return true
		}
	}
	if !now.Before(e.effectiveSessionExpiryLocked()) {
		return true
	}
	return false
}

func (e *Engine) shellWorkStopped(work *workState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.shellWorkStoppedLocked(work, time.Now())
}

// markShellChainUnconfirmedLocked records that a closed-out chain may still be
// running. The caller holds e.mu.
func (e *Engine) markShellChainUnconfirmedLocked(run *shellState) {
	if e.cleanup != nil && e.session != nil && e.session.Epoch == run.Epoch {
		if e.cleanup.Execution != protocol.CleanupUnconfirmed {
			e.cleanup.Execution = protocol.CleanupUnconfirmed
			if e.cleanup.ExecReason == "" {
				e.cleanup.ExecReason = "shell_chain"
			}
			if e.cleanup.Error == nil {
				e.cleanup.Error = &protocol.Error{Code: "execution_unconfirmed",
					Message: "存在未确认结束的受管命令"}
			}
		}
		e.cleanup.needsExecutionRecheck = true
	}
}

// freezeShellDeadlineLocked records the work-deadline terminal of a dispatched
// shell: the operation is uncertain, the exact chain moves to the orphan slot
// and the cleanup execution fact stays unconfirmed. The caller holds e.mu.
func (e *Engine) freezeShellDeadlineLocked(work *workState, run *shellState) {
	if work == nil || work.Kind != WorkShell {
		return
	}
	if op := e.operations[work.OperationID]; op != nil && op.State == OperationRunning {
		op.State, op.FinishedAt = OperationFinished, time.Now()
		op.Phase = "work_deadline"
		if run != nil && run.State == ShellConfirmed {
			op.Outcome = OutcomeExecuted
			op.Error = nil
			op.Shell = &protocol.ShellView{Termination: run.Termination, ExitCode: run.ExitCode}
			op.Activity.ShellTermination = run.Termination
			op.Activity.ExitCode = cloneControlInt(run.ExitCode)
		} else {
			op.Outcome = OutcomeUncertain
			op.Error = protocol.NewError(504, protocol.CodeShellUnknown,
				"受管命令的工作期限已到，结束状态未确认").Public()
			op.Shell = &protocol.ShellView{Termination: terminationUnknown}
			op.Activity.ShellTermination = terminationUnknown
			op.Activity.ExitCode = nil
		}
		e.sealDiagnosisLocked(op)
		e.recordSessionLastWorkLocked(op, controlCodeOf(op), op.FinishedAt)
		e.broadcastStatusLocked()
	}
	if run == nil || run.OperationID != work.OperationID || run.settled() {
		return
	}
	e.noteShellTerminalLocked(run)
	run.State, run.Phase = ShellUnknown, "unconfirmed"
	run.Termination, run.ExitCode = terminationUnknown, nil
	run.ConfirmedAt = time.Now()
	if e.shell == run {
		e.shell = nil
	}
	e.shellOrphan = run
	e.markShellChainUnconfirmedLocked(run)
	e.refreshExecutionUnknownLocked()
	e.broadcastAppLocked()
}

// freezeShellNotDispatchedLocked records a work slot that expired before its
// dispatch boundary. It is not a user revocation and never renews a lease.
func (e *Engine) freezeShellNotDispatchedLocked(work *workState) {
	if work == nil || work.Kind != WorkShell {
		return
	}
	op := e.operations[work.OperationID]
	if op == nil || op.State != OperationRunning {
		return
	}
	op.State, op.FinishedAt = OperationFinished, time.Now()
	op.Phase = "work_deadline"
	op.Outcome = OutcomeNotExecuted
	apiErr := protocol.NewError(503, protocol.CodeDeviceUnavailable, "命令未派发：工作期限已到")
	op.Error = apiErr.Public()
	if apiErr.HTTPStatus != 0 && apiErr.HTTPStatus != protocol.Status(apiErr.Code) {
		op.HTTPStatus = apiErr.HTTPStatus
	}
	op.Shell = &protocol.ShellView{Termination: terminationNotStarted}
	op.Activity.ShellTermination = terminationNotStarted
	op.Activity.ExitCode = nil
	e.sealDiagnosisLocked(op)
	e.recordSessionLastWorkLocked(op, controlCodeOf(op), op.FinishedAt)
	e.broadcastStatusLocked()
}

// detachShellWorkLocked handles the shell-specific part of an abandoned work
// slot. A revoked slot lifts protection without renewal; a dispatched slot
// settles at the work deadline and freezes as uncertain; a pre-dispatch slot
// lifts protection and freezes as not executed. The caller holds e.mu.
func (e *Engine) detachShellWorkLocked(work *workState) {
	if work == nil || work.Kind != WorkShell {
		return
	}
	run := e.shell
	if run != nil && run.OperationID != work.OperationID {
		run = nil
	}
	if work.Settled {
		if !work.Revoked && work.Dispatched {
			e.freezeShellDeadlineLocked(work, run)
		}
		return
	}
	switch {
	case work.Revoked:
		e.settleShellWorkLocked(work, time.Now(), false)
	case work.Dispatched:
		e.settleShellWorkLocked(work, work.Deadline, true)
		e.freezeShellDeadlineLocked(work, run)
	default:
		e.settleShellWorkLocked(work, time.Now(), false)
		e.freezeShellNotDispatchedLocked(work)
	}
}

// Shell runs one managed command. The reference only locates the original
// session: it may name a retired/claimed/expired O of the live session or a P
// whose SessionOrigin is that session. The command text is passed to the
// runner as stdin bytes only; it is never persisted, logged or echoed.
//
// A request-context cancellation does not abandon the exact-chain barrier: the
// termination confirmation uses an independent bounded context.
func (e *Engine) Shell(ctx context.Context, agent, p string, req *protocol.ShellRequest) (finalResult *protocol.Result, finalErr *protocol.APIError) {
	op, duplicate, apiErr := e.registerOperationCtx(ctx, p, agent, "shell")
	if apiErr != nil {
		return nil, apiErr
	}
	if duplicate != nil {
		return duplicate, nil
	}
	if req != nil {
		// The request shape is known before admission; only the controlled
		// length and the root flag are projected, never the command text.
		activity := controlActivity{
			Action: "shell", CommandLen: controlInt(len([]rune(req.Command))),
		}
		if req.Root {
			activity.Action = "root"
		}
		e.setControlActivity(op, activity)
	}
	if req == nil || req.Command == "" {
		return e.finishWithError(op, "admission", protocol.Invalid("shell 需要非空 command")), nil
	}
	timeoutSeconds, apiErr := req.EffectiveTimeoutSeconds()
	if apiErr != nil {
		return e.finishWithError(op, "admission", apiErr), nil
	}
	shellBudget := time.Duration(timeoutSeconds) * time.Second
	defer func() { e.applyFrozenResult(op, &finalResult) }()
	e.setOperationReference(op, referenceKind(req.Reference), req.Reference)

	session, admissionErr := e.shellAdmissionLocked(agent, req.Reference)
	if admissionErr != nil {
		return e.finishWithError(op, "admission", admissionErr), nil
	}
	// A quick capability read keeps the idle non-root rejection ahead of the
	// work slot while preserving the existing busy precedence.
	e.mu.Lock()
	rootAvailablePre := e.deviceReady && !e.deviceLinkLost && e.deviceRootAvailable
	e.mu.Unlock()
	if req.Root && !rootAvailablePre {
		return e.finishWithError(op, "admission",
			protocol.NewError(409, protocol.CodeRootUnavailable, "未取得 root 权限")), nil
	}

	work, busy := e.acquireShellWork(op, shellBudget, session)
	if busy != nil {
		// A busy device never consumes or retires the caller's observation.
		return e.finishWithError(op, "admission", busy), nil
	}
	defer e.releaseWork(work)
	// Every return path lifts the temporary protection; only dispatched work
	// may renew the ordinary lease.
	defer e.settleShellWorkOnExit(work)
	e.setOperationPhase(op, "admission")
	e.setWorkPhase(work, "shell.preparing")

	runID := NewUUID()
	run := &shellState{
		RunnerID: runID, OperationID: op.ID, Agent: agent,
		Origin: session.Origin, Epoch: session.Epoch,
		AppInstanceID: session.AppInstanceID, ModeGeneration: session.ModeGeneration,
		DisplayID: session.Display.ID, DisplayGeneration: session.Display.Generation,
		Root: req.Root, State: ShellPreparing, Phase: "preparing",
		CommandRunes: len([]rune(req.Command)),
		StartedAt:    time.Now(),
	}
	run.DeadlineAt = run.StartedAt.Add(shellStartAllowance + shellBudget)

	// Ownership is durable before any device write. A failed durable write
	// means the command is not dispatched at all. The scope is frozen from the
	// same locked read that revalidates the session and the live capability.
	e.mu.Lock()
	if !e.workAuthorizedLocked(work, time.Now()) || e.session == nil || e.session.Epoch != session.Epoch {
		e.mu.Unlock()
		return e.finishWithError(op, "admission",
			protocol.NewError(409, protocol.CodeStopped, "命令未派发：原会话已撤销")), nil
	}
	if !e.deviceReady || e.deviceDisconnectedLocked() {
		e.mu.Unlock()
		return e.finishWithError(op, "admission",
			protocol.NewError(503, protocol.CodeDeviceUnavailable, "设备未就绪")), nil
	}
	if req.Root && !e.deviceRootAvailable {
		e.mu.Unlock()
		return e.finishWithError(op, "admission",
			protocol.NewError(409, protocol.CodeRootUnavailable, "未取得 root 权限")), nil
	}
	run.Dir = shellDirScope(e.deviceRootAvailable)
	op.SessionOrigin = session.Origin
	op.bindDiagnosis(session)
	e.shell = run
	e.mu.Unlock()

	persistCtx, cancelPersist := context.WithTimeout(work.Ctx, e.cfg.LedgerTimeout)
	persistErr := e.persistSync(persistCtx)
	cancelPersist()
	if persistErr != nil {
		code, message := protocol.CodeDeviceUnavailable, "恢复账本不可写，命令未派发"
		if e.shellWorkStopped(work) {
			code, message = protocol.CodeStopped, "命令未派发：原会话已撤销"
		}
		return e.finishShellNotStarted(op, work, run, code, message), nil
	}

	// Dispatch boundary. One lock acquisition records the unknown dispatch
	// before any device write. The ready observation keeps its status and the
	// confirmed baseline is kept, so the next act revalidates the live target
	// against that O and the next observe still has its delta reference. The
	// projector is deliberately not reset: leaving its ref counter alone keeps
	// conservatively allocated refs.
	dispatchAt := time.Now()
	e.mu.Lock()
	if !e.workAuthorizedLocked(work, dispatchAt) || e.session == nil ||
		e.session.Epoch != run.Epoch || e.session.State != SessionActive {
		e.mu.Unlock()
		return e.finishShellNotStarted(op, work, run,
			protocol.CodeStopped, "命令未派发：原会话已撤销"), nil
	}
	work.Dispatched = true
	work.DispatchUnknown = true
	e.session.ExecutionUnknown = true
	e.executionEvidenceRevision++
	run.State, run.Phase = ShellDispatched, "dispatch"
	run.StartedAt = dispatchAt
	// The latest possible start is after Prepare (30s) and Start (23s). The
	// persisted bound is lowered to the observed start evidence below.
	run.DeadlineAt = dispatchAt.Add(shellStartAllowance + shellBudget)
	e.shell = run
	e.mu.Unlock()
	e.setWorkPhase(work, "shell.dispatch")
	e.logShell("shell.dispatch", run, eventlog.Str("phase", "dispatch"))

	// The boundary is crossed; a revocation before prepare is provably not
	// started and is reported as such (never as a dispatched unknown).
	if e.workRevoked(work) {
		return e.finishShellNotStarted(op, work, run, protocol.CodeStopped,
			"命令未启动：原会话已撤销"), nil
	}

	prepareCtx, cancelPrepare := context.WithTimeout(work.Ctx, 30*time.Second)
	prepareErr := e.dev.PrepareManagedShell(prepareCtx, run.RunnerID, []byte(req.Command), run.Dir)
	cancelPrepare()
	if prepareErr != nil {
		if e.workRevoked(work) {
			return e.finishShellNotStarted(op, work, run, protocol.CodeStopped,
				"命令未启动：原会话已撤销"), nil
		}
		return e.finishShellNotStarted(op, work, run, protocol.CodeShellStartFailed,
			"命令未能启动"), nil
	}

	startCtx, cancelStart := context.WithTimeout(work.Ctx, e.cfg.ShellStartTimeout+20*time.Second)
	start, startErr := e.dev.StartManagedShell(startCtx, run.RunnerID, run.Dir, shellBudget)
	cancelStart()
	if startErr != nil {
		if errors.Is(startErr, device.ErrShellNotStarted) {
			if e.workRevoked(work) {
				return e.finishShellNotStarted(op, work, run, protocol.CodeStopped,
					"命令未启动：原会话已撤销"), nil
			}
			return e.finishShellNotStarted(op, work, run, protocol.CodeShellStartFailed,
				"命令未能启动"), nil
		}
		if e.workRevoked(work) {
			// The dispatch may still have reached the runner; only a confirmed
			// stop may release the barrier.
			return e.finishShellRevoked(op, work, run), nil
		}
		// The start state is unknown. Keep the persisted barrier at the latest
		// possible start instant so recovery never waits past the work slot.
		latestStart := dispatchAt.Add(shellStartAllowance)
		if now := time.Now(); now.Before(latestStart) {
			latestStart = now
		}
		e.mu.Lock()
		run.DeadlineAt = latestStart.Add(shellBudget)
		e.mu.Unlock()
		return e.finishShellUncertain(op, work, run, "无法确认本次命令开始状态"), nil
	}

	e.mu.Lock()
	startEvidenceAt := time.Now()
	run.Start, run.HasStart = start, start.HasIdentity
	run.State, run.Phase = ShellRunning, "running"
	run.DeadlineAt = startEvidenceAt.Add(shellBudget)
	e.mu.Unlock()
	e.setWorkPhase(work, "shell.running")
	e.persistAsync()

	waited := e.awaitManagedShell(work, run, run.DeadlineAt)
	switch {
	case waited.revoked:
		return e.finishShellRevoked(op, work, run), nil
	case waited.workDeadline:
		return e.finishShellWorkDeadline(op, work, run), nil
	case waited.hasDone:
		return e.finishShellDone(op, work, run, waited.done), nil
	default:
		return e.finishShellTimeout(op, work, run), nil
	}
}

// shellAdmissionLocked resolves the reference to the current active session and
// applies the base gates. It performs no device I/O and never claims or retires
// the referenced observation.
func (e *Engine) shellAdmissionLocked(agent, reference string) (*sessionState, *protocol.APIError) {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	kind, obs, op := e.findReferenceLocked(reference)
	var session *sessionState
	switch kind {
	case "O":
		if obs == nil || obs.Agent != agent {
			return nil, protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")
		}
		session = e.sessionByEpochLocked(obs.SessionEpoch)
		if session == nil {
			return nil, protocol.NewError(409, protocol.CodeReferenceNoSession,
				"原观察没有可用的会话")
		}
	case "P":
		if op == nil {
			if _, closed := e.closed[reference]; closed {
				return nil, protocol.NewError(409, protocol.CodeRequestClosed,
					"原请求已封闭且未执行")
			}
			return nil, protocol.NewError(409, protocol.CodeOperationUnknown, "原操作不可用")
		}
		if op.Agent != agent {
			return nil, protocol.NewError(409, protocol.CodeOperationNotFound, "原操作不可用")
		}
		if op.SessionOrigin == "" {
			return nil, protocol.NewError(409, protocol.CodeReferenceNoSession,
				"原操作没有可用的会话")
		}
		session = e.sessionByOriginLocked(op.SessionOrigin)
		if session == nil {
			return nil, protocol.NewError(409, protocol.CodeReferenceNoSession,
				"原操作没有可用的会话")
		}
	default:
		return nil, protocol.Invalid("reference 类型无效")
	}
	switch {
	case session.State == SessionEnded:
		return nil, protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
	case session != e.session || session.State != SessionActive:
		return nil, protocol.NewError(409, protocol.CodeReferenceNoSession,
			"原会话不是当前活动会话")
	case !e.liveSessionBeforeDeadlineLocked(session, now):
		return nil, protocol.NewError(409, protocol.CodeSessionExpired, "原会话已过期")
	}
	if ready, why := e.appReadyLocked(now); !ready {
		return nil, startBlockedError(why)
	}
	if session.AppInstanceID != e.app.InstanceID {
		return nil, startBlockedError(protocol.CodeControlUnavailable)
	}
	if session.Mode != e.app.Mode || session.ModeGeneration != e.app.ModeGeneration {
		return nil, startBlockedError(protocol.CodeModeNotSelected)
	}
	return session, nil
}

// shellWait is one bounded wait result for the managed runner.
type shellWait struct {
	done         device.ShellDone
	hasDone      bool
	revoked      bool
	workDeadline bool
}

// awaitManagedShell polls the runner metadata until a done receipt appears, the
// execution budget expires, the work deadline freezes the slot or the work is
// revoked. Device round trips happen outside the state lock.
func (e *Engine) awaitManagedShell(work *workState, run *shellState, deadline time.Time) shellWait {
	timer := time.NewTimer(shellPollInterval)
	defer timer.Stop()
	for {
		if e.shellWorkStopped(work) {
			return shellWait{revoked: true}
		}
		if work.Settled {
			// The clock settled the slot and cancelled its context; this is the
			// work deadline, not a user revocation.
			return shellWait{workDeadline: true}
		}
		if work.Ctx.Err() != nil {
			if errors.Is(work.Ctx.Err(), context.DeadlineExceeded) {
				return shellWait{workDeadline: true}
			}
			return shellWait{revoked: true}
		}
		if !work.Deadline.IsZero() && !time.Now().Before(work.Deadline) {
			return shellWait{workDeadline: true}
		}
		inspectCtx, cancel := context.WithTimeout(work.Ctx, 8*time.Second)
		snapshot, err := e.dev.InspectManagedShell(inspectCtx, run.RunnerID, run.Dir)
		cancel()
		if err == nil {
			e.recordShellSnapshot(run, snapshot)
			if snapshot.HasDone {
				return shellWait{done: snapshot.Done, hasDone: true}
			}
		}
		if !time.Now().Before(deadline) {
			return shellWait{}
		}
		select {
		case <-timer.C:
		case <-work.Ctx.Done():
		}
		timer.Reset(shellPollInterval)
	}
}

func (e *Engine) recordShellSnapshot(run *shellState, snapshot device.ShellSnapshot) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if snapshot.HasStart && !run.HasStart {
		run.Start, run.HasStart = snapshot.Start, true
	}
	if snapshot.HasDone {
		run.Done, run.HasDone = snapshot.Done, true
	}
}

// finishShellDone classifies a runner that produced its own end receipt.
func (e *Engine) finishShellDone(op *operationState, work *workState, run *shellState,
	done device.ShellDone) *protocol.Result {
	switch done.Reason {
	case terminationExited:
		return e.finishShellConfirmed(op, work, run, terminationExited, done.ExitCode, "finished")
	case terminationTimeout:
		return e.finishShellConfirmed(op, work, run, terminationTimeout, nil, "finished")
	case terminationCancelled:
		return e.finishShellConfirmed(op, work, run, terminationCancelled, nil, "finished")
	default:
		// The runner finalized but could not prove how the command ended. The
		// chain is gone; the action result stays unknown.
		e.confirmShellBarrier(run, terminationUnknown, nil)
		e.persistAsync()
		e.removeManagedShellDir(run)
		return e.finishShellUncertain(op, work, run, "无法确认本次命令结束状态")
	}
}

// finishShellTimeout terminates a run that exceeded its execution budget. The
// termination attempt spends the confirmation budget; when it cannot prove the
// exact chain gone the chain is closed out as unconfirmed, the work position is
// released and the identity moves to the orphan slot. The result stays
// uncertain.
func (e *Engine) finishShellTimeout(op *operationState, work *workState, run *shellState) *protocol.Result {
	e.settleShellWork(work)
	e.setWorkPhase(work, "shell.terminating")
	termination, err := e.terminateShellRun(run, terminationTimeout)
	if err != nil || !termination.Confirmed {
		e.closeOutUnresolvedShell(run)
		return e.finishShellUncertain(op, work, run, "命令超时后无法确认受管链已停止")
	}
	return e.finishShellConfirmed(op, work, run, terminationTimeout, nil, "finished")
}

// finishShellRevoked terminates a cancelled run. A natural exit recorded before
// the signal keeps its own fact; a confirmed stop is a cancellation fact. An
// unconfirmed stop closes out exactly like a timed-out chain.
func (e *Engine) finishShellRevoked(op *operationState, work *workState, run *shellState) *protocol.Result {
	e.settleShellWork(work)
	e.setWorkPhase(work, "shell.terminating")
	termination, err := e.terminateShellRun(run, terminationCancelled)
	if err != nil || !termination.Confirmed {
		e.closeOutUnresolvedShell(run)
		return e.finishShellUncertain(op, work, run, "取消后无法确认受管链已停止")
	}
	if termination.ExitCode != nil {
		return e.finishShellConfirmed(op, work, run, terminationExited, termination.ExitCode, "executed_revoked")
	}
	return e.finishShellConfirmed(op, work, run, terminationCancelled, nil, "executed_revoked")
}

// finishShellNotStarted records a provably unstarted command. The dispatch
// boundary was crossed, so the response carries termination=not_started. The
// ready observation was never touched and no observation is published.
func (e *Engine) finishShellNotStarted(op *operationState, work *workState, run *shellState,
	code, message string) *protocol.Result {
	e.settleShellWork(work)
	frozen := false
	e.mu.Lock()
	if work != nil && work.Settled && op != nil && op.State == OperationFinished {
		// The clock already froze this operation. A late handler must not claim
		// that a possibly dispatched chain never started.
		frozen = true
	} else {
		e.noteShellTerminalLocked(run)
		run.State, run.Phase = ShellAborted, "not_started"
		run.Termination = terminationNotStarted
		run.ConfirmedAt = time.Now()
		work.DispatchUnknown = false
		if e.session != nil && e.session.Epoch == run.Epoch {
			e.session.ExecutionUnknown = e.executionUnknownLocked()
		}
		if e.shell == run {
			e.shell = nil
		}
		if e.shellOrphan == run {
			e.shellOrphan = nil
		}
		e.confirmRetiredShellLocked(run)
		if e.session != nil && e.session.Epoch == run.Epoch {
			e.confirmCleanupBarrierLocked()
		}
		e.broadcastStatusLocked()
	}
	e.mu.Unlock()
	if !frozen {
		e.persistAsync()
		e.removeManagedShellDir(run)
	}

	apiErr := protocol.NewError(protocol.Status(code), code, message)
	apiErr.Outcome = OutcomeNotExecuted
	result := &protocol.Result{
		Outcome: OutcomeNotExecuted,
		Shell:   &protocol.ShellView{Termination: terminationNotStarted},
	}
	return e.finishShellResult(op, work, result, OutcomeNotExecuted, apiErr)
}

// finishShellUncertain keeps the exact-chain barrier closed. No observation is
// published and no output is claimed.
func (e *Engine) finishShellUncertain(op *operationState, work *workState, run *shellState,
	message string) *protocol.Result {
	e.settleShellWork(work)
	e.mu.Lock()
	if !run.settled() {
		run.Phase = "unconfirmed"
	}
	e.mu.Unlock()
	e.persistAsync()
	apiErr := protocol.NewError(504, protocol.CodeShellUnknown, message)
	apiErr.Outcome = OutcomeUncertain
	result := &protocol.Result{
		Outcome: OutcomeUncertain,
		Shell:   &protocol.ShellView{Termination: terminationUnknown},
	}
	e.logShell("shell.uncertain", run,
		eventlog.Str("phase", "uncertain"), eventlog.Str("state", run.State))
	return e.finishShellResult(op, nil, result, OutcomeUncertain, apiErr)
}

// finishShellWorkDeadline settles a dispatched shell whose work slot expired
// while its original session is still live. The result is uncertain, the exact
// chain keeps no proven end fact and the work position is released by the
// caller's defer.
func (e *Engine) finishShellWorkDeadline(op *operationState, work *workState, run *shellState) *protocol.Result {
	e.mu.Lock()
	if !work.Settled {
		e.settleShellWorkLocked(work, work.Deadline, true)
		e.freezeShellDeadlineLocked(work, run)
	}
	e.mu.Unlock()
	e.persistAsync()
	apiErr := protocol.NewError(504, protocol.CodeShellUnknown,
		"受管命令的工作期限已到，结束状态未确认")
	apiErr.Outcome = OutcomeUncertain
	result := &protocol.Result{
		Outcome: OutcomeUncertain,
		Shell:   &protocol.ShellView{Termination: terminationUnknown},
	}
	e.logShell("shell.uncertain", run,
		eventlog.Str("phase", "work_deadline"), eventlog.Str("termination", terminationUnknown))
	return e.finishShellResult(op, nil, result, OutcomeUncertain, apiErr)
}

// finishShellConfirmed records one confirmed end, reads the bounded output
// once and promotes the cleanup barrier. It publishes no observation: the
// screen is only inspected again by the caller's next read.
func (e *Engine) finishShellConfirmed(op *operationState, work *workState, run *shellState,
	termination string, exitCode *int, phase string) *protocol.Result {
	e.settleShellWork(work)
	e.noteKnownOutcome(op, OutcomeExecuted)
	output, truncated, outputErr := e.readShellOutput(run)
	e.confirmShellBarrier(run, termination, exitCode)
	e.persistAsync()
	e.removeManagedShellDir(run)

	result := &protocol.Result{
		Outcome: OutcomeExecuted,
		Shell: &protocol.ShellView{
			Termination: termination, ExitCode: exitCode,
			Output: output, Truncated: truncated, OutputError: outputErr,
		},
	}
	extra := []eventlog.Field{
		eventlog.Str("phase", phase),
		eventlog.Str("termination", termination),
		eventlog.Int("bytes", run.OutputBytes),
	}
	if exitCode != nil {
		extra = append(extra, eventlog.Int("exit_code", *exitCode))
	}
	if truncated != nil {
		extra = append(extra, eventlog.Bool("truncated", *truncated))
	}
	if outputErr != nil && outputErr.Code == protocol.CodeShellOutput {
		e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
			r.ObsErrorCode = protocol.CodeShellOutput
		})
	}
	e.logShell("shell.finish", run, extra...)
	return e.finishShellResult(op, work, result, OutcomeExecuted, nil)
}

// confirmShellBarrier marks the exact runner gone and clears the barrier. It is
// release-of-barrier evidence only: the action outcome is never rewritten.
func (e *Engine) confirmShellBarrier(run *shellState, termination string, exitCode *int) {
	e.mu.Lock()
	e.noteShellTerminalLocked(run)
	run.State, run.Phase = ShellConfirmed, "confirmed"
	run.Termination, run.ExitCode = termination, exitCode
	if run.HasDone {
		run.Truncated = run.Done.Truncated
		if run.Done.HasBytes {
			run.OutputBytes = run.Done.Bytes
		}
	}
	run.ConfirmedAt = time.Now()
	if e.session != nil && e.session.Epoch == run.Epoch {
		e.session.ExecutionUnknown = e.executionUnknownLocked()
	}
	if e.work != nil && e.work.OperationID == run.OperationID {
		e.work.DispatchUnknown = false
	}
	if e.shell == run {
		e.shell = nil
	}
	if e.shellOrphan == run {
		e.shellOrphan = nil
	}
	e.confirmRetiredShellLocked(run)
	if e.session != nil && e.session.Epoch == run.Epoch {
		e.confirmCleanupBarrierLocked()
	}
	e.broadcastStatusLocked()
	e.mu.Unlock()
	e.launchExecutionCleanupRecheck()
}

// readShellOutput reads the retained prefix exactly once. An unreadable output
// is reported in shell.output_error and never changes the end fact.
func (e *Engine) readShellOutput(run *shellState) (*string, *bool, *protocol.Error) {
	ctx, cancel := context.WithTimeout(e.bindCleanupReadGeneration(context.Background()), 12*time.Second)
	defer cancel()
	data, err := e.dev.ReadManagedShellOutput(ctx, run.RunnerID, run.Dir)
	if err != nil {
		truncated := run.Truncated
		if truncated == nil && run.HasDone {
			truncated = run.Done.Truncated
		}
		return nil, truncated, &protocol.Error{
			Code: protocol.CodeShellOutput, Message: "命令已结束，但未能取得输出内容",
		}
	}
	limit := e.cfg.ShellOutputBytes
	if limit <= 0 {
		limit = 65536
	}
	text := strings.ToValidUTF8(string(data), "\uFFFD")
	truncated := run.Truncated
	if truncated == nil && run.HasDone {
		// The runner's own receipt is trusted truncation evidence even when the
		// text could not be read.
		truncated = run.Done.Truncated
	}
	if len(text) > limit {
		text = text[:limit]
		// A byte limit may split the last multi-byte rune; trim only that
		// incomplete tail so the text projection stays valid.
		for len(text) > 0 && !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
		value := true
		truncated = &value
	} else if truncated == nil && run.Done.HasBytes {
		value := run.Done.Bytes > limit
		truncated = &value
	}
	e.mu.Lock()
	run.OutputBytes = len(text)
	e.mu.Unlock()
	return &text, truncated, nil
}

// terminateShellRun stops the exact recorded process group with an independent
// bounded context. Cancelling the work context never cancels this confirmation.
func (e *Engine) terminateShellRun(run *shellState, reason string) (device.ShellTermination, error) {
	ctx, cancel := context.WithTimeout(e.bindCleanupReadGeneration(context.Background()), e.cfg.ShellConfirmTimeout+3*time.Second)
	defer cancel()
	e.mu.Lock()
	if !run.settled() {
		run.State, run.Phase = ShellTerminating, "terminating"
	}
	e.mu.Unlock()
	return e.dev.TerminateManagedShell(ctx, run.RunnerID, run.Dir, reason)
}

func (e *Engine) removeManagedShellDir(run *shellState) {
	ctx, cancel := context.WithTimeout(e.bindCleanupReadGeneration(context.Background()), 8*time.Second)
	defer cancel()
	_ = e.dev.RemoveManagedShell(ctx, run.RunnerID, run.Dir)
}

// finishShellResult records the operation facts. A managed command never
// captures, publishes or retires an observation: the ready O keeps its status
// and the confirmed baseline stays, so the next act revalidates the live target
// against that O and the next observe still has its delta reference. A command
// that changes the screen is answered by that revalidation, not by this result.
func (e *Engine) finishShellResult(op *operationState, work *workState, result *protocol.Result,
	outcome string, apiErr *protocol.APIError) *protocol.Result {
	if apiErr != nil {
		result.Error = apiErr.Public()
	}
	if op != nil && result != nil && result.Shell != nil {
		// The terminal summary keeps the controlled end fact. A frozen operation
		// already recorded its own projection and never accepts a late value.
		e.mu.Lock()
		if !op.LastWorkRecorded {
			op.Activity.ShellTermination = result.Shell.Termination
			op.Activity.ExitCode = cloneControlInt(result.Shell.ExitCode)
		}
		e.mu.Unlock()
	}
	if work == nil || e.workRevoked(work) {
		result.Recovery = e.finishOperation(op, outcome, "executed_revoked", apiErr)
		e.addShellSession(op, result)
		return result
	}
	result.Recovery = e.finishOperation(op, outcome, "finished", apiErr)
	return result
}

// addShellSession attaches the original session view without changing any
// authority. A completed closure may already have moved it to lastSession.
func (e *Engine) addShellSession(op *operationState, result *protocol.Result) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if op == nil {
		return
	}
	session := e.sessionByOriginLocked(op.SessionOrigin)
	if session == nil {
		return
	}
	result.IncludeSession = true
	result.Session = e.sessionViewLocked(session)
}

// confirmCleanupBarrierLocked applies release-of-barrier evidence to a cleanup
// record whose execution uncertainty came from this shell chain. It promotes
// only the barrier fact (cleanup.execution); it never rewrites the action
// outcome, the session state or any observation.
func (e *Engine) confirmCleanupBarrierLocked() {
	cleanup := e.cleanup
	if cleanup == nil || e.uiPendingLocked() || e.legacyUI != nil || e.shellUnprovenLocked() {
		return
	}
	if cleanup.ExecReason == "ui_input" && e.ui == nil {
		return
	}
	if cleanup.Execution != protocol.CleanupUnconfirmed {
		return
	}
	cleanup.Execution = protocol.CleanupConfirmed
	if cleanup.Error != nil && cleanup.Error.Code == "execution_unconfirmed" {
		cleanup.Error = nil
	}
	// Recovery keeps its own copy of the durable closure facts; mirror the
	// promotion so the same pass may complete instead of blocking forever.
	if e.recovery != nil && e.recovery.Cleanup != nil {
		e.recovery.Cleanup.Execution = cleanup.Execution
		e.recovery.Cleanup.State = cleanup.State
	}
	e.broadcastAppLocked()
}

// closureComplete is the single completeness rule for the cleanup five-tuple.
func closureComplete(cleanup *cleanupState) bool {
	if cleanup == nil || cleanup.needsExecutionRecheck {
		return false
	}
	return cleanup.Execution != protocol.CleanupPending &&
		cleanup.Execution != protocol.CleanupUnconfirmed &&
		cleanup.Display != protocol.CleanupPending &&
		cleanup.Display != protocol.CleanupUnconfirmed &&
		cleanup.Tasks != protocol.CleanupPending &&
		cleanup.Tasks != protocol.CleanupUnconfirmed &&
		cleanup.Recents != protocol.CleanupPending &&
		cleanup.Recents != protocol.CleanupUnconfirmed
}

// confirmUnresolvedShell is the bounded clock retry for a chain that was left
// unresolved (an unconfirmed start or an unconfirmed termination). A natural
// end or a dead process releases the barrier; a live chain is stopped only
// when its session is already gone, because an active session may still own a
// legitimately running command. Past the confirmation budget the chain is
// closed out instead of being re-probed forever.
func (e *Engine) confirmUnresolvedShell(ctx context.Context) {
	e.mu.Lock()
	run := e.shell
	if run == nil || run.settled() || e.work != nil || e.shellProbing {
		e.mu.Unlock()
		return
	}
	e.shellProbing = true
	sessionGone := e.session == nil || e.session.State == SessionEnded
	cleanupActive := e.cleanup != nil && e.cleanup.State != protocol.CleanupComplete
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.shellProbing = false
		e.mu.Unlock()
	}()
	if !time.Now().Before(e.shellBarrierLimit(run)) {
		e.closeOutUnresolvedShell(run)
		return
	}

	inspectCtx, cancel := context.WithTimeout(e.bindCleanupReadGeneration(ctx), 8*time.Second)
	snapshot, err := e.dev.InspectManagedShell(inspectCtx, run.RunnerID, run.Dir)
	cancel()
	if err != nil {
		return
	}
	switch {
	case snapshot.HasDone:
		e.completeUnresolvedShell(run, snapshot.Done)
	case !snapshot.HasStart:
		return
	case snapshot.EffectiveLiveness() == device.ShellLivenessGone:
		e.completeUnresolvedShell(run, device.ShellDone{})
	case snapshot.EffectiveLiveness() != device.ShellLivenessAlive:
		return
	default:
		if !sessionGone && !cleanupActive {
			return
		}
		termination, termErr := e.terminateShellRun(run, terminationCancelled)
		if termErr != nil || !termination.Confirmed {
			return
		}
		done := device.ShellDone{Reason: terminationCancelled}
		if termination.ExitCode != nil {
			done.Reason, done.ExitCode = terminationExited, termination.ExitCode
		}
		e.completeUnresolvedShell(run, done)
	}
}

// completeUnresolvedShell releases the barrier with the evidence available. It
// never reads output (the original request is over) and never rewrites the
// already-frozen action outcome.
func (e *Engine) completeUnresolvedShell(run *shellState, done device.ShellDone) {
	termination := done.Reason
	switch termination {
	case terminationExited, terminationTimeout, terminationCancelled:
	default:
		termination = terminationUnknown
	}
	exitCode := done.ExitCode
	if termination != terminationExited {
		exitCode = nil
	}
	e.recordRecoveredShellOperation(run, termination, exitCode)
	e.confirmShellBarrier(run, termination, exitCode)
	e.mu.Lock()
	run.Truncated = done.Truncated
	if done.HasBytes {
		run.OutputBytes = done.Bytes
	}
	e.mu.Unlock()
	e.persistAsync()
	e.removeManagedShellDir(run)
	e.logShell("shell.barrier_confirmed", run,
		eventlog.Str("phase", "late_confirmation"),
		eventlog.Str("termination", termination))
}

// recordRecoveredShellOperation makes a runner restored from the ledger
// addressable by status(P). An operation that already finished in this process
// is left untouched: a late barrier confirmation never rewrites the frozen
// action outcome.
func (e *Engine) recordRecoveredShellOperation(run *shellState, termination string, exitCode *int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	op := e.operations[run.OperationID]
	if op != nil && op.State == OperationFinished {
		return
	}
	if op == nil {
		if len(e.operations) >= e.cfg.MaxOperations {
			e.evictOperationsLocked()
		}
		op = &operationState{ID: run.OperationID, Agent: run.Agent, Kind: "shell", CreatedAt: run.StartedAt}
		op.diag = diagOperation{registration: e.nextRegistrationLocked(), epoch: run.Epoch, origin: run.Origin, sealed: true}
		e.operations[run.OperationID] = op
	}
	op.State = OperationFinished
	op.Phase = "previous_instance"
	op.SessionOrigin = run.Origin
	op.FinishedAt = time.Now()
	if termination == terminationExited && exitCode != nil {
		op.Outcome = OutcomeExecuted
		e.broadcastStatusLocked()
		return
	}
	op.Outcome = OutcomeUncertain
	op.Error = &protocol.Error{Code: protocol.CodeShellUnknown, Message: "无法确认本次命令结束状态"}
	e.broadcastStatusLocked()
}

func (e *Engine) logShell(name string, run *shellState, extra ...eventlog.Field) {
	if e.log == nil || run == nil {
		return
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", run.OperationID),
		eventlog.Bool("root", run.Root),
		eventlog.Str("state", run.State),
	}
	if run.Origin != "" {
		fields = append(fields, eventlog.Str("origin", run.Origin))
	}
	if run.CommandRunes > 0 {
		fields = append(fields, eventlog.Int("count", run.CommandRunes))
	}
	if !run.StartedAt.IsZero() {
		fields = append(fields, eventlog.Duration("ms", time.Since(run.StartedAt)))
	}
	e.log.Event(eventlog.Info, name, append(fields, extra...)...)
}
