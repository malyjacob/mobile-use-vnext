package engine

import (
	"context"
	"encoding/json/v2"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"slices"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

type evidenceDevice struct {
	*fakeDevice
	xml  []byte
	hook func()
}

func (d *evidenceDevice) CaptureWithEvidence(ctx context.Context, display device.Display) (device.Capture, device.CaptureEvidence, error) {
	c, err := d.Capture(ctx, display)
	if d.hook != nil {
		d.hook()
	}
	return c, device.CaptureEvidence{XML: d.xml, Source: "hierarchy", Compressed: false, MaxDepth: 50}, err
}

func TestEvidenceSameFrameReplayAndHistoricalRead(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	d := &evidenceDevice{fakeDevice: h.device, xml: []byte("<hierarchy/>")}
	h.engine.dev = d
	before := d.captureCalls
	r, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil || r.Result == nil || r.Result.Observation == nil || r.Evidence.State != "ready" {
		t.Fatalf("capture: %+v %v", r, err)
	}
	if d.captureCalls != before+1 {
		t.Fatal("diagnostic capture must acquire exactly once")
	}
	o := r.Result.Observation.ID
	replay, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil || replay.Result.Observation != nil || replay.Evidence.ObservationID != o || d.captureCalls != before+1 {
		t.Fatal("replay reacquired or lost binding")
	}
	if _, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", o, 1); err == nil {
		t.Fatal("changed fingerprint accepted")
	}
	h.engine.End("agent", "PstopEvidence", start.OperationID)
	export, err := h.engine.OpenEvidenceExport(context.Background(), "agent", o)
	if err != nil {
		t.Fatalf("historical export: %v", err)
	}
	defer export.Close()
	if export.manifest.Compressed || export.manifest.MaxDepth != 50 || export.manifest.ContractVersion != protocol.ContractVersion {
		t.Fatal("wrong acquisition policy")
	}
	var frame device.Capture
	if err := json.Unmarshal(export.members[1].Data, &frame); err != nil || len(frame.Nodes) == 0 || len(frame.TapProofs) != len(frame.Nodes) || frame.TapPrepared() {
		t.Fatal("invalid diagnostic frame")
	}
	expected := slices.Clone(frame.TapProofs)
	frame.TapProofs[0] = device.TapUnit
	replayed, prepErr := observation.PrepareTap(&frame, nil)
	if prepErr != nil || !slices.Equal(expected, replayed.TapProofs) {
		t.Fatal("replay trusted serialized proofs")
	}
	if string(export.members[0].Data) != string(d.xml) {
		t.Fatal("XML not bound to input frame")
	}
	if _, err := h.engine.OpenEvidenceExport(context.Background(), "other", o); err == nil {
		t.Fatal("foreign export accepted")
	}
}

func TestEvidenceStopBeforeCommitDoesNotPublish(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	d := &evidenceDevice{fakeDevice: h.device, xml: []byte("<hierarchy/>")}
	d.hook = func() { h.engine.End("agent", "PstopEvidence", start.OperationID) }
	h.engine.dev = d
	r, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Evidence.State == "ready" || r.Result.Observation != nil && r.Result.Observation.ID != "" {
		t.Fatal("STOP allowed late publication")
	}
}

func TestEvidenceXMLBudgetKeepsOrdinaryObservation(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	h.engine.dev = &evidenceDevice{fakeDevice: h.device, xml: make([]byte, (8<<20)+1)}
	r, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil || r.Result.Observation == nil || r.Result.Observation.ID == "" || r.Evidence.State != "failed" || r.Evidence.Reason != "xml_over_limit" {
		t.Fatalf("budget: %+v %v", r, err)
	}
}
