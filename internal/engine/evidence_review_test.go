package engine

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Delays only cancellation callbacks, as the runtime scheduler can do. Err and
// Done already report cancellation before the callback is allowed to run.
type delayedEvidenceContext struct {
	context.Context
	done      chan struct{}
	cancelled atomic.Bool
}

func TestEvidenceCompleteFrameChainAndManifestSize(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(markerCapture("old-frame"))
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	h.device.scriptCaptures(markerCapture("evidence-frame"))
	d := &evidenceDevice{fakeDevice: h.device, xml: []byte(`<hierarchy><node text="evidence-frame"/></hierarchy>`)}
	h.engine.dev = d
	r, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil || r.Evidence.State != "ready" {
		t.Fatal("capture failed")
	}
	x, err := h.engine.OpenEvidenceExport(context.Background(), "agent", r.Evidence.ObservationID)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	m, manifestErr := x.Manifest()
	if manifestErr != nil {
		t.Fatal(manifestErr)
	}
	var manifest evidenceManifest
	if json.Unmarshal(m, &manifest) != nil {
		t.Fatal("manifest invalid")
	}
	if manifest.ObservationID != h.engine.current.ID || manifest.Revision != h.engine.current.Revision {
		t.Fatal("manifest not final O")
	}
	var buf bytes.Buffer
	if err := x.WriteTAR(&buf, m); err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(&buf)
	members := map[string][]byte{}
	total := 0
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		members[header.Name] = data
		total += len(data)
	}
	if len(members) != 7 || r.Evidence.MemberBytes == nil || *r.Evidence.MemberBytes != total {
		t.Fatal("member size metadata is not exact")
	}
	for _, member := range manifest.Members {
		sum := sha256.Sum256(members[member.Name])
		if hex.EncodeToString(sum[:]) != member.SHA256 {
			t.Fatal("member digest mismatch")
		}
	}
	var capture device.Capture
	var source map[string]int
	if json.Unmarshal(members["capture.json"], &capture) != nil || json.Unmarshal(members["source.json"], &source) != nil {
		t.Fatal("raw/source invalid")
	}
	var tree protocol.Tree
	if json.Unmarshal(members["public-tree.json"], &tree) != nil {
		t.Fatal("public tree invalid")
	}
	var compact protocol.ReadTree
	if json.Unmarshal(members["compact-tree.json"], &compact) != nil {
		t.Fatal("compact invalid")
	}
	for _, name := range []string{"hierarchy.xml", "capture.json", "public-tree.json", "compact-tree.json"} {
		if !bytes.Contains(members[name], []byte("evidence-frame")) || bytes.Contains(members[name], []byte("old-frame")) {
			t.Fatalf("wrong frame in %s", name)
		}
	}
	for ref, index := range source {
		if index < 0 || index >= len(capture.Nodes) || h.engine.current.Projection.Source[ref] != index {
			t.Fatal("Source not from final projection")
		}
	}
}

func (c *delayedEvidenceContext) Done() <-chan struct{} { return c.done }
func (c *delayedEvidenceContext) Err() error {
	if c.cancelled.Load() {
		return context.Canceled
	}
	return nil
}
func (c *delayedEvidenceContext) AfterFunc(func()) func() bool { return func() bool { return true } }
func (c *delayedEvidenceContext) cancel()                      { c.cancelled.Store(true); close(c.done) }

func TestEvidenceRequestCancellationBeforeCallback(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	ctx := &delayedEvidenceContext{Context: context.Background(), done: make(chan struct{})}
	h.engine.dev = &evidenceDevice{fakeDevice: h.device, xml: []byte("<hierarchy/>"), hook: ctx.cancel}
	r, err := h.engine.CaptureEvidence(ctx, "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Evidence.State == "ready" || h.engine.current.ID != start.Observation.ID {
		t.Fatal("cancelled original request published before callback ran")
	}
}

func TestEvidenceManifestPreflightBeforeReady(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	h.engine.cfg.SourceCommit = strings.Repeat("x", evidenceManifestLimit)
	h.engine.dev = &evidenceDevice{fakeDevice: h.device, xml: []byte("<hierarchy/>")}
	r, err := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
	if err != nil || r.Result.Observation == nil || r.Result.Observation.ID == "" {
		t.Fatal("ordinary observation failed")
	}
	if r.Evidence.State != "failed" {
		t.Fatal("unexportable manifest committed as ready")
	}
}

func TestEvidenceClosedHandleReleasesSlotReferences(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.engine.cfg.MaintenanceEvidence = true
	h.engine.dev = &evidenceDevice{fakeDevice: h.device, xml: []byte("<hierarchy/>")}
	r, _ := h.engine.CaptureEvidence(context.Background(), "agent", "Pevidence", start.Observation.ID, 1)
	x, err := h.engine.OpenEvidenceExport(context.Background(), "agent", r.Evidence.ObservationID)
	if err != nil {
		t.Fatal(err)
	}
	old := h.engine.evidence
	x.Close()
	h.engine.DiscardEvidence("agent", r.Evidence.ObservationID, 0)
	if x.close != nil || old.members != nil || old.manifest.Members != nil {
		t.Fatal("closed handle or retired slot retains uncharged bytes")
	}
}

func TestEvidenceUnknownTimesAreOmitted(t *testing.T) {
	encoded, err := json.Marshal(EvidenceStatus{Version: 1, State: "empty", Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if json.Unmarshal(encoded, &fields) != nil {
		t.Fatal("metadata invalid")
	}
	for _, key := range []string{"captured_at", "committed_at", "expires_at"} {
		if _, ok := fields[key]; ok {
			t.Fatalf("unknown %s emitted", key)
		}
	}
}
