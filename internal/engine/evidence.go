package engine

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const evidenceLimit = 16 << 20
const evidenceManifestLimit = 16 << 10
const evidenceRetention = 30 * time.Minute

// EvidenceStatus contains only bounded attribution and lifecycle metadata.
type EvidenceStatus struct {
	Version       int       `json:"version"`
	CapturedAt    time.Time `json:"captured_at,omitzero"`
	CommittedAt   time.Time `json:"committed_at,omitzero"`
	XMLBytes      *int      `json:"xml_bytes,omitempty"`
	MemberBytes   *int      `json:"member_bytes,omitempty"`
	State         string    `json:"state"`
	Generation    uint64    `json:"generation"`
	OperationID   string    `json:"capture_operation_id,omitempty"`
	ObservationID string    `json:"observation_id,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	ExpiresAt     time.Time `json:"expires_at,omitzero"`
}

type EvidenceResult struct {
	Result   *protocol.Result `json:"result,omitempty"`
	Evidence EvidenceStatus   `json:"evidence"`
}

type evidenceMember struct {
	Name   string `json:"name"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
	Data   []byte `json:"-"`
}

type evidenceManifest struct {
	EvidenceVersion   int              `json:"evidence_version"`
	ServiceInstance   string           `json:"service_instance_id"`
	Agent             string           `json:"agent"`
	Session           string           `json:"session_origin"`
	DisplayGeneration string           `json:"display_generation"`
	ObservationID     string           `json:"observation_id"`
	OperationID       string           `json:"operation_id"`
	Revision          int              `json:"revision"`
	CapturedAt        time.Time        `json:"captured_at"`
	CommittedAt       time.Time        `json:"committed_at"`
	ReleaseVersion    string           `json:"release_version"`
	ContractVersion   string           `json:"contract_version"`
	SourceCommit      string           `json:"source_commit"`
	Source            string           `json:"source"`
	Compressed        bool             `json:"compressed"`
	MaxDepth          int              `json:"max_depth"`
	Members           []evidenceMember `json:"members"`
}

// Only the slot and its one export own encoded material. Ordinary snapshots
// and operation records never retain this object or the XML sidecar.
type evidenceSlot struct {
	agent, reference string
	status           EvidenceStatus
	op               *operationState
	ctx              context.Context
	cancel           context.CancelFunc
	preparing        bool
	exporting        bool
	removed          bool
	timer            *time.Timer
	members          []evidenceMember
	manifest         evidenceManifest
}

type evidenceContextKey struct{}
type evidenceAttempt struct {
	requestCtx    context.Context
	manifest      evidenceManifest
	manifestBytes int
	bodyBytes     int
	xmlBytes      *int
	slot          *evidenceSlot
	sidecar       device.CaptureEvidence
	members       []evidenceMember
	reason        string
}

func evidenceError(code string) *protocol.APIError {
	return protocol.NewError(409, code, "维护证据请求不可用")
}

func (e *Engine) EvidenceEnabled() bool { return e.cfg.MaintenanceEvidence }

func (e *Engine) expireEvidenceLocked(now time.Time) {
	s := e.evidence
	if s != nil && !s.status.ExpiresAt.IsZero() && !now.Before(s.status.ExpiresAt) {
		e.removeEvidenceLocked(s)
	}
}

func (e *Engine) removeEvidenceLocked(s *evidenceSlot) {
	s.removed = true
	s.cancel()
	if s.timer != nil {
		s.timer.Stop()
	}
	if !s.preparing && !s.exporting {
		s.members = nil
		s.manifest.Members = nil
		s.timer = nil
		if e.evidence == s {
			e.evidence = nil
		}
	}
}

func (e *Engine) evidenceStatusLocked(agent string) EvidenceStatus {
	e.expireEvidenceLocked(time.Now())
	if s := e.evidence; s != nil && !s.removed && s.agent == agent {
		return s.status
	}
	return EvidenceStatus{Version: 1, State: "empty", Generation: e.evidenceGeneration + 1}
}

func (e *Engine) EvidenceStatus(agent string) EvidenceStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.evidenceStatusLocked(agent)
}

func (e *Engine) DiscardEvidence(agent, reference string, generation uint64) *protocol.APIError {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.expireEvidenceLocked(time.Now())
	s := e.evidence
	if s == nil || s.removed || s.agent != agent {
		return evidenceError("evidence_unavailable")
	}
	match := s.status.ObservationID != "" && s.status.ObservationID == reference && generation == 0
	if s.status.State == "preparing" {
		match = reference == s.status.OperationID && generation == s.status.Generation
	}
	if !match {
		return evidenceError("evidence_unavailable")
	}
	e.removeEvidenceLocked(s)
	return nil
}

// CaptureEvidence reserves a generation and registers P in one engine lock,
// then runs the ordinary observe core. No route has independent device access.
func (e *Engine) CaptureEvidence(ctx context.Context, agent, p, reference string, generation uint64) (*EvidenceResult, *protocol.APIError) {
	if !e.cfg.MaintenanceEvidence {
		return nil, evidenceError("evidence_unavailable")
	}
	if !validOperationID(p) || len(reference) > protocol.MaxReferenceLen || generation == 0 || generation == math.MaxUint64 {
		return nil, protocol.Invalid("维护采证参数无效")
	}
	e.mu.Lock()
	e.expireEvidenceLocked(time.Now())
	if s := e.evidence; s != nil && s.status.OperationID == p {
		if s.agent != agent || s.reference != reference || s.status.Generation != generation {
			e.mu.Unlock()
			return nil, evidenceError("evidence_request_conflict")
		}
		meta := s.status
		if s.removed {
			meta = EvidenceStatus{Version: 1, State: "unavailable"}
		}
		result := e.operationViewLocked(s.op)
		e.mu.Unlock()
		return &EvidenceResult{Result: result, Evidence: meta}, nil
	}
	if op := e.operations[p]; op != nil {
		if op.Agent != agent || op.evidenceGeneration == 0 || op.evidenceGeneration != generation || op.evidenceReference != reference {
			e.mu.Unlock()
			return nil, evidenceError("evidence_request_conflict")
		}
		result := e.operationViewLocked(op)
		e.mu.Unlock()
		return &EvidenceResult{Result: result, Evidence: EvidenceStatus{Version: 1, State: "unavailable"}}, nil
	}
	if generation != e.evidenceGeneration+1 {
		e.mu.Unlock()
		return nil, evidenceError("evidence_request_stale")
	}
	if e.evidence != nil {
		e.mu.Unlock()
		return nil, evidenceError("evidence_busy")
	}
	op, duplicate, apiErr := e.registerOperationLockedCtx(ctx, p, agent, "observe", true)
	if apiErr != nil || duplicate != nil {
		e.mu.Unlock()
		if apiErr != nil {
			return nil, apiErr
		}
		return nil, evidenceError("evidence_request_conflict")
	}
	e.evidenceGeneration++
	op.evidenceGeneration, op.evidenceReference = generation, reference
	slotCtx, cancel := context.WithCancel(context.Background())
	s := &evidenceSlot{agent: agent, reference: reference, op: op, ctx: slotCtx, cancel: cancel, preparing: true,
		status: EvidenceStatus{Version: 1, State: "preparing", Generation: generation, OperationID: p}}
	e.evidence = s
	e.mu.Unlock()
	attempt := &evidenceAttempt{slot: s, requestCtx: ctx}
	result, apiErr := e.observeRegistered(ctx, agent, op, &protocol.ObserveRequest{Reference: reference, Full: true}, attempt)
	e.mu.Lock()
	s.preparing = false
	if s.status.State == "preparing" || s.removed {
		e.removeEvidenceLocked(s)
	}
	meta := s.status
	if s.removed {
		meta = EvidenceStatus{Version: 1, State: "unavailable", Generation: generation, OperationID: p}
	}
	e.mu.Unlock()
	return &EvidenceResult{Result: result, Evidence: meta}, apiErr
}

var errEvidenceLimit = errors.New("evidence content limit")

type evidenceWriter struct {
	ctx context.Context
	bytes.Buffer
	left int
}

func (w *evidenceWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > w.left {
		return 0, errEvidenceLimit
	}
	n, err := w.Buffer.Write(p)
	w.left -= n
	return n, err
}

func encodeEvidenceJSON(ctx context.Context, value any, limit int) ([]byte, error) {
	w := &evidenceWriter{ctx: ctx, left: limit}
	err := json.MarshalWrite(w, value, json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))
	if err != nil {
		return nil, err
	}
	return w.Bytes(), nil
}

func makeEvidenceMember(name string, data []byte) evidenceMember {
	hash := sha256.Sum256(data)
	return evidenceMember{Name: name, Size: len(data), SHA256: hex.EncodeToString(hash[:]), Data: data}
}

// prepareEvidence runs outside the state lock, with a cumulative content cap.
func prepareEvidence(ctx context.Context, a *evidenceAttempt, tree *treeAttempt) {
	defer func() { a.sidecar.XML = nil }()
	if !a.sidecar.XMLOverLimit {
		n := len(a.sidecar.XML)
		a.xmlBytes = &n
	}
	if a.sidecar.XMLOverLimit || len(a.sidecar.XML) > device.EvidenceXMLLimit {
		a.reason = "xml_over_limit"
		return
	}
	if len(a.sidecar.XML) == 0 {
		a.reason = "encoding_failed"
		return
	}
	a.members = []evidenceMember{makeEvidenceMember("hierarchy.xml", a.sidecar.XML)}
	left := evidenceLimit - evidenceManifestLimit - len(a.sidecar.XML)
	for _, item := range []struct {
		name  string
		value any
	}{
		{"capture.json", tree.projection.Capture}, {"public-tree.json", tree.projection.Tree},
		{"source.json", tree.projection.Source}, {"context-source.json", tree.projection.ContextSource}, {"compact-tree.json", tree.compact},
	} {
		data, err := encodeEvidenceJSON(ctx, item.value, left)
		if err != nil {
			a.reason = "encoding_failed"
			if errors.Is(err, errEvidenceLimit) {
				a.reason = "member_over_limit"
			}
			if ctx.Err() != nil {
				a.reason = "capture_cancelled"
			}
			a.members = nil
			return
		}
		left -= len(data)
		a.members = append(a.members, makeEvidenceMember(item.name, data))
	}
}

// Preflight all variable metadata before ready publication. Three bounded ASCII
// values are filled at commit; their exact encoded length is arithmetic only.
func (e *Engine) prepareEvidenceManifest(ctx context.Context, a *evidenceAttempt, tree *treeAttempt, session *sessionState) {
	if a.reason != "" {
		return
	}
	a.manifest = evidenceManifest{EvidenceVersion: 1, ServiceInstance: e.cfg.ServiceInstanceID, Agent: a.slot.agent,
		Session: session.Origin, DisplayGeneration: session.Display.Generation, ObservationID: "O", OperationID: a.slot.op.ID,
		Revision: 0, CapturedAt: tree.capture.CapturedAt, CommittedAt: time.Unix(0, 0).UTC(), ReleaseVersion: protocol.ReleaseVersion,
		ContractVersion: protocol.ContractVersion, SourceCommit: e.cfg.SourceCommit, Source: a.sidecar.Source,
		Compressed: a.sidecar.Compressed, MaxDepth: a.sidecar.MaxDepth, Members: a.members}
	for _, m := range a.members {
		a.bodyBytes += m.Size
	}
	// O is bounded ASCII; revision <= 20 decimal bytes; RFC3339Nano UTC <=30.
	const dynamicReserve = protocol.MaxReferenceLen - 1 + 19 + 10
	encoded, err := encodeEvidenceJSON(ctx, a.manifest, evidenceManifestLimit-dynamicReserve)
	if err != nil {
		a.reason = "encoding_failed"
		a.members = nil
		a.manifest.Members = nil
		return
	}
	a.manifestBytes = len(encoded)
}

func (e *Engine) commitEvidenceLocked(a *evidenceAttempt, obs *observationState, now time.Time) {
	s := a.slot
	s.status.ObservationID = obs.ID
	s.status.ExpiresAt = now.Add(evidenceRetention)
	s.status.State = "ready"
	s.status.Reason = a.reason
	if a.reason != "" {
		s.status.State = "failed"
	}
	s.status.Version = 1
	s.status.CapturedAt = obs.CapturedAt
	s.status.CommittedAt = now.UTC()
	s.status.XMLBytes = a.xmlBytes
	s.members = a.members
	s.manifest = a.manifest
	s.manifest.ObservationID = obs.ID
	s.manifest.Revision = obs.Revision
	s.manifest.CommittedAt = now.UTC()
	if a.reason == "" {
		n := a.bodyBytes + a.manifestBytes + len(obs.ID) - 1 + len(strconv.Itoa(obs.Revision)) - 1 + len(now.UTC().Format(time.RFC3339Nano)) - 20
		s.status.MemberBytes = &n
	}
	s.timer = time.AfterFunc(evidenceRetention, func() { e.mu.Lock(); defer e.mu.Unlock(); e.removeEvidenceLocked(s) })
}

// EvidenceExport owns one immutable historical read, independent of live
// session authority. Close releases physical accounting after every send.
type EvidenceExport struct {
	Context  context.Context
	members  []evidenceMember
	manifest evidenceManifest
	close    func()
	once     sync.Once
}

func (x *EvidenceExport) Close() { x.once.Do(func() { x.close(); x.close = nil }) }

func (e *Engine) OpenEvidenceExport(ctx context.Context, agent, reference string) (*EvidenceExport, *protocol.APIError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.expireEvidenceLocked(time.Now())
	s := e.evidence
	if !e.cfg.MaintenanceEvidence || s == nil || s.removed || s.agent != agent || s.status.ObservationID != reference || s.status.State != "ready" {
		return nil, evidenceError("evidence_unavailable")
	}
	if s.exporting {
		return nil, evidenceError("evidence_export_busy")
	}
	s.exporting = true
	exportCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	stop := context.AfterFunc(s.ctx, cancel)
	x := &EvidenceExport{Context: exportCtx, members: s.members, manifest: s.manifest}
	x.close = func() {
		cancel()
		stop()
		e.mu.Lock()
		defer e.mu.Unlock()
		s.exporting = false
		x.members = nil
		x.manifest.Members = nil
		if s.removed {
			e.removeEvidenceLocked(s)
		}
	}
	return x, nil
}

// Manifest preflights the reserved bounded header before HTTP sends TAR bytes.
func (x *EvidenceExport) Manifest() ([]byte, error) {
	return encodeEvidenceJSON(x.Context, x.manifest, evidenceManifestLimit)
}

type evidenceStreamWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w evidenceStreamWriter) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		if err := w.ctx.Err(); err != nil {
			return total, err
		}
		n, err := w.w.Write(p[:min(len(p), 256<<10)])
		total += n
		p = p[n:]
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}
func (x *EvidenceExport) WriteTAR(w io.Writer, manifest []byte) error {
	if len(manifest) > evidenceManifestLimit {
		return errEvidenceLimit
	}
	tw := tar.NewWriter(evidenceStreamWriter{x.Context, w})
	write := func(name string, data []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	if err := write("manifest.json", manifest); err != nil {
		return err
	}
	for _, m := range x.members {
		if err := write(m.Name, m.Data); err != nil {
			return err
		}
	}
	return tw.Close()
}
