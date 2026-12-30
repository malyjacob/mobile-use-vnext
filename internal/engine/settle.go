package engine

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// maxSettleBudget bounds any single settle run. Together with the per-phase
// work windows this keeps one convergence wait inside a small fraction of the
// operation it belongs to.
const maxSettleBudget = 5 * time.Second

// SettlePolicy is the fixed convergence policy of one acquisition phase. It is
// service policy: no request field carries it and the calling agent can
// neither shorten nor extend it.
type SettlePolicy struct {
	Enabled    bool
	MinSamples int           // samples a converged pair needs at minimum
	MaxSamples int           // hard frame limit
	MinDwell   time.Duration // required quiet window between two sampled frames
	MaxBudget  time.Duration // total wall-clock limit of one settle run
	// InitialDelay is the interruptible quiet delay before the first sample.
	// Transition and inertial actions use it to skip the start of an animation
	// that cannot agree with the quiet frame yet. The run clock and budget both
	// start before the delay, so the delay is always inside MaxBudget.
	InitialDelay time.Duration
	// SparseMaxWait, SparsePollInterval and SparseMaxSamples bound the optional
	// continuation window when an admitted phase lands on a sparse compact tree.
	// Zero values disable sparse continuation.
	SparseMaxWait      time.Duration
	SparsePollInterval time.Duration
	SparseMaxSamples   int
}

// SettlePolicies holds the per-phase policies. observe and shell have none:
// observe runs at the caller's pace and shell is not a UI acquisition.
type SettlePolicies struct {
	// Act is the transition/default action policy: tap, long_press, a text
	// submission and navigation keys.
	Act SettlePolicy
	// ActGesture covers scroll and swipe, whose inertial travel outlives the
	// dispatch receipt.
	ActGesture SettlePolicy
	// ActTextWrite covers write-only text (auto_submit omitted or false) and
	// the text-partial
	// fallback, whose write is already confirmed by an exact readback.
	ActTextWrite SettlePolicy
	// ActKeyEdit covers the non-navigation edit and direction keys.
	ActKeyEdit SettlePolicy
	// AppAction covers app.claim/app.handoff/app.close/app.kill.
	AppAction SettlePolicy
	Start     SettlePolicy
	// StartVirtual covers a newly created virtual display, whose first
	// composition is already triggered by the create confirmation.
	StartVirtual SettlePolicy
	OpenApp      SettlePolicy
}

// DefaultSettlePolicies returns the initial per-phase values. They are sized
// against the work windows of the three phases and are expected to be
// calibrated on real devices; calibration changes these numbers only.
func DefaultSettlePolicies() SettlePolicies {
	return SettlePolicies{
		Act: SettlePolicy{
			Enabled: true, MinSamples: 2, MaxSamples: 4,
			MinDwell: 260 * time.Millisecond, MaxBudget: 3500 * time.Millisecond,
			InitialDelay:       200 * time.Millisecond,
			SparseMaxWait:      1800 * time.Millisecond,
			SparsePollInterval: 350 * time.Millisecond,
			SparseMaxSamples:   6,
		},
		ActGesture: SettlePolicy{
			Enabled: true, MinSamples: 2, MaxSamples: 4,
			MinDwell: 175 * time.Millisecond, MaxBudget: 3800 * time.Millisecond,
			InitialDelay:       500 * time.Millisecond,
			SparseMaxWait:      2100 * time.Millisecond,
			SparsePollInterval: 350 * time.Millisecond,
			SparseMaxSamples:   5,
		},
		ActTextWrite: SettlePolicy{
			Enabled: true, MinSamples: 2, MaxSamples: 3,
			MinDwell: 200 * time.Millisecond, MaxBudget: 2600 * time.Millisecond,
			InitialDelay:       80 * time.Millisecond,
			SparseMaxWait:      1200 * time.Millisecond,
			SparsePollInterval: 300 * time.Millisecond,
			SparseMaxSamples:   4,
		},
		ActKeyEdit: SettlePolicy{
			Enabled: true, MinSamples: 2, MaxSamples: 3,
			MinDwell: 200 * time.Millisecond, MaxBudget: 2600 * time.Millisecond,
			InitialDelay:       80 * time.Millisecond,
			SparseMaxWait:      1200 * time.Millisecond,
			SparsePollInterval: 300 * time.Millisecond,
			SparseMaxSamples:   4,
		},
		AppAction: SettlePolicy{
			Enabled: true, MinSamples: 2, MaxSamples: 5,
			MinDwell: 400 * time.Millisecond, MaxBudget: 2 * time.Second,
		},
		Start: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4, MinDwell: 300 * time.Millisecond, MaxBudget: 1500 * time.Millisecond},
		// A newly created virtual display has no task window to wait for; the
		// create confirmation already triggered its first composition.
		StartVirtual: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4, MinDwell: 100 * time.Millisecond, MaxBudget: 1500 * time.Millisecond},
		// The launch/focus verification already consumed part of the transition;
		// the initial delay is deducted through work.SettleAnchor.
		OpenApp: SettlePolicy{
			Enabled: true, MinSamples: 2, MaxSamples: 5,
			InitialDelay: 150 * time.Millisecond, MinDwell: 300 * time.Millisecond,
			MaxBudget:          4500 * time.Millisecond,
			SparseMaxWait:      2800 * time.Millisecond,
			SparsePollInterval: 400 * time.Millisecond,
			SparseMaxSamples:   7,
		},
	}
}

// Validate rejects a policy set that cannot behave as documented. It is checked
// once when the process builds its configuration, never per call.
func (p SettlePolicies) Validate() error {
	for _, entry := range []struct {
		name   string
		policy SettlePolicy
	}{
		{"settle.act", p.Act},
		{"settle.completion_unknown", completionPolicy()},
		{"settle.act_gesture", p.ActGesture},
		{"settle.act_text_write", p.ActTextWrite},
		{"settle.act_key_edit", p.ActKeyEdit},
		{"settle.app_action", p.AppAction},
		{"settle.start", p.Start},
		{"settle.start_virtual", p.StartVirtual},
		{"settle.open_app", p.OpenApp},
	} {
		if err := entry.policy.validate(); err != nil {
			return fmt.Errorf("%s: %w", entry.name, err)
		}
		if entry.name == "settle.act_gesture" && entry.policy.Enabled {
			// The three-frame relaxation needs the first delay and two quiet
			// windows to leave a real capture window for the reacting frames.
			if entry.policy.MaxBudget-(entry.policy.InitialDelay+2*entry.policy.MinDwell) < time.Second {
				return fmt.Errorf("%s: budget must leave at least 1000ms beyond the first delay and two dwell windows", entry.name)
			}
			if entry.policy.SparseMaxWait > 0 &&
				entry.policy.MaxBudget-(entry.policy.SparseMaxWait+2*entry.policy.MinDwell) < time.Second {
				return fmt.Errorf("%s: budget must leave at least 1000ms beyond sparse wait and two dwell windows", entry.name)
			}
		}
	}
	return nil
}

func (p SettlePolicy) validate() error {
	if !p.Enabled {
		return nil
	}
	if p.MaxSamples < 2 {
		return errors.New("max samples must be at least 2")
	}
	if p.MinSamples < 2 || p.MinSamples > p.MaxSamples {
		return errors.New("min samples must be between 2 and max samples")
	}
	if p.InitialDelay < 0 {
		return errors.New("initial delay must not be negative")
	}
	if p.MinDwell < 0 {
		return errors.New("min dwell must not be negative")
	}
	if p.MaxBudget <= 0 || p.MaxBudget > maxSettleBudget {
		return errors.New("budget must be positive and not exceed the settle limit")
	}
	// The nominal pure-wait floor must leave real wall-clock room for device
	// frame reads and scheduling variance. Equality already leaves none.
	if p.InitialDelay+time.Duration(p.MinSamples-1)*p.MinDwell >= p.MaxBudget {
		return errors.New("initial delay plus minimum dwell must stay below the budget")
	}
	if p.SparseMaxWait < 0 || p.SparsePollInterval < 0 || p.SparseMaxSamples < 0 {
		return errors.New("sparse policy fields must not be negative")
	}
	if p.SparseMaxWait == 0 {
		if p.SparsePollInterval != 0 || p.SparseMaxSamples != 0 {
			return errors.New("sparse poll interval and max samples must be zero when sparse wait is disabled")
		}
		return nil
	}
	if p.SparseMaxSamples < 1 {
		return errors.New("sparse max samples must be at least 1 when sparse wait is enabled")
	}
	if p.SparseMaxWait <= p.InitialDelay {
		return errors.New("sparse max wait must exceed initial delay")
	}
	if p.SparseMaxWait+time.Duration(p.MinSamples-1)*p.MinDwell >= p.MaxBudget {
		return errors.New("sparse max wait plus minimum dwell must stay below the budget")
	}
	return nil
}

// settlePolicy returns the fixed policy of one non-act acquisition phase. A
// phase without a policy never waits for convergence.
func (e *Engine) settlePolicy(phase string) SettlePolicy {
	switch phase {
	case "start":
		return e.cfg.Settle.Start
	case "open_app", "app.open":
		return e.cfg.Settle.OpenApp
	case "app.claim", "app.handoff", "app.close", "app.kill":
		return e.appActionSettlePolicy()
	default:
		return SettlePolicy{}
	}
}

// settlePolicyForWork resolves the policy of one acquisition from the phase and
// the work's action classification. The act phase keeps its single logged
// phase name while its action selects the concrete convergence tier.
func (e *Engine) settlePolicyForWork(phase string, work *workState) SettlePolicy {
	if phase == "act" {
		action := ""
		if work != nil {
			action = work.SettleAction
		}
		return e.actSettlePolicy(action)
	}
	return e.settlePolicy(phase)
}

// settlePolicyForSession resolves the policy of one acquisition from the phase,
// the work classification and the session mode. A virtual start uses its own
// lighter tier; a zero-value StartVirtual falls back to Start so unit tests that
// configure only Start keep their behavior. An explicit policy always wins.
func (e *Engine) settlePolicyForSession(phase string, work *workState,
	session *sessionState, explicit *SettlePolicy) SettlePolicy {
	policy := e.settlePolicyForWork(phase, work)
	if phase == "start" && session != nil && session.Mode == "virtual" &&
		e.cfg.Settle.StartVirtual.Enabled {
		// A newly created virtual display has no existing task window to wait
		// for; the create confirmation already started its first composition.
		policy = e.cfg.Settle.StartVirtual
	}
	if explicit != nil {
		policy = *explicit
	}
	return policy
}

// actSettlePolicy selects one act convergence tier. An unconfigured (disabled)
// Act* field falls back to the configured Act policy so unit tests that
// construct only SettlePolicies{Act: ...} keep their existing behavior.
// Production defaults enable every tier, so the fallback never applies there.
func (e *Engine) actSettlePolicy(action string) SettlePolicy {
	var policy SettlePolicy
	switch action {
	case settleActionGesture:
		policy = e.cfg.Settle.ActGesture
	case settleActionTextWrite:
		policy = e.cfg.Settle.ActTextWrite
	case settleActionKeyEdit:
		policy = e.cfg.Settle.ActKeyEdit
	default:
		return e.cfg.Settle.Act
	}
	if !policy.Enabled && e.cfg.Settle.Act.Enabled {
		return e.cfg.Settle.Act
	}
	return policy
}

// appActionSettlePolicy keeps the unconfigured-tier compatibility of the app
// lifecycle phase: a set that configures only Act still governs app actions.
func (e *Engine) appActionSettlePolicy() SettlePolicy {
	if !e.cfg.Settle.AppAction.Enabled && e.cfg.Settle.Act.Enabled {
		return e.cfg.Settle.Act
	}
	return e.cfg.Settle.AppAction
}

// act settle classifications carried on one work position. They are fixed at
// admission and never select a public contract value.
const (
	settleActionAct       = "act"
	settleActionGesture   = "gesture"
	settleActionTextWrite = "text_write"
	settleActionKeyEdit   = "key_edit"
)

// settleActionForOperation classifies one act operation into its convergence
// tier. An omitted auto_submit is effectively false, so a text action uses the
// write-only tier unless auto_submit=true is explicitly set.
func settleActionForOperation(operation *protocol.Operation) string {
	if operation == nil {
		return settleActionAct
	}
	switch operation.Type {
	case "scroll", "swipe":
		return settleActionGesture
	case "text":
		if !operation.ShouldSubmit() {
			return settleActionTextWrite
		}
		return settleActionAct
	case "key":
		if settleKeyIsEdit(operation) {
			return settleActionKeyEdit
		}
		return settleActionAct
	default:
		return settleActionAct
	}
}

// settleKeyIsEdit reports the light edit tier: an unmodified editing, cursor,
// direction, clipboard or alphanumeric key, or one of those (plus ENTER) with
// SHIFT as the only modifier. Every other combination is a navigation or
// application command and keeps the ordinary tier.
func settleKeyIsEdit(operation *protocol.Operation) bool {
	if len(operation.Modifiers) == 0 {
		return keyIsEditKey(operation.Key)
	}
	if len(operation.Modifiers) != 1 || operation.Modifiers[0] != protocol.KeyModifierShift {
		return false
	}
	return operation.Key == "ENTER" || keyIsEditKey(operation.Key)
}

// keyIsEditKey reports the unmodified keys that edit or move inside one
// field/page rather than navigating the application.
func keyIsEditKey(key string) bool {
	switch key {
	case "DEL", "FORWARD_DEL", "TAB", "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT",
		"MOVE_HOME", "MOVE_END", "PAGE_UP", "PAGE_DOWN", "SPACE",
		"COPY", "CUT", "PASTE":
		return true
	}
	return protocol.IsAlphanumericKey(key)
}

// sampleDigest is the settle criterion. Two samples describe the same page
// state only when all three layers agree:
//
//	L1 the raw node identity chain in preorder, i.e. exactly what live
//	   revalidation compares;
//	L2 the canonical public tree, i.e. exactly what the agent reads;
//	L3 the context: foreground state/package/task and display geometry.
//
// The layers are a superset of revalidation, so a converged pair can never be
// followed by a target_changed caused by content that changed after it.
type sampleDigest struct {
	hierarchy [32]byte
	tree      [32]byte
	screen    [32]byte
}

// sampleFrame is one tree-only sample of a settle run.
type sampleFrame struct {
	capture device.Capture
	// projection is retained only when the run carries a dispatched gesture
	// clue. The three-frame displacement proof needs the public tree and its
	// raw mapping; every other settle run releases it after digesting.
	projection *Projection
	transition transitionRisk
	digest     sampleDigest
	took       time.Duration // wall-clock cost of reading and digesting this frame
	readTook   time.Duration // wall-clock hierarchy read cost, from
	// CapturedAt to the end of the read. It is the time uncertainty of the
	// content this frame proves.
	sparse            bool
	sparseInteractive int
}

// settleRun is the accumulated state of one convergence attempt. It is local
// to the acquisition; only the three fixed quality facts reach the published
// observation. stopReason is always one of the protocol quality stop reasons
// once the run is complete, so a projection can never leave it empty.
type settleRun struct {
	completion    *completionSamples
	frame         *sampleFrame
	samples       int
	normalSamples int
	sparseSamples int
	stable        bool
	stopReason    string
	started       time.Time
	lastTook      time.Duration
	// window holds at most three consecutive valid frames of a gesture run.
	// It is the local evidence of the three-frame displacement proof and is
	// discarded with the run.
	window []*sampleFrame
	// budgetExited records that the ordinary loop stopped because the next
	// sample no longer fit the budget. A later image refresh may only complete
	// an exact pair then.
	budgetExited    bool
	inSparse        bool
	sparseEntered   bool
	sparseExhausted bool
	lastPairEqual   bool
	lastPairSpan    time.Duration
	imageAt         time.Time
}

// captureSample reads one frame and digests it without touching continuity
// state. It runs entirely outside the state lock.
func (e *Engine) captureSample(ctx context.Context, work *workState, session *sessionState,
	phase string, needSparse bool) (*sampleFrame, *protocol.APIError) {
	started := time.Now()
	cap, apiErr := e.readCapture(ctx, work, session, phase+".settle")
	if apiErr != nil {
		return nil, apiErr
	}
	readTook := time.Since(started)
	startedProjection := time.Now()
	projection, err := work.Projector.Preview(&cap)
	e.finishStage(work, stageProjection, startedProjection)
	if err != nil {
		return nil, protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	digest, err := sampleDigestOf(&cap, projection.Tree)
	if err != nil {
		return nil, protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	frame := &sampleFrame{
		capture: cap, digest: digest, transition: work.transition.classify(&cap, projection),
		took: time.Since(started), readTook: readTook,
	}
	if needSparse {
		compact := observation.ProjectCompactTreeWithDecorations(projection.Tree, projection.DecorationSource)
		stats := sparseStatsOf(compact)
		frame.sparse = stats.isSparse
		frame.sparseInteractive = stats.interactive
	}
	if work.GestureSettle != nil {
		// The three-frame proof compares raw evidence and the public mapping.
		// Retaining the projection is bounded by the three-frame window.
		frame.projection = projection
	}
	return frame, nil
}

// settleInitialWait returns the remaining initial quiet delay after deducting
// time already elapsed since work.SettleAnchor. Unset anchors or nil work fall
// back to the full policy delay.
func settleInitialWait(policy SettlePolicy, work *workState, started time.Time) time.Duration {
	if policy.InitialDelay <= 0 {
		return 0
	}
	anchor := started
	if work != nil && !work.SettleAnchor.IsZero() {
		anchor = work.SettleAnchor
	}
	wait := policy.InitialDelay - started.Sub(anchor)
	if wait <= 0 {
		return 0
	}
	if wait > policy.InitialDelay {
		return policy.InitialDelay
	}
	return wait
}

// settleCapture samples the target display until two consecutive frames agree
// or the frame/budget limits are exhausted. It always returns at least one
// frame; running out of budget is not a failed acquisition. A revoked work or
// an expired context is reported as stopped, and the caller must not publish.
// The optional InitialDelay runs before the first sample and is interruptible
// exactly like the quiet-window waits.
func (e *Engine) settleCapture(ctx context.Context, work *workState, session *sessionState,
	phase string, policy SettlePolicy) (*settleRun, *protocol.APIError) {
	return e.settleCaptureWithGuard(ctx, work, session, phase, policy, settleSparseGuard{})
}

func (e *Engine) settleCaptureWithGuard(ctx context.Context, work *workState, session *sessionState,
	phase string, policy SettlePolicy, guard settleSparseGuard) (*settleRun, *protocol.APIError) {
	// not_sampled is the zero fact of a run that never reached its first
	// comparison; every completed exit below overwrites it with the real reason.
	run := &settleRun{started: time.Now(), stopReason: protocol.QualityStopNotSampled}
	stopped := protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	if e.workRevoked(work) || ctx.Err() != nil {
		return nil, stopped
	}
	if wait := settleInitialWait(policy, work, run.started); wait > 0 && !pauseInterruptible(ctx, wait) {
		return nil, stopped
	}
	if e.workRevoked(work) || ctx.Err() != nil {
		return nil, stopped
	}
	defer e.finishStage(work, stageSettle, time.Now())
	frame, apiErr := e.captureSample(ctx, work, session, phase, guard.enabled)
	if apiErr != nil {
		return nil, apiErr
	}
	run.frame = frame
	run.samples = 1
	run.normalSamples = 1
	run.lastTook = frame.took
	if work.GestureSettle != nil {
		run.window = append(run.window, frame)
	}
	if sparseEligible(guard, frame) {
		run.inSparse = true
		run.sparseEntered = true
		run.window = nil
	}
	if apiErr := e.settleUntilStable(ctx, work, session, phase, policy, guard, run); apiErr != nil {
		return nil, apiErr
	}
	if run.frame.transition == transitionOld {
		if e.workRevoked(work) || ctx.Err() != nil {
			return nil, stopped
		}
		return nil, protocol.NewError(503, protocol.CodeHierarchyFailed, "切换后仍为原应用的节点树")
	}
	return run, nil
}

// settleUntilStable extends one run with further samples. The sampling period
// is the measured cost of a sample, never a fixed interval, so a slow device
// automatically samples less often. The quiet window is enforced as a minimum
// distance between two sample starts, which is why a converged pair is always
// published as its later frame: the earlier one is never re-sent after a wait.
func (e *Engine) settleUntilStable(ctx context.Context, work *workState, session *sessionState,
	phase string, policy SettlePolicy, guard settleSparseGuard, run *settleRun) *protocol.APIError {
	stopped := protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	maxTotal := policy.MaxSamples + policy.SparseMaxSamples
	for {
		if e.workRevoked(work) || ctx.Err() != nil {
			return stopped
		}
		if run.inSparse {
			gap := policy.SparsePollInterval - time.Since(run.frame.capture.CapturedAt)
			if gap < 0 {
				gap = 0
			}
			elapsed := time.Since(run.started)
			canPoll := run.sparseSamples < policy.SparseMaxSamples &&
				run.samples < maxTotal &&
				elapsed+gap+run.lastTook <= policy.SparseMaxWait &&
				elapsed+gap+run.lastTook <= policy.MaxBudget
			if !canPoll {
				run.inSparse = false
				run.sparseExhausted = true
				if run.lastPairEqual && run.samples >= policy.MinSamples && run.lastPairSpan >= policy.MinDwell {
					run.normalSamples = max(1, policy.MinSamples-1)
					run.stable = true
					run.stopReason = protocol.QualityStopStable
					return nil
				}
				run.normalSamples = 1
				continue
			}
			if !pauseInterruptible(ctx, gap) {
				return stopped
			}
			next, apiErr := e.captureSample(ctx, work, session, phase, true)
			if apiErr != nil {
				if apiErr.Code == protocol.CodeStopped {
					return apiErr
				}
				run.stopReason = protocol.QualityStopUnreadable
				return nil
			}
			prev := run.frame
			run.samples++
			run.sparseSamples++
			run.lastTook = next.took
			run.lastPairEqual = stablePair(prev, next)
			run.lastPairSpan = next.capture.CapturedAt.Sub(prev.capture.CapturedAt)
			run.frame = next
			run.stable = false
			if !sparseEligible(guard, next) {
				run.inSparse = false
				run.sparseExhausted = true
				run.normalSamples = 1
				run.lastPairEqual = false
				if work.GestureSettle != nil {
					run.window = []*sampleFrame{next}
				}
			} else {
				run.window = nil
			}
			continue
		}
		gap := policy.MinDwell - time.Since(run.frame.capture.CapturedAt)
		if gap < 0 {
			gap = 0
		}
		// Frame limit and budget are checked before the wait so a run never
		// starts a sample it cannot keep. They stay separate so the published
		// quality can name the real reason the run ended.
		if run.normalSamples+1 > policy.MaxSamples || run.samples+1 > maxTotal {
			run.stopReason = protocol.QualityStopMaxSamples
			return nil
		}
		// Budget pre-check: estimate the next sample from the measured cost of
		// the previous one and never start a sample that cannot fit.
		if time.Since(run.started)+gap+run.lastTook > policy.MaxBudget ||
			(!run.imageAt.IsZero() && time.Since(run.imageAt)+gap+run.lastTook > e.cfg.ImageMaxSpan) {
			run.stopReason = protocol.QualityStopBudget
			run.budgetExited = true
			return nil
		}
		if !pauseInterruptible(ctx, gap) {
			return stopped
		}
		needSparse := run.sparseEntered || (guard.enabled && !run.sparseExhausted)
		next, apiErr := e.captureSample(ctx, work, session, phase, needSparse)
		if apiErr != nil {
			if apiErr.Code == protocol.CodeStopped {
				return apiErr
			}
			// One unreadable sample is not a failed post observation: the frame
			// before it is still valid evidence of the same acquisition. The
			// failed read never counts as a sample.
			run.stopReason = protocol.QualityStopUnreadable
			return nil
		}
		if e.acceptSettleFrame(policy, run, next, work.GestureSettle, true) {
			return nil
		}
		if guard.enabled && !run.sparseExhausted && sparseEligible(guard, next) {
			if run.sparseSamples < policy.SparseMaxSamples &&
				run.samples < maxTotal &&
				time.Since(run.started) < policy.SparseMaxWait {
				run.inSparse = true
				run.sparseEntered = true
				run.lastPairEqual = false
				run.window = nil
			} else {
				run.sparseExhausted = true
			}
		}
	}
}

// acceptSettleFrame compares one valid frame against the run and records it.
// The strict two-frame equality path always applies. The three-frame gesture
// relaxation additionally requires allowRelax and only ever uses the latest
// three valid frames. It reports whether the run converged.
func (e *Engine) acceptSettleFrame(policy SettlePolicy, run *settleRun,
	next *sampleFrame, clue *gestureSettleClue, allowRelax bool) bool {
	previous := run.frame
	run.samples++
	run.normalSamples++
	run.lastTook = next.took
	if clue != nil {
		run.window = append(run.window, next)
		if len(run.window) > 3 {
			run.window = run.window[len(run.window)-3:]
		}
	}
	if stablePair(previous, next) && run.normalSamples >= policy.MinSamples {
		run.frame = next
		run.stable = true
		run.stopReason = protocol.QualityStopStable
		return true
	}
	if clue != nil && allowRelax && len(run.window) == 3 &&
		time.Since(run.started)+gestureProofBudget <= policy.MaxBudget &&
		e.gestureSettleProves(clue, run.window, policy) {
		run.frame = next
		run.stable = true
		run.stopReason = protocol.QualityStopStable
		return true
	}
	run.frame = next
	run.stable = false
	return false
}

// qualityOf projects one settle run onto the public observation quality. The
// run itself never reaches the observation: only the state, the counted frames
// and the reason the run ended do.
//
// The state follows the latest comparison of the published frame, never a pair
// seen earlier: a run that once converged but was invalidated by a later frame
// stays unstable. A stable run always names stable as its reason.
func qualityOf(policy SettlePolicy, run *settleRun) *protocol.Quality {
	if !policy.Enabled || run == nil {
		return &protocol.Quality{
			State: protocol.QualityUnknown, Samples: 0,
			StopReason: protocol.QualityStopNotSampled,
		}
	}
	stopReason := run.stopReason
	if stopReason == "" {
		// Defensive: a completed settle run always sets a reason, and an empty
		// one must never escape as an invalid enum.
		stopReason = protocol.QualityStopNotSampled
	}
	if run.stable {
		return &protocol.Quality{
			State: protocol.QualityStable, Samples: run.samples,
			StopReason: protocol.QualityStopStable,
		}
	}
	if run.samples >= 2 {
		return &protocol.Quality{
			State: protocol.QualityUnstable, Samples: run.samples,
			StopReason: stopReason,
		}
	}
	return &protocol.Quality{
		State: protocol.QualityUnknown, Samples: run.samples,
		StopReason: stopReason,
	}
}

// pauseInterruptible waits for gap or until the work context is done. It
// reports whether the wait completed.
func pauseInterruptible(ctx context.Context, gap time.Duration) bool {
	if gap <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(gap)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// sampleDigestOf hashes the three settle layers of one frame.
func sampleDigestOf(cap *device.Capture, tree *protocol.Tree) (sampleDigest, error) {
	encoded, err := json.Marshal(tree)
	if err != nil {
		return sampleDigest{}, err
	}
	return sampleDigest{
		hierarchy: hierarchyDigest(cap),
		tree:      sha256.Sum256(encoded),
		screen:    screenDigest(cap),
	}, nil
}

// rawIdentityFieldCount is the number of fields rawIdentity has today. The
// digest below writes exactly those fields; the field-coverage test fails when
// identityOf grows without the digest being extended in the same change.
const rawIdentityFieldCount = 19

// hierarchyDigest is L1: every node's identity chained to its parent's
// fingerprint, hashed in preorder.
func hierarchyDigest(cap *device.Capture) [32]byte {
	h := sha256.New()
	type pending struct {
		index  int
		parent [32]byte
	}
	stack := []pending{{index: cap.Root}}
	seen := make([]bool, len(cap.Nodes))
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.index < 0 || top.index >= len(cap.Nodes) || seen[top.index] {
			continue
		}
		seen[top.index] = true
		node := &cap.Nodes[top.index]
		fingerprint := identityFingerprint(node, top.parent)
		h.Write(fingerprint[:])
		for i := len(node.Children) - 1; i >= 0; i-- {
			stack = append(stack, pending{index: node.Children[i], parent: fingerprint})
		}
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// identityFingerprint hashes one node identity together with its parent's
// fingerprint. The zero parent keeps the root well defined.
func identityFingerprint(node *device.RawNode, parent [32]byte) [32]byte {
	id := identityOf(node)
	h := sha256.New()
	writeText(h, id.Package)
	writeText(h, id.Class)
	writeText(h, id.ResourceID)
	writeText(h, id.Text)
	writeText(h, id.Description)
	writeInt(h, int64(id.Bounds.Left))
	writeInt(h, int64(id.Bounds.Top))
	writeInt(h, int64(id.Bounds.Right))
	writeInt(h, int64(id.Bounds.Bottom))
	for _, flag := range []bool{
		id.Clickable, id.LongClickable, id.Scrollable, id.Editable, id.Password,
		id.HasEnabled, id.Enabled,
		id.HasChecked, id.Checked,
		id.HasSelected, id.Selected,
		id.HasFocused, id.Focused,
	} {
		writeBool(h, flag)
	}
	h.Write(parent[:])
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// screenDigest is L3: the context a tree belongs to. A foreground switch or a
// geometry change makes two otherwise identical trees different frames.
func screenDigest(cap *device.Capture) [32]byte {
	h := sha256.New()
	writeText(h, cap.Foreground.State)
	writeText(h, cap.Foreground.Package)
	if cap.Foreground.TaskID == nil {
		writeBool(h, false)
	} else {
		writeBool(h, true)
		writeInt(h, int64(*cap.Foreground.TaskID))
	}
	writeInt(h, int64(cap.Display.Width))
	writeInt(h, int64(cap.Display.Height))
	writeInt(h, int64(cap.Display.Rotation))
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// writeText writes a length-prefixed string so field boundaries cannot be
// confused with field content.
func writeText(h hash.Hash, value string) {
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(value)))
	h.Write(length[:])
	h.Write([]byte(value))
}

func writeInt(h hash.Hash, value int64) {
	var encoded [8]byte
	binary.BigEndian.PutUint64(encoded[:], uint64(value))
	h.Write(encoded[:])
}

func writeBool(h hash.Hash, value bool) {
	if value {
		h.Write([]byte{1})
		return
	}
	h.Write([]byte{0})
}

// logSettle records the convergence facts of one post observation. They are
// diagnostic only; the published observation carries only the bounded quality
// object.
func (e *Engine) logSettle(operationID, phase string, run *settleRun) {
	if run == nil {
		return
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", operationID),
		eventlog.Str("phase", phase),
		eventlog.Int("samples", run.samples),
		eventlog.Bool("stable", run.stable),
		eventlog.Str("stop_reason", run.stopReason),
		eventlog.Duration("ms", time.Since(run.started)),
	}
	if run.sparseEntered {
		fields = append(fields,
			eventlog.Int("sparse_samples", run.sparseSamples),
			eventlog.Bool("sparse_resolved", run.frame != nil && !run.frame.sparse),
		)
	}
	e.log.Event(eventlog.Debug, "observation.settle", fields...)
}

// logQuality records the quality of one publication attempt after its commit
// outcome is known. The observation id is written only when an observation was
// actually published; a failed commit never invents a post observation id.
func (e *Engine) logQuality(operationID, phase string, published *protocol.Observation,
	quality *protocol.Quality) {
	if quality == nil {
		return
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", operationID),
		eventlog.Str("phase", phase),
		eventlog.Str("state", quality.State),
		eventlog.Int("samples", quality.Samples),
		eventlog.Str("stop_reason", quality.StopReason),
	}
	if published != nil && published.ID != "" {
		fields = append(fields, eventlog.Str("observation_id", published.ID))
	}
	e.log.Event(eventlog.Debug, "observation.quality", fields...)
}
