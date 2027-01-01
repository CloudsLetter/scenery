package image

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"scenery/server/ent"
	entimage "scenery/server/ent/image"
	"scenery/server/ent/storagepolicy"
	"scenery/server/internal/db"
	"scenery/server/internal/policy"
	"scenery/server/internal/settings"
	"scenery/server/internal/storage/local"
	"scenery/server/internal/vipsengine"
)

// TestPurgeExpiredRacingDedupUploadKeepsFiles exercises the GC/dedup race:
// the same content is being reclaimed while a concurrent upload tries to
// dedup against it. Final state must have either a valid dedup or a fresh
// unique blob — never a DB row whose physical files were deleted.
func TestPurgeExpiredRacingDedupUploadKeepsFiles(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(context.Background(), db.Options{Driver: "sqlite3", DSN: filepath.Join(dir, "race.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.Migrate(context.Background(), d.SQL); err != nil {
		t.Fatal(err)
	}
	eng := vipsengine.New()
	if err := eng.Startup(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Shutdown)

	ctx := context.Background()
	if _, err := d.User.Create().
		SetEmail("race@example.com").SetUsername("race").SetPasswordHash("x").
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := d.User.Query().Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.StoragePolicy.Create().
		SetName("local").SetDriverType(storagepolicy.DriverTypeLocal).SetIsDefault(true).
		SetAllowedMimes([]string{"image/jpeg"}).Save(ctx); err != nil {
		t.Fatal(err)
	}
	svc := &Service{
		DB: d, Engine: eng, Settings: settings.New(d.Client),
		Registry: policy.NewRegistry(dir, bytes.Repeat([]byte{7}, 32)),
		TempDir:  dir,
	}
	fixturePath := filepath.Join("..", "..", "test", "fixtures", "jpeg_plain.jpg")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	in := UploadInput{
		OwnerID: u.ID, Filename: "race.jpg", SizeLimit: 10 << 20,
		AllowedMimes: map[string]bool{"image/jpeg": true}, Visibility: "public",
	}
	// Seed one upload.
	in.Data = bytes.NewReader(raw)
	img, err := svc.Upload(ctx, in)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 5; i++ {
		// Mark every current image expired in the trash so PurgeExpired races
		// the next identical upload.
		if _, err := d.Image.Update().
			SetDeletedAt(time.Now().UTC().Add(-time.Hour)).
			SetPurgeAfter(time.Now().UTC().Add(-time.Minute)).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		var purgeErr, uploadErr error
		var upImg *ent.Image
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, purgeErr = svc.PurgeExpired(ctx)
		}()
		go func() {
			defer wg.Done()
			<-start
			in.Data = bytes.NewReader(raw)
			upImg, uploadErr = svc.Upload(ctx, in)
		}()
		close(start)
		wg.Wait()
		if purgeErr != nil {
			t.Fatalf("iteration %d purge: %v", i, purgeErr)
		}
		if uploadErr != nil {
			t.Fatalf("iteration %d upload: %v", i, uploadErr)
		}
		img = upImg
		verifyImageFiles(t, d, dir, img.ID)
	}

	// Final invariant across all live rows: blob exists, ref_count matches,
	// physical primary/variants all present.
	all, err := d.Image.Query().WithBlob(func(q *ent.BlobQuery) { q.WithVariants() }).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("expected at least one surviving image")
	}
	for _, im := range all {
		verifyImageFiles(t, d, dir, im.ID)
		b := im.Edges.Blob
		cnt, err := d.Image.Query().Where(entimage.BlobIDEQ(b.ID)).Count(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if b.RefCount != cnt {
			t.Fatalf("blob %s ref_count=%d images=%d", b.ID, b.RefCount, cnt)
		}
	}
}

func verifyImageFiles(t *testing.T, d *db.DB, dir, imageID string) {
	t.Helper()
	im, err := d.Image.Query().
		Where(entimage.IDEQ(imageID)).
		WithBlob(func(q *ent.BlobQuery) { q.WithVariants().WithPolicy() }).
		Only(context.Background())
	if err != nil {
		t.Fatalf("load image %s: %v", imageID, err)
	}
	b := im.Edges.Blob
	if b == nil {
		t.Fatalf("image %s missing blob edge", imageID)
	}
	drv, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{b.PrimaryKey}
	if b.OriginalKey != nil && *b.OriginalKey != "" {
		keys = append(keys, *b.OriginalKey)
	}
	for _, v := range b.Edges.Variants {
		keys = append(keys, v.StorageKey)
	}
	for _, k := range keys {
		st, err := drv.Stat(context.Background(), k)
		if err != nil || st.SizeBytes <= 0 {
			t.Fatalf("image %s blob file %s missing: stat=%+v err=%v", imageID, k, st, err)
		}
	}
}
