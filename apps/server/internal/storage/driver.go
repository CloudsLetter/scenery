// Package storage defines the driver abstraction shared by the local
// filesystem and S3-compatible backends (AWS S3 / MinIO / Cloudflare R2).
package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrObjectNotFound is returned by Stat/Open when the object is absent.
var ErrObjectNotFound = errors.New("object not found")

// PutInput describes one object write.
type PutInput struct {
	Key          string
	Body         io.Reader
	SizeBytes    int64
	ContentType  string
	CacheControl string
}

// PresignOptions tune short-lived GET URLs (S3 drivers only).
type PresignOptions struct {
	Expires          time.Duration
	ResponseFilename string
}

// ObjectStat carries the facts delivery needs about an object.
type ObjectStat struct {
	SizeBytes int64
	MimeType  string
}

// StorageDriver is stream-first and content-addressed: every key is derived
// server-side from a SHA-256 (never from user input), which makes path
// traversal structurally impossible.
type StorageDriver interface {
	Kind() string // "local" | "s3"
	Put(ctx context.Context, in PutInput) error
	Open(ctx context.Context, key string) (io.ReadCloser, ObjectStat, error)
	Stat(ctx context.Context, key string) (ObjectStat, error)
	Delete(ctx context.Context, key string) error
	// PresignGet returns (url, true, nil) when short-lived URLs are
	// supported; the local driver returns ("", false, nil) and the
	// application streams with its own auth instead.
	PresignGet(ctx context.Context, key string, opts PresignOptions) (string, bool, error)
	HealthCheck(ctx context.Context) error
}
