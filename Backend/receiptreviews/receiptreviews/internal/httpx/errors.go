// Package httpx holds the HTTP plumbing shared by every handler: JSON
// encoding, a uniform error format, request decoding with size limits,
// multipart upload reading, client-IP detection and middleware.
package httpx

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

// Error is an error that is safe to show to API clients. Services return it
// for every expected failure (bad input, not found, forbidden...). Anything
// else becomes a generic 500 and is logged, so internal details never leak.
type Error struct {
	Status  int    `json:"-"`       // HTTP status code
	Code    string `json:"code"`    // stable, machine-readable (the app switches on it)
	Message string `json:"message"` // human-readable English
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Constructors for the common statuses.
func BadRequest(code, msg string) *Error   { return &Error{http.StatusBadRequest, code, msg} }
func Unauthorized(code, msg string) *Error { return &Error{http.StatusUnauthorized, code, msg} }
func Forbidden(code, msg string) *Error    { return &Error{http.StatusForbidden, code, msg} }
func NotFound(code, msg string) *Error     { return &Error{http.StatusNotFound, code, msg} }
func Conflict(code, msg string) *Error     { return &Error{http.StatusConflict, code, msg} }
func Gone(code, msg string) *Error         { return &Error{http.StatusGone, code, msg} }
func Unprocessable(code, msg string) *Error {
	return &Error{http.StatusUnprocessableEntity, code, msg}
}
func TooMany(code, msg string) *Error     { return &Error{http.StatusTooManyRequests, code, msg} }
func Unavailable(code, msg string) *Error { return &Error{http.StatusServiceUnavailable, code, msg} }
func BadGateway(code, msg string) *Error  { return &Error{http.StatusBadGateway, code, msg} }

// errorBody is the JSON shape of every error response:
//
//	{"error": {"code": "receipt_rejected", "message": "...", "details": {...}}}
type errorBody struct {
	Error struct {
		*Error
		Details any `json:"details,omitempty"`
	} `json:"error"`
}

// DetailedError carries extra structured information (e.g. why OCR rejected
// a receipt) alongside a client-safe Error.
type DetailedError struct {
	Err     *Error
	Details any
}

func (e *DetailedError) Error() string { return e.Err.Error() }
func (e *DetailedError) Unwrap() error { return e.Err }

// WriteError writes err as a JSON error response. Client-safe errors keep
// their status and code; anything else is logged and hidden behind a 500.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return // client went away; nothing useful to send or log
	}
	drainBody(r)
	var body errorBody
	var de *DetailedError
	var ae *Error
	switch {
	case errors.As(err, &de):
		body.Error.Error, body.Error.Details = de.Err, de.Details
	case errors.As(err, &ae):
		body.Error.Error = ae
	case errors.Is(err, context.DeadlineExceeded):
		body.Error.Error = Unavailable("timeout", "The request took too long. Please try again.")
	default:
		slog.ErrorContext(r.Context(), "unhandled error",
			"err", err, "method", r.Method, "path", r.URL.Path, "request_id", RequestID(r.Context()))
		body.Error.Error = &Error{http.StatusInternalServerError, "internal", "Something went wrong."}
	}
	WriteJSON(w, body.Error.Status, body)
}

// maxDrainBytes bounds how much of an unread request body is read and
// discarded before an error response. It covers the largest legal upload
// (10 MiB photo plus form fields) with room to spare.
const maxDrainBytes = 16 << 20

// drainBody reads and discards what is left of the request body before an
// error response is written. Without it, an upload rejected early (expired
// token, rate limit, oversized file) gets its connection closed while the
// phone is still sending the photo, and the app sees "network error"
// instead of the real answer, so it cannot refresh its token and retry.
// Bodies declared larger than the cap are not drained; closing is right for
// those.
func drainBody(r *http.Request) {
	if r == nil || r.Body == nil || r.Body == http.NoBody || r.ContentLength > maxDrainBytes {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, maxDrainBytes))
}
