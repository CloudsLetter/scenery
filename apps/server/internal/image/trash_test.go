package image

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"scenery/server/ent"
	"scenery/server/ent/blob"
	"scenery/server/ent/blobvariant"
	"scenery/server/ent/image"
	"scenery/server/ent/storagepolicy"
	"scenery/server/ent/user"
	"scenery/server/internal/db"
	"scenery/server/internal/policy"
	"scenery/server/internal/storage"
	"scenery/server/internal/storage/local"
)

func newTrashFixture(t *testing.T) (*Service, *db.DB, *ent.User, *ent.Blob, string, string) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(context.Background(), db.Options{Driver: "sqlite3", DSN: filepath.Join(dir, "t.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.Migrate(context.Background(), d.SQL); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	u, err := d.User.Create().
		SetEmail("u@example.com").SetUsername("u").SetPasswordHash("x").Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.StoragePolicy.Create().
		SetName("local").SetDriverType(storagepolicy.DriverTypeLocal).SetIsDefault(true).
		SetAllowedMimes([]string{"image/jpeg"}).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	drv, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	sha := "ab" + string(bytes.Repeat([]byte("cd"), 31))
	primary := PrimaryKey(sha)
	orig := OriginalKey(sha, "jpeg")
	thumb := ThumbKey(sha)
	for _, k := range []string{primary, orig, thumb} {
		if err := drv.Put(ctx, storage.PutInput{Key: k, Body: bytes.NewReader([]byte("object"))}); err != nil {
			t.Fatal(err)
		}
	}
	b, err := d.Blob.Create().
		SetSha256(sha).SetPrimaryKey(primary).SetOriginalKey(orig).
		SetMimeType("image/jpeg").SetSizeBytes(9).SetWidth(10).SetHeight(10).
		SetRefCount(1).SetStoragePolicyID(p.ID).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.BlobVariant.Create().
		SetKind(blobvariant.KindThumb400).SetStorageKey(thumb).SetMimeType("image/webp").
		SetWidth(10).SetHeight(10).SetSizeBytes(9).SetBlobID(b.ID).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.User.UpdateOneID(u.ID).SetUsedBytes(999).Save(ctx); err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-48 * time.Hour)
	img, err := d.Image.Create().
		SetShortID("abcd123456").SetTitle("t").SetOriginalFilename("a.jpg").SetSlugFilename("a.jpg").
		SetVisibility(image.VisibilityPublic).SetQuotaChargedBytes(999).
		SetDeletedAt(past).SetPurgeAfter(past).
		SetOwnerID(u.ID).SetBlobID(b.ID).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{DB: d, Registry: policy.NewRegistry(dir, bytes.Repeat([]byte{1}, 32))}
	return svc, d, u, b, img.ShortID, dir
}

func TestPurgeExpiredReclaimsObjectsAndQuota(t *testing.T) {
	svc, d, u, b, _, dir := newTrashFixture(t)
	ctx := context.Background()
	n, err := svc.PurgeExpired(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("purged %d, want 1", n)
	}
	if cnt, _ := d.Image.Query().Count(ctx); cnt != 0 {
		t.Fatalf("images left: %d", cnt)
	}
	if cnt, _ := d.BlobVariant.Query().Count(ctx); cnt != 0 {
		t.Fatalf("variants left: %d", cnt)
	}
	if cnt, _ := d.Blob.Query().Count(ctx); cnt != 0 {
		t.Fatalf("blobs left: %d", cnt)
	}
	after, err := d.User.Query().Where(user.ID(u.ID)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.UsedBytes != 0 {
		t.Fatalf("used_bytes = %d, want 0", after.UsedBytes)
	}
	if _, err := os.Stat(filepath.Join(dir, "blobs", b.Sha256[0:2], b.Sha256[2:4], b.Sha256+"_primary.webp")); !os.IsNotExist(err) {
		t.Fatalf("primary object still exists: %v", err)
	}
}

func TestPurgeExpiredCleansStaleZeroRefBlob(t *testing.T) {
	svc, d, _, _, _, _ := newTrashFixture(t)
	ctx := context.Background()
	// Remove the trashed image's blob reference so it becomes stale zero-ref.
	old := time.Now().UTC().Add(-time.Hour)
	sha := "ef" + string(bytes.Repeat([]byte("12"), 31))
	key := PrimaryKey(sha)
	b, err := d.Blob.Create().
		SetSha256(sha).SetPrimaryKey(key).SetMimeType("image/webp").
		SetSizeBytes(1).SetWidth(1).SetHeight(1).SetRefCount(0).SetCreatedAt(old).
		SetStoragePolicyID((mustPolicy(t, d)).ID).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// First purge the expired image from the fixture.
	if _, err := svc.PurgeExpired(ctx); err != nil {
		t.Fatal(err)
	}
	if cnt, _ := d.Blob.Query().Where(blob.ID(b.ID)).Count(ctx); cnt != 0 {
		t.Fatal("stale zero-ref blob not reclaimed")
	}
	if cnt, _ := d.Image.Query().Count(ctx); cnt != 0 {
		t.Fatalf("image still present: %d", cnt)
	}
}

func mustPolicy(t *testing.T, d *db.DB) *ent.StoragePolicy {
	t.Helper()
	p, err := d.StoragePolicy.Query().Where(storagepolicy.IsDefault(true)).Only(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return p
}
