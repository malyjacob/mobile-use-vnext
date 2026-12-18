// Package httpapi is the authenticated local HTTP boundary. It performs strict
// JSON admission, maps controlled errors to HTTP status and never owns device
// or session authority.
package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Header names of the shared ordinary contract and the pre-assigned operation.
const (
	ContractHeader  = "X-Mobile-Use-Contract"
	OperationHeader = "X-Mobile-Use-Operation"

	// shellWriteMargin covers the engine's work slot (N+90s) and the bounded
	// confirmation/read phase before the response is written.
	shellWriteMargin = 110 * time.Second
)

// Config is the local listener and identity configuration.
type Config struct {
	Host              string
	Port              int
	AgentToken        string
	ControlToken      string
	AgentName         string
	ServiceInstanceID string
	ReleaseVersion    string
}

// Server wraps the engine behind the authenticated local HTTP boundary.
type Server struct {
	cfg      Config
	engine   *engine.Engine
	log      *eventlog.Logger
	delivery *deliveryLimiter
	http     *http.Server
	handler  http.Handler
}

// New creates the HTTP server. The caller obtains a listener with Listen and
// then runs Serve.
func New(cfg Config, eng *engine.Engine, log *eventlog.Logger) *Server {
	s := &Server{cfg: cfg, engine: eng, log: log, delivery: &deliveryLimiter{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.health)
	mux.HandleFunc("/api/start", s.agent(s.start))
	mux.HandleFunc("/api/status", s.agent(s.status))
	mux.HandleFunc("/api/observe", s.agent(s.observe))
	mux.HandleFunc("/api/snap", s.agent(s.snap))
	mux.HandleFunc("/api/watch", s.agent(s.watch))
	mux.HandleFunc("/api/wait_for", s.agent(s.waitFor))
	mux.HandleFunc("/api/act", s.agent(s.act))
	mux.HandleFunc("/api/end", s.agent(s.end))
	mux.HandleFunc("/api/inspect", s.agent(s.inspect))
	mux.HandleFunc("/api/keepalive", s.agent(s.keepalive))
	mux.HandleFunc("/api/diagnose", s.agent(s.diagnose))
	mux.HandleFunc("/api/notify", s.agent(s.notify))
	mux.HandleFunc("/api/app", s.agent(s.app))
	mux.HandleFunc("/api/shell", s.agent(s.shell))
	mux.HandleFunc("/v1/control/sync", s.control(s.sync))
	mux.HandleFunc("/v1/control/stop", s.control(s.stop))
	if eng != nil && eng.EvidenceEnabled() {
		mux.HandleFunc("/maintenance/evidence", s.agent(s.evidence))
		mux.HandleFunc("/maintenance/evidence/export", s.agent(s.evidenceExport))
	}
	s.handler = mux
	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
	return s
}

// Handler exposes the routes for tests.
func (s *Server) Handler() http.Handler { return s.handler }

// Listen binds the configured loopback address synchronously. A bind failure is
// returned to the process assembly, which owns the structural exit code; no
// serving goroutine sees the error first.
func (s *Server) Listen() (net.Listener, error) {
	address := net.JoinHostPort(s.cfg.Host, fmt.Sprintf("%d", s.cfg.Port))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	s.http.Addr = address
	return listener, nil
}

// Serve serves on an already bound listener until Shutdown. A normal close is
// reported as nil; every other unexpected listener failure is returned.
func (s *Server) Serve(listener net.Listener) error {
	err := s.http.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown stops accepting connections and waits for in-flight handlers.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, &protocol.Health{
		Status: "ok", ContractVersion: protocol.ContractVersion,
		ServiceInstanceID: s.cfg.ServiceInstanceID,
		ReleaseVersion:    s.cfg.ReleaseVersion,
	})
}

type agentHandler func(w http.ResponseWriter, r *http.Request, p string)

// agent wraps an ordinary tool route: POST only, bearer agent identity, exact
// contract version and an optional pre-assigned P.
func (s *Server) agent(next agentHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, protocol.NewError(http.StatusMethodNotAllowed, protocol.CodeInvalidRequest,
				"仅接受 POST"))
			return
		}
		if !s.authorized(r, s.cfg.AgentToken) {
			writeAPIError(w, protocol.NewError(http.StatusUnauthorized, protocol.CodeUnauthorized,
				"认证失败"))
			return
		}
		if r.Header.Get(ContractHeader) != protocol.ContractVersion {
			writeAPIError(w, protocol.NewError(http.StatusConflict, protocol.CodeContractMismatch,
				"普通契约版本不匹配"))
			return
		}
		p := r.Header.Get(OperationHeader)
		next(w, r, p)
	}
}

type controlHandler func(w http.ResponseWriter, r *http.Request)

// control wraps a control-App route: POST only and bearer control identity.
func (s *Server) control(next controlHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, protocol.NewError(http.StatusMethodNotAllowed, protocol.CodeInvalidRequest,
				"仅接受 POST"))
			return
		}
		if !s.authorized(r, s.cfg.ControlToken) {
			writeAPIError(w, protocol.NewError(http.StatusUnauthorized, protocol.CodeUnauthorized,
				"认证失败"))
			return
		}
		next(w, r)
	}
}

func (s *Server) authorized(r *http.Request, token string) bool {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	provided := header[len(prefix):]
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(token)) == 1
}

func (s *Server) start(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 16*1024)
	if !ok {
		return
	}
	if _, apiErr := protocol.DecodeStart(body); apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	release, ok := s.delivery.acquire(deliveryReserveTree)
	if !ok {
		writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
			"结果交付容量不足，请在当前结果交付后再试"))
		return
	}
	defer release()
	result, apiErr := s.engine.Start(r.Context(), s.cfg.AgentName, p)
	s.finish(w, result, apiErr)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 16*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeStatus(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	result, apiErr := s.engine.Status(s.cfg.AgentName, req.Reference)
	s.finish(w, result, apiErr)
}

func (s *Server) observe(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 32*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeObserve(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	if req.Image {
		release, ok := s.delivery.acquire(deliveryReserveImage)
		if !ok {
			writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
				"结果交付容量不足，请在当前结果交付后再试"))
			return
		}
		defer release()
	} else {
		release, ok := s.delivery.acquire(deliveryReserveTree)
		if !ok {
			writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
				"结果交付容量不足，请在当前结果交付后再试"))
			return
		}
		defer release()
	}
	result, apiErr := s.engine.Observe(r.Context(), s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

// snap admits the single-image read. It always reserves the image delivery
// budget before the engine takes the device work position.
func (s *Server) snap(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 8*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeSnap(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	ctx, release := s.delivery.readContext(r.Context(), deliveryReserveImage)
	defer release()
	result, apiErr := s.engine.Snap(ctx, s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

// watch admits the read-only contact-sheet sampling. Its request stays inside
// the same 8 KiB bound as snap, while its delivery budget reserves the single
// bounded JPEG carrier plus the operation summary; the reservation happens
// before the engine takes the device work position.
func (s *Server) watch(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 8*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeWatch(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	ctx, release := s.delivery.readContext(r.Context(), deliveryReserveWatch)
	defer release()
	result, apiErr := s.engine.Watch(ctx, s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

// waitFor admits the condition wait. The delivery budget is reserved before the
// engine takes the single device work position, exactly like observe: a long
// wait holds one slot for the whole call, and the slot is released after the
// response is written.
func (s *Server) waitFor(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 16*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeWaitFor(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	reserve := int64(deliveryReserveTree)
	if req.Image {
		reserve = deliveryReserveImage
	}
	release, ok := s.delivery.acquire(reserve)
	if !ok {
		writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
			"结果交付容量不足，请在当前结果交付后再试"))
		return
	}
	defer release()
	result, apiErr := s.engine.WaitFor(r.Context(), s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

func (s *Server) act(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 64*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeAct(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	reserve := int64(deliveryReserveTree)
	if req.Watch != nil {
		// The combined act delivery carries one bounded storyboard plus the final
		// tree; its reservation happens before the engine takes the work position.
		reserve = deliveryReserveActWatch
	} else if req.Image {
		reserve = deliveryReserveImage
	}
	release, ok := s.delivery.acquire(reserve)
	if !ok {
		writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
			"结果交付容量不足，请在当前结果交付后再试"))
		return
	}
	defer release()
	result, apiErr := s.engine.Act(r.Context(), s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

func (s *Server) end(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 16*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeEnd(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	result, apiErr := s.engine.EndWithOptions(s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

func (s *Server) inspect(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 8*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeInspect(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	release, ok := s.delivery.acquire(deliveryReserveTree)
	if !ok {
		writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
			"结果交付容量不足，请在当前结果交付后再试"))
		return
	}
	defer release()
	result, apiErr := s.engine.Inspect(s.cfg.AgentName, req)
	s.finish(w, result, apiErr)
}

func (s *Server) keepalive(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 8*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeKeepalive(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	result, apiErr := s.engine.Keepalive(s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

func (s *Server) diagnose(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 8*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeDiagnose(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	release, ok := s.delivery.acquire(deliveryReserveDiag)
	if !ok {
		writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
			"结果交付容量不足，请在当前结果交付后再试"))
		return
	}
	defer release()
	result, apiErr := s.engine.Diagnose(s.cfg.AgentName, req)
	s.finish(w, result, apiErr)
}

func (s *Server) notify(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 16*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeNotify(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	result, apiErr := s.engine.Notify(s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

func (s *Server) app(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 8*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeApp(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	ctx := r.Context()
	reserve := appDeliveryReserve(req)
	if req.IsQuery() {
		var release func()
		ctx, release = s.delivery.readContext(ctx, reserve)
		defer release()
	} else {
		release, ok := s.delivery.acquire(reserve)
		if !ok {
			writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
				"结果交付容量不足，请在当前结果交付后再试"))
			return
		}
		defer release()
	}
	result, apiErr := s.engine.App(ctx, s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

// appDeliveryReserve returns the delivery budget of one admitted app kind.
// Queries publish only bounded collections; every mutating kind also publishes
// the full post-action observation.
func appDeliveryReserve(req *protocol.AppRequest) int64 {
	if req.IsQuery() {
		return deliveryReserveApps
	}
	return deliveryReserveTree
}

func (s *Server) shell(w http.ResponseWriter, r *http.Request, p string) {
	body, ok := readBody(w, r, 32*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeShell(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	// The global 90s write timeout is a server-wide ceiling. A managed shell
	// owns its own end-to-end budget, so lift this request's deadline before
	// waiting on the engine and restore it on exit.
	if seconds, timeoutErr := req.EffectiveTimeoutSeconds(); timeoutErr == nil {
		controller := http.NewResponseController(w)
		if err := controller.SetWriteDeadline(time.Now().Add(
			time.Duration(seconds)*time.Second + shellWriteMargin)); err == nil {
			defer controller.SetWriteDeadline(time.Time{})
		}
	}
	release, ok := s.delivery.acquire(deliveryReserveShell)
	if !ok {
		writeAPIError(w, protocol.NewError(503, protocol.CodeDeliveryUnavailable,
			"结果交付容量不足，请在当前结果交付后再试"))
		return
	}
	defer release()
	result, apiErr := s.engine.Shell(r.Context(), s.cfg.AgentName, p, req)
	s.finish(w, result, apiErr)
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, 32*1024)
	if !ok {
		return
	}
	req, apiErr := protocol.DecodeAppSync(body)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	response, apiErr := s.engine.SyncApp(r.Context(), req)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, 8*1024)
	if !ok {
		return
	}
	var req protocol.ControlStopRequest
	if err := protocol.Decode(body, &req); err != nil {
		writeAPIError(w, protocol.Invalid("停止请求不符合最小载体契约"))
		return
	}
	response, apiErr := s.engine.Stop(r.Context(), &req)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

// finish writes the engine result and derives the layered HTTP status without
// rewriting any known stage fact.
func (s *Server) finish(w http.ResponseWriter, result *protocol.Result, apiErr *protocol.APIError) {
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	if result == nil {
		writeAPIError(w, protocol.Internal())
		return
	}
	status := http.StatusOK
	if result.Error != nil {
		code := result.Error.Code
		// A phase-specific status is a transport hint only; the wire error keeps
		// its code/message/details.
		status = result.HTTPStatus
		if status == 0 {
			status = protocol.Status(code)
			if status == http.StatusInternalServerError {
				status = http.StatusConflict
			}
		}
	} else if result.Observation != nil &&
		(result.Observation.Status == "failed" ||
			(result.Observation.Status == "partial" && result.Observation.ID == "")) {
		// A valid core observation (with an O) stays 200 even when only the
		// requested image is missing. Read-only image material without a new O
		// is not a usable observation, so the acquisition failed.
		status = http.StatusServiceUnavailable
	}
	writeJSONDelivery(w, status, result)
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		writeAPIError(w, protocol.Invalid("请求体读取失败"))
		return nil, false
	}
	if int64(len(body)) > limit {
		writeAPIError(w, protocol.Invalid("请求体超过大小上限"))
		return nil, false
	}
	return body, true
}

func writeAPIError(w http.ResponseWriter, apiErr *protocol.APIError) {
	status := apiErr.HTTPStatus
	if status == 0 {
		status = protocol.Status(apiErr.Code)
	}
	// Access-layer errors have no operation and no observation; only the
	// contract-mismatch code carries a next step.
	result := &protocol.Result{
		Error:    apiErr.Public(),
		Recovery: protocol.AccessRecovery(apiErr.Code),
	}
	if apiErr.Outcome != "" {
		result.Outcome = apiErr.Outcome
	}
	// A failed shell handler may still carry its long request deadline. Bound
	// this error write and clear the deadline so a reused connection never
	// inherits it.
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Now().Add(deliveryDeadline))
	writeJSON(w, status, result)
	_ = controller.SetWriteDeadline(time.Time{})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := protocol.JSON(value)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":"internal_error","message":"服务内部错误"}}`)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
