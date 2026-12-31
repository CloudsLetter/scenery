package local

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"scenery/server/internal/storage"
)

func newDriver(t *testing.T) *Driver {
	t.Helper()
	d, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPutOpenStatDeleteRoundtrip(t *testing.T) {
	d := newDriver(t)
	ctx := context.Background()

	err := d.Put(ctx, storage.PutInput{
		Key:         "blobs/ab/cd/abcdabcd_thumb.webp",
		Body:        bytes.NewReader([]byte("image-bytes")),
		SizeBytes:   11,
		ContentType: "image/webp",
	})
	if err != nil {
		t.Fatal(err)
	}

	st, err := d.Stat(ctx, "blobs/ab/cd/abcdabcd_thumb.webp")
	if err != nil || st.SizeBytes != 11 {
		t.Fatalf("stat: %+v %v", st, err)
	}

	r, _, err := d.Open(ctx, "blobs/ab/cd/abcdabcd_thumb.webp")
	if err != nil {
		t.Fatal(err)
	}
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	if buf.String() != "image-bytes" {
		t.Fatalf("content: %q", buf.String())
	}

	if err := d.Delete(ctx, "blobs/ab/cd/abcdabcd_thumb.webp"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Stat(ctx, "blobs/ab/cd/abcdabcd_thumb.webp"); err != storage.ErrObjectNotFound {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestPathTraversalDefense(t *testing.T) {
	d := newDriver(t)

	evil := []string{
		"../../etc/passwd",
		"/etc/passwd",
		"blobs/../../x",
		"blobs/..\\..\\x",
		"blobs/\x00x",
		"",
		".",
	}
	for _, k := range evil {
		if _, err := d.safeKey(k); err == nil {
			t.Fatalf("key %q accepted", k)
		}
	}

	// Unicode lookalike separators are just letters: fine as long as they
	// stay inside the root.
	p, err := d.safeKey("blobs/ab/cd/ﬁlename")
	if err != nil || !strings.HasPrefix(p, d.root) {
		t.Fatalf("unicode key rejected: %v", err)
	}
}

func TestPresignUnsupported(t *testing.T) {
	d := newDriver(t)
	url, ok, err := d.PresignGet(context.Background(), "k", storage.PresignOptions{})
	if err != nil || ok || url != "" {
		t.Fatalf("local presign must be a no-op: %q %v %v", url, ok, err)
	}
}

func TestAtomicWriteNoPartialObjects(t *testing.T) {
	d := newDriver(t)
	ctx := context.Background()

	// A body that fails mid-read (always errors) must not leave the object.
	errBody := &errReader{}
	err := d.Put(ctx, storage.PutInput{Key: "blobs/ab/cd/x", Body: errBody})
	if err == nil {
		t.Fatal("expected put error")
	}
	if _, err := d.Stat(ctx, "blobs/ab/cd/x"); err != storage.ErrObjectNotFound {
		t.Fatalf("partial object left behind: %v", err)
	}
}

type errReader struct{}

func (e *errReader) Read([]byte) (int, error) { return 0, errBoom }

var errBoom = &simpleError{}

type simpleError struct{}

func (s *simpleError) Error() string { return "boom" }
