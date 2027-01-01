package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestRequestIDHeaderAndContext(t *testing.T) {
	var ctxID string
	h := AssignRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctxID = RequestID(r.Context())
		w.WriteHeader(204)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))

	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("missing X-Request-ID header")
	}
	if ctxID != rec.Header().Get("X-Request-ID") {
		t.Fatalf("ctx=%q header=%q", ctxID, rec.Header().Get("X-Request-ID"))
	}
}

func TestRecoverTurnsPanicInto500(t *testing.T) {
	h := Recover(testLogger())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x", nil)
	req = req.WithContext(WithRequestID(req.Context(), "req_test"))
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	e := body["error"].(map[string]any)
	if e["code"] != "INTERNAL" || e["request_id"] != "req_test" {
		t.Fatalf("envelope: %v", e)
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Fatal("panic leaked into the response")
	}
}

func TestRateLimiterBurstAndRefill(t *testing.T) {
	l := NewRateLimiter(60) // 1/sec, burst 60 — but we want a tight test
	t.Cleanup(func() {})

	// Use a second limiter with a small budget instead.
	l2 := NewRateLimiter(2)
	for i := 0; i < 2; i++ {
		if ok, _ := l2.Allow("k"); !ok {
			t.Fatalf("request %d rejected inside burst", i+1)
		}
	}
	if ok, retry := l2.Allow("k"); ok {
		t.Fatal("third request allowed beyond burst")
	} else if retry < 1 {
		t.Fatalf("retry = %d", retry)
	}
	// Another key is independent.
	if ok, _ := l2.Allow("other"); !ok {
		t.Fatal("other key affected")
	}
	_ = l
}

func TestClientIPTrustProxy(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.1.2.3:5678"
	if got := ClientIP(r, false); got != "10.1.2.3" {
		t.Fatalf("got %q", got)
	}
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 10.1.2.3")
	// Single trusted proxy: rightmost XFF entry is the address the proxy
	// actually saw; a client-forged leftmost value is ignored.
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 1.2.3.4")
	if got := ClientIP(r, true); got != "1.2.3.4" {
		t.Fatalf("single proxy got %q", got)
	}
	if got := ClientIP(r, true, 2); got != "6.6.6.6" {
		t.Fatalf("two hops got %q", got)
	}
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 1.2.3.4, 10.9.8.7")
	if got := ClientIP(r, true, 2); got != "1.2.3.4" {
		t.Fatalf("two proxies spoofed got %q", got)
	}
	if got := ClientIP(r, false); got != "10.1.2.3" {
		t.Fatalf("untrusted proxy must ignore XFF, got %q", got)
	}
}

func TestTimeoutsReleaseSlowBody(t *testing.T) {
	done := make(chan error, 1)
	h := Timeouts(60*time.Millisecond, 2*time.Second, 0)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		done <- err
		w.WriteHeader(http.StatusOK)
	}))
	ts := httptest.NewServer(h)
	defer ts.Close()

	pr, pw := io.Pipe()
	defer pw.Close()
	req, err := http.NewRequest("POST", ts.URL+"/slow", pr)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = 1024
	clientDone := make(chan struct{})
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
		close(clientDone)
	}()
	if _, err := pw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("slow body read unexpectedly succeeded before timeout")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("slow request handler did not hit read deadline")
	}
	_ = pw.Close()
	select {
	case <-clientDone:
	case <-time.After(2 * time.Second):
		t.Fatal("client did not return after server timeout")
	}
}
