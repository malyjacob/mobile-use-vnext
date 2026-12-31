package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Shared exact recovery assertion helpers for engine integration tests.
// Every helper pins the complete Recovery object (action, call, message).

func recoveryOf(result *protocol.Result) *protocol.Recovery {
	if result == nil {
		return nil
	}
	return result.Recovery
}

func requireNoRecovery(t *testing.T, result *protocol.Result) {
	t.Helper()
	if r := recoveryOf(result); r != nil {
		t.Fatalf("recovery = %+v, want omitted", r)
	}
}

func requireRecoveryEqual(t *testing.T, result *protocol.Result, want *protocol.Recovery) {
	t.Helper()
	got := recoveryOf(result)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("recovery = %+v, want %+v", got, want)
	}
}

func requireRecoveryAction(t *testing.T, result *protocol.Result, action, message string) {
	t.Helper()
	want := &protocol.Recovery{Action: action, Message: message}
	requireRecoveryEqual(t, result, want)
}

func requireRecoveryCall(t *testing.T, result *protocol.Result, call *protocol.RecoveryCall, message string) {
	t.Helper()
	want := &protocol.Recovery{
		Action:  protocol.RecoveryActionCheck,
		Call:    call,
		Message: message,
	}
	requireRecoveryEqual(t, result, want)
}

// TestRecoveryInvariants verifies contract.md closed validity, no-retry,
// STOP-priority, image-capability, status anti-loop, determinism, and closed
// access-layer mapping invariants across all tools.
func TestRecoveryInvariants(t *testing.T) {
	cases := []struct {
		name string
		in   recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "stop_overrides_act_error",
			in: recoveryFacts{
				Tool: "act", ActAction: "tap", ErrorCode: protocol.CodeNodeNotFound,
				Outcome: OutcomeNotExecuted, OrigSessionStop: true, ObserveTargetP: "Pstart",
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "stop_overrides_status_op",
			in: recoveryFacts{
				Tool: "status", StatusView: "operation", OpID: "Pop1",
				OrigTool: "act", OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "act_static_ambiguous_point",
			in: recoveryFacts{
				Tool: "act", ActAction: "tap", ErrorCode: protocol.CodeAmbiguousPoint,
				Outcome: OutcomeNotExecuted, RequestOEffective: true,
			},
			want: protocol.RecoveryRevise(msgActTapAmbiguousPoint),
		},
		{
			name: "act_post_claim_target_changed_delivered",
			in: recoveryFacts{
				Tool: "act", ActAction: "tap", ErrorCode: protocol.CodeTargetChanged,
				Outcome: OutcomeNotExecuted, Claimed: true, DeliveredNewO: "Onew",
				DeliveredNewOEffective: true, OrigSessionLive: true, ObserveTargetP: "Pstart",
			},
			want: protocol.RecoveryRevise(msgActLocateInNewObs),
		},
		{
			name: "act_uncertain_delivered_first_response",
			in: recoveryFacts{
				Tool: "act", ActAction: "tap", ErrorCode: protocol.CodeActionUnknown,
				Outcome: OutcomeUncertain, Claimed: true, DeliveredNewO: "Onew",
				DeliveredNewOEffective: true, OrigSessionLive: true, ObserveTargetP: "Pstart",
			},
			want: protocol.RecoveryCheckMessage(msgActVerifyEffect),
		},
		{
			name: "act_uncertain_no_delivery_live_session",
			in: recoveryFacts{
				Tool: "act", ActAction: "tap", ErrorCode: protocol.CodeActionUnknown,
				Outcome: OutcomeUncertain, Claimed: true, OrigSessionLive: true,
				ObserveTargetP: "Pstart",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("Pstart"), msgActVerifyEffect),
		},
		{
			name: "observe_tree_too_large_falls_back_to_snap",
			in: recoveryFacts{
				Tool: "observe", ErrorCode: protocol.CodeTreeTooLarge,
				OrigSessionLive: true, SnapTargetRef: "Pstart",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("Pstart"), msgTreeVisualInspect),
		},
		{
			name: "observe_tree_too_large_with_image_cap_unavailable_omits_snap",
			in: recoveryFacts{
				Tool: "observe", ErrorCode: protocol.CodeTreeTooLarge,
				OrigSessionLive: true, SnapTargetRef: "Pstart", ImageCapUnavailable: true,
			},
			want: nil,
		},
		{
			name: "observe_tree_too_large_with_image_cap_and_device_unavailable_waits",
			in: recoveryFacts{
				Tool: "observe", ErrorCode: protocol.CodeTreeTooLarge,
				OrigSessionLive: true, SnapTargetRef: "Pstart",
				ImageCapUnavailable: true, LiveDeviceUnavailable: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "snap_capture_failed_no_loop",
			in: recoveryFacts{
				Tool: WorkSnap, ErrorCode: protocol.CodeImageCapture,
				OrigSessionLive: true, ObserveTargetP: "Pstart",
			},
			want: nil,
		},
		{
			name: "status_self_no_self_loop_after_wait",
			in: recoveryFacts{
				Tool: "status", StatusView: "self", StatusWaited: true,
				StatusWaitMS: 3000, BlockingCode: protocol.CodeDeviceBusy, LiveWorkBusy: true,
			},
			want: protocol.RecoveryCheckMessage(msgStatusWorkWaited),
		},
		{
			name: "status_operation_no_self_loop_after_wait",
			in: recoveryFacts{
				Tool: "status", StatusView: "operation", OpID: "Pop1",
				OpFound: true, OpState: OperationRunning, StatusWaited: true, StatusWaitMS: 3000,
			},
			want: protocol.RecoveryCheckMessage(msgStatusRunningWaited),
		},
		{
			name: "diagnose_always_omitted",
			in: recoveryFacts{
				Tool: "diagnose", ErrorCode: protocol.CodeHierarchyFailed,
				OrigSessionStop: true,
			},
			want: nil,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			got := planRecovery(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("planRecovery = %+v, want %+v", got, tc.want)
			}
			// Determinism.
			if again := planRecovery(tc.in); !reflect.DeepEqual(got, again) {
				t.Fatalf("non-deterministic: %+v != %+v", got, again)
			}
			if got == nil {
				return
			}
			if !protocol.ValidRecovery(got) {
				t.Fatalf("invalid recovery emitted: %+v", got)
			}
			if got.Action == protocol.RecoveryActionRetry {
				t.Fatalf("production path emitted retry: %+v", got)
			}
			if got.Call != nil && got.Action != protocol.RecoveryActionCheck {
				t.Fatalf("non-check recovery carried call: %+v", got)
			}
			if tc.in.ImageCapUnavailable && got.Call != nil && got.Call.Tool == "snap" {
				t.Fatalf("emitted snap when ImageCapUnavailable: %+v", got)
			}
		})
	}

	// Access layer is a separate closed mapping (transport.md).
	for _, code := range []string{
		protocol.CodeInvalidRequest, protocol.CodeUnauthorized, protocol.CodeForbidden,
		protocol.CodeDeviceBusy, protocol.CodeSessionEnded, protocol.CodeStopped,
	} {
		if got := protocol.AccessRecovery(code); got != nil {
			t.Fatalf("AccessRecovery(%s) = %+v, want nil", code, got)
		}
	}
	if got := protocol.AccessRecovery(protocol.CodeContractMismatch); !reflect.DeepEqual(got,
		protocol.RecoveryUser(msgContractMismatch)) {
		t.Fatalf("AccessRecovery(contract_mismatch) = %+v", got)
	}
	if got := protocol.AccessRecovery(protocol.CodeDeliveryUnavailable); !reflect.DeepEqual(got,
		protocol.RecoveryCheckMessage(msgDeliveryUnavailable)) {
		t.Fatalf("AccessRecovery(delivery_unavailable) = %+v", got)
	}
}

// TestRecoveryReviseKeepsObservation verifies a static rejection returns revise,
// keeps O ready, and allows a subsequent valid act on the same O.
func TestRecoveryReviseKeepsObservation(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(coordinateOverlapStep(true, false, true))
	start := h.startSession()
	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 300, Y: 200},
	})
	requireNotExecuted(t, result, ambiguousPointCode)
	requireRecoveryAction(t, result, protocol.RecoveryActionRevise, msgActTapAmbiguousPoint)
	if status := observationStatus(h, start.Observation.ID); status != ObservationReady {
		t.Fatalf("observation status = %q, want ready", status)
	}

	h.device.scriptCaptures()
	retry, apiErr := h.engine.Act(context.Background(), "agent", "Pretry", &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{Type: "key", Key: "BACK"},
	})
	if apiErr != nil {
		t.Fatalf("retry rejected: %v", apiErr)
	}
	if retry.Outcome != OutcomeExecuted {
		t.Fatalf("retry outcome = %q, want executed", retry.Outcome)
	}
	requireNoRecovery(t, retry)
}

// TestRecoveryDeliveryAfterClaim verifies a post-claim target_changed retires
// the old O, delivers the newly read O, and returns revise over that new O.
func TestRecoveryDeliveryAfterClaim(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	if button == nil {
		t.Fatal("button not found in tree")
	}
	h.device.scriptCaptures(markerCapture("OK-changed"))
	result, apiErr := h.engine.Act(context.Background(), "agent", "Ptarget", &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{Type: "tap",
			Target: &protocol.Target{UseRef: true, Ref: button.Ref}},
	})
	if apiErr != nil {
		t.Fatalf("act rejected: %v", apiErr)
	}
	requireNotExecuted(t, result, protocol.CodeTargetChanged)
	requireRecoveryAction(t, result, protocol.RecoveryActionRevise, msgActLocateInNewObs)
	if result.Observation == nil || result.Observation.ID == start.Observation.ID {
		t.Fatalf("delivered observation = %+v, want a new ready observation", result.Observation)
	}
	if status := observationStatus(h, start.Observation.ID); status != ObservationRetired {
		t.Fatalf("claimed observation status = %q, want retired", status)
	}
	replay, apiErr := h.engine.Status("agent", "Ptarget")
	if apiErr != nil {
		t.Fatalf("status(Ptarget) rejected: %v", apiErr)
	}
	requireRecoveryAction(t, replay, protocol.RecoveryActionRevise, msgActLocateInLatestObs)
}

// TestRecoveryPostObservationFailed verifies an executed action whose
// post-observation fails stays executed and returns O(s) with no-repeat guidance.
func TestRecoveryPostObservationFailed(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaxFullTreeBytes = 16
	request := tapButtonRequest(t, h, start.Observation.ID)
	result, apiErr := h.engine.Act(context.Background(), "agent", "", request)
	if apiErr != nil {
		t.Fatalf("act rejected: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %q, want executed", result.Outcome)
	}
	requireRecoveryCall(t, result, protocol.RecoveryCallObserve(start.OperationID), msgActCheckCurrentNoRepeat)
}

// TestRecoveryAppUncertainConvergence verifies all five mutating app kinds emit
// B(P) while running, and their exact verification recovery on finish & status(P) replay.
func TestRecoveryAppUncertainConvergence(t *testing.T) {
	for _, test := range []struct {
		kind string
		code string
		want func(sessionOrigin string) *protocol.Recovery
	}{
		{
			kind: protocol.AppKindOpen, code: protocol.CodeAppLaunchUnknown,
			want: func(s string) *protocol.Recovery {
				return protocol.RecoveryCheckCall(protocol.RecoveryCallAppList(s, protocol.AppScopeSession), msgAppOpenVerifyLanding)
			},
		},
		{
			kind: protocol.AppKindClaim, code: protocol.CodeTaskMoveUnconfirmed,
			want: func(s string) *protocol.Recovery {
				return protocol.RecoveryCheckCall(protocol.RecoveryCallAppList(s, protocol.AppScopeSession), msgAppClaimMoveUnconfirmed)
			},
		},
		{
			kind: protocol.AppKindHandoff, code: protocol.CodeTaskMoveUnconfirmed,
			want: func(s string) *protocol.Recovery {
				return protocol.RecoveryCheckCall(protocol.RecoveryCallAppList(s, protocol.AppScopePrimary), msgAppHandoffMoveUnconfirmed)
			},
		},
		{
			kind: protocol.AppKindClose, code: protocol.CodeAppTaskUnconfirmed,
			want: func(s string) *protocol.Recovery {
				return protocol.RecoveryCheckCall(protocol.RecoveryCallAppList(s, protocol.AppScopeSession), msgAppCloseUnconfirmed)
			},
		},
		{
			kind: protocol.AppKindKill, code: protocol.CodeKillUnconfirmed,
			want: func(s string) *protocol.Recovery {
				return protocol.RecoveryCheckMessage(msgAppKillUnconfirmed)
			},
		},
	} {
		test := test
		t.Run(test.kind, func(t *testing.T) {
			h := newHarness(t)
			start := h.startSession()
			operationID := "Puncertain" + test.kind
			op, duplicate, apiErr := h.engine.registerOperation(operationID, "agent", appTool)
			if apiErr != nil || duplicate != nil || op == nil {
				t.Fatalf("register %s: op=%+v duplicate=%+v apiErr=%+v",
					operationID, op, duplicate, apiErr)
			}
			h.engine.setOperationAppKind(op, test.kind)
			h.engine.setOperationReference(op, opRefO)
			h.engine.mu.Lock()
			op.Claimed = true
			op.rec.Dispatched = true
			h.engine.mu.Unlock()

			running, apiErr := h.engine.Status("agent", operationID)
			if apiErr != nil {
				t.Fatalf("running status(%s) rejected: %v", operationID, apiErr)
			}
			requireRecoveryCall(t, running, protocol.RecoveryCallStatusOpWait(operationID), "")

			dispatchErr := protocol.NewError(protocol.Status(test.code), test.code, "已派发但未确认")
			got := h.engine.finishOperation(op, OutcomeUncertain, "dispatch", dispatchErr)
			want := test.want(start.OperationID)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s finishOperation recovery = %+v, want %+v", test.kind, got, want)
			}

			replay, apiErr := h.engine.Status("agent", operationID)
			if apiErr != nil {
				t.Fatalf("status(%s) rejected: %v", operationID, apiErr)
			}
			if replay.Outcome != OutcomeUncertain {
				t.Fatalf("%s replayed outcome = %q, want uncertain", test.kind, replay.Outcome)
			}
			requireRecoveryEqual(t, replay, want)
		})
	}
}

// TestRecoveryAppTaskLifecycleBusy verifies task_lifecycle_busy returns C when
// no own blocking operation is known, and B(blockingOp) when one is live.
func TestRecoveryAppTaskLifecycleBusy(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	operationID := "Pbusyclaim"
	op, duplicate, apiErr := h.engine.registerOperation(operationID, "agent", appTool)
	if apiErr != nil || duplicate != nil || op == nil {
		t.Fatalf("register %s: op=%+v duplicate=%+v apiErr=%+v",
			operationID, op, duplicate, apiErr)
	}
	h.engine.setOperationAppKind(op, protocol.AppKindClaim)
	h.engine.setOperationReference(op, opRefO)

	busy := protocol.NewError(409, protocol.CodeTaskLifecycleBusy, "任务仍有搬移或删除责任在途")
	got := h.engine.finishOperation(op, OutcomeNotExecuted, "admission", busy)
	want := protocol.RecoveryCheckMessage(msgAppLifecycleBusy)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("finishOperation recovery = %+v, want %+v", got, want)
	}
	replay, apiErr := h.engine.Status("agent", operationID)
	if apiErr != nil {
		t.Fatalf("status(%s) rejected: %v", operationID, apiErr)
	}
	requireRecoveryEqual(t, replay, want)
}

// TestRecoverySessionEndIsStatusSelf verifies an ended session returns S rather
// than observe or end.
func TestRecoverySessionEndIsStatusSelf(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	if _, apiErr := h.engine.End("agent", "Pend", start.OperationID); apiErr != nil {
		t.Fatalf("end rejected: %v", apiErr)
	}
	result, apiErr := h.engine.Act(context.Background(), "agent", "Pact", &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{Type: "key", Key: "BACK"},
	})
	if apiErr != nil {
		t.Fatalf("act transport error: %v", apiErr)
	}
	requireNotExecuted(t, result, protocol.CodeSessionEnded)
	requireRecoveryCall(t, result, protocol.RecoveryCallStatusSelf(), "")
}

// TestStatusExpiredObservationKeepsExpiredInputState pins the independent
// input_state fact on status(O) alongside the new O(s) recovery projection.
func TestStatusExpiredObservationKeepsExpiredInputState(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	observationID := start.Observation.ID
	h.engine.mu.Lock()
	h.engine.observations[observationID].ActionableUntil = time.Now().Add(-time.Minute)
	h.engine.mu.Unlock()

	result, apiErr := h.engine.Status("agent", observationID)
	if apiErr != nil {
		t.Fatalf("status rejected: %v", apiErr)
	}
	if result.ObservationState != ObservationExpired {
		t.Fatalf("observation_state = %q, want expired", result.ObservationState)
	}
	if result.InputState != protocol.InputStateExpired {
		t.Fatalf("input_state = %q, want expired", result.InputState)
	}
	requireRecoveryCall(t, result, protocol.RecoveryCallObserve(start.OperationID), "")
}

// TestRecoveryOmittedOnSuccess verifies ordinary successes omit recovery.
func TestRecoveryOmittedOnSuccess(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	requireNoRecovery(t, start)
	act, apiErr := h.engine.Act(context.Background(), "agent", "", tapButtonRequest(t, h, start.Observation.ID))
	if apiErr != nil {
		t.Fatalf("act rejected: %v", apiErr)
	}
	requireNoRecovery(t, act)
	obs, apiErr := h.engine.Observe(context.Background(), "agent", "Pobs",
		&protocol.ObserveRequest{Reference: act.Observation.ID})
	if apiErr != nil {
		t.Fatalf("observe rejected: %v", apiErr)
	}
	requireNoRecovery(t, obs)
}

// TestRecoveryIsNotReadByEngine is the reverse control: with planRecovery
// disabled, engine paths return nil recovery.
func TestRecoveryIsNotReadByEngine(t *testing.T) {
	original := planRecovery
	planRecovery = func(recoveryFacts) *protocol.Recovery { return nil }
	t.Cleanup(func() { planRecovery = original })

	h := newHarness(t)
	start := h.startSession()
	h.device.scriptCaptures(overlayCaptureStep())
	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	if result.Recovery != nil {
		t.Fatalf("engine synthesized a projection without the planner: %+v", result.Recovery)
	}
}

// TestResultJSONHasNoNext verifies the legacy wire member is gone and the new
// recovery schema is the final member of protocol.Result JSON.
func TestResultJSONHasNoNext(t *testing.T) {
	result := &protocol.Result{
		OperationID: "P1",
		Outcome:     OutcomeNotExecuted,
		Error:       &protocol.Error{Code: protocol.CodeSessionEnded, Message: "原会话已结束"},
		Recovery:    protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
	}
	data, err := protocol.JSON(result)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	text := string(data)
	if strings.Contains(text, `"next"`) {
		t.Fatalf("result still carries next: %s", text)
	}
	const tail = `"recovery":{"action":"check","call":{"tool":"status","arguments":{}}}}`
	if !strings.HasSuffix(text, tail) {
		t.Fatalf("recovery is not the final member or schema drifted: %s", text)
	}
	var decoded protocol.Result
	if err := protocol.Decode(data, &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !reflect.DeepEqual(decoded.Recovery, result.Recovery) {
		t.Fatalf("decoded recovery = %+v, want %+v", decoded.Recovery, result.Recovery)
	}
}

// TestContractVersionMatchesGenerated checks that release/versions.json and the
// generated protocol constants stay synchronized.
func TestContractVersionMatchesGenerated(t *testing.T) {
	data, err := os.ReadFile("../../release/versions.json")
	if err != nil {
		t.Fatalf("read version source: %v", err)
	}
	var versions struct {
		ContractVersion int    `json:"contract_version"`
		ReleaseVersion  string `json:"release_version"`
	}
	if err := json.Unmarshal(data, &versions); err != nil {
		t.Fatalf("decode version source: %v", err)
	}
	if fmt.Sprint(versions.ContractVersion) != protocol.ContractVersion {
		t.Fatalf("contract version source=%d compiled=%q",
			versions.ContractVersion, protocol.ContractVersion)
	}
	if versions.ReleaseVersion != protocol.ReleaseVersion {
		t.Fatalf("release version source=%q compiled=%q",
			versions.ReleaseVersion, protocol.ReleaseVersion)
	}
}

// TestRecoveryRejectedOnRequest is the reverse control: requests never accept a
// recovery field.
func TestRecoveryRejectedOnRequest(t *testing.T) {
	body := []byte(`{"reference":"O1","kind":"key","key":"BACK",` +
		`"recovery":{"action":"revise","message":"nope"}}`)
	if _, apiErr := protocol.DecodeAct(body); apiErr == nil ||
		apiErr.Code != protocol.CodeInvalidRequest {
		t.Fatalf("act request with recovery was admitted: %+v", apiErr)
	}
	if _, apiErr := protocol.DecodeStart([]byte(`{"recovery":{"action":"stop"}}`)); apiErr == nil ||
		apiErr.Code != protocol.CodeInvalidRequest {
		t.Fatalf("start request with recovery was admitted: %+v", apiErr)
	}
	if _, apiErr := protocol.DecodeStatus([]byte(`{"recovery":{"action":"stop"}}`)); apiErr == nil ||
		apiErr.Code != protocol.CodeInvalidRequest {
		t.Fatalf("status request with recovery was admitted: %+v", apiErr)
	}
}

// --- Cross-tool recovery chain integration tests (contract.md §验收) ---

// TestRecoveryCrossToolChainStrictSnapToObserveToSnapNoLoop verifies:
// strict snap target_changed -> O(s) -> observe tree failure -> F(s) -> full
// snap source failure -> nil (no loop back to observe or watch).
func TestRecoveryCrossToolChainStrictSnapToObserveToSnapNoLoop(t *testing.T) {
	h, _, start, nodeRef := snapTestSetup(t)

	// Step 1: strict snap detects target_changed -> O(s).
	h.device.scriptCaptures(snapFixture(func(c *device.Capture) {
		c.Nodes[2].Text = "Changed Label"
	}))
	strictTrue := true
	snap1, apiErr := h.engine.Snap(context.Background(), "agent", "Psnap1", &protocol.SnapRequest{
		Reference: start.Observation.ID,
		Node:      &nodeRef,
		Strict:    &strictTrue,
	})
	if apiErr != nil {
		t.Fatalf("strict snap transport error: %v", apiErr)
	}
	if snap1.Error == nil || snap1.Error.Code != protocol.CodeTargetChanged {
		t.Fatalf("strict snap error = %+v, want target_changed", snap1.Error)
	}
	requireRecoveryCall(t, snap1, protocol.RecoveryCallObserve(start.OperationID), msgSnapTargetChanged)

	// Step 2: follow O(s) -> tree_too_large -> F(s).
	h.engine.cfg.MaxFullTreeBytes = 16
	obs, apiErr := h.engine.Observe(context.Background(), "agent", "Pobs1", &protocol.ObserveRequest{
		Reference: snap1.Recovery.Call.Arguments.Reference,
	})
	if apiErr != nil {
		t.Fatalf("observe transport error: %v", apiErr)
	}
	if obs.Observation == nil || obs.Observation.Status != "failed" ||
		obs.Observation.Error == nil || obs.Observation.Error.Code != protocol.CodeTreeTooLarge {
		t.Fatalf("observe observation = %+v, want failed tree_too_large", obs.Observation)
	}
	requireRecoveryCall(t, obs, protocol.RecoveryCallSnap(start.OperationID), msgTreeVisualInspect)

	// Step 3: follow F(s) -> full snap image capture fails -> omitted (no loop back to observe/watch).
	h.device.mu.Lock()
	h.device.imageErr = errors.New("capture failed")
	h.device.mu.Unlock()
	snap2, apiErr := h.engine.Snap(context.Background(), "agent", "Psnap2", &protocol.SnapRequest{
		Reference: obs.Recovery.Call.Arguments.Reference,
	})
	if apiErr != nil {
		t.Fatalf("full snap transport error: %v", apiErr)
	}
	if snap2.Error == nil || snap2.Error.Code != protocol.CodeImageCapture {
		t.Fatalf("full snap error = %+v, want image_capture_failed", snap2.Error)
	}
	requireNoRecovery(t, snap2)
}

// TestRecoveryCrossToolChainBusyStartToWaitToCheck verifies:
// start device_busy -> W -> status(wait_ms>0) expires while still busy -> C (no repeat W).
func TestRecoveryCrossToolChainBusyStartToWaitToCheck(t *testing.T) {
	h := newHarnessWithClock(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.engine.mu.Lock()
	h.engine.work = &workState{
		OperationID: "Potherwork",
		Agent:       "other-agent",
		Kind:        WorkObserve,
		Start:       time.Now(),
		Deadline:    time.Now().Add(time.Minute),
		Ctx:         ctx,
		Cancel:      cancel,
	}
	h.engine.mu.Unlock()

	startRes, apiErr := h.engine.Start(context.Background(), "agent", "Pstartbusy")
	if apiErr != nil {
		t.Fatalf("start transport error: %v", apiErr)
	}
	if startRes.Error == nil || startRes.Error.Code != protocol.CodeDeviceBusy {
		t.Fatalf("start error = %+v, want device_busy", startRes.Error)
	}
	requireRecoveryCall(t, startRes, protocol.RecoveryCallStatusWait(), "")

	// Follow with bounded wait_ms; still busy at timeout -> C, never another W.
	waited, apiErr := h.engine.StatusWithRequest(context.Background(), "agent", &protocol.StatusRequest{
		WaitMS:    30,
		HasWaitMS: true,
	})
	if apiErr != nil {
		t.Fatalf("status(wait_ms) error: %v", apiErr)
	}
	requireRecoveryAction(t, waited, protocol.RecoveryActionCheck, msgStatusWorkWaited)
}

// TestRecoveryCrossToolChainRunningOpToWaitToCheck verifies:
// status(P) on running op -> B(P) -> status(P, wait_ms>0) expires while still running -> C (no repeat B(P)).
func TestRecoveryCrossToolChainRunningOpToWaitToCheck(t *testing.T) {
	h := newHarnessWithClock(t, false)
	h.startSession()
	op, _, apiErr := h.engine.registerOperation("Prunningchain", "agent", "observe")
	if apiErr != nil {
		t.Fatalf("registerOperation: %v", apiErr)
	}

	first, apiErr := h.engine.Status("agent", op.ID)
	if apiErr != nil {
		t.Fatalf("status(P) error: %v", apiErr)
	}
	requireRecoveryCall(t, first, protocol.RecoveryCallStatusOpWait(op.ID), "")

	waited, apiErr := h.engine.StatusWithRequest(context.Background(), "agent", &protocol.StatusRequest{
		Reference: op.ID,
		HasRef:    true,
		WaitMS:    30,
		HasWaitMS: true,
	})
	if apiErr != nil {
		t.Fatalf("status(P, wait_ms) error: %v", apiErr)
	}
	requireRecoveryAction(t, waited, protocol.RecoveryActionCheck, msgStatusRunningWaited)
}

// TestReviewRegressions pins fixes from the independent read-only implementation reviews.
func TestReviewRegressions(t *testing.T) {
	t.Run("unrelated_live_stop_does_not_override_closed_before_admission", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		h.engine.mu.Lock()
		h.engine.closed["Pclosed_unadmitted"] = time.Now()
		h.engine.closedKnown["Pclosed_unadmitted"] = true
		h.engine.app.StopPending = &protocol.AppStopPending{Seq: 1, Reason: "user_stop"}
		h.engine.mu.Unlock()

		st, apiErr := h.engine.Status("agent", "Pclosed_unadmitted")
		if apiErr != nil {
			t.Fatalf("status closed P: %v", apiErr)
		}
		requireNoRecovery(t, st)

		_, dup, apiErr := h.engine.registerOperation("Pclosed_unadmitted", "agent", "act")
		if apiErr != nil || dup == nil {
			t.Fatalf("duplicate closed P: dup=%+v err=%v", dup, apiErr)
		}
		requireNoRecovery(t, dup)
	})

	t.Run("app_control_package_target_refusals_return_revise", func(t *testing.T) {
		h := newHarness(t)
		start := h.startSession()
		ctrlPkg := h.engine.cfg.ControlPackage
		h.addTask(device.Task{TaskID: 91, RootID: 91, DisplayID: 0, Package: ctrlPkg})
		h.addTask(device.Task{TaskID: 92, RootID: 92, DisplayID: h.engine.session.Display.ID, Package: ctrlPkg})

		for _, tc := range []struct {
			name string
			req  *protocol.AppRequest
		}{
			{
				name: "claim_control_pkg",
				req: &protocol.AppRequest{
					Kind: protocol.AppKindClaim, Reference: start.Observation.ID,
					Target: &protocol.AppTarget{App: ctrlPkg},
				},
			},
			{
				name: "handoff_control_pkg",
				req: &protocol.AppRequest{
					Kind: protocol.AppKindHandoff, Reference: start.Observation.ID,
					Target: &protocol.AppTarget{App: ctrlPkg},
				},
			},
			{
				name: "close_control_pkg",
				req: &protocol.AppRequest{
					Kind: protocol.AppKindClose, Reference: start.Observation.ID,
					Target: &protocol.AppTarget{App: ctrlPkg},
				},
			},
			{
				name: "kill_control_pkg",
				req: &protocol.AppRequest{
					Kind: protocol.AppKindKill, Reference: start.Observation.ID,
					Target: &protocol.AppTarget{App: ctrlPkg},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				res, apiErr := h.engine.App(context.Background(), "agent", "", tc.req)
				if apiErr != nil {
					t.Fatalf("%s transport err: %v", tc.name, apiErr)
				}
				if res.Error == nil || res.Error.Code != protocol.CodeControlUI {
					t.Fatalf("%s error = %+v, want control_ui_on_virtual_display", tc.name, res.Error)
				}
				requireRecoveryAction(t, res, protocol.RecoveryActionRevise, msgAppTargetControlUI)
			})
		}
	})
}
