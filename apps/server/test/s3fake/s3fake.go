// Package s3fake is a minimal S3-compatible HTTP server used ONLY inside
// test processes (product code has zero mocks; real S3/MinIO/R2 integration
// is exercised on user hosts via the compose s3-postgres profile).
//
// It implements exactly what the StorageDriver uses: PUT/GET/HEAD/DELETE
// object, HEAD bucket. Authorization headers are accepted but ignored —
// the point is driver wire-format correctness, not auth.
package s3fake

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Server is a throwaway S3 backend rooted at a temp directory.
type Server struct {
	*httptest.Server
	Bucket string
	Root   string

	mu sync.Mutex
}

// New starts the fake server with one bucket.
func New(t interface {
	TempDir() string
	Fatal(...any)
}) *Server {
	root := t.TempDir()
	bucket := "scenery-test"
	if err := os.MkdirAll(filepath.Join(root, bucket), 0o750); err != nil {
		t.Fatal(err)
	}
	s := &Server{Bucket: bucket, Root: root}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		key := filepath.FromSlash(strings.TrimPrefix(r.URL.Path, "/"+bucket+"/"))
		path := filepath.Join(root, bucket, filepath.FromSlash(cleanKey(key)))

		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/"+bucket:
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodHead && r.URL.Path == "/"+bucket:
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPut:
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			body, _ := io.ReadAll(r.Body)
			if err := os.WriteFile(path, body, 0o640); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			sum := md5.Sum(body)
			w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet:
			data, err := os.ReadFile(path)
			if os.IsNotExist(err) {
				s3Error(w, 404, "NoSuchKey")
				return
			}
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			if ct := r.Header.Get("ResponseContentType"); ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case r.Method == http.MethodHead:
			st, err := os.Stat(path)
			if os.IsNotExist(err) {
				s3Error(w, 404, "NoSuchKey")
				return
			}
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprint(st.Size()))
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete:
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			s3Error(w, 400, "MethodNotAllowed")
		}
	})

	s.Server = httptest.NewServer(mux)
	return s
}

// Endpoint returns the base endpoint URL (path-style compatible).
func (s *Server) Endpoint() string { return s.Server.URL }

func cleanKey(k string) string {
	k = filepath.Clean("/" + k)
	return strings.TrimPrefix(k, "/")
}

func s3Error(w http.ResponseWriter, code int, codeStr string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(code)
	_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><Error><Code>%s</Code></Error>`, codeStr)
}
