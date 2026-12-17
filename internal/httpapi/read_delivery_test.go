package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const deliveryAppID = "11111111-1111-4111-8111-111111111111"

type deliveryDevice struct {
	engine.Device
	first chan struct{}
	reads int
}

func (d *deliveryDevice) AppList(ctx context.Context) ([]device.AppEntry, error) {
	d.reads++
	if d.reads == 1 {
		select {
		case <-d.first:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return []device.AppEntry{{Name: "Example", Package: "org.example"}}, nil
}

type deliveryStore struct{}

func (deliveryStore) Load() (*engine.Ledger, error)                       { return nil, nil }
func (deliveryStore) Save(context.Context, *engine.Ledger) (int64, error) { return 1, nil }

func newDeliveryServer(t *testing.T, dev *deliveryDevice) *Server {
	t.Helper()
	s := newAppTestServer()
	s.engine = engine.New(engine.DefaultConfig(s.cfg.ServiceInstanceID, s.cfg.AgentName), nil, dev, deliveryStore{}, nil, nil)
	s.engine.SetDeviceGenerationReady(1, nil)
	_, err := s.engine.SyncApp(t.Context(), &protocol.AppSyncRequest{
		ContractVersion: protocol.ContractVersion, AppInstanceID: deliveryAppID, SelectedMode: "virtual",
		ModeGeneration: "mode", ModeReady: true, StopReady: true, NotificationsEnabled: true, BackgroundRunning: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type deliveryWriter struct {
	*httptest.ResponseRecorder
	gate     chan struct{}
	deadline time.Time
	writing  bool
}

func (w *deliveryWriter) SetWriteDeadline(v time.Time) error { w.deadline = v; return nil }
func (w *deliveryWriter) Write(data []byte) (int, error) {
	if w.gate != nil {
		w.writing = true
		<-w.gate
		return 0, io.ErrClosedPipe
	}
	return w.ResponseRecorder.Write(data)
}

func requireDelivery(t *testing.T, s *Server, active int, reserved int64) {
	t.Helper()
	if n, b := s.delivery.stats(); n != active || b != reserved {
		t.Fatalf("delivery = (%d,%d), want (%d,%d)", n, b, active, reserved)
	}
}

func TestReadDeliveryFullSlots(t *testing.T) {
	dev := &deliveryDevice{first: make(chan struct{})}
	close(dev.first)
	s := newDeliveryServer(t, dev)
	for _, cached := range []bool{false, true} {
		if cached {
			w := doAppRequest(t, s, http.MethodPost, "/api/app", `{"kind":"find"}`, true)
			if w.Code != http.StatusOK || dev.reads != 1 {
				t.Fatal("failed to populate cache")
			}
		}
		first, ok := s.delivery.acquire(deliveryReserveTree)
		if !ok {
			t.Fatal("first slot refused")
		}
		second, ok := s.delivery.acquire(deliveryReserveTree)
		if !ok {
			t.Fatal("second slot refused")
		}
		reads := dev.reads
		for _, body := range []string{
			`{"kind":"find"}`,
			`{"kind":"open","reference":"O1","target":{"app":"com.example"}}`,
		} {
			w := doAppRequest(t, s, http.MethodPost, "/api/app", body, true)
			result := decodeAppResult(t, w)
			if w.Code != http.StatusServiceUnavailable || result.Error == nil ||
				result.Error.Code != protocol.CodeDeliveryUnavailable || dev.reads != reads {
				t.Fatalf("full slots (cached=%t): status %d, error %+v, reads %d", cached, w.Code, result.Error, dev.reads)
			}
		}
		// A stale reference must still reach the engine for validation.
		for _, tc := range []struct{ path, body, code string }{
			{"/api/snap", `{"reference":"O1"}`, protocol.CodeObservationGone},
			{"/api/watch", `{"reference":"O1"}`, protocol.CodeObservationGone},
			{"/api/app", `{"kind":"list","reference":"O1"}`, protocol.CodeSessionEnded},
		} {
			w := doAppRequest(t, s, http.MethodPost, tc.path, tc.body, true)
			result := decodeAppResult(t, w)
			if w.Code != http.StatusConflict || result.Error == nil || result.Error.Code != tc.code {
				t.Fatalf("%s: status %d, error %+v", tc.path, w.Code, result.Error)
			}
		}
		requireDelivery(t, s, 2, 2*deliveryReserveTree)
		first()
		second()
		requireDelivery(t, s, 0, 0)
	}
}

// Block the first inventory read while six cold requests queue. Once the
// first two responses stall in Write, the remaining head must wait for a
// slot and still respond to cancellation or STOP.
func TestReadDeliveryQueuedFind(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop=%t", stop), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dev := &deliveryDevice{first: make(chan struct{})}
				start := sync.OnceFunc(func() { close(dev.first) })
				defer start()
				s := newDeliveryServer(t, dev)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				headCtx, cancelHead := context.WithCancel(ctx)
				defer cancelHead()
				writerCtx, cancelWriter := context.WithCancel(ctx)
				defer cancelWriter()
				var writes [7]*deliveryWriter
				for i := range writes {
					w := &deliveryWriter{ResponseRecorder: httptest.NewRecorder()}
					writes[i] = w
					if i < 2 {
						w.gate = make(chan struct{})
						defer close(w.gate)
					}
					p := fmt.Sprintf("P%d", i)
					r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/app", strings.NewReader(`{"kind":"find"}`))
					if i == 0 {
						r = r.WithContext(writerCtx)
					} else if i == 2 {
						r = r.WithContext(headCtx)
					}
					r.Header.Set("Authorization", "Bearer "+appTestToken)
					r.Header.Set(ContractHeader, protocol.ContractVersion)
					r.Header.Set(OperationHeader, p)
					go s.Handler().ServeHTTP(w, r)
					synctest.Wait()
					requireDelivery(t, s, 1, deliveryReserveApps)
					if i > 0 {
						status, err := s.engine.Status(s.cfg.AgentName, p)
						if err != nil || status.Phase != "queued" || status.OperationState != "running" {
							t.Fatalf("%s did not queue: %+v %v", p, status, err)
						}
					}
				}
				start()
				synctest.Wait()
				requireDelivery(t, s, 2, 2*deliveryReserveApps)
				for _, w := range writes[:2] {
					if !w.writing || w.deadline.Sub(time.Now()) != 15*time.Second {
						t.Fatal("missing slow write or write deadline")
					}
				}
				// Cancellation cannot return a slot while Write still holds the result.
				cancelWriter()
				synctest.Wait()
				requireDelivery(t, s, 2, 2*deliveryReserveApps)
				if dev.reads != 2 {
					t.Fatalf("reads with both slots held = %d", dev.reads)
				}
				if stop {
					_, err := s.engine.Stop(ctx, &protocol.ControlStopRequest{AppInstanceID: deliveryAppID, StopSeq: 1})
					if err != nil {
						t.Fatal(err)
					}
				} else {
					cancelHead()
				}
				synctest.Wait()
				head := decodeAppResult(t, writes[2].ResponseRecorder)
				status, err := s.engine.Status(s.cfg.AgentName, "P2")
				if dev.reads != 2 || err != nil || status.OperationState != "finished" {
					t.Fatal("waiting head did not exit before delivery release")
				}
				if stop {
					if head.Error == nil || head.Error.Code != protocol.CodeStopped {
						t.Fatalf("STOP head = %+v", head)
					}
				} else if head.Phase != "query_cancelled" || head.Error != nil || head.Outcome != "" {
					t.Fatalf("cancelled head = %+v", head)
				}
				requireDelivery(t, s, 2, 2*deliveryReserveApps)
				writes[0].gate <- struct{}{}
				synctest.Wait()
				requireDelivery(t, s, 1, deliveryReserveApps)
				for _, w := range writes[3:] {
					result := decodeAppResult(t, w.ResponseRecorder)
					if stop {
						if result.Error == nil || result.Error.Code != protocol.CodeStopped {
							t.Fatalf("STOP result = %+v", result)
						}
					} else if w.Code != 200 || result.App == nil {
						t.Fatalf("successor result = %+v", result)
					}
				}
				want := 6
				if stop {
					want = 2
				}
				if dev.reads != want {
					t.Fatalf("reads = %d, want %d", dev.reads, want)
				}
				writes[1].gate <- struct{}{}
				synctest.Wait()
				requireDelivery(t, s, 0, 0)
			})
		})
	}
}
