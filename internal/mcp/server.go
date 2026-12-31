// Package mcp is the transport-independent MCP adapter core. It registers the
// fixed tool catalog, performs strict admission with the shared protocol
// decoders, allocates the operation ID before each work call, projects results
// as readable text plus canonical structured JSON, and bounds cancellation
// cleanup. The Streamable HTTP entry point applies these rules.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	// protocolVersion is the newest MCP protocol revision this adapter speaks.
	// The SDK server advertises the full support set below and narrows the
	// legacy initialize handshake to the two older versions.
	protocolVersion               = "2026-07-28"
	legacyProtocolVersion20251125 = "2025-11-25"
	legacyProtocolVersion20250618 = "2025-06-18"
)

// supportedProtocolVersions is the fixed MCP protocol support set, newest
// first. It is passed to the SDK server and returned by server/discover.
var supportedProtocolVersions = []string{
	protocolVersion,
	legacyProtocolVersion20251125,
	legacyProtocolVersion20250618,
}

const (
	cancellationEndTimeout   = 5 * time.Second
	cancellationDrainTimeout = 2 * time.Second
)

// Options configures the MCP server. Client is required for normal operation;
// Logger is optional and nil-safe. Client must address the device service with
// an Agent credential held in private configuration.
type Options struct {
	Client            *client.Client
	Logger            *eventlog.Logger
	Version           string
	DefaultResultMode ResultMode
}

// NewServer registers exactly the public tool catalog and returns the SDK
// server. The adapter holds no session, lease or device authority: every
// work call goes through the device service client.
func NewServer(opts Options) (*sdk.Server, error) {
	if opts.Client == nil {
		return nil, errors.New("mcp: device service client is required")
	}
	if !opts.DefaultResultMode.valid() {
		return nil, errInvalidResultMode
	}
	version := opts.Version
	if version == "" {
		version = protocol.ReleaseVersion
	}
	server := sdk.NewServer(&sdk.Implementation{
		Name:    "mobile-use-vnext",
		Version: version,
	}, &sdk.ServerOptions{
		SupportedProtocolVersions: slices.Clone(supportedProtocolVersions),
		Instructions:              ServerInstructions(),
	})
	adapter := &adapter{client: opts.Client, logger: opts.Logger, defaultResultMode: opts.DefaultResultMode}
	for _, definition := range toolCatalog {
		definition := definition
		tool := &sdk.Tool{
			Name:        definition.name,
			Description: definition.description,
			InputSchema: definition.schema,
		}
		if definition.readOnlyHint() {
			tool.Annotations = &sdk.ToolAnnotations{ReadOnlyHint: true}
		}
		server.AddTool(tool, func(ctx context.Context, request *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			mode := adapter.defaultResultMode
			pv := "default"
			if request != nil && request.Extra != nil {
				var err error
				mode, err = ResultModeFromHeader(request.Extra.Header, mode)
				if err != nil {
					return projectExecution(&execution{result: &protocol.Result{Error: &protocol.Error{Code: protocol.CodeInvalidRequest, Message: "结果模式无效"}}}, definition.name, adapter.defaultResultMode), nil
				}
				pv = normalizeProtocolVersion(request.Extra.Header.Get(protocolVersionHeader))
			}
			return adapter.handleWithVersion(ctx, definition, requestArguments(request), mode, pv), nil
		})
	}
	return server, nil
}

// normalizeProtocolVersion maps Mcp-Protocol-Version to a bounded safe token
// so arbitrary header strings never enter structured logs.
func normalizeProtocolVersion(raw string) string {
	switch raw {
	case "":
		return "default"
	case protocolVersion, legacyProtocolVersion20251125, legacyProtocolVersion20250618:
		return raw
	default:
		return "other"
	}
}

// adapter is stateless beyond its service client and logger. It never keeps
// operation IDs, observations or sessions across calls.
type adapter struct {
	client            *client.Client
	logger            *eventlog.Logger
	defaultResultMode ResultMode
}

// execution is one fully projected tool call. requestRef lives only inside
// this one call; it is never stored across calls and never mutates the
// structured result's recovery.reference.
type execution struct {
	result       *protocol.Result
	image        *client.Image
	service      bool
	admission    bool
	cancelled    bool
	cancellation string
	code         string
	appKind      string
	requestRef   string
	operationID  string
	httpStatus   int
}

func (a *adapter) handle(ctx context.Context, definition toolDefinition, arguments []byte, modes ...ResultMode) *sdk.CallToolResult {
	mode := a.defaultResultMode
	if len(modes) > 0 {
		mode = modes[0]
	}
	return a.handleWithVersion(ctx, definition, arguments, mode, "default")
}

func (a *adapter) handleWithVersion(ctx context.Context, definition toolDefinition, arguments []byte, mode ResultMode, pv string) *sdk.CallToolResult {
	started := time.Now()
	reqID := eventlog.NewRequestID()
	traceCtx := eventlog.WithContext(ctx, eventlog.TraceContext{RequestID: reqID})
	exec := a.run(traceCtx, definition, arguments)
	projected := projectExecution(exec, definition.name, mode)

	level := eventlog.Info
	if projected.IsError {
		level = eventlog.Warn
	}
	fields := []eventlog.Field{
		eventlog.Str("request_id", reqID),
		eventlog.Str("tool", definition.name),
		eventlog.Str("protocol_version", pv),
		eventlog.Str("result_mode", mode.String()),
		eventlog.Bool("is_error", projected.IsError),
		eventlog.Duration("ms", time.Since(started)),
	}
	opID := exec.operationID
	if opID == "" && exec.result != nil {
		opID = exec.result.OperationID
	}
	if opID != "" {
		fields = append(fields, eventlog.Str("operation_id", opID))
	}
	if exec.appKind != "" {
		fields = append(fields, eventlog.Str("app_kind", exec.appKind))
	}
	if exec.httpStatus > 0 {
		fields = append(fields, eventlog.Int("http_status", exec.httpStatus))
	}
	if exec.result != nil && exec.result.Outcome != "" {
		fields = append(fields, eventlog.Str("outcome", exec.result.Outcome))
	}
	if exec.code != "" {
		fields = append(fields, eventlog.Str("code", exec.code))
	}
	a.logger.Event(level, "mcp.tool", fields...)
	return projected
}

// run performs admission, allocates the operation ID for work tools, then
// invokes the client under the cancellation wrapper.
func (a *adapter) run(ctx context.Context, definition toolDefinition, arguments []byte) *execution {
	prepared, apiErr := prepareCall(a.client, definition, arguments)
	if apiErr != nil {
		return &execution{
			result: &protocol.Result{
				Error:    apiErr.Public(),
				Recovery: protocol.AccessRecovery(apiErr.Code),
			},
			admission: true,
			code:      apiErr.Code,
		}
	}
	if definition.readOnly {
		return a.invoke(ctx, prepared, "")
	}
	operationID, err := client.NewOperationID()
	if err != nil {
		return &execution{
			result: &protocol.Result{
				Error: &protocol.Error{
					Code:    protocol.CodeInternal,
					Message: "操作编号生成失败",
				},
			},
			code: protocol.CodeInternal,
		}
	}
	return a.invoke(ctx, prepared, operationID)
}

// preparedCall is one admitted request. run executes the client method with
// the pre-allocated operation ID; read-only calls ignore it. kind carries the
// app branch so cancellation and IsError can distinguish the two query kinds
// from the five mutating ones: the app tool is not read-only as a whole, but a
// cancelled query must never issue end.
type preparedCall struct {
	tool     string
	readOnly bool
	kind     string
	// snap is the one-frame image read that receives a pre-allocated P but
	// never issues an end on cancellation and discards its image when
	// cancelled.
	snap bool
	// watch is the read-only burst image read. It receives a pre-allocated P
	// (so status(P) can replay the frozen summary), never issues an end on
	// cancellation and discards both the image and the watch summary when
	// cancelled.
	watch bool
	// Cancelled actions keep execution facts but drop post-action material.
	act bool
	// requestRef is the decoded request reference of this call only. It feeds
	// result v4 recovery resolution and is never retained.
	requestRef string
	run        func(ctx context.Context, operationID string) (*client.Response, error)
}

// appQuery reports one of the two app kinds that read without an outcome.
func (c *preparedCall) appQuery() bool {
	return c.kind == protocol.AppKindFind || c.kind == protocol.AppKindList
}

// appMutation reports one of the five app kinds that consume a ready O and
// dispatch a task or process change.
func (c *preparedCall) appMutation() bool {
	return c.kind != "" && !c.appQuery()
}

// endsOnCancel reports whether cancellation may issue a bounded end. Only the
// five app mutation kinds and the other work tools do; app queries, snap and
// watch do not, even though the app tool is not marked read-only.
func (c *preparedCall) endsOnCancel() bool {
	return !c.readOnly && !c.snap && !c.watch && !c.appQuery()
}

type callOutcome struct {
	response *client.Response
	err      error
}

// invoke runs the client call in its own goroutine so cancellation can be
// observed without ever using the cancelled context for cleanup.
func (a *adapter) invoke(ctx context.Context, call *preparedCall, operationID string) *execution {
	callStarted := time.Now()
	reqID := eventlog.FromContext(ctx).RequestID
	tool := call.tool
	done := make(chan callOutcome, 1)
	go func() {
		response, err := call.run(ctx, operationID)
		done <- callOutcome{response: response, err: err}
	}()

	select {
	case outcome := <-done:
		if tool == "end" && outcome.err == nil && outcome.response != nil {
			waitEndCleanup(ctx, operationID, outcome.response.Result, a.client.Status)
		}
		if ctx.Err() != nil {
			return a.cancelledWithTrace(reqID, tool, call, operationID, done, outcome, true)
		}
		if outcome.err != nil && pickResult(outcome.response, outcome.err) == nil {
			a.logUpstreamError(reqID, operationID, tool, outcome.response, outcome.err, time.Since(callStarted))
		}
		exec := projectCall(outcome.response, outcome.err, tool, operationID, call.kind)
		exec.requestRef = call.requestRef
		return exec
	case <-ctx.Done():
		select {
		case outcome := <-done:
			return a.cancelledWithTrace(reqID, tool, call, operationID, done, outcome, true)
		default:
			return a.cancelledWithTrace(reqID, tool, call, operationID, done, callOutcome{}, false)
		}
	}
}

func (a *adapter) logUpstreamError(reqID, operationID, tool string, response *client.Response, err error, elapsed time.Duration) {
	code, _ := controlledError(err)
	fields := []eventlog.Field{
		eventlog.Str("tool", tool),
		eventlog.Str("code", code),
		eventlog.Int("http_status", httpStatusOf(response, err)),
		eventlog.Duration("ms", elapsed),
	}
	if reqID != "" {
		fields = append(fields, eventlog.Str("request_id", reqID))
	}
	if operationID != "" {
		fields = append(fields, eventlog.Str("operation_id", operationID))
	}
	a.logger.Event(eventlog.Warn, "mcp.upstream.error", fields...)
}

const (
	cancellationReadOnlyMessage   = "调用已取消；只读工具未发起 end"
	cancellationQueryMessage      = "查询已取消；未发起 end"
	cancellationSnapMessage       = "截图调用已取消；未发起 end，且不交付图片"
	cancellationWatchMessage      = "连续观察调用已取消；未发起 end，且不交付图片"
	msgCheckOperationBeforeRepeat = "Check the operation before repeating it."
)

// cancelled builds the cancellation result. Only work calls outside the app
// query kinds issue a bounded end with a background context. A cancelled app
// query keeps any service facts it already has, clears outcome and recovery,
// and never claims an end was sent; the five mutation kinds retain the existing
// bounded end behaviour and its real session/cleanup facts.
func (a *adapter) cancelled(call *preparedCall, operationID string, done <-chan callOutcome, known callOutcome, haveKnown bool) *execution {
	return a.cancelledWithTrace("", call.tool, call, operationID, done, known, haveKnown)
}

func (a *adapter) cancelledWithTrace(reqID, tool string, call *preparedCall, operationID string, done <-chan callOutcome, known callOutcome, haveKnown bool) *execution {
	cancelStarted := time.Now()
	var endResult *protocol.Result
	endSent := false
	if call.endsOnCancel() {
		endSent = true
		endBase := context.Background()
		if reqID != "" {
			endBase = eventlog.WithContext(endBase, eventlog.TraceContext{RequestID: reqID})
		}
		endCtx, cancel := context.WithTimeout(endBase, cancellationEndTimeout)
		endResponse, endErr := a.client.EndWithOptions(endCtx, &protocol.EndRequest{
			Reference: operationID, AllowBorrowed: true,
		})
		cancel()
		endResult = pickResult(endResponse, endErr)
	}

	if !haveKnown {
		timer := time.NewTimer(cancellationDrainTimeout)
		select {
		case known = <-done:
			haveKnown = true
		case <-timer.C:
		}
		timer.Stop()
	}

	origService := pickResult(known.response, known.err)
	service := origService != nil
	var origServiceError *protocol.Error
	var origRecovery *protocol.Recovery
	origHadPostObsFailure := false
	stripped := false
	base := origService
	if base != nil {
		// Work on an adapter-owned copy: cancellation may clear outcome,
		// recovery or an image body, but it must never rewrite the service
		// result object.
		origServiceError = base.Error
		origRecovery = base.Recovery
		origHadPostObsFailure = base.Observation != nil &&
			(base.Observation.Status == "failed" || base.Observation.Error != nil)
		snapshot := *base
		base = &snapshot
	}
	sent := callMayHaveSent(known, haveKnown)
	query := call.appQuery()
	if base == nil {
		base = &protocol.Result{}
	}
	switch {
	case query:
		// A query never has an outcome and cancellation never fabricates one.
		base.OperationID = operationID
		base.Outcome = ""
		// The adapter's query-cancellation recovery is omission; a known service
		// recovery is not copied into a cancelled query.
		base.Recovery = nil
		if base.App == nil && !service {
			// Adapter call metadata only: strict decode succeeded and this P was
			// pre-allocated, but no service result was obtained. Never add task,
			// display or PID facts here.
			base.App = &protocol.AppView{Kind: call.kind}
		}
		if base.Error == nil {
			base.Error = &protocol.Error{
				Code:    "call_cancelled",
				Message: cancellationQueryMessage,
			}
		}
	case call.readOnly:
		if !service && base.Error == nil {
			base.Error = &protocol.Error{
				Code:    "call_cancelled",
				Message: cancellationReadOnlyMessage,
			}
		}
	case call.snap:
		// A cancelled snap never delivers material it may already have read or
		// committed: both the metadata and the transport image are cleared, and
		// the adapter-owned cancellation code is the published failure.
		if base.Image != nil || base.Observation != nil || (known.response != nil && known.response.Image != nil) {
			stripped = true
		}
		base.OperationID = operationID
		base.Image = nil
		base.Observation = nil
		base.Error = &protocol.Error{
			Code:    "call_cancelled",
			Message: cancellationSnapMessage,
		}
	case call.watch:
		// A cancelled watch never delivers a partially sampled burst: the image,
		// the frozen watch summary and any observation are all cleared, and the
		// adapter-owned cancellation code is the published failure.
		if base.Image != nil || base.Watch != nil || base.Observation != nil || (known.response != nil && known.response.Image != nil) {
			stripped = true
		}
		base.OperationID = operationID
		base.Image = nil
		base.Watch = nil
		base.Observation = nil
		base.Error = &protocol.Error{
			Code:    "call_cancelled",
			Message: cancellationWatchMessage,
		}
	default:
		base.OperationID = operationID
		if call.act {
			// Frozen post-action summaries remain recoverable through status(P).
			if base.Image != nil || base.ActWatch != nil || base.Wait != nil || base.Observation != nil || (known.response != nil && known.response.Image != nil) {
				stripped = true
			}
			base.Image = nil
			base.ActWatch = nil
			base.Wait = nil
			base.Observation = nil
		}
		if base.App == nil && !service && call.appMutation() {
			base.App = &protocol.AppView{Kind: call.kind}
		}
		if base.Error == nil {
			base.Error = &protocol.Error{
				Code:    "call_cancelled",
				Message: cancellationEndMessage(operationID),
			}
		}
	}
	if endResult != nil {
		if base.RequestClosed == nil {
			base.RequestClosed = endResult.RequestClosed
		}
		if !service && endResult.Error != nil && endResult.Error.Code == protocol.CodeOperationUnknown {
			base.Error = endResult.Error
			base.Outcome = "uncertain"
			base.Phase = endResult.Phase
		}
		if !base.IncludeSession {
			base.IncludeSession = endResult.IncludeSession
			base.Session = endResult.Session
		}
		if base.Cleanup == nil {
			base.Cleanup = endResult.Cleanup
		}
	}
	// Cancellation override rules run strictly after merging endResult and
	// before any general fallback; general fallback never overrides them.
	base.Recovery = planCancelledRecovery(cancelledRecoveryInput{
		tool:                  tool,
		call:                  call,
		operationID:           operationID,
		service:               service,
		sent:                  sent,
		stripped:              stripped,
		origService:           origService,
		origServiceError:      origServiceError,
		origRecovery:          origRecovery,
		origHadPostObsFailure: origHadPostObsFailure,
		base:                  base,
		endResult:             endResult,
	})
	clearImageBase64(base)

	cancellation := cancellationEndMessage(operationID)
	switch {
	case call.readOnly:
		cancellation = cancellationReadOnlyMessage
	case call.snap:
		cancellation = cancellationSnapMessage
	case call.watch:
		cancellation = cancellationWatchMessage
	case query:
		cancellation = cancellationQueryMessage
	}
	var image *client.Image
	if known.response != nil && !call.snap && !call.watch && !call.act {
		image = known.response.Image
	}
	code := logCode(base)
	cancelFields := []eventlog.Field{
		eventlog.Str("tool", tool),
		eventlog.Bool("end_sent", endSent),
		eventlog.Duration("ms", time.Since(cancelStarted)),
	}
	if reqID != "" {
		cancelFields = append(cancelFields, eventlog.Str("request_id", reqID))
	}
	if operationID != "" {
		cancelFields = append(cancelFields, eventlog.Str("operation_id", operationID))
	}
	if call.kind != "" {
		cancelFields = append(cancelFields, eventlog.Str("app_kind", call.kind))
	}
	if base.Outcome != "" {
		cancelFields = append(cancelFields, eventlog.Str("outcome", base.Outcome))
	}
	if code != "" {
		cancelFields = append(cancelFields, eventlog.Str("code", code))
	}
	a.logger.Event(eventlog.Warn, "mcp.tool.cancelled", cancelFields...)
	return &execution{
		result:       base,
		image:        image,
		service:      service,
		cancelled:    true,
		cancellation: cancellation,
		code:         code,
		appKind:      call.kind,
		requestRef:   call.requestRef,
		operationID:  operationID,
		httpStatus:   httpStatusOf(known.response, known.err),
	}
}

func cancellationEndMessage(operationID string) string {
	return fmt.Sprintf("调用已取消；已对本次操作发起有界 end(%s)，不证明设备动作已撤回或执行链已结束", operationID)
}

// projectCall converts one client response or error into a canonical result.
// A service structured failure keeps its facts; an adapter failure gets a
// controlled error without any raw transport text. When the service result is
// unknown and the admitted tool was app, the adapter adds app:{kind} call
// metadata only — never a task id, display or PID it did not prove.
func projectCall(response *client.Response, err error, tool, operationID, appKind string) *execution {
	result := pickResult(response, err)
	service := result != nil
	if result == nil {
		code, message := controlledError(err)
		sent := response != nil || mayHaveSent(err)
		result = &protocol.Result{
			OperationID: operationID,
			Error:       &protocol.Error{Code: code, Message: message},
			Recovery:    adapterRecovery(tool, code, operationID, sent),
		}
		if appKind != "" {
			result.App = &protocol.AppView{Kind: appKind}
		}
	} else {
		if result.OperationID == "" && operationID != "" {
			result.OperationID = operationID
		}
		if err != nil && result.Error == nil {
			// Trusted service facts exist (e.g. image carrier failure after
			// main facts were decoded): keep original recovery untouched.
			code, message := controlledError(err)
			result.Error = &protocol.Error{Code: code, Message: message}
		}
	}
	clearImageBase64(result)
	var image *client.Image
	if response != nil {
		image = response.Image
	}
	return &execution{
		result:      result,
		image:       image,
		service:     service,
		code:        logCode(result),
		appKind:     appKind,
		operationID: operationID,
		httpStatus:  httpStatusOf(response, err),
	}
}

func httpStatusOf(response *client.Response, err error) int {
	if response != nil && response.HTTPStatus > 0 {
		return response.HTTPStatus
	}
	var clientErr *client.Error
	if errors.As(err, &clientErr) && clientErr.HTTPStatus > 0 {
		return clientErr.HTTPStatus
	}
	return 0
}

func pickResult(response *client.Response, err error) *protocol.Result {
	if response != nil && response.Result != nil {
		return response.Result
	}
	var clientErr *client.Error
	if errors.As(err, &clientErr) && clientErr.Result != nil {
		return clientErr.Result
	}
	return nil
}

type cancelledRecoveryInput struct {
	tool                  string
	call                  *preparedCall
	operationID           string
	service               bool
	sent                  bool
	stripped              bool
	origService           *protocol.Result
	origServiceError      *protocol.Error
	origRecovery          *protocol.Recovery
	origHadPostObsFailure bool
	base                  *protocol.Result
	endResult             *protocol.Result
}

func planCancelledRecovery(in cancelledRecoveryInput) *protocol.Recovery {
	// Rule 1: app.find/list cancellation always omits recovery; no-P read-only
	// queries omit recovery when no trusted service result arrived.
	if in.call.appQuery() {
		return nil
	}
	if in.call.readOnly && !in.service {
		return nil
	}
	// Rule 2: confirmed user STOP evidence (never inferred from adapter auto-end).
	if isConfirmedUserStop(in.origService, in.endResult) {
		return protocol.RecoveryStop("")
	}
	// Rule 3: stripped material (image, O, wait, storyboard) or confirmed
	// session revocation drops any recovery depending on the stripped/old live scene.
	sessionRevoked := (in.base.Session != nil && in.base.Session.State == "ended") ||
		(in.endResult != nil && in.endResult.Session != nil && in.endResult.Session.State == "ended")
	if in.stripped || sessionRevoked {
		switch {
		case in.call.snap || in.call.watch:
			if in.service {
				return nil
			}
			return adapterRecovery(in.tool, "call_cancelled", in.operationID, in.sent)
		case in.call.act:
			if in.service && in.base.Outcome == "executed" && in.origServiceError == nil && !in.origHadPostObsFailure {
				return nil
			}
			if in.service && in.base.Outcome == "not_executed" {
				if dependsOnLiveScene(in.origRecovery) || sessionRevoked {
					return nil
				}
				return in.origRecovery
			}
			if in.sent && protocol.ValidOperationReference(in.operationID) {
				return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOp(in.operationID), msgCheckOperationBeforeRepeat)
			}
			return nil
		default:
			if in.service && !sessionRevoked {
				if dependsOnLiveScene(in.origRecovery) {
					if in.sent && protocol.ValidOperationReference(in.operationID) {
						return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOp(in.operationID), msgCheckOperationBeforeRepeat)
					}
					return nil
				}
				return in.origRecovery
			}
			if in.service && in.base.Outcome == "executed" && in.origServiceError == nil {
				return nil
			}
			if in.service && in.base.Outcome == "not_executed" && sessionRevoked {
				return nil
			}
			if in.sent && protocol.ValidOperationReference(in.operationID) {
				return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOp(in.operationID), msgCheckOperationBeforeRepeat)
			}
			return nil
		}
	}
	// Rule 4: trusted unaffected service result keeps its business recovery;
	// otherwise fall through to the general loss table. When no trusted service
	// result exists for the original call (e.g. auto-end returned
	// operation_unknown without proving non-dispatch), preserve call_cancelled
	// loss recovery so in-flight mutations get P(p).
	if in.service {
		return in.origRecovery
	}
	code := "call_cancelled"
	if in.base.Error != nil && in.base.Error.Code != "" && in.base.Error.Code != protocol.CodeOperationUnknown {
		code = in.base.Error.Code
	}
	return adapterRecovery(in.tool, code, in.operationID, in.sent)
}

func isConfirmedUserStop(origService, endResult *protocol.Result) bool {
	if origService != nil {
		if origService.Error != nil && origService.Error.Code == protocol.CodeStopped &&
			(origService.Session == nil || !isKnownNonStopSessionReason(origService.Session.Reason)) {
			return true
		}
		if origService.Session != nil && isUserStopSessionReason(origService.Session.Reason) {
			return true
		}
	}
	if endResult != nil {
		if endResult.Error != nil && endResult.Error.Code == protocol.CodeStopped &&
			(endResult.Session == nil || !isKnownNonStopSessionReason(endResult.Session.Reason)) {
			return true
		}
		if endResult.Session != nil && isUserStopSessionReason(endResult.Session.Reason) {
			return true
		}
	}
	return false
}

func isKnownNonStopSessionReason(reason string) bool {
	switch reason {
	case "lease_expired", "client_end", "device_disconnected", "display_lost",
		"app_restarted", "service_shutdown", "service_restarted", "start_failed":
		return true
	default:
		return false
	}
}

func isUserStopSessionReason(reason string) bool {
	switch reason {
	case "user_stop", "mode_switch", "mode_changed", "user_mode_switch":
		return true
	default:
		return false
	}
}

func dependsOnLiveScene(r *protocol.Recovery) bool {
	if r == nil || r.Call == nil {
		return false
	}
	switch r.Call.Tool {
	case "observe", "snap", "app":
		return true
	default:
		return false
	}
}

func callMayHaveSent(known callOutcome, haveKnown bool) bool {
	if !haveKnown {
		return true
	}
	if known.response != nil {
		return true
	}
	var clientErr *client.Error
	if errors.As(known.err, &clientErr) {
		return clientErr.MayHaveSent
	}
	return known.err != nil
}

func mayHaveSent(err error) bool {
	var clientErr *client.Error
	if errors.As(err, &clientErr) {
		return clientErr.MayHaveSent
	}
	return false
}

func isQueryToolNoP(tool string) bool {
	return tool == "status" || tool == "inspect" || tool == "diagnose"
}

func isLossRecoveryCode(code string) bool {
	switch code {
	case "call_cancelled", client.ErrorTransport, client.ErrorResponse, client.ErrorTooLarge:
		return true
	default:
		return false
	}
}

// adapterRecovery supplies a fallback only when the request was sent or may
// have been sent, no trusted service result exists, a valid concrete P was
// allocated for this call, and the tool is not status/inspect/diagnose.
func adapterRecovery(tool, code, operationID string, sent bool) *protocol.Recovery {
	if !sent || isQueryToolNoP(tool) || !protocol.ValidOperationReference(operationID) {
		return nil
	}
	if isLossRecoveryCode(code) {
		return protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOp(operationID), msgCheckOperationBeforeRepeat)
	}
	return nil
}

// controlledError reduces any adapter failure to a stable code and a
// controlled short sentence. It never returns a raw Go error string.
func controlledError(err error) (string, string) {
	var clientErr *client.Error
	if errors.As(err, &clientErr) {
		code := clientErr.Code
		if code == "" {
			code = client.ErrorResponse
		}
		message := clientErr.Message
		if message == "" {
			message = "服务请求失败"
		}
		return code, message
	}
	if errors.Is(err, context.Canceled) {
		return "call_cancelled", "调用已取消"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return client.ErrorTransport, "服务请求未完成"
	}
	return protocol.CodeInternal, "适配器内部失败"
}

func clearImageBase64(result *protocol.Result) {
	if result == nil || result.Observation == nil || result.Observation.Image == nil {
		return
	}
	result.Observation.Image.Base64 = ""
}

// isError applies the per-tool success rule. It distinguishes a served query
// fact from an admission, protocol, transport or service-level error, so
// status/diagnose stay non-error only when a result actually carries the
// queried facts.
func (e *execution) isError(tool string) bool {
	result := e.result
	switch tool {
	case "status", "diagnose":
		return result == nil || result.Error != nil
	case "observe", "wait_for":
		return result == nil || result.Observation == nil || result.Observation.ID == ""
	case "snap":
		// A snap success requires the complete image to be delivered: the
		// metadata alone, a failure, or a duplicate P summary is an error.
		return result == nil || result.Image == nil ||
			e.image == nil || len(e.image.Data) == 0
	case "watch":
		// A watch success requires both halves of the delivered burst: the
		// frozen summary and the complete contact-sheet image. A duplicate P
		// summary (summary without image), a failure, or an empty carrier is an
		// error.
		return result == nil || result.Watch == nil || result.Image == nil ||
			e.image == nil || len(e.image.Data) == 0
	case "act":
		// Only the complete outcome is success: a partial text act confirms the
		// write but certainly did not submit, so it stays an error even when it
		// delivers a fresh ready observation.
		return result == nil || result.Outcome != "executed"
	case "inspect":
		return result == nil || result.Inspection == nil
	case "app":
		return appResultIsError(result)
	default:
		return result == nil || result.Outcome != "executed"
	}
}

// appResultIsError applies the per-kind success rule. A find/list call is a
// success only when the first complete query delivered its collection or an
// explicitly marked no-error summary arrived; a read, admission or transport
// failure stays an error. The five mutating kinds follow the public outcome:
// executed is success, not_executed and uncertain are errors. A close that is
// only missing recents confirmation, a handoff whose foreground restore is
// unconfirmed, or a failed post-observation do not rewrite the main outcome.
func appResultIsError(result *protocol.Result) bool {
	if result == nil || result.App == nil {
		return true
	}
	switch result.App.Kind {
	case protocol.AppKindFind:
		if result.Error != nil {
			return true
		}
		return result.App.Items == nil && result.OperationState == ""
	case protocol.AppKindList:
		if result.Error != nil {
			return true
		}
		return result.App.TaskItems == nil && result.OperationState == ""
	default:
		return result.Outcome != "executed"
	}
}

func logCode(result *protocol.Result) string {
	if result == nil {
		return ""
	}
	if result.Error != nil {
		return result.Error.Code
	}
	if observation := result.Observation; observation != nil {
		if observation.Error != nil {
			return observation.Error.Code
		}
		if observation.Image != nil && observation.Image.Error != nil {
			return observation.Image.Error.Code
		}
	}
	if result.Shell != nil && result.Shell.OutputError != nil {
		return result.Shell.OutputError.Code
	}
	if result.Notification != nil && result.Notification.Error != nil {
		return result.Notification.Error.Code
	}
	if result.Cleanup != nil && result.Cleanup.Error != nil {
		return result.Cleanup.Error.Code
	}
	return ""
}

func requestArguments(request *sdk.CallToolRequest) []byte {
	if request == nil || request.Params == nil || len(request.Params.Arguments) == 0 {
		return []byte("{}")
	}
	return request.Params.Arguments
}

// prepareCall decodes one tool's raw arguments with the shared strict
// decoder. No client method is selected until admission succeeds.
func prepareCall(service *client.Client, definition toolDefinition, body []byte) (*preparedCall, *protocol.APIError) {
	call := &preparedCall{tool: definition.name, readOnly: definition.readOnly, snap: definition.snap,
		watch: definition.watch, act: definition.name == "act"}
	switch definition.name {
	case "start":
		if _, apiErr := protocol.DecodeStart(body); apiErr != nil {
			return nil, apiErr
		}
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.Start(ctx, client.WithOperationID(operationID))
		}
	case "status":
		request, apiErr := protocol.DecodeStatus(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, _ string) (*client.Response, error) {
			return service.StatusWithRequest(ctx, request)
		}
	case "observe":
		request, apiErr := protocol.DecodeObserve(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.Observe(ctx, &protocol.ObserveRequest{
				Reference: request.Reference,
				Full:      request.Full,
				Image:     request.Image,
				WaitMS:    request.WaitMS,
			}, client.WithOperationID(operationID))
		}
	case "snap":
		request, apiErr := protocol.DecodeSnap(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.Snap(ctx, request,
				client.WithOperationID(operationID))
		}
	case "watch":
		request, apiErr := protocol.DecodeWatch(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.Watch(ctx, &protocol.WatchRequest{
				Reference: request.Reference,
				FPS:       request.FPS,
				HasFPS:    request.HasFPS,
				Frames:    request.Frames,
				HasFrames: request.HasFrames,
			}, client.WithOperationID(operationID))
		}
	case "wait_for":
		request, apiErr := protocol.DecodeWaitFor(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.WaitFor(ctx, request, client.WithOperationID(operationID))
		}
	case "act":
		request, apiErr := protocol.DecodeAct(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.Act(ctx, request, client.WithOperationID(operationID))
		}
	case "inspect":
		request, apiErr := protocol.DecodeInspect(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, _ string) (*client.Response, error) {
			return service.Inspect(ctx, request)
		}
	case "keepalive":
		request, apiErr := protocol.DecodeKeepalive(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			if request.HasDurationMinutes {
				return service.KeepaliveWithDuration(ctx, request.Reference, request.DurationMinutes, client.WithOperationID(operationID))
			}
			return service.Keepalive(ctx, request.Reference, client.WithOperationID(operationID))
		}
	case "end":
		request, apiErr := protocol.DecodeEnd(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.EndWithOptions(ctx, request, client.WithOperationID(operationID))
		}
	case "app":
		request, apiErr := protocol.DecodeApp(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.kind = request.Kind
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.App(ctx, request, client.WithOperationID(operationID))
		}
	case "notify":
		request, apiErr := protocol.DecodeNotify(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.Notify(ctx, &protocol.NotifyRequest{Title: request.Title, Message: request.Message},
				client.WithOperationID(operationID))
		}
	case "shell":
		request, apiErr := protocol.DecodeShell(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, operationID string) (*client.Response, error) {
			return service.Shell(ctx, &protocol.ShellRequest{
				Reference:         request.Reference,
				Command:           request.Command,
				Root:              request.Root,
				TimeoutSeconds:    request.TimeoutSeconds,
				HasTimeoutSeconds: request.HasTimeoutSeconds,
			}, client.WithOperationID(operationID))
		}
	case "diagnose":
		request, apiErr := protocol.DecodeDiagnose(body)
		if apiErr != nil {
			return nil, apiErr
		}
		call.requestRef = request.Reference
		call.run = func(ctx context.Context, _ string) (*client.Response, error) {
			return service.Diagnose(ctx, &protocol.DiagnoseRequest{Detail: request.Detail,
				Reference: request.Reference,
				HasRef:    request.HasRef,
			})
		}
	default:
		return nil, protocol.NewError(protocol.Status(protocol.CodeInternal),
			protocol.CodeInternal, "未知工具")
	}
	return call, nil
}
