// Package shizuku implements the private AF_UNIX bridge between the device
// service and the Android control App for the Shizuku backend.
//
// One authenticated control connection carries a transport generation and the
// one-time invitations for device primitives. Every primitive then uses its
// own authenticated, single-use data connection. The bridge reports only
// controlled internal descriptions: tokens, request bodies, commands and
// device output are never logged or embedded in errors.
package shizuku

import (
	"errors"
	"regexp"
)

// Request kinds accepted by the bridge. The adapter validates the meaning of
// each kind; the bridge only enforces the common framing bounds.
const (
	KindVerify          = "verify"
	KindCheckPermission = "check_permission"
	KindCheckForceStop  = "check_force_stop"
	KindCommand         = "command"
	KindVisualSample    = "visual_sample"
	KindScreenshot      = "screenshot"
	KindPrepareDisplay  = "prepare_display"
	KindPushU2          = "push_u2"
	KindPushArtifact    = "push_artifact"
	KindStartU2         = "start_u2"
	KindStopU2          = "stop_u2"
	KindShellPrepare    = "shell_prepare"
	KindShellStart      = "shell_start"
	KindShellInspect    = "shell_inspect"
	KindShellReadOutput = "shell_read_output"
	KindShellTerminate  = "shell_terminate"
	KindShellRemove     = "shell_remove"
	KindGesture         = "gesture"
)

// Reply status values. They are the complete wire enumeration.
const (
	StatusOK       = "ok"
	StatusRejected = "rejected"
	StatusUnknown  = "unknown"
	StatusOverflow = "overflow"
	StatusTimeout  = "timeout"
)

// Protocol bounds. The request JSON frame is 1..4096 bytes; stdout, stderr and
// screenshot payloads have separate caps; every round gets a bounded budget.
const (
	maxRequestJSON        = 4096
	maxReplyJSON          = 8 << 10
	maxStdout             = 8 << 20
	maxStderr             = 64 << 10
	maxScreenshot         = 24 << 20
	maxUpload             = 32 << 20
	maxShellCommandUpload = 64 << 10
	maxCommandMS          = 30_000
	maxGestureMS          = 3_000
	maxPrepareDisplayMS   = 15_000
	maxStartMS            = 30_000
	maxPushMS             = 60_000
	maxHandshake          = 256
)

// Error codes are stable short tokens. Error messages are fixed phrases and
// never contain tokens, request bodies, commands or device output.
const (
	CodeInvalidArgument = "shizuku_bridge_invalid_argument"
	CodeUnsupported     = "shizuku_bridge_unsupported"
	CodeUnavailable     = "shizuku_bridge_unavailable"
	CodeAuthentication  = "shizuku_bridge_authentication"
	CodeProtocol        = "shizuku_bridge_protocol"
	CodeCancelled       = "shizuku_bridge_cancelled"
	CodeTimeout         = "shizuku_bridge_timeout"
	CodeClosed          = "shizuku_bridge_closed"
	CodeStaleGeneration = "shizuku_bridge_stale_generation"
	CodeTruncated       = "shizuku_bridge_truncated"
	CodeOversize        = "shizuku_bridge_oversize"
)

// Error is the controlled failure shape returned by this package. Code is
// stable; Message is a fixed phrase.
type Error struct {
	Code    string
	Message string
	Err     error
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	return e.Code + ": " + e.Message
}

// Unwrap exposes the cause for errors.Is/errors.As without exposing its text
// through Error().
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// CodeOf returns the stable code of a controlled error, or "" otherwise.
func CodeOf(err error) string {
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}
	return ""
}

func fixedError(code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, Err: cause}
}

// ErrUnsupportedPlatform is the fixed failure returned by Listen on platforms
// without the Linux AF_UNIX implementation.
var ErrUnsupportedPlatform = fixedError(CodeUnsupported,
	"the shizuku bridge is supported only on linux", nil)

// Request is one device primitive sent to the App bridge. Generation and the
// request identifier are assigned by Channel.Call and are not caller fields.
type Request struct {
	VisualUntil   int64
	Kind          string
	TimeoutMS     int
	Command       string
	SFID          string
	Size          int
	Bearer        string
	AppInstance   string
	CreateCommand string
}

// Reply is one validated bridge reply. ExitCode, ExitZero and ExitSeven stay
// nil when the App did not report them. HasUID distinguishes an absent identity
// from the trusted root UID zero.
type Reply struct {
	Status    string
	ExitCode  *int
	Stdout    []byte
	Stderr    []byte
	UID       int
	HasUID    bool
	ExitZero  *int
	ExitSeven *int
	Port      int
}

// wireRequest is the frozen request JSON body. Only additional visual display probes carry visual_until.
type wireRequest struct {
	VisualUntil   int64  `json:"visual_until,omitempty"`
	Kind          string `json:"kind"`
	TimeoutMS     int    `json:"timeout_ms"`
	Command       string `json:"command"`
	SFID          string `json:"sfid"`
	Size          int    `json:"size"`
	Bearer        string `json:"bearer"`
	AppInstance   string `json:"app_instance"`
	CreateCommand string `json:"create_command"`
	Generation    uint64 `json:"generation"`
	RequestID     uint64 `json:"request_id"`
}

// wireReply is the frozen reply JSON body. Pointer members preserve a missing
// value instead of turning it into a known zero. The UID is a pointer because
// root is the legitimate identity zero: an absent member and an explicit null
// are both rejected as malformed where an identity is required.
type wireReply struct {
	Status     string `json:"status"`
	ExitCode   *int   `json:"exit_code"`
	StdoutSize int    `json:"stdout_size"`
	StderrSize int    `json:"stderr_size"`
	UID        *int   `json:"uid,omitempty"`
	ExitZero   *int   `json:"exit_zero"`
	ExitSeven  *int   `json:"exit_seven"`
	Port       int    `json:"port"`
	Generation uint64 `json:"generation"`
	RequestID  uint64 `json:"request_id"`
}

var displayUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// validKind reports whether the bridge knows one request kind.
func validKind(kind string) bool {
	switch kind {
	case KindVerify, KindCheckPermission, KindCheckForceStop, KindCommand, KindScreenshot, KindVisualSample,
		KindPushU2, KindPushArtifact, KindStartU2, KindStopU2, KindPrepareDisplay,
		KindShellPrepare, KindShellStart, KindShellInspect, KindShellReadOutput,
		KindShellTerminate, KindShellRemove, KindGesture:
		return true
	}
	return false
}

// validStatus reports whether one decoded status is in the frozen enumeration.
func validStatus(status string) bool {
	switch status {
	case StatusOK, StatusRejected, StatusUnknown, StatusOverflow, StatusTimeout:
		return true
	}
	return false
}

// validToken reports whether token is exactly 64 lowercase hexadecimal
// characters. Tokens are generated by the service and never logged.
func validToken(token string) bool {
	if len(token) != 64 {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func invalidTokenError() *Error {
	return fixedError(CodeInvalidArgument,
		"the bridge token must be 64 lowercase hexadecimal characters", nil)
}

func invalidPathError() *Error {
	return fixedError(CodeInvalidArgument, "the bridge socket path must be absolute", nil)
}

func formatError() *Error {
	return fixedError(CodeProtocol, "the bridge frame is malformed", nil)
}

func truncationError() *Error {
	return fixedError(CodeTruncated, "the bridge stream ended before its declared length", nil)
}

func oversizeError() *Error {
	return fixedError(CodeOversize, "the bridge frame exceeds its declared bound", nil)
}
