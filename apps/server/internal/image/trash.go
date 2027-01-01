package image

import (
	"context"
	"time"

	"scenery/server/ent"
	"scenery/server/ent/album"
	"scenery/server/ent/albumimage"
	"scenery/server/ent/blob"
	"scenery/server/ent/blobvariant"
	"scenery/server/ent/image"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/db"
)

// Trash soft-deletes the image: it disappears from the gallery but keeps
// quota charged until permanent deletion (or GC after the retention window).
func (s *Service) Trash(ctx context.Context, ownerID, shortID string) error {
	retentionDays := s.Settings.TrashRetentionDays(ctx)
	now := time.Now().UTC()
	rows, err := s.DB.Image.Update().
		Where(
			image.ShortIDEQ(shortID),
			image.OwnerIDEQ(ownerID),
			image.DeletedAtIsNil(),
		).
		SetDeletedAt(now).
		SetPurgeAfter(now.Add(time.Duration(retentionDays) * 24 * time.Hour)).
		Save(ctx)
	if err != nil {
		return err
	}
	if rows == 0 {
		return api.ErrNotFound("图片不存在或已在回收站中。")
	}
	audit.Write(ctx, s.DB.Client, audit.Entry{
		ActorID: ownerID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionImageTrashed, TargetType: "image", TargetID: shortID,
	})
	return nil
}

// Restore returns a trashed image to the gallery.
func (s *Service) Restore(ctx context.Context, ownerID, shortID string) (*ent.Image, error) {
	rows, err := s.DB.Image.Update().
		Where(
			image.ShortIDEQ(shortID),
			image.OwnerIDEQ(ownerID),
			image.DeletedAtNotNil(),
		).
		ClearDeletedAt().
		ClearPurgeAfter().
		Save(ctx)
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return nil, api.ErrNotFound("回收站中没有这张图片。")
	}
	audit.Write(ctx, s.DB.Client, audit.Entry{
		ActorID: ownerID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionImageRestored, TargetType: "image", TargetID: shortID,
	})
	return s.DB.Image.Query().
		Where(image.ShortIDEQ(shortID), image.OwnerIDEQ(ownerID)).
		WithBlob(func(q *ent.BlobQuery) { q.WithVariants().WithPolicy() }).
		Only(ctx)
}

// Purge permanently deletes one image (owner or GC triggered): removes the
// logical row, decrements the blob refcount, releases quota, and when the
// blob reaches zero references reclaims the physical objects.
func (s *Service) Purge(ctx context.Context, ownerID, shortID string) error {
	img, err := s.DB.Image.Query().
		Where(image.ShortIDEQ(shortID), image.OwnerIDEQ(ownerID)).
		WithBlob(func(q *ent.BlobQuery) { q.WithVariants() }).
		Only(ctx)
	if ent.IsNotFound(err) {
		return api.ErrNotFound("")
	}
	if err != nil {
		return err
	}
	return s.purgeImage(ctx, img)
}

// purgeImage is the shared core (user-triggered and GC-triggered).
func (s *Service) purgeImage(ctx context.Context, img *ent.Image) error {
	b := img.Edges.Blob

	err := db.RunTx(ctx, s.DB.Client, func(tx *ent.Tx) error {
		// Remove album memberships and any cover reference (FK SET NULL).
		if _, err := tx.AlbumImage.Delete().
			Where(albumimage.ImageIDEQ(img.ID)).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.Album.Update().
			Where(album.CoverImageID(img.ID)).
			ClearCoverImageID().
			Save(ctx); err != nil {
			return err
		}
		if err := tx.Image.DeleteOneID(img.ID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.Blob.Update().
			Where(blob.ID(b.ID), blob.RefCountGTE(1)).
			AddRefCount(-1).
			Save(ctx); err != nil {
			return err
		}
		if _, err := db.ReleaseQuota(ctx, tx, img.OwnerID, img.QuotaChargedBytes); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	audit.Write(ctx, s.DB.Client, audit.Entry{
		ActorID: img.OwnerID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionImagePurged, TargetType: "image", TargetID: img.ShortID,
	})

	// Re-read the blob: if unreferenced, reclaim physical objects and rows.
	after, err := s.DB.Blob.Get(ctx, b.ID)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if after.RefCount > 0 {
		return nil
	}
	return s.reclaimBlob(ctx, after.ID, after.Sha256)
}

// reclaimBlob removes zero-reference blob objects and rows under the shared
// content lock so a concurrent dedup upload cannot attach to a blob whose
// files are being deleted. Storage failures leave ref_count 0 for retry.
func (s *Service) reclaimBlob(ctx context.Context, blobID, sha string) error {
	unlock := uploadLocks.lock(sha)
	defer unlock()

	fresh, err := s.DB.Blob.Query().
		Where(blob.ID(blobID)).
		WithVariants().
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if fresh.RefCount > 0 {
		return nil
	}
	policy, err := s.DB.StoragePolicy.Get(ctx, fresh.StoragePolicyID)
	if err != nil {
		return err
	}
	driver, err := s.Registry.DriverFor(ctx, policy)
	if err != nil {
		return err
	}

	keys := []string{fresh.PrimaryKey}
	if fresh.OriginalKey != nil && *fresh.OriginalKey != "" {
		keys = append(keys, *fresh.OriginalKey)
	}
	for _, v := range fresh.Edges.Variants {
		keys = append(keys, v.StorageKey)
	}
	var failed bool
	for _, k := range keys {
		if err := driver.Delete(ctx, k); err != nil {
			failed = true
		}
	}
	if failed {
		return nil // GC retries later
	}
	return db.RunTx(ctx, s.DB.Client, func(tx *ent.Tx) error {
		if _, err := tx.BlobVariant.Delete().
			Where(blobvariant.BlobIDEQ(fresh.ID)).Exec(ctx); err != nil {
			return err
		}
		// Only delete the blob row when still unreferenced.
		if _, err := tx.Blob.Delete().
			Where(blob.ID(fresh.ID), blob.RefCountEQ(0)).Exec(ctx); err != nil {
			return err
		}
		return nil
	})
}

// PurgeExpired removes trashed images past their purge_after deadline and
// reclaims zero-reference blobs. Called by the GC ticker.
func (s *Service) PurgeExpired(ctx context.Context) (int, error) {
	expired, err := s.DB.Image.Query().
		Where(
			image.DeletedAtNotNil(),
			image.PurgeAfterLTE(time.Now().UTC()),
		).
		WithBlob(func(q *ent.BlobQuery) { q.WithVariants() }).
		All(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, img := range expired {
		if err := s.purgeImage(ctx, img); err == nil {
			n++
		}
	}

	// Zero-reference blobs from crashes/races (grace period to avoid racing
	// an in-flight upload commit).
	grace := time.Now().UTC().Add(-10 * time.Minute)
	stale, err := s.DB.Blob.Query().
		Where(blob.RefCountEQ(0), blob.CreatedAtLTE(grace)).
		All(ctx)
	if err != nil {
		return n, err
	}
	for _, b := range stale {
		_ = s.reclaimBlob(ctx, b.ID, b.Sha256)
	}
	return n, nil
}
