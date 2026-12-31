package engine

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const prefixReason = "suspected_decorated_prefix"

func decoratedPage(value string) captureStep {
	return func(f *fakeDevice, d device.Display) (device.Capture, error) {
		page, err := submitTextPageStep(submitTextInputBounds(), value, true, true)(f, d)
		n := &page.Nodes[1]
		n.TextSource, n.HasWindowID, n.WindowID = "12345678-abcd-4321-8765-123456789abc:1", true, 7
		return page, err
	}
}

func decoratedSet(prefix, value string) textSetStep {
	result := exactText(value)
	result.TextBeforeWhenShowingHint = &prefix
	return textSetStep{result: result}
}

func requireMismatch(t *testing.T, r *protocol.Result, reason string, want, got int) {
	t.Helper()
	if len(r.Warnings) != 1 {
		t.Fatalf("warning count = %d", len(r.Warnings))
	}
	w := r.Warnings[0]
	if w.Code != "text_readback_mismatch" || w.Stage != "verify" || w.Reason != reason ||
		w.ExpectedLen == nil || *w.ExpectedLen != want || w.ActualLen == nil || *w.ActualLen != got || len(w.Refs) != 0 {
		t.Errorf("wrong mismatch classification: %s, want %s (%d/%d)", w.Reason, reason, want, got)
	}
}

// Decorated prefix warnings do not block an authorized submit when the write
// was accepted and the submit target still passes its own safety checks.
func TestTextDecoratedPrefixNoSubmit(t *testing.T) {
	const prefix = "搜索, "
	for _, tc := range []struct {
		name, text   string
		auto, button bool
	}{
		{"write", "手冲咖啡", false, false},
		{"enter", prefix + "手冲咖啡", true, false},
		{"button", "咖啡😀A", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				value := prefix + tc.text
				h, dev, o, ref, root := newSubmitTextHarness(t, decoratedPage(prefix))
				fastTextDeliverySettle(h)
				h.device.scriptCaptures(decoratedPage(prefix), decoratedPage(value))
				dev.setSteps = []textSetStep{decoratedSet(prefix, value)}
				dev.getSteps = []textGetStep{textVerifyRead(value), textVerifyRead(value), textVerifyRead(value)}
				dev.getSteps[0].result.Focused = true
				wantGet := 3
				wantKey := 0
				if tc.auto && !tc.button {
					submitRead := textVerifyRead(value)
					submitRead.result.Focused = true
					dev.getSteps = append(dev.getSteps, submitRead)
					wantGet = 4
					wantKey = 1
				}
				button := ""
				if tc.button {
					button = proposalFindLabel(t, root, "Search").Ref
				}
				req := submitTextActRequest(o, ref, tc.text, &tc.auto, button)
				req.WaitFor = &protocol.ActWaitOptions{TimeoutSeconds: new(1)}
				r := h.actWith(t, "Pdecorated", req)
				tap, set, get, key := dev.counts()
				wantTap := 0
				if tc.button {
					wantTap = 1
				}
				if tap != wantTap || set != 1 || get != wantGet || key != wantKey {
					t.Fatalf("calls tap=%d set=%d get=%d key=%d, want %d/1/%d/%d", tap, set, get, key, wantTap, wantGet, wantKey)
				}
				if r.Outcome != OutcomeExecuted || r.Error != nil || r.Wait == nil ||
					r.Wait.Trigger != "elapsed" || r.Wait.ElapsedMS != 1000 {
					t.Fatalf("unexpected settlement: outcome=%s err=%+v wait=%+v", r.Outcome, r.Error, r.Wait)
				}
				if tc.auto {
					requireTextInput(t, r, protocol.TextInputExecuted, protocol.TextInputExecuted)
				} else if r.TextInput != nil {
					t.Fatalf("write-only text_input = %+v", r.TextInput)
				}
				if r.Observation == nil || r.Observation.ID == "" || r.Observation.ID == o {
					t.Fatal("missing new observation")
				}
				requireRecoveryAction(t, r, protocol.RecoveryActionCheck, msgActTextReadbackIssue)
				input := findRole(currentTree(t, h.engine).Root, protocol.RoleInput)
				if input == nil || input.Value == nil || *input.Value != value {
					t.Fatal("public value changed")
				}
				n := utf8.RuneCountInString(tc.text)
				requireMismatch(t, r, prefixReason, n, n+4)
				status, apiErr := h.engine.Status("agent", r.OperationID)
				if apiErr != nil || status == nil || status.Observation != nil || !reflect.DeepEqual(status.Warnings, r.Warnings) {
					t.Fatal("status warning or observation")
				}
				replay, apiErr := h.engine.Act(context.Background(), "agent", r.OperationID, req)
				if apiErr != nil || replay == nil || replay.Observation != nil || !reflect.DeepEqual(replay.Warnings, r.Warnings) {
					t.Fatal("replay warning or observation")
				}
				if _, _, getAfter, keyAfter := dev.counts(); getAfter != wantGet || keyAfter != wantKey {
					t.Fatalf("replay touched device: get=%d key=%d", getAfter, keyAfter)
				}
			})
		})
	}
}

func TestTextDecoratedPrefixExactSequence(t *testing.T) {
	for _, tc := range []struct {
		name, before, want, actual, reason string
	}{
		{"empty_write", "h", "", "h", textMismatchClearedNonEmpty},
		{"empty_before", "", "x", " x", textMismatchWhitespace},
		{"spaces_match", "  ", "x", "  x", prefixReason},
		{"spaces_differ", "  ", "x", " x", textMismatchWhitespace},
		{"case", "A", "x", "ax", textMismatchLengthChanged},
		{"trailing_space", "h, ", "x", "h,x", textMismatchLengthChanged},
		{"suffix", "h", "x", "xh", textMismatchLengthChanged},
		{"wrong_body", "h", "x", "hy", textMismatchLengthChanged},
		{"canonical", "h", "é", "he\u0301", textMismatchLengthChanged},
		{"changed", "x", "aa", "ab", textMismatchContentChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, n, m := classifyWriteMismatch(tc.want, tc.actual, &tc.before)
			if got != tc.reason || n != utf8.RuneCountInString(tc.want) || m != utf8.RuneCountInString(tc.actual) {
				t.Fatalf("wrong classification %s %d/%d", got, n, m)
			}
		})
	}
}

func TestTextDecoratedPrefixPolling(t *testing.T) {
	const d, w = "pre ", "x"
	decorated, other, empty := textVerifyRead(d+w), textVerifyRead("xx"), textVerifyRead("")
	unavailable := textGetStep{result: device.TextResult{CandidateCount: 2}}
	matched := textVerifyRead(w)
	matched.result.Focused = true
	for _, tc := range []struct {
		name, immediate string
		reads           []textGetStep
		reason          string
		length, calls   int
	}{
		{"immediate_only", d + w, []textGetStep{unavailable}, prefixReason, 5, 3},
		{"later_prefix", "", []textGetStep{other, decorated, unavailable}, prefixReason, 5, 3},
		{"later_other", d + w, []textGetStep{decorated, other, unavailable}, textMismatchLengthChanged, 2, 3},
		{"later_empty", d + w, []textGetStep{empty, unavailable}, textMismatchLengthChanged, 0, 3},
		{"stale", d + w, []textGetStep{{}}, textUnavailableNodeStale, 0, 1},
		{"immediate_exact", w, nil, "", 0, 0},
		{"poll_exact", d + w, []textGetStep{matched}, "", 0, 1},
		{"submit_exact", d + w, []textGetStep{matched, matched}, "", 0, 2},
		{"submit_changed", d + w, []textGetStep{matched, decorated}, "", 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, dev, o, ref := newTwoTierHarness(t, twoTierPage(true, true, false, ""))
				fastTextDeliverySettle(h)
				dev.setSteps = []textSetStep{decoratedSet(d, tc.immediate)}
				dev.getSteps = tc.reads
				auto := tc.name == "submit_exact" || tc.name == "submit_changed"
				r := h.actWith(t, "Ppoll", textFlowRequest(o, ref, w, &auto))
				keys := 0
				if tc.name == "submit_changed" {
					details := requireSubmitReason(t, r, protocol.CodeTextSubmitNotExecuted, "submit_target_unconfirmed")
					requireTextDetail(t, details, "stage", "submit")
				} else {
					requireTextVerifyExecuted(t, r)
					if auto {
						keys = 1
					}
				}
				switch tc.reason {
				case "":
					if len(r.Warnings) != 0 {
						t.Fatal("exact match retained an earlier warning")
					}
				case textUnavailableNodeStale:
					if len(r.Warnings) != 1 || r.Warnings[0].Code != "text_readback_unavailable" || r.Warnings[0].Reason != tc.reason {
						t.Fatal("stale did not override mismatch")
					}
				default:
					requireMismatch(t, r, tc.reason, 1, tc.length)
				}
				requireTextVerifyCalls(t, dev, tc.calls, keys)
			})
		})
	}
}

func TestTextDecoratedPrefixPrivacy(t *testing.T) {
	const prefix, body = "prefix-sentinel ", "body-sentinel"
	sink := &syncBuffer{}
	log := eventlog.New(sink, "instance-test")
	t.Cleanup(log.Close)
	h := newHarnessWithLogger(t, true, log)
	dev := &textEvDevice{revalDevice: &revalDevice{fakeDevice: h.device}}
	h.engine.dev = dev
	fastTextDeliverySettle(h)
	// Keep the observed value distinct from the private write and read samples.
	h.device.scriptCaptures(twoTierPage(true, true, true, ""))
	start := h.startSession()
	input := findRole(currentTree(t, h.engine).Root, protocol.RoleInput)
	dev.setSteps = []textSetStep{decoratedSet(prefix, prefix+body)}
	dev.getSteps = []textGetStep{textVerifyRead(prefix + body)}
	req := textFlowRequest(start.Observation.ID, input.Ref, body, new(true))
	r := h.actWith(t, "Pprivacy", req)
	if r.Outcome != OutcomePartial || len(r.Warnings) != 2 || r.Warnings[0].Code != "text_focus_conflict" ||
		r.Warnings[1].Reason != prefixReason {
		t.Fatal("expected focus conflict and prefix warnings")
	}
	status, err := h.engine.Status("agent", r.OperationID)
	if err != nil || status == nil {
		t.Fatal("status missing")
	}
	replay, err := h.engine.Act(context.Background(), "agent", r.OperationID, req)
	if err != nil || replay == nil {
		t.Fatal("replay missing")
	}
	for _, resp := range []*protocol.Result{r, status, replay} {
		wire, encodeErr := protocol.JSON(resp)
		if encodeErr != nil || !reflect.DeepEqual(resp.Warnings, r.Warnings) || strings.Contains(string(wire), "sentinel") ||
			strings.Contains(string(wire), "textBeforeWhenShowingHint") {
			t.Fatal("public projection leaked a private sample or lost warnings")
		}
	}
	events := waitForEvent(t, sink, "engine.text.finished")
	if strings.Contains(events, "sentinel") || strings.Contains(events, prefixReason) ||
		strings.Contains(events, "textBeforeWhenShowingHint") {
		t.Fatal("verify log leaked a sample or detailed reason")
	}
	if findEngineEvent(parseEngineEvents(t, events), "engine.text.verify", map[string]any{"reason": "readback_mismatch", "outcome": "executed"}) == nil {
		t.Fatal("verify log lost the generic reason")
	}
}

func TestTextDecoratedPrefixScope(t *testing.T) {
	for _, mode := range []string{"coordinate", "legacy", "rejected", "timeout", "stop", "overwrite"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const d, w = "h", "x"
				page := twoTierPage(mode != "legacy", true, false, "")
				h, dev, o, ref := newTwoTierHarness(t, page)
				fastTextDeliverySettle(h)
				h.device.scriptCaptures(page, twoTierPage(mode != "legacy", true, false, d+w))
				dev.setSteps = []textSetStep{decoratedSet(d, d+w)}
				dev.getSteps = []textGetStep{textVerifyRead(d + w)}
				req := textFlowRequest(o, ref, w, nil)
				switch mode {
				case "coordinate":
					req = coordinateTextRequest(o, 500, 350, w)
				case "rejected":
					dev.setSteps[0].result.Accepted = false
				case "timeout":
					h.engine.dev = &blockingTextReadDevice{textEvDevice: dev}
				case "stop":
					dev.setHook = func() {
						h.engine.mu.Lock()
						defer h.engine.mu.Unlock()
						work := h.engine.work
						work.Ctx = cancelOnVerifyWait{Context: work.Ctx, cancel: work.Cancel}
					}
				}
				r := h.actWith(t, "Pscope", req)
				switch mode {
				case "rejected":
					if r.Outcome != OutcomeUncertain || r.Error == nil || r.Error.Code != protocol.CodeTextResultUnknown ||
						len(r.Warnings) != 0 || r.Observation == nil {
						t.Fatalf("rejected write unexpected projection: %+v err=%+v obs=%+v rec=%+v",
							r, r.Error, r.Observation, r.Recovery)
					}
					requireRecoveryAction(t, r, protocol.RecoveryActionCheck, msgActTextResultUncertain)
					d := textDetailsOf(t, r)
					requireTextDetail(t, d, "stage", "write")
					requireTextDetail(t, d, "reason", "write_rejected")
				case "stop":
					if r.Outcome != OutcomeUncertain || r.Error == nil || r.Error.Code != protocol.CodeStopped ||
						len(r.Warnings) != 0 || r.Observation != nil {
						t.Fatal("stopped write exposed a diagnostic or observation")
					}
				case "legacy":
					requireMismatch(t, r, textMismatchLengthChanged, 1, 2)
				default:
					requireMismatch(t, r, prefixReason, 1, 2)
				}
				if mode == "overwrite" {
					input := findRole(currentTree(t, h.engine).Root, protocol.RoleInput)
					dev.setSteps = []textSetStep{{result: exactText("hy")}}
					dev.getSteps = []textGetStep{textVerifyRead("hy")}
					second := h.actWith(t, "Poverwrite", textFlowRequest(r.Observation.ID, input.Ref, "y", nil))
					requireMismatch(t, second, textMismatchLengthChanged, 1, 2)
				}
			})
		})
	}
}
