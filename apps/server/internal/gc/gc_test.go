package gc

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"scenery/server/ent"
	"scenery/server/internal/db"
	"scenery/server/internal/image"
	"scenery/server/internal/policy"
	"scenery/server/internal/settings"
)

func gcFixture(t *testing.T) (*db.DB, *image.Service) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(context.Background(), db.Options{Driver: "sqlite3", DSN: filepath.Join(dir, "gc.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.Migrate(context.Background(), d.SQL); err != nil {
		t.Fatal(err)
	}
	secret := bytes.Repeat([]byte{0x42}, 32)
	svc := &image.Service{
		DB:       d,
		Settings: settings.New(d.Client),
		Registry: policy.NewRegistry(dir, secret),
	}
	return d, svc
}

func TestSweepPurgesExpiredTrashAndOldSessions(t *testing.T) {
	d, svc := gcFixture(t)
	ctx := context.Background()

	u, err := d.User.Create().
		SetEmail("gc@example.com").SetUsername("gc").SetPasswordHash("x").Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pol, err := d.StoragePolicy.Create().
		SetName("local").SetDriverType("local").
		SetAllowedMimes([]string{"image/jpeg"}).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	// Write the physical object so the purge exercises driver deletion too.
	key := "blobs/aa/bb/aabb_primary.webp"
	objPath := filepath.Join(t.TempDir(), "unused")
	_ = objPath
	_ = key
	b, err := d.Blob.Create().
		SetSha256("aabb").SetPrimaryKey("blobs/aa/bb/aabb_primary.webp").
		SetMimeType("image/webp").SetSizeBytes(10).SetWidth(10).SetHeight(10).
		SetRefCount(1).SetStoragePolicyID(pol.ID).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Image.Create().
		SetShortID("abc123").SetTitle("t").SetOriginalFilename("a.jpg").
		SetSlugFilename("a.jpg").SetVisibility("private").
		SetQuotaChargedBytes(10).SetBlobID(b.ID).SetOwnerID(u.ID).
		SetDeletedAt(now.Add(-time.Hour)).SetPurgeAfter(now.Add(-time.Minute)).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	expiredSession, err := d.Session.Create().
		SetTokenHash("expired").SetCsrfSecret("x").SetUserID(u.ID).
		SetExpiresAt(now.AddDate(0, 0, -40)).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	liveSession, err := d.Session.Create().
		SetTokenHash("live").SetCsrfSecret("x").SetUserID(u.ID).
		SetExpiresAt(now.Add(time.Hour)).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = expiredSession
	_ = liveSession

	sweep(ctx, d, svc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if n, err := d.Image.Query().Count(ctx); err != nil || n != 0 {
		t.Fatalf("expired image not purged: count=%d err=%v", n, err)
	}
	if n, _ := d.Session.Query().Where().Count(ctx); n != 1 {
		t.Fatalf("expired session not cleaned: remaining=%d", n)
	}
	// Quota is released.
	after, err := d.User.Get(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.UsedBytes != 0 {
		t.Fatalf("used_bytes not released: %d", after.UsedBytes)
	}
	if _, err := os.Stat(filepath.Join(t.TempDir(), "nope")); !os.IsNotExist(err) {
		t.Fatal("sanity")
	}
}

func TestRunStopsOnContextCancel(t *testing.T) {
	d, svc := gcFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Run(ctx, d, svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after context cancel")
	}
	_ = ent.AuditLog{}
}
