package httpapi

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const EvidenceVersionHeader = "X-Mobile-Use-Evidence-Version"
const EvidenceInstanceHeader = "X-Mobile-Use-Service-Instance"

type evidenceRequest struct {
	Kind       string
	Reference  string
	Generation uint64
}

func decodeEvidence(body []byte, export bool) (evidenceRequest, *protocol.APIError) {
	var fields map[string]jsontext.Value
	r := evidenceRequest{}
	invalid := protocol.Invalid("维护请求字段无效")
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return r, invalid
	}
	for name, raw := range fields {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return r, invalid
		}
		var err error
		switch name {
		case "kind":
			err = json.Unmarshal(raw, &r.Kind)
		case "reference":
			err = json.Unmarshal(raw, &r.Reference)
		case "expected_generation":
			err = json.Unmarshal(raw, &r.Generation)
		default:
			return r, invalid
		}
		if err != nil {
			return r, invalid
		}
	}
	validRef := len(r.Reference) >= 2 && len(r.Reference) <= protocol.MaxReferenceLen && (r.Reference[0] == 'O' || r.Reference[0] == 'P')
	if export {
		if len(fields) != 1 || !validRef || r.Reference[0] != 'O' {
			return r, invalid
		}
		return r, nil
	}
	switch r.Kind {
	case "status":
		if len(fields) != 1 {
			return r, invalid
		}
	case "capture":
		if len(fields) != 3 || !validRef || r.Generation == 0 {
			return r, invalid
		}
	case "discard":
		if !validRef {
			return r, invalid
		}
		if r.Reference[0] == 'O' {
			if len(fields) != 2 {
				return r, invalid
			}
		} else if len(fields) != 3 || r.Generation == 0 {
			return r, invalid
		}
	default:
		return r, invalid
	}
	return r, nil
}

func (s *Server) evidenceVersion(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get(EvidenceVersionHeader) != "1" {
		writeAPIErrorCtx(w, r, protocol.NewError(409, "evidence_version_mismatch", "维护版本不匹配"))
		return false
	}
	if r.Header.Get(EvidenceInstanceHeader) != s.engine.InstanceID() {
		writeAPIErrorCtx(w, r, protocol.NewError(409, "evidence_instance_mismatch", "维护服务实例不匹配"))
		return false
	}
	return true
}

func (s *Server) evidence(w http.ResponseWriter, r *http.Request, p string) {
	if !s.evidenceVersion(w, r) {
		return
	}
	body, ok := readBodyCtx(w, r, 8<<10)
	if !ok {
		return
	}
	req, apiErr := decodeEvidence(body, false)
	if apiErr != nil {
		writeAPIErrorCtx(w, r, apiErr)
		return
	}
	switch req.Kind {
	case "status":
		writeJSON(w, 200, s.engine.EvidenceStatus(s.cfg.AgentName))
	case "discard":
		if apiErr := s.engine.DiscardEvidence(s.cfg.AgentName, req.Reference, req.Generation); apiErr != nil {
			writeAPIErrorCtx(w, r, apiErr)
			return
		}
		writeJSON(w, 200, map[string]string{"state": "discarded"})
	case "capture":
		release, ok := s.delivery.acquire(deliveryReserveTree)
		if !ok {
			s.rejectDelivery(w, r, "evidence", "结果交付容量不足")
			return
		}
		defer release()
		result, apiErr := s.engine.CaptureEvidence(r.Context(), s.cfg.AgentName, p, req.Reference, req.Generation)
		if apiErr != nil {
			writeAPIErrorCtx(w, r, apiErr)
			return
		}
		writeJSONDelivery(w, 200, result)
	}
}

func (s *Server) evidenceExport(w http.ResponseWriter, r *http.Request, p string) {
	if !s.evidenceVersion(w, r) {
		return
	}
	body, ok := readBodyCtx(w, r, 8<<10)
	if !ok {
		return
	}
	req, apiErr := decodeEvidence(body, true)
	if apiErr != nil {
		writeAPIErrorCtx(w, r, apiErr)
		return
	}
	x, apiErr := s.engine.OpenEvidenceExport(r.Context(), s.cfg.AgentName, req.Reference)
	if apiErr != nil {
		writeAPIErrorCtx(w, r, apiErr)
		return
	}
	defer x.Close()
	manifest, err := x.Manifest()
	if err != nil {
		writeAPIErrorCtx(w, r, protocol.NewError(409, "evidence_unavailable", "维护证据不可用"))
		return
	}
	controller := http.NewResponseController(w)
	deadline, _ := x.Context.Deadline()
	if err := controller.SetWriteDeadline(deadline); err != nil {
		writeAPIErrorCtx(w, r, protocol.NewError(503, "evidence_unavailable", "维护传输不可用"))
		return
	}
	finishCancellation := evidenceWriteCancellation(x.Context, controller)
	defer finishCancellation()
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", `attachment; filename="observation-evidence.tar"`)
	w.WriteHeader(200)
	if err := x.WriteTAR(w, manifest); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func evidenceWriteCancellation(ctx context.Context, controller *http.ResponseController) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); _ = controller.SetWriteDeadline(time.Now()) })
	return func() {
		if !stop() {
			<-done
		}
	}
}
