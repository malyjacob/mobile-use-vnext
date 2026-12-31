package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// The ordinary recorder has no deadline support. Record both the longer work
// budget and the replacement send budget through the real route middleware.
type actWaitWriter struct {
	*httptest.ResponseRecorder
	budgets []time.Duration
	reject  bool
}

func (w *actWaitWriter) SetWriteDeadline(end time.Time) error {
	var budget time.Duration
	if !end.IsZero() {
		budget = time.Until(end)
	}
	w.budgets = append(w.budgets, budget)
	if w.reject && len(w.budgets) == 1 {
		return http.ErrNotSupported
	}
	return nil
}

func actWaitHTTP(ctx context.Context, s *Server, w http.ResponseWriter, body string) {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/act", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+appTestToken)
	r.Header.Set(ContractHeader, protocol.ContractVersion)
	r.Header.Set(OperationHeader, "Pact")
	s.Handler().ServeHTTP(w, r)
}

type actWaitDevice struct {
	*snapHTTPDevice
	keys       int
	blockTree  bool
	unknownKey bool
}

func (d *actWaitDevice) Foreground(context.Context, int) (device.Foreground, error) {
	return device.Foreground{State: device.ForegroundPresent, Package: "test"}, nil
}

func (d *actWaitDevice) Key(context.Context, int, string, []string) (device.DispatchReceipt, error) {
	d.keys++
	if d.unknownKey {
		return device.DispatchUnknown, io.ErrUnexpectedEOF
	}
	return device.DispatchTerminated, nil
}

func (d *actWaitDevice) Capture(ctx context.Context, display device.Display) (device.Capture, error) {
	if d.blockTree && d.keys > 0 {
		<-ctx.Done()
		return device.Capture{}, ctx.Err()
	}
	return d.snapHTTPDevice.Capture(ctx, display)
}

func (d *actWaitDevice) CaptureImage(context.Context, uint64) (device.ImageSource, error) {
	d.images++
	return device.ImageSource{}, io.ErrUnexpectedEOF
}

func newActWaitHTTP(t *testing.T) (*Server, *actWaitDevice, string) {
	t.Helper()
	d := &actWaitDevice{snapHTTPDevice: &snapHTTPDevice{deliveryDevice: &deliveryDevice{}}}
	s := newPrimaryHTTPServer(t, d, compactHTTPDiffer{})
	start, err := s.engine.Start(t.Context(), s.cfg.AgentName, "Pstart")
	if err != nil || start.Observation == nil || start.Observation.ID == "" {
		t.Fatal("start failed", err)
	}
	prefix := fmt.Sprintf(`{"reference":%q,"kind":"key","key":"BACK",`, start.Observation.ID)
	return s, d, prefix
}

func TestActWaitHTTPBeforeClaim(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, d, prefix := newActWaitHTTP(t)
		defer s.engine.Shutdown(t.Context())
		if s.http.WriteTimeout != 90*time.Second {
			t.Fatal("global server write timeout changed")
		}
		for _, tail := range []string{
			`"operation":{"type":"key","key":"BACK"}}`, `"type":"key"}`, `"submit":"enter_key"}`, `"assume_action":false}`,
			`"wait_for":null}`, `"wait_for":{},"watch":{}}`, `"wait_for":{"stable":true,"timeout_s":1}}`,
			`"wait_for":{"target":{"match":"regex","text":"("}}}`, `"wait_for":{}}` + strings.Repeat(" ", 64<<10),
		} {
			w := httptest.NewRecorder()
			actWaitHTTP(t.Context(), s, w, prefix+tail)
			out := decodeAppResult(t, w)
			if w.Code != 422 || out.OperationID != "" || out.Error == nil || out.Error.Code != protocol.CodeInvalidRequest {
				t.Fatal("invalid request passed admission", w.Code, out.Error)
			}
		}
		body := prefix + `"wait_for":{"target":{"text":"fixture"},"timeout_s":40}}`
		reject := func(w *actWaitWriter) {
			t.Helper()
			actWaitHTTP(t.Context(), s, w, body)
			out := decodeAppResult(t, w.ResponseRecorder)
			if w.Code != 503 || out.Error == nil || out.Error.Code != protocol.CodeDeliveryUnavailable ||
				out.OperationID != "" || out.Outcome != "" || out.Wait != nil || d.keys != 0 {
				t.Fatal("delivery refusal changed action facts", w.Code, out.Error)
			}
		}
		reject(&actWaitWriter{ResponseRecorder: httptest.NewRecorder(), reject: true})
		requireDelivery(t, s, 0, 0)
		release, ok := s.delivery.acquire(deliveryMaxBytes)
		if !ok {
			t.Fatal("failed to occupy delivery capacity")
		}
		reject(&actWaitWriter{ResponseRecorder: httptest.NewRecorder()})
		release()
		// All previous requests used this same O and P. Neither was consumed.
		w := &actWaitWriter{ResponseRecorder: httptest.NewRecorder()}
		actWaitHTTP(t.Context(), s, w, body)
		out := decodeAppResult(t, w.ResponseRecorder)
		if w.Code != 200 || d.keys != 1 || out.Outcome != "executed" || out.Wait == nil ||
			out.Wait.Trigger != protocol.WaitTriggerExists || out.Wait.Condition != protocol.WaitConditionMet ||
			out.Observation == nil || out.Wait.ObservationID != out.Observation.ID || out.Observation.ID == "" {
			t.Fatal("original O did not reach the target wait", w.Code, d.keys, out.Outcome, out.Wait, out.Error)
		}
		if len(w.budgets) < 3 || w.budgets[0] != 150*time.Second || w.budgets[1] != 15*time.Second || w.budgets[len(w.budgets)-1] != 0 {
			t.Fatal("unexpected write deadlines", w.budgets)
		}
		requireDelivery(t, s, 0, 0)
	})
}

func TestActWaitHTTPDisconnectAndReplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, d, prefix := newActWaitHTTP(t)
		defer s.engine.Shutdown(t.Context())
		body := prefix + `"wait_for":{},"image":true}`
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w := &actWaitWriter{ResponseRecorder: httptest.NewRecorder()}
		done := make(chan struct{})
		go func() { defer close(done); actWaitHTTP(ctx, s, w, body) }()
		synctest.Wait()
		requireDelivery(t, s, 1, deliveryReserveImage)
		if d.keys != 1 || len(w.budgets) != 1 || w.budgets[0] != 115*time.Second {
			t.Fatal("missing action or request-specific budget", d.keys, w.budgets)
		}
		status := func() *protocol.Result {
			return decodeAppResult(t, doAppRequest(t, s, http.MethodPost, "/api/status", `{"reference":"Pact"}`, true))
		}
		if running := status(); running.OperationState != "running" || running.Wait != nil {
			t.Fatal("wait summary visible during work", running.OperationState, running.Wait)
		}
		// A separate wait cannot take this work position. A read may queue
		// behind it without taking a second delivery slot.
		busy := doAppRequest(t, s, http.MethodPost, "/api/wait_for", `{"reference":"Pstart","timeout_s":1}`, true)
		if out := decodeAppResult(t, busy); busy.Code != 409 || out.Error == nil || out.Error.Code != protocol.CodeDeviceBusy ||
			out.Error.Details["blocking_operation_id"] != "Pact" {
			t.Fatal("overlap did not identify the work owner", busy.Code, out.Error)
		}
		d.first = make(chan struct{})
		close(d.first)
		queued := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			queued <- doAppRequest(t, s, http.MethodPost, "/api/app", `{"kind":"find"}`, true)
		}()
		synctest.Wait()
		if d.reads != 0 || len(queued) != 0 {
			t.Fatal("queued read bypassed ongoing act")
		}
		requireDelivery(t, s, 1, deliveryReserveImage)
		cancel()
		<-done
		if read := <-queued; read.Code != 200 || d.reads != 1 {
			t.Fatal("queued read did not resume", read.Code, d.reads)
		}
		requireDelivery(t, s, 0, 0)
		first := decodeAppResult(t, w.ResponseRecorder)
		if w.Code != 200 || first.Outcome != "executed" || first.Wait == nil || first.Wait.Trigger != protocol.WaitTriggerElapsed ||
			first.Wait.ElapsedMS != 5000 || first.Wait.Condition != "" || first.Observation == nil ||
			first.Observation.ID == "" || first.Observation.Status != "partial" || d.images != 1 {
			t.Fatal("HTTP cancellation changed the action", w.Code, first.Outcome, first.Wait, first.Error, d.images)
		}
		duplicate := &actWaitWriter{ResponseRecorder: httptest.NewRecorder()}
		actWaitHTTP(t.Context(), s, duplicate, body)
		for _, replay := range []*protocol.Result{status(), decodeAppResult(t, duplicate.ResponseRecorder)} {
			if replay.Outcome != "executed" || !reflect.DeepEqual(replay.Wait, first.Wait) || replay.Image != nil ||
				replay.Observation != nil && (replay.Observation.Tree != nil || replay.Observation.Image != nil) || d.keys != 1 || d.images != 1 {
				t.Fatal("replay lost wait or repeated work", replay.Outcome, replay.Wait, replay.Error)
			}
		}
	})
}

func TestActWaitHTTPVerificationDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, d, prefix := newActWaitHTTP(t)
		defer s.engine.Shutdown(t.Context())
		d.blockTree = true
		w := &actWaitWriter{ResponseRecorder: httptest.NewRecorder()}
		actWaitHTTP(t.Context(), s, w, prefix+`"wait_for":{"timeout_s":1}}`)
		out := decodeAppResult(t, w.ResponseRecorder)
		if w.Code != 503 || d.keys != 1 || out.Outcome != "executed" || out.Error != nil ||
			out.Observation == nil || out.Observation.Status != "failed" || out.Observation.ID != "" ||
			out.Observation.Error == nil || out.Observation.Error.Code != protocol.CodeHierarchyFailed ||
			out.Wait == nil || out.Wait.Trigger != protocol.WaitTriggerElapsed || out.Wait.ObservationID != "" || out.Wait.ElapsedMS != 36000 ||
			out.Recovery == nil || out.Recovery.Action != protocol.RecoveryActionCheck ||
			out.Recovery.Call == nil || out.Recovery.Call.Tool != "snap" ||
			out.Recovery.Call.Arguments.Reference == "" ||
			out.Recovery.Message != "Inspect the screen visually. Input requires a ready observation." {
			t.Fatal("failed verification lost wait or recovery", w.Code, out.Outcome, out.Wait, out.Recovery, out.Error)
		}
		requireDelivery(t, s, 0, 0)
	})
}

func TestActUncertainHTTP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, d, prefix := newActWaitHTTP(t)
		defer s.engine.Shutdown(t.Context())
		d.unknownKey = true
		for i := 0; i < 2; i++ {
			w := httptest.NewRecorder()
			actWaitHTTP(t.Context(), s, w, prefix+`"image":true}`)
			out := decodeAppResult(t, w)
			if w.Code != 504 || out.Outcome != "uncertain" || d.keys != 1 || len(out.Warnings) != 1 || out.Warnings[0].Code != protocol.WarningActionCompletionUnknown {
				t.Fatalf("status=%d outcome=%s err=%v", w.Code, out.Outcome, out.Error)
			}
			const wantMsg = "Check whether the action took effect before repeating it. It may still complete later."
			if out.Recovery == nil || out.Recovery.Action != protocol.RecoveryActionCheck ||
				out.Recovery.Call != nil || out.Recovery.Message != wantMsg {
				t.Fatalf("i=%d bad recovery: obs=%+v recovery=%+v", i, out.Observation, out.Recovery)
			}
			if i == 0 && (out.Observation == nil || out.Observation.ID == "" || out.Observation.Image == nil) {
				t.Fatal("missing delivery")
			}
			if i == 1 && out.Observation != nil {
				t.Fatalf("bad replay: obs=%+v recovery=%+v", out.Observation, out.Recovery)
			}
		}
	})
}
