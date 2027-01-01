package api

import (
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// statusRecorder captures the response status for logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status = code
		r.wrote = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.status = http.StatusOK
		r.wrote = true
	}
	return r.ResponseWriter.Write(b)
}

// AssignRequestID assigns a short random request id, exposes it as X-Request-ID
// and stores it in the context.
func AssignRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := make([]byte, 10)
		if _, err := rand.Read(raw); err != nil {
			raw = []byte(r.RemoteAddr + time.Now().String())[:10]
		}
		id := "req_" + base64.RawURLEncoding.EncodeToString(raw)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))
	})
}

// Logger logs each request with method, path, status, duration and request id.
func Logger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: 200}
			next.ServeHTTP(rec, r)
			attrs := []any{
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", float64(time.Since(start).Microseconds()) / 1000.0,
				"request_id", RequestID(r.Context()),
				"ip", ClientIP(r, false),
			}
			if rec.status >= 500 {
				log.Error("http", attrs...)
			} else {
				log.Info("http", attrs...)
			}
		})
	}
}

// Timeouts sets per-request read/write deadlines so slow clients cannot hold
// connections forever. Uploads get a longer read budget (uploadRead) while
// other endpoints use the stricter default read timeout.
func Timeouts(read, write, uploadRead time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rc := http.NewResponseController(w)
			now := time.Now()
			if read > 0 {
				deadline := now.Add(read)
				if uploadRead > 0 && r.Method == http.MethodPost && r.URL.Path == "/api/v1/images" {
					deadline = now.Add(uploadRead)
				}
				_ = rc.SetReadDeadline(deadline)
			}
			if write > 0 {
				_ = rc.SetWriteDeadline(now.Add(write))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Recover turns panics into 500 envelopes with a stack trace in the log only.
func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if v := recover(); v != nil {
					log.Error("panic recovered",
						"request_id", RequestID(r.Context()),
						"panic", v,
						"stack", string(debug.Stack()))
					WriteError(w, r, NewError(http.StatusInternalServerError, "INTERNAL", "服务器内部错误，请稍后重试。"))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// ClientIP extracts the client IP. X-Forwarded-For is honoured only behind a
// trusted proxy, and the client address is resolved from the right side of the
// header according to the configured trusted proxy hop count — never the
// client-controlled leftmost value. hops defaults to 1.
func ClientIP(r *http.Request, trustProxy bool, hops ...int) string {
	if trustProxy {
		if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
			parts := strings.Split(xf, ",")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			n := 1
			if len(hops) > 0 && hops[0] > 0 {
				n = hops[0]
			}
			idx := len(parts) - n
			if idx < 0 {
				idx = 0
			}
			if ip := net.ParseIP(parts[idx]); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// RetryAfterHeader sets the standard Retry-After header.
func RetryAfterHeader(w http.ResponseWriter, seconds int) {
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
}
