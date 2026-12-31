// Package client is the typed HTTP client for the mobile-use-vnext device
// service. It sends only canonical protocol request bodies, applies the
// ordinary-contract headers, performs at most one HTTP request per logical
// call and projects service results, observation images and controlled errors
// for the MCP adapter and verification code.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	defaultTimeout = 90 * time.Second
	// Shell and act.wait_for both need room beyond their N+110s write
	// deadline for the request, final delivery and transport.
	requestTimeoutMargin = 150 * time.Second
	maxResponseBytes     = 8 << 20
	maxHealthBytes       = 64 << 10

	authorizationHeader = "Authorization"
	contractHeader      = "X-Mobile-Use-Contract"
	operationHeader     = "X-Mobile-Use-Operation"
	requestHeader       = "X-Mobile-Use-Request"
)

// Config is the immutable client configuration.
type Config struct {
	BaseURL    string        // e.g. http://127.0.0.1:18881
	AgentToken string        // bearer credential for /api/*
	HTTPClient *http.Client  // optional; default a fresh client with no redirects
	Timeout    time.Duration // optional override; 90s except shell and act.wait_for
}

// Image is one decoded observation image. Base64 is the HTTP transport carrier
// only; the client decodes it once and clears it from the structured result.
type Image struct {
	MediaType  string
	Data       []byte // decoded bytes
	Width      int
	Height     int
	CapturedAt string
	ReadOnly   bool
	Screen     *protocol.Screen
	Crop       *protocol.Bounds
}

// Response is one service response. OperationID is the P allocated or supplied
// for this call and is empty for status, inspect and diagnose.
type Response struct {
	HTTPStatus  int
	OperationID string // P allocated/used for this call; "" for status/inspect/diagnose
	Result      *protocol.Result
	Image       *Image // decoded from observation.image.base64; Base64 is cleared on Result
}

// Instance is the read-only discovery projection built from GET /health and
// POST /api/status {}.
type Instance struct {
	ContractVersion   string
	ServiceInstanceID string
	ReleaseVersion    string
	CanStart          bool
	BlockingCode      string
	StartOperationID  string
	Session           *protocol.Session
	Cleanup           *protocol.Cleanup
}

// callOptions collects per-call overrides.
type callOptions struct {
	operationID     string
	explicit        bool
	requestID       string
	explicitRequest bool
}

// CallOption overrides per-call headers such as operation or request ID.
type CallOption func(*callOptions)

// WithOperationID uses id instead of a generated operation ID. The ID is
// validated before any request is sent.
func WithOperationID(id string) CallOption {
	return func(options *callOptions) {
		options.operationID = id
		options.explicit = true
	}
}

// WithRequestID overrides X-Mobile-Use-Request for this call. Only IDs accepted
// by eventlog.IsValidRequestID are emitted; invalid IDs are silently omitted.
func WithRequestID(id string) CallOption {
	return func(options *callOptions) {
		options.requestID = id
		options.explicitRequest = true
	}
}

// NewRequestID allocates one correlation request ID suitable for
// X-Mobile-Use-Request.
func NewRequestID() string {
	return eventlog.NewRequestID()
}

// Client is safe for concurrent use. It owns no business state and keeps no
// second copy of the service authority.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	timeout    time.Duration
	// explicitTimeout records whether Config.Timeout was supplied. Only an
	// implicit default may be replaced by a request-specific budget.
	explicitTimeout bool
}

// New validates the configuration and builds a client. Redirects are never
// followed, including on a caller-supplied HTTP client.
func New(cfg Config) (*Client, error) {
	baseURL, err := validateBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if cfg.AgentToken == "" {
		return nil, errors.New("client: agent token is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	httpClient := &http.Client{}
	if cfg.HTTPClient != nil {
		// Copy so the caller's client is not mutated.
		clone := *cfg.HTTPClient
		httpClient = &clone
	}
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &Client{
		baseURL:         baseURL,
		token:           cfg.AgentToken,
		httpClient:      httpClient,
		timeout:         timeout,
		explicitTimeout: cfg.Timeout > 0,
	}, nil
}

// validateBaseURL accepts an absolute http(s) URL with a host and no user
// information, query or fragment. Trailing path slashes are trimmed so tool
// paths can be appended once.
func validateBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("client: base URL is not a valid URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("client: base URL must use http or https")
	}
	if parsed.Opaque != "" || parsed.Host == "" || parsed.Hostname() == "" {
		return "", errors.New("client: base URL must include a host")
	}
	if parsed.User != nil {
		return "", errors.New("client: base URL must not contain user information")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery {
		return "", errors.New("client: base URL must not contain a query")
	}
	if parsed.Fragment != "" || parsed.RawFragment != "" || strings.Contains(raw, "#") {
		return "", errors.New("client: base URL must not contain a fragment")
	}
	parsed.Scheme = scheme
	if parsed.Path == "/" {
		parsed.Path = ""
	} else {
		parsed.Path = strings.TrimRight(parsed.Path, "/")
	}
	if parsed.RawPath != "" {
		parsed.RawPath = strings.TrimRight(parsed.RawPath, "/")
	}
	return parsed.String(), nil
}

// Start calls POST /api/start with the canonical empty object.
func (c *Client) Start(ctx context.Context, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	body, err := (&protocol.StartRequest{}).Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	return c.post(ctx, "start", body, operation, options)
}

// Status calls POST /api/status immediately. An empty reference encodes {};
// status never uses or allocates an operation ID.
func (c *Client) Status(ctx context.Context, reference string) (*Response, error) {
	return c.StatusWithRequest(ctx, &protocol.StatusRequest{
		Reference: reference,
		HasRef:    reference != "",
	})
}

// StatusWithRequest calls POST /api/status with the full request, including
// optional wait_ms. It performs a single HTTP request with no client-side
// polling loop and never uses or allocates an operation ID.
func (c *Client) StatusWithRequest(ctx context.Context, request *protocol.StatusRequest) (*Response, error) {
	if request == nil {
		return nil, invalidRequest("", messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest("", messageInvalidRequest)
	}
	return c.post(ctx, "status", body, "", callOptions{})
}

// Observe calls POST /api/observe.
func (c *Client) Observe(ctx context.Context, request *protocol.ObserveRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	return c.post(ctx, "observe", body, operation, options)
}

// Act calls POST /api/act.
func (c *Client) Act(ctx context.Context, request *protocol.ActRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	timeout := c.timeout
	if request.WaitFor != nil && !c.explicitTimeout {
		timeout = time.Duration(request.WaitFor.EffectiveTimeoutSeconds())*time.Second + requestTimeoutMargin
	}
	return c.postTimeout(ctx, "act", body, operation, timeout, options)
}

// Snap calls POST /api/snap. The top-level transport image is decoded into
// Response.Image; the structured Result keeps the metadata without base64.
func (c *Client) Snap(ctx context.Context, request *protocol.SnapRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	response, err := c.post(ctx, "snap", body, operation, options)
	if err == nil && response.Image != nil && !validSnapImage(request, response.Image) {
		return nil, invalidResponseError(response)
	}
	return response, err
}

// validSnapImage binds a single delivered JPEG to this request. Reject bogus
// headers before allocating any raster for the full stream check.
func validSnapImage(request *protocol.SnapRequest, img *Image) bool {
	screen := img.Screen
	if screen == nil || screen.Width <= 0 || screen.Height <= 0 || screen.Width > imaging.MaxSourcePixels/screen.Height || len(img.Data) > 512<<10 {
		return false
	}
	width, height := screen.Width, screen.Height
	if (request.Node != nil || request.Region != nil) != (img.Crop != nil) {
		return false
	}
	if b := img.Crop; b != nil {
		if !b.InScreen(width, height) || request.Region != nil && *b != request.Region.BoundsFor(width, height) {
			return false
		}
		width, height = b.Width(), b.Height()
	}
	w, h := imaging.SnapSize(width, height)
	if img.Width != w || img.Height != h {
		return false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(img.Data))
	if err != nil || cfg.Width != w || cfg.Height != h {
		return false
	}
	_, err = jpeg.Decode(bytes.NewReader(img.Data))
	return err == nil
}

// Watch calls POST /api/watch. It is read-only: it captures a short burst of
// frames and returns one shared contact-sheet image plus the watch summary. The
// top-level transport image is decoded into Response.Image; the structured
// Result keeps the metadata without base64 and the watch facts under
// Result.Watch. A watch success is the only response that carries both halves.
func (c *Client) Watch(ctx context.Context, request *protocol.WatchRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	return c.post(ctx, "watch", body, operation, options)
}

// WaitFor calls POST /api/wait_for.
func (c *Client) WaitFor(ctx context.Context, request *protocol.WaitForRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	return c.post(ctx, "wait_for", body, operation, options)
}

// End calls POST /api/end with the default borrowed-task protection. A virtual
// session with unreturned borrowed windows is refused with end_refused_borrowed.
func (c *Client) End(ctx context.Context, reference string, opts ...CallOption) (*Response, error) {
	return c.EndWithOptions(ctx, &protocol.EndRequest{Reference: reference}, opts...)
}

// EndWithOptions calls POST /api/end with explicit options. AllowBorrowed=true
// ends the session and starts cleanup even when borrowed windows remain.
func (c *Client) EndWithOptions(ctx context.Context, request *protocol.EndRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	return c.post(ctx, "end", body, operation, options)
}

// Inspect calls POST /api/inspect. It is read-only and never uses a P.
func (c *Client) Inspect(ctx context.Context, request *protocol.InspectRequest) (*Response, error) {
	if request == nil {
		return nil, invalidRequest("", messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest("", messageInvalidRequest)
	}
	return c.post(ctx, "inspect", body, "", callOptions{})
}

// Keepalive resets the session lease to thirty minutes from server application
// time. The omitted duration may shorten an existing lease, including start's
// thirty-minute lease. Success reports the new session.expires_at.
func (c *Client) Keepalive(ctx context.Context, reference string, opts ...CallOption) (*Response, error) {
	return c.keepalive(ctx, &protocol.KeepaliveRequest{Reference: reference}, opts)
}

// KeepaliveWithDuration resets the lease to durationMinutes (5–120) from server
// application time, possibly shortening it. Ordinary activity may extend it
// again. Reusing a recognizable P reads its original operation without updating
// the lease; a changed duration requires a new operation.
func (c *Client) KeepaliveWithDuration(ctx context.Context, reference string, durationMinutes int, opts ...CallOption) (*Response, error) {
	return c.keepalive(ctx, &protocol.KeepaliveRequest{
		Reference: reference, DurationMinutes: durationMinutes, HasDurationMinutes: true,
	}, opts)
}

func (c *Client) keepalive(ctx context.Context, request *protocol.KeepaliveRequest, opts []CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	return c.post(ctx, "keepalive", body, operation, options)
}

// App calls POST /api/app with one strict kind branch. The kind decides the
// admitted members; Encode rejects a branch that is not fully specified before
// any request is sent. The pre-assigned P is retained for every kind.
func (c *Client) App(ctx context.Context, request *protocol.AppRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	return c.post(ctx, "app", body, operation, options)
}

// Notify calls POST /api/notify.
func (c *Client) Notify(ctx context.Context, request *protocol.NotifyRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	return c.post(ctx, "notify", body, operation, options)
}

// Shell calls POST /api/shell.
func (c *Client) Shell(ctx context.Context, request *protocol.ShellRequest, opts ...CallOption) (*Response, error) {
	operation, options, operationErr := c.newCall(opts)
	if operationErr != nil {
		return nil, operationErr
	}
	if request == nil {
		return nil, invalidRequest(operation, messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest(operation, messageInvalidRequest)
	}
	timeout := c.timeout
	if !c.explicitTimeout {
		// An implicit default must not truncate a legitimate long command:
		// cover the server's N+110s write budget plus transport slack.
		if seconds, apiErr := request.EffectiveTimeoutSeconds(); apiErr == nil {
			timeout = time.Duration(seconds)*time.Second + requestTimeoutMargin
		}
	}
	return c.postTimeout(ctx, "shell", body, operation, timeout, options)
}

// Diagnose calls POST /api/diagnose. It is read-only and never uses a P.
func (c *Client) Diagnose(ctx context.Context, request *protocol.DiagnoseRequest) (*Response, error) {
	if request == nil {
		return nil, invalidRequest("", messageMissingRequest)
	}
	body, err := request.Encode()
	if err != nil {
		return nil, invalidRequest("", messageInvalidRequest)
	}
	return c.post(ctx, "diagnose", body, "", callOptions{})
}

// Discover reads GET /health and then POST /api/status {}. It performs exactly
// those two read-only requests and never allocates a P.
func (c *Client) Discover(ctx context.Context) (*Instance, error) {
	health, healthStatus, healthErr := c.fetchHealth(ctx)
	if healthErr != nil {
		return nil, healthErr
	}
	if health.Status != "ok" {
		return nil, &Error{
			Code:       ErrorResponse,
			Message:    messageHealthStatus,
			HTTPStatus: healthStatus,
		}
	}
	if health.ContractVersion != protocol.ContractVersion {
		return nil, &Error{
			Code:       protocol.CodeContractMismatch,
			Message:    messageContractMismatch,
			HTTPStatus: healthStatus,
		}
	}

	response, err := c.Status(ctx, "")
	if err != nil {
		return nil, err
	}
	if response == nil || response.Result == nil {
		return nil, &Error{Code: ErrorResponse, Message: messageInvalidResponse}
	}
	result := response.Result
	instance := &Instance{
		ContractVersion:   health.ContractVersion,
		ServiceInstanceID: health.ServiceInstanceID,
		ReleaseVersion:    health.ReleaseVersion,
		BlockingCode:      result.BlockingCode,
		StartOperationID:  result.StartOperation,
		Session:           result.Session,
		Cleanup:           result.Cleanup,
	}
	if result.CanStart != nil {
		instance.CanStart = *result.CanStart
	}
	return instance, nil
}

// fetchHealth performs the unauthenticated bounded GET /health.
func (c *Client) fetchHealth(ctx context.Context) (*protocol.Health, int, *Error) {
	if ctx == nil {
		return nil, 0, invalidRequest("", messageMissingContext)
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		return nil, 0, transportFailure("")
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, 0, transportFailure("")
	}
	defer response.Body.Close()

	body, err := readBounded(response.Body, maxHealthBytes)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			return nil, 0, &Error{
				Code:       ErrorTooLarge,
				Message:    messageTooLarge,
				HTTPStatus: response.StatusCode,
			}
		}
		return nil, 0, transportFailure("")
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, 0, &Error{
			Code:       ErrorResponse,
			Message:    messageHealthHTTP,
			HTTPStatus: response.StatusCode,
		}
	}
	var health protocol.Health
	if err := json.Unmarshal(body, &health); err != nil {
		return nil, 0, &Error{
			Code:       ErrorResponse,
			Message:    messageInvalidResponse,
			HTTPStatus: response.StatusCode,
		}
	}
	return &health, response.StatusCode, nil
}

// post performs one authenticated tool request.
func (c *Client) post(ctx context.Context, tool string, body []byte, operationID string, options callOptions) (*Response, error) {
	return c.postTimeout(ctx, tool, body, operationID, c.timeout, options)
}

// postTimeout performs one authenticated tool request under an explicit wait
// budget. A shorter caller context still wins.
func (c *Client) postTimeout(ctx context.Context, tool string, body []byte, operationID string,
	timeout time.Duration, options callOptions) (*Response, error) {
	if ctx == nil {
		return nil, invalidRequest(operationID, messageMissingContext)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/"+tool, bytes.NewReader(body))
	if err != nil {
		return nil, transportFailureBeforeSend(operationID)
	}
	request.Header.Set(authorizationHeader, "Bearer "+c.token)
	request.Header.Set(contractHeader, protocol.ContractVersion)
	request.Header.Set("Content-Type", "application/json")
	if operationID != "" {
		request.Header.Set(operationHeader, operationID)
	}
	reqID := eventlog.FromContext(ctx).RequestID
	if options.explicitRequest {
		reqID = options.requestID
	}
	if eventlog.IsValidRequestID(reqID) {
		request.Header.Set(requestHeader, reqID)
	}
	if ctx.Err() != nil {
		return nil, transportFailureBeforeSend(operationID)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, transportFailure(operationID)
	}
	defer response.Body.Close()

	payload, err := readBounded(response.Body, maxResponseBytes)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			return nil, &Error{
				OperationID: operationID,
				Code:        ErrorTooLarge,
				Message:     messageTooLarge,
				HTTPStatus:  response.StatusCode,
				MayHaveSent: true,
			}
		}
		return nil, transportFailure(operationID)
	}

	var result protocol.Result
	if err := json.Unmarshal(payload, &result); err != nil {
		return nil, &Error{
			OperationID: operationID,
			Code:        ErrorResponse,
			Message:     messageInvalidResponse,
			HTTPStatus:  response.StatusCode,
			MayHaveSent: true,
		}
	}
	projected := &Response{
		HTTPStatus:  response.StatusCode,
		OperationID: operationID,
		Result:      &result,
	}
	// A top-level image is an exclusive success shape. The act post-action burst
	// is the one contract that pairs it with an executed outcome, the act_watch
	// summary and the final observation; an error never coexists with an image.
	if result.Image != nil {
		actStoryboard := tool == "act" && result.Error == nil &&
			result.Outcome == "executed" && result.ActWatch != nil &&
			result.ActWatch.Status == protocol.ActWatchComplete
		if result.Error != nil ||
			(!actStoryboard && (result.Outcome != "" || result.Observation != nil)) {
			return nil, invalidResponseError(projected)
		}
	}
	if result.Error != nil {
		// The service produced a structured failure: keep both the projection
		// and the controlled error. An uncertain act can still deliver a
		// fresh observation. Decode its image before MCP strips the carrier.
		if tool == "act" && result.Outcome == "uncertain" && result.Observation != nil && result.Observation.ID != "" {
			if imageErr := decodeResponseImage(projected, tool); imageErr != nil {
				return nil, imageErr
			}
		}
		return projected, &Error{
			OperationID: operationID,
			Code:        result.Error.Code,
			Message:     result.Error.Message,
			HTTPStatus:  response.StatusCode,
			MayHaveSent: true,
			Result:      &result,
		}
	}

	if imageErr := decodeResponseImage(projected, tool); imageErr != nil {
		return nil, imageErr
	}
	return projected, nil
}

// decodeResponseImage attaches the transport image once and removes the base64
// carrier from the structured result. A malformed carrier is a response
// contract failure, not a usable image. The top-level image belongs to exactly
// one tool contract: a snap success carries it alone, and a watch success
// carries it together with the watch summary. Any other combination of the
// image, the watch summary, an error, an action outcome or an observation is
// rejected instead of being projected. An observation image stays available to
// every tool that returns one.
func decodeResponseImage(response *Response, tool string) *Error {
	if response == nil || response.Result == nil {
		return nil
	}
	result := response.Result
	if result.Image != nil {
		if tool != "snap" && result.Image.Crop != nil || tool == "snap" && (result.OperationState != "" || result.ActWatch != nil) {
			result.Image.Base64 = ""
			return invalidResponseError(response)
		}
		allowActionFacts := false
		switch tool {
		case "snap":
			// A snap success never carries the watch summary member.
			if result.Watch != nil {
				result.Image.Base64 = ""
				return invalidResponseError(response)
			}
		case "watch":
			// A watch success is the only shape that pairs the image with the
			// watch summary; either half alone is not a delivered image.
			if result.Watch == nil {
				result.Image.Base64 = ""
				return invalidResponseError(response)
			}
		case "act":
			// The act storyboard is delivered only with the executed outcome and
			// a complete act_watch fact; it may accompany the final observation
			// (including a failed tree delivered with 503).
			if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchComplete ||
				result.Outcome != "executed" || result.Error != nil {
				result.Image.Base64 = ""
				return invalidResponseError(response)
			}
			allowActionFacts = true
		}
		if err := decodeTopLevelImage(response, result.Image, allowActionFacts); err != nil {
			return err
		}
		return nil
	}
	if tool == "snap" && (result.Watch != nil || result.Observation != nil || result.ActWatch != nil) {
		return invalidResponseError(response)
	}
	// A watch result never carries an action outcome or an observation: it is
	// either the paired image/summary success or a frozen summary.
	if tool == "watch" && (result.Outcome != "" || result.Observation != nil) {
		return invalidResponseError(response)
	}
	if result.Observation == nil || result.Observation.Image == nil {
		return nil
	}
	meta := result.Observation.Image
	if meta.Base64 == "" {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(meta.Base64)
	if err != nil || len(data) == 0 || meta.MediaType == "" || meta.Width <= 0 || meta.Height <= 0 {
		meta.Base64 = ""
		return invalidResponseError(response)
	}
	response.Image = &Image{
		MediaType:  meta.MediaType,
		Data:       data,
		Width:      meta.Width,
		Height:     meta.Height,
		CapturedAt: meta.CapturedAt,
		ReadOnly:   meta.ReadOnly,
		Screen:     meta.Screen,
	}
	meta.Base64 = ""
	return nil
}

// decodeTopLevelImage validates and decodes the one top-level image of a snap,
// watch or act storyboard success. Every required metadata fact is checked
// before the image counts as delivered. allowActionFacts admits the act
// storyboard's executed outcome and final observation.
func decodeTopLevelImage(response *Response, meta *protocol.ImageMeta, allowActionFacts bool) *Error {
	result := response.Result
	if result.Error != nil ||
		(!allowActionFacts && (result.Outcome != "" || result.Observation != nil)) {
		meta.Base64 = ""
		return invalidResponseError(response)
	}
	if meta.Base64 == "" || meta.MediaType != "image/jpeg" || !meta.ReadOnly ||
		meta.Error != nil ||
		meta.Width <= 0 || meta.Height <= 0 || meta.Screen == nil ||
		meta.Screen.Width <= 0 || meta.Screen.Height <= 0 ||
		meta.Screen.Rotation < 0 || meta.Screen.Rotation > 3 {
		meta.Base64 = ""
		return invalidResponseError(response)
	}
	if _, err := time.Parse(time.RFC3339, meta.CapturedAt); err != nil {
		meta.Base64 = ""
		return invalidResponseError(response)
	}
	data, err := base64.StdEncoding.DecodeString(meta.Base64)
	if err != nil || len(data) == 0 {
		meta.Base64 = ""
		return invalidResponseError(response)
	}
	response.Image = &Image{
		MediaType:  meta.MediaType,
		Data:       data,
		Width:      meta.Width,
		Height:     meta.Height,
		CapturedAt: meta.CapturedAt,
		ReadOnly:   meta.ReadOnly,
		Screen:     meta.Screen,
		Crop:       meta.Crop,
	}
	meta.Base64 = ""
	return nil
}

func invalidResponseError(response *Response) *Error {
	// An adapter may project the error's Result for other proven facts.
	// Never project metadata, crop or bytes from a rejected top-level image.
	result := response.Result
	if result != nil && result.Image != nil {
		summary := *result
		summary.Image = nil
		result = &summary
	}
	return &Error{
		OperationID: response.OperationID,
		Code:        ErrorResponse,
		Message:     messageInvalidResponse,
		HTTPStatus:  response.HTTPStatus,
		MayHaveSent: true,
		Result:      result,
	}
}

// readBounded reads at most limit bytes plus one detection byte.
func readBounded(reader io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errBodyTooLarge
	}
	return body, nil
}

// errBodyTooLarge marks a bounded read that saw more than its limit.
var errBodyTooLarge = errors.New("client: response body exceeds limit")

// newCall validates an explicit P or allocates a fresh one before any request
// is built, and collects optional per-call tracing overrides. It never sends.
func (c *Client) newCall(opts []CallOption) (string, callOptions, *Error) {
	var options callOptions
	for _, option := range opts {
		if option != nil {
			option(&options)
		}
	}
	if options.explicit {
		if !validOperationID(options.operationID) {
			return "", options, invalidRequest("", messageInvalidOperation)
		}
		return options.operationID, options, nil
	}
	operation, err := NewOperationID()
	if err != nil {
		return "", options, &Error{Code: protocol.CodeInternal, Message: messageOperationID}
	}
	return operation, options, nil
}

// Operation identity policy. One P identity is a 4-digit decimal process tag
// plus a process-wide monotonic sequence, for example P7391_12: the tag stays
// short, the sequence keeps every call of this process collision-free, and the
// visible shape is the same one the device service generates for its own O/P.
const (
	operationTagMin  = 1000
	operationTagMax  = 9999
	operationTagSpan = operationTagMax - operationTagMin + 1
)

var (
	operationPrefixMu sync.Mutex
	operationPrefix   string
	operationSequence atomic.Uint64
)

// NewOperationID allocates one operation ID of the form P plus a 4-digit
// process tag, an underscore and a process-wide monotonic sequence. Callers
// that must be able to recover an in-flight call (for example an MCP
// cancellation path that issues End for the same P) allocate it first and pass
// it with WithOperationID; the default allocation inside each work-tool call
// uses the same form.
func NewOperationID() (string, error) {
	prefix, err := operationIDPrefix()
	if err != nil {
		return "", err
	}
	return "P" + prefix + "_" + strconv.FormatUint(operationSequence.Add(1), 10), nil
}

// operationIDPrefix lazily draws the 4-digit tag this process keeps for its
// whole lifetime. A failed random read reports the error and caches nothing, so
// a later call can still succeed rather than reusing a half-built identity. The
// 64-bit modulo of the 9,000-value range is off uniform by less than 10^-15.
func operationIDPrefix() (string, error) {
	operationPrefixMu.Lock()
	defer operationPrefixMu.Unlock()
	if operationPrefix != "" {
		return operationPrefix, nil
	}
	var entropy [8]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", err
	}
	operationPrefix = strconv.Itoa(int(binary.BigEndian.Uint64(entropy[:])%operationTagSpan) + operationTagMin)
	return operationPrefix, nil
}

// validOperationID accepts 2..64 characters: a leading P followed by ASCII
// letters, digits, hyphen or underscore. The service requires the same minimum.
func validOperationID(operation string) bool {
	if len(operation) < 2 || len(operation) > 64 || operation[0] != 'P' {
		return false
	}
	for index := 1; index < len(operation); index++ {
		character := operation[index]
		switch {
		case character >= 'a' && character <= 'z':
		case character >= 'A' && character <= 'Z':
		case character >= '0' && character <= '9':
		case character == '-', character == '_':
		default:
			return false
		}
	}
	return true
}
