// Package api provides the shared HTTP plumbing: the unified error envelope,
// request ids, logging, recovery, rate limiting and CORS. It is a leaf
// package — feature handlers may import it freely; it imports no handler.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

// RequestIDKey is the context key carrying the per-request id.
type ctxKeyRequestID struct{}

// RequestID returns the request id from the context ("" if absent).
func RequestID(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID{}).(string); ok {
		return v
	}
	return ""
}

// WithRequestID stores the request id in the context.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKeyRequestID{}, id)
}

// Error is a structured API error carrying the exact envelope payload.
// Internal details never leak: everything >=500 collapses to INTERNAL.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NewError builds an *Error.
func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Frequently used constructors. Codes are the frontend contract; messages are
// user-facing Chinese.
func ErrInvalid(msg string) *Error {
	if msg == "" {
		msg = "请求参数不正确。"
	}
	return NewError(http.StatusBadRequest, "VALIDATION_FAILED", msg)
}

func ErrUnauthorized(msg string) *Error {
	if msg == "" {
		msg = "请先登录或提供有效的 API Token。"
	}
	return NewError(http.StatusUnauthorized, "UNAUTHENTICATED", msg)
}

func ErrForbidden(msg string) *Error {
	if msg == "" {
		msg = "没有执行此操作的权限。"
	}
	return NewError(http.StatusForbidden, "FORBIDDEN", msg)
}

func ErrNotFound(msg string) *Error {
	if msg == "" {
		msg = "资源不存在。"
	}
	return NewError(http.StatusNotFound, "NOT_FOUND", msg)
}

func ErrConflict(code, msg string) *Error {
	if code == "" {
		code = "ALREADY_EXISTS"
	}
	return NewError(http.StatusConflict, code, msg)
}

func ErrPayloadTooLarge(code, msg string) *Error {
	if code == "" {
		code = "PAYLOAD_TOO_LARGE"
	}
	return NewError(http.StatusRequestEntityTooLarge, code, msg)
}

// WriteJSON writes a success envelope payload with the given status.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

// WriteError maps err onto the envelope; unknown errors become a generic 500
// (logged server-side with the request id for diagnosis). The envelope always
// carries the request id so users can report failures precisely.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		slog.Error("internal error",
			"err", err.Error(),
			"request_id", RequestID(r.Context()),
			"path", r.URL.Path)
		e = NewError(http.StatusInternalServerError, "INTERNAL", "服务器内部错误，请稍后重试。")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":       e.Code,
			"message":    e.Message,
			"request_id": RequestID(r.Context()),
		},
	})
}
