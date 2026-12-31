// Package local implements the StorageDriver on the local filesystem with
// content-addressed two-level sharding and atomic writes.
package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"scenery/server/internal/storage"
)

// Driver stores objects under Root with the given (sanitized) keys.
type Driver struct {
	root string
}

// New validates and returns a local driver.
func New(root string) (*Driver, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("create storage root: %w", err)
	}
	return &Driver{root: abs}, nil
}

func (d *Driver) Kind() string { return "local" }

// safeKey joins key under root, rejecting anything that could escape it.
// Keys are server-derived (sha256) but we verify anyway — defense in depth.
func (d *Driver) safeKey(key string) (string, error) {
	if key == "" || strings.HasPrefix(key, "/") || strings.ContainsAny(key, "\x00\\") || strings.Contains(key, "..") {
		return "", errors.New("invalid storage key")
	}
	clean := path.Clean("/" + key) // forces absolute-ish clean, removes .
	if clean == "/" {
		return "", errors.New("invalid storage key")
	}
	return filepath.Join(d.root, filepath.FromSlash(clean)), nil
}

func (d *Driver) Put(_ context.Context, in storage.PutInput) error {
	dst, err := d.safeKey(in.Key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}

	// Atomic write: temp file next to the target, then rename.
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op after successful rename

	if in.SizeBytes > 0 {
		if _, err := io.Copy(tmp, io.LimitReader(in.Body, in.SizeBytes)); err != nil {
			_ = tmp.Close()
			return err
		}
	} else {
		if _, err := io.Copy(tmp, in.Body); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o640); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}

func (d *Driver) Open(_ context.Context, key string) (io.ReadCloser, storage.ObjectStat, error) {
	p, err := d.safeKey(key)
	if err != nil {
		return nil, storage.ObjectStat{}, err
	}
	f, err := os.Open(p)
	if os.IsNotExist(err) {
		return nil, storage.ObjectStat{}, storage.ErrObjectNotFound
	}
	if err != nil {
		return nil, storage.ObjectStat{}, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, storage.ObjectStat{}, err
	}
	return f, storage.ObjectStat{SizeBytes: st.Size()}, nil
}

func (d *Driver) Stat(_ context.Context, key string) (storage.ObjectStat, error) {
	p, err := d.safeKey(key)
	if err != nil {
		return storage.ObjectStat{}, err
	}
	st, err := os.Stat(p)
	if os.IsNotExist(err) {
		return storage.ObjectStat{}, storage.ErrObjectNotFound
	}
	if err != nil {
		return storage.ObjectStat{}, err
	}
	return storage.ObjectStat{SizeBytes: st.Size()}, nil
}

func (d *Driver) Delete(_ context.Context, key string) error {
	p, err := d.safeKey(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (d *Driver) PresignGet(context.Context, string, storage.PresignOptions) (string, bool, error) {
	// Private content is streamed by the application with its own auth.
	return "", false, nil
}

func (d *Driver) HealthCheck(_ context.Context) error {
	// Probe writability with a transient marker file.
	probe, err := d.safeKey(".healthcheck")
	if err != nil {
		return err
	}
	if err := os.WriteFile(probe, []byte("ok"), 0o640); err != nil {
		return err
	}
	return os.Remove(probe)
}
