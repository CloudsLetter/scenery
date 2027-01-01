// Package storagetest runs the driver contract suite against BOTH drivers:
// local (temp dir) and s3 (against the in-process s3fake). Product code uses
// zero mocks; s3fake is a test-only wire server.
package storagetest

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"scenery/server/internal/storage"
	"scenery/server/internal/storage/local"
	s3drv "scenery/server/internal/storage/s3"
	"scenery/server/test/s3fake"
)

type makeDriver func(t *testing.T) storage.StorageDriver

func runContract(t *testing.T, name string, mk makeDriver, presignSupported bool) {
	t.Run(name+"/roundtrip", func(t *testing.T) {
		d := mk(t)
		ctx := context.Background()
		payload := bytes.Repeat([]byte("scenery"), 1000)

		if err := d.Put(ctx, storage.PutInput{
			Key:          "blobs/ab/cd/abcdef_primary.webp",
			Body:         bytes.NewReader(payload),
			SizeBytes:    int64(len(payload)),
			ContentType:  "image/webp",
			CacheControl: "public, max-age=300, must-revalidate",
		}); err != nil {
			t.Fatal(err)
		}

		st, err := d.Stat(ctx, "blobs/ab/cd/abcdef_primary.webp")
		if err != nil || st.SizeBytes != int64(len(payload)) {
			t.Fatalf("stat: %+v %v", st, err)
		}

		r, st, err := d.Open(ctx, "blobs/ab/cd/abcdef_primary.webp")
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(r)
		_ = r.Close()
		if !bytes.Equal(got, payload) {
			t.Fatalf("content mismatch: %d bytes", len(got))
		}

		url, ok, err := d.PresignGet(ctx, "blobs/ab/cd/abcdef_primary.webp", storage.PresignOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if presignSupported {
			if !ok || !strings.Contains(url, "abcdef_primary.webp") {
				t.Fatalf("presign url: %q ok=%v", url, ok)
			}
		} else if ok {
			t.Fatal("local driver must not presign")
		}

		if err := d.Delete(ctx, "blobs/ab/cd/abcdef_primary.webp"); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Stat(ctx, "blobs/ab/cd/abcdef_primary.webp"); err != storage.ErrObjectNotFound {
			t.Fatalf("expected not found, got %v", err)
		}
	})

	t.Run(name+"/healthcheck", func(t *testing.T) {
		d := mk(t)
		if err := d.HealthCheck(context.Background()); err != nil {
			t.Fatalf("healthcheck: %v", err)
		}
	})

	t.Run(name+"/put-failure-leaves-no-object", func(t *testing.T) {
		d := mk(t)
		ctx := context.Background()
		err := d.Put(ctx, storage.PutInput{
			Key: "blobs/ab/cd/boom", Body: failingReader{}, SizeBytes: 1024,
		})
		if err == nil {
			t.Fatal("expected failure")
		}
		if _, err := d.Stat(ctx, "blobs/ab/cd/boom"); err != storage.ErrObjectNotFound {
			t.Fatalf("object left behind after failed put: %v", err)
		}
	})
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestDriverContract(t *testing.T) {
	runContract(t, "local", func(t *testing.T) storage.StorageDriver {
		d, err := local.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return d
	}, false)

	runContract(t, "s3", func(t *testing.T) storage.StorageDriver {
		fake := s3fake.New(t)
		t.Cleanup(fake.Close)
		d, err := s3drv.New(context.Background(), s3drv.Config{
			Endpoint:     fake.Endpoint(),
			Region:       "auto",
			Bucket:       fake.Bucket,
			UsePathStyle: true,
			AccessKeyID:  "scenery",
			SecretKey:    "scenery-secret",
		})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}, true)
}
