package engine

import (
	"context"
	"encoding/json/v2"
	"errors"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestEvidenceDiscardChargesInflightExportAndPreservesOrdinaryO(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	d := &evidenceDevice{fakeDevice: h.device, xml: []byte("<hierarchy/>")}
	h.engine.dev = d
	ctx, cancel := context.WithCancel(context.Background())
	r, err := h.engine.CaptureEvidence(ctx, "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil || r.Evidence.State != "ready" {
		t.Fatal("capture failed")
	}
	cancel() // End of HTTP capture request must not revoke retained evidence.
	o := r.Evidence.ObservationID
	x, err := h.engine.OpenEvidenceExport(context.Background(), "agent", o)
	if err != nil {
		t.Fatal(err)
	}
	if x.Context.Err() != nil {
		t.Fatal("capture request cancellation revoked historical export")
	}
	if _, err = h.engine.OpenEvidenceExport(context.Background(), "agent", o); err == nil || err.Code != "evidence_export_busy" {
		t.Fatal("concurrent export accepted")
	}
	var raw device.Capture
	if json.Unmarshal(x.members[1].Data, &raw) != nil {
		t.Fatal("raw capture not decodable")
	}
	var source map[string]int
	if json.Unmarshal(x.members[3].Data, &source) != nil {
		t.Fatal("source not decodable")
	}
	for ref, index := range source {
		if index < 0 || index >= len(raw.Nodes) || h.engine.current.Projection.Source[ref] != index {
			t.Fatal("source indexes do not bind final projection")
		}
	}
	if err = h.engine.DiscardEvidence("agent", o, 0); err != nil {
		t.Fatal(err)
	}
	select {
	case <-x.Context.Done():
	case <-time.After(time.Second):
		t.Fatal("discard did not cancel export")
	}
	if _, err = h.engine.CaptureEvidence(context.Background(), "agent", "Pnext", o, 2); err == nil || err.Code != "evidence_busy" {
		t.Fatal("discard bypassed physical accounting")
	}
	x.Close()
	if h.engine.current.ID != o || h.engine.current.Projection == nil {
		t.Fatal("discard deleted ordinary observation")
	}
	next, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pnext", o, 2)
	if err != nil || next.Evidence.State != "ready" {
		t.Fatal("released export still blocks capture")
	}
}

func TestEvidencePreparingGenerationDiscardRace(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	d := &evidenceDevice{fakeDevice: h.device, xml: []byte("<hierarchy/>")}
	h.engine.dev = d
	entered, release := make(chan struct{}), make(chan struct{})
	d.hook = func() { close(entered); <-release }
	done := make(chan *EvidenceResult, 1)
	go func() {
		r, _ := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
		done <- r
	}()
	<-entered
	if err := h.engine.DiscardEvidence("agent", "Pevidence", 1); err != nil {
		t.Fatal(err)
	}
	close(release)
	first := <-done
	if first.Evidence.State != "unavailable" {
		t.Fatal("discarded preparing slot published")
	}
	h.engine.mu.Lock()
	delete(h.engine.operations, "Pevidence")
	h.engine.mu.Unlock()
	entered, release = make(chan struct{}), make(chan struct{})
	go func() {
		r, _ := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 2)
		done <- r
	}()
	<-entered
	if err := h.engine.DiscardEvidence("agent", "Pevidence", 1); err == nil {
		t.Fatal("old generation cancelled new request")
	}
	close(release)
	second := <-done
	if second.Evidence.State != "ready" {
		t.Fatal("new generation did not complete")
	}
	if _, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pstale", second.Evidence.ObservationID, 1); err == nil || err.Code != "evidence_request_stale" {
		t.Fatal("old generation recaptured")
	}
}

func TestEvidenceExpirationAndCrossEntryReplay(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	h.engine.dev = &evidenceDevice{fakeDevice: h.device, xml: []byte("<hierarchy/>")}
	r, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	before := h.device.captureCalls
	h.engine.mu.Lock()
	delete(h.engine.operations, "Pevidence")
	h.engine.mu.Unlock()
	dup, err := h.engine.Observe(context.Background(), "agent", "Pevidence", &protocol.ObserveRequest{Reference: r.Evidence.ObservationID})
	if err != nil || dup.Observation != nil || h.device.captureCalls != before {
		t.Fatal("ordinary entrance redispatched protected P")
	}
	expires := r.Evidence.ExpiresAt
	if status := h.engine.EvidenceStatus("agent"); status.ExpiresAt != expires {
		t.Fatal("read renewed deadline")
	}
	h.engine.mu.Lock()
	h.engine.expireEvidenceLocked(expires)
	h.engine.mu.Unlock()
	if status := h.engine.EvidenceStatus("agent"); status.State != "empty" || status.Generation != 2 {
		t.Fatal("expiration did not release slot")
	}
	if _, err = h.engine.OpenEvidenceExport(context.Background(), "agent", r.Evidence.ObservationID); err == nil {
		t.Fatal("expired export accepted")
	}
}

func TestEvidenceBoundedEncoding(t *testing.T) {
	if b, err := encodeEvidenceJSON(context.Background(), "abc", 5); err != nil || string(b) != `"abc"` {
		t.Fatal("exact JSON budget rejected")
	}
	if _, err := encodeEvidenceJSON(context.Background(), "abcd", 5); !errors.Is(err, errEvidenceLimit) {
		t.Fatal("JSON overrun accepted")
	}
}
