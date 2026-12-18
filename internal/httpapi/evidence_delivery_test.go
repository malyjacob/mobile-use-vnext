package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type evidenceDeadlineWriter struct {
	*httptest.ResponseRecorder
	deadline         time.Time
	sawDeadline      bool
	entered, release chan struct{}
}

func (w *evidenceDeadlineWriter) SetWriteDeadline(v time.Time) error {
	if w.entered != nil {
		close(w.entered)
		<-w.release
	}
	w.deadline = v
	return nil
}
func (w *evidenceDeadlineWriter) Write(data []byte) (int, error) {
	w.sawDeadline = !w.deadline.IsZero() && time.Until(w.deadline) <= 15*time.Second
	return w.ResponseRecorder.Write(data)
}

func TestEvidenceCaptureUsesDeliveryDeadline(t *testing.T) {
	cfg := engine.DefaultConfig("instance-test", "agent")
	cfg.MaintenanceEvidence = true
	eng := engine.New(cfg, nil, &deliveryDevice{}, deliveryStore{}, nil, nil)
	s := New(Config{AgentName: "agent", AgentToken: appTestToken}, eng, nil)
	req := httptest.NewRequest("POST", "/maintenance/evidence", strings.NewReader(`{"kind":"capture","reference":"Omissing","expected_generation":1}`))
	req.Header.Set("Authorization", "Bearer "+appTestToken)
	req.Header.Set(ContractHeader, protocol.ContractVersion)
	req.Header.Set(EvidenceInstanceHeader, "instance-test")
	req.Header.Set(EvidenceVersionHeader, "1")
	req.Header.Set(OperationHeader, "Pevidence")
	w := &evidenceDeadlineWriter{ResponseRecorder: httptest.NewRecorder()}
	s.Handler().ServeHTTP(w, req)
	if w.Code != 200 || !w.sawDeadline {
		t.Fatal("capture response bypassed 15-second delivery deadline")
	}
	requireDelivery(t, s, 0, 0)
}

func TestEvidenceWriteCancellationJoinsCallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		w := &evidenceDeadlineWriter{ResponseRecorder: httptest.NewRecorder(), entered: make(chan struct{}), release: make(chan struct{})}
		finish := evidenceWriteCancellation(ctx, http.NewResponseController(w))
		cancel()
		<-w.entered
		done := make(chan struct{})
		go func() { finish(); close(done) }()
		synctest.Wait()
		premature := false
		select {
		case <-done:
			premature = true
		default:
		}
		close(w.release)
		<-done
		if premature {
			t.Fatal("handler cleanup returned while callback could still touch writer")
		}
	})
}
