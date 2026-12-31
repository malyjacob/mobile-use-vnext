package main

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestStatusSchemaWaitMSDrift(t *testing.T) {
	t.Run("source_catalog_passes", func(t *testing.T) {
		if failure := checkSchemas(sourceCatalogTools(t)); failure != nil {
			t.Fatalf("source catalog rejected: %s %v", failure.reason, failure.fields)
		}
	})
	mutations := []struct {
		name   string
		mutate func(doc map[string]any)
	}{
		{"missing_wait_ms", func(doc map[string]any) {
			delete(doc["properties"].(map[string]any), "wait_ms")
		}},
		{"wrong_type", func(doc map[string]any) {
			doc["properties"].(map[string]any)["wait_ms"].(map[string]any)["type"] = "number"
		}},
		{"wrong_maximum", func(doc map[string]any) {
			doc["properties"].(map[string]any)["wait_ms"].(map[string]any)["maximum"] = float64(3000)
		}},
		{"wrong_minimum", func(doc map[string]any) {
			doc["properties"].(map[string]any)["wait_ms"].(map[string]any)["minimum"] = float64(1)
		}},
		{"wrong_default", func(doc map[string]any) {
			doc["properties"].(map[string]any)["wait_ms"].(map[string]any)["default"] = float64(3000)
		}},
		{"extra_member", func(doc map[string]any) {
			doc["properties"].(map[string]any)["extra"] = map[string]any{"type": "boolean"}
		}},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			tools := sourceCatalogTools(t)
			for _, tool := range tools {
				if tool.Name != "status" {
					continue
				}
				raw, err := json.Marshal(tool.InputSchema)
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]any
				if err := json.Unmarshal(raw, &doc); err != nil {
					t.Fatal(err)
				}
				tc.mutate(doc)
				tool.InputSchema = doc
			}
			if failure := checkSchemas(tools); failure == nil {
				t.Fatalf("accepted mutated status schema for %s", tc.name)
			}
		})
	}
}

// TestStatusWaitMSPassthroughAndORefRejection verifies that status.wait_ms
// passes through the real MCP adapter to /api/status, and that O-ref + positive
// wait_ms is rejected as invalid_request (422).
func TestStatusWaitMSPassthroughAndORefRejection(t *testing.T) {
	fake := startFakeRecoveryService(t)
	fake.operations["P100"] = operationFinished
	fake.outcomes["P100"] = outcomeExecuted
	fake.statusReply = func(req *protocol.StatusRequest) *protocol.Result {
		if req.Reference == "O100" {
			return &protocol.Result{
				ObservationState: protocol.InputStateEffective,
				InputState:       protocol.InputStateEffective,
			}
		}
		if req.Reference == "P100" {
			return &protocol.Result{
				OperationID:    "P100",
				OperationState: operationFinished,
				Outcome:        outcomeExecuted,
			}
		}
		canStart := true
		return &protocol.Result{CanStart: &canStart}
	}
	session, service := newRealAdapterSession(t, fake, resultModeBoth)
	p := &probe{session: session, service: service, resultMode: resultModeBoth}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	// Self status with wait_ms=3000 passes through.
	out, failure := p.call(ctx, "status", map[string]any{"wait_ms": 3000})
	if failure != nil || out.result.IsError {
		t.Fatalf("status(wait_ms=3000) failed: %v %+v", failure, out)
	}
	fake.mutex.Lock()
	gotRef, gotWait, gotHasWait := fake.lastStatusRef, fake.lastStatusWaitMS, fake.lastStatusHasWaitMS
	fake.mutex.Unlock()
	if gotRef != "" || !gotHasWait || gotWait != 3000 {
		t.Fatalf("forwarded status = (ref=%q, hasWait=%v, wait=%d), want (\"\", true, 3000)", gotRef, gotHasWait, gotWait)
	}

	// P status with wait_ms=5000 passes through.
	out, failure = p.call(ctx, "status", map[string]any{"reference": "P100", "wait_ms": 5000})
	if failure != nil || out.result.IsError {
		t.Fatalf("status(P100, wait_ms=5000) failed: %v %+v", failure, out)
	}
	fake.mutex.Lock()
	gotRef, gotWait, gotHasWait = fake.lastStatusRef, fake.lastStatusWaitMS, fake.lastStatusHasWaitMS
	fake.mutex.Unlock()
	if gotRef != "P100" || !gotHasWait || gotWait != 5000 {
		t.Fatalf("forwarded status = (ref=%q, hasWait=%v, wait=%d), want (\"P100\", true, 5000)", gotRef, gotHasWait, gotWait)
	}

	// O reference with wait_ms=0 is allowed.
	out, failure = p.call(ctx, "status", map[string]any{"reference": "O100", "wait_ms": 0})
	if failure != nil || out.result.IsError {
		t.Fatalf("status(O100, wait_ms=0) failed: %v %+v", failure, out)
	}

	// O reference with positive wait_ms must be rejected (invalid_request).
	out, failure = p.call(ctx, "status", map[string]any{"reference": "O100", "wait_ms": 1})
	if failure != nil {
		t.Fatalf("status(O100, wait_ms=1) projection failed: %v", failure)
	}
	if !out.result.IsError || out.view.Error == nil || out.view.Error.Code != protocol.CodeInvalidRequest {
		t.Fatalf("status(O100, wait_ms=1) = (isErr=%v, err=%+v), want invalid_request", out.result.IsError, out.view.Error)
	}
	if out.view.Recovery != nil {
		t.Fatalf("invalid_request on status(O100, wait_ms=1) must omit recovery, got %+v", out.view.Recovery)
	}
}

// TestRecoveryFirstResponseVsReplayAndNoGuess verifies that the probe preserves
// distinct first-response vs history replay recovery projections, never accepts
// legacy tokens, never guesses an unavailable P, and round-trips escaped quotes.
func TestRecoveryFirstResponseVsReplayAndNoGuess(t *testing.T) {
	firstPayload := map[string]any{
		"operation_id": "P200",
		"outcome":      outcomeExecuted,
		"phase":        "post_observation_failed",
		"observation": map[string]any{
			"status":  "failed",
			"missing": []any{"tree"},
			"error":   map[string]any{"code": "hierarchy_unavailable", "message": "no tree"},
		},
		"recovery": map[string]any{
			"action": "check",
			"call": map[string]any{
				"tool":      "observe",
				"arguments": map[string]any{"reference": "P100"},
			},
			"message": "Check the current screen without repeating the action.",
		},
	}
	replayPayload := map[string]any{
		"operation_id":    "P200",
		"operation_state": operationFinished,
		"outcome":         "uncertain",
		"recovery": map[string]any{
			"action":  "check",
			"message": `Verify the "previous" effect before attempting it again.`,
		},
	}

	for _, mode := range []string{resultModeText, resultModeStructured, resultModeBoth} {
		t.Run(mode, func(t *testing.T) {
			fake := startFakeRecoveryService(t)
			fake.statusReply = func(req *protocol.StatusRequest) *protocol.Result {
				if req.Reference == "P999" {
					return &protocol.Result{
						OperationID:    "P999",
						OperationState: operationNotSeen,
						Recovery:       protocol.RecoveryCheckMessage("Verify the reference and the operation's effect before repeating it."),
					}
				}
				return &protocol.Result{
					OperationID:    "P200",
					OperationState: operationFinished,
					Outcome:        "uncertain",
					Recovery:       protocol.RecoveryCheckMessage(`Verify the "previous" effect before attempting it again.`),
				}
			}
			session, service := newRealAdapterSession(t, fake, mode)
			p := &probe{session: session, service: service, resultMode: mode}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			// Replay of P200 carries a different recovery than first response (no reused observe call).
			replay, failure := p.call(ctx, "status", map[string]any{"reference": "P200"})
			if failure != nil {
				t.Fatalf("replay failed: %v", failure)
			}
			if replay.view.Recovery == nil || replay.view.Recovery.Action != "check" ||
				replay.view.Recovery.Call != nil ||
				replay.view.Recovery.Message != `Verify the "previous" effect before attempting it again.` {
				t.Fatalf("replay recovery = %+v", replay.view.Recovery)
			}
			for _, text := range replay.texts {
				for _, legacy := range []string{"entry=", "ref=", "input=", "cause="} {
					if strings.Contains(text, legacy) {
						t.Fatalf("legacy token %q found in replay text:\n%s", legacy, text)
					}
				}
			}

			// Unavailable/unknown P must not guess a call.
			unknown, failure := p.call(ctx, "status", map[string]any{"reference": "P999"})
			if failure != nil {
				t.Fatalf("unknown P failed: %v", failure)
			}
			if unknown.view.Recovery == nil || unknown.view.Recovery.Action != "check" || unknown.view.Recovery.Call != nil {
				t.Fatalf("unknown P recovery guessed a call: %+v", unknown.view.Recovery)
			}

			// Sanity check firstPayload vs replayPayload distinction in result_v4 round-trip.
			firstDecoded, failure := decodeResultText(fakeResultText(firstPayload, false))
			if failure != nil {
				t.Fatalf("first payload decode failed: %v", failure)
			}
			replayDecoded, failure := decodeResultText(fakeResultText(replayPayload, false))
			if failure != nil {
				t.Fatalf("replay payload decode failed: %v", failure)
			}
			if firstDecoded.view.Recovery.Call == nil || replayDecoded.view.Recovery.Call != nil {
				t.Fatalf("first/replay recovery shape not distinct: first=%+v replay=%+v",
					firstDecoded.view.Recovery, replayDecoded.view.Recovery)
			}
		})
	}
}
