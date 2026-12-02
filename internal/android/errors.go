package android

import (
	"context"
	"errors"
	"fmt"
)

// Error codes are stable, short tokens. They never contain device output, user
// text, commands or raw exception strings; callers map them to public errors.
const (
	CodeAvailability   = "device_unavailable"
	CodeTransport      = "transport_failed"
	CodeCancelled      = "cancelled"
	CodeTimeout        = "timeout"
	CodeExitCode       = "exit_code"
	CodeOutputTooBig   = "output_oversize"
	CodeArtifact       = "u2_artifact_invalid"
	CodeServerStart    = "u2_server_start_failed"
	CodeServerStopped  = "u2_server_stopped"
	CodeRPC            = "u2_rpc_error"
	CodeRPCMethod      = "u2_rpc_unknown_method"
	CodeHierarchy      = "hierarchy_invalid"
	CodeDisplayAbsent  = "display_absent"
	CodeDisplayUnknown = "display_unconfirmed"
	CodeHelper         = "display_helper_failed"
	CodeInvalidKey     = "invalid_key"
	CodeInvalidArgs    = "invalid_argument"
	CodeRootDenied     = "root_denied"
)

// Error is the controlled failure shape returned by this package. The code is
// stable; the message is a fixed phrase and never embeds device output.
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
func (e *Error) Unwrap() error { return e.Err }

func newErr(code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, Err: cause}
}

// CodeOf returns the stable code of a controlled error, or "" otherwise.
func CodeOf(err error) string {
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}
	return ""
}

var (
	errNilDevice    = newErr(CodeInvalidArgs, "device handle is not initialized", nil)
	errContextEnded = newErr(CodeCancelled, "the operation context ended", nil)
)

// contextError converts a finished context into the controlled cancellation
// error so callers never receive a bare context.Canceled.
func contextError(ctx context.Context) error {
	if ctx == nil {
		return errContextEnded
	}
	if err := ctx.Err(); err != nil {
		return newErr(CodeCancelled, "the operation was cancelled", err)
	}
	return nil
}

// exitDetail is a fixed phrase for one device-side non-zero status.
func exitDetail(code int) *Error {
	return newErr(CodeExitCode, fmt.Sprintf("the device command exited with status %d", code), nil)
}
