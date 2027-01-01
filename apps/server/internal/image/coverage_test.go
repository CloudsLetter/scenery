package image

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scenery/server/ent/albumimage"
	"scenery/server/internal/storage"
	"scenery/server/internal/storage/local"
)

func TestKeyAndSortHelpersCoverage(t *testing.T) {
	if got := AVIFKey(strings.Repeat("ab", 32)); !strings.HasSuffix(got, "_primary.avif") {
		t.Fatalf("AVIFKey = %q", got)
	}
	_ = sortColLt("created_at", "2026-01-01T00:00:00Z")
	_ = sortColGt("created_at", "2026-01-01T00:00:00Z")
	_ = sortColEq("created_at", "2026-01-01T00:00:00Z")
	_ = sortColLt("quota_charged_bytes", "10")
	_ = sortColGt("quota_charged_bytes", "10")
	_ = sortColEq("quota_charged_bytes", "10")
	_ = sortColLt("unknown", "v")
	_ = sortColGt("unknown", "v")
	_ = sortColEq("unknown", "v")
}

func TestCompensateOnlyWhenUnreferenced(t *testing.T) {
	svc, d, _, b, _, dir := newTrashFixture(t)
	ctx := context.Background()
	drv, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := drv.Put(ctx, storage.PutInput{Key: b.PrimaryKey, Body: bytes.NewReader([]byte("keep"))}); err != nil {
		t.Fatal(err)
	}
	svc.compensateIfUnreferenced(ctx, drv, b.StoragePolicyID, b.Sha256, []string{b.PrimaryKey})
	if _, err := drv.Stat(ctx, b.PrimaryKey); err != nil {
		t.Fatalf("referenced object deleted: %v", err)
	}
	sha := strings.Repeat("ef", 32)
	key := PrimaryKey(sha)
	if err := drv.Put(ctx, storage.PutInput{Key: key, Body: bytes.NewReader([]byte("new"))}); err != nil {
		t.Fatal(err)
	}
	svc.compensateIfUnreferenced(ctx, drv, b.StoragePolicyID, sha, []string{key})
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(key))); !os.IsNotExist(err) {
		t.Fatalf("unreferenced object not removed: %v", err)
	}
	// Empty key list returns immediately.
	svc.compensateIfUnreferenced(ctx, drv, b.StoragePolicyID, sha, nil)
	// compensate helper removes keys directly.
	key2 := PrimaryKey(strings.Repeat("cd", 32))
	if err := drv.Put(ctx, storage.PutInput{Key: key2, Body: bytes.NewReader([]byte("x"))}); err != nil {
		t.Fatal(err)
	}
	svc.compensate(ctx, drv, []string{key2})
	if _, err := drv.Stat(ctx, key2); err == nil {
		t.Fatal("compensate left object")
	}
	_ = d
}

func TestRemoveFromAlbumCoverage(t *testing.T) {
	svc, d, u, _, shortID, _ := newTrashFixture(t)
	ctx := context.Background()
	a, err := d.Album.Create().
		SetShortID("alb0000001").SetName("cov").SetOwnerID(u.ID).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	imgs, err := d.Image.Query().All(ctx)
	if err != nil || len(imgs) != 1 {
		t.Fatalf("images: %v %v", imgs, err)
	}
	if _, err := d.AlbumImage.Create().SetAlbumID(a.ID).SetImageID(imgs[0].ID).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.removeFromAlbum(ctx, u.ID, shortID); err != nil {
		t.Fatal(err)
	}
	n, err := d.AlbumImage.Query().Where(albumimage.AlbumIDEQ(a.ID)).Count(ctx)
	if err != nil || n != 0 {
		t.Fatalf("album links after remove = %d err=%v", n, err)
	}
}
