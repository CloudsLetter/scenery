package db

import (
	"context"
	"testing"

	"scenery/server/ent"
	"scenery/server/ent/blob"
	"scenery/server/ent/user"
)

func mustUser(t *testing.T, d *DB, email string) string {
	t.Helper()
	u, err := d.User.Create().
		SetEmail(email).
		SetUsername("u" + email).
		SetPasswordHash("x").
		Save(context.Background())
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u.ID
}

func TestUniqueConstraints(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	uid := mustUser(t, d, "a@example.com")

	// Duplicate email.
	if _, err := d.User.Create().
		SetEmail("a@example.com").SetUsername("other").SetPasswordHash("x").
		Save(ctx); err == nil {
		t.Fatal("expected duplicate email to fail")
	}
	// Duplicate username.
	if _, err := d.User.Create().
		SetEmail("b@example.com").SetUsername("ua@example.com").SetPasswordHash("x").
		Save(ctx); err == nil {
		t.Fatal("expected duplicate username to fail")
	}

	// Blob: unique (storage_policy_id, sha256).
	p, err := d.StoragePolicy.Create().
		SetName("local-default").
		SetDriverType("local").
		SetAllowedMimes([]string{"image/jpeg"}).
		SetIsDefault(true).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b1, err := d.Blob.Create().
		SetSha256("aa").SetPrimaryKey("blobs/aa/aa/aa_orig").
		SetMimeType("image/jpeg").SetSizeBytes(10).SetWidth(1).SetHeight(1).
		SetStoragePolicyID(p.ID).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Blob.Create().
		SetSha256("aa").SetPrimaryKey("other").SetMimeType("image/jpeg").
		SetSizeBytes(10).SetWidth(1).SetHeight(1).
		SetStoragePolicyID(p.ID).
		Save(ctx); err == nil {
		t.Fatal("expected duplicate (policy, sha256) to fail")
	}

	// Image short_id unique.
	i1, err := d.Image.Create().
		SetShortID("abcd012345").SetTitle("t").SetOriginalFilename("f.jpg").
		SetSlugFilename("f.jpg").SetQuotaChargedBytes(0).
		SetOwnerID(uid).SetBlobID(b1.ID).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Image.Create().
		SetShortID("abcd012345").SetTitle("t2").SetOriginalFilename("g.jpg").
		SetSlugFilename("g.jpg").SetQuotaChargedBytes(0).
		SetOwnerID(uid).SetBlobID(b1.ID).
		Save(ctx); err == nil {
		t.Fatal("expected duplicate short_id to fail")
	}

	// Album share_code unique (when set).
	a1, err := d.Album.Create().
		SetShortID("album00001").SetName("A").SetOwnerID(uid).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Album.Create().
		SetShortID("album00002").SetName("B").SetOwnerID(uid).
		SetShareCode("SHARECODE1").
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Album.UpdateOneID(a1.ID).
		SetShareCode("SHARECODE1").
		Save(ctx); err == nil {
		t.Fatal("expected duplicate share_code to fail")
	}

	// BlobVariant (blob_id, kind) unique.
	if _, err := d.BlobVariant.Create().
		SetKind("thumb_400").SetStorageKey("k").SetMimeType("image/webp").
		SetWidth(400).SetHeight(300).SetSizeBytes(1).SetBlobID(b1.ID).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.BlobVariant.Create().
		SetKind("thumb_400").SetStorageKey("k2").SetMimeType("image/webp").
		SetWidth(400).SetHeight(300).SetSizeBytes(1).SetBlobID(b1.ID).
		Save(ctx); err == nil {
		t.Fatal("expected duplicate (blob_id, kind) to fail")
	}
	_ = i1
}

func TestUsedBytesNonNegative(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	uid := mustUser(t, d, "quota@example.com")

	// Create with negative used_bytes rejected.
	if _, err := d.User.Create().
		SetEmail("neg@example.com").SetUsername("neg").SetPasswordHash("x").
		SetUsedBytes(-1).
		Save(ctx); err == nil {
		t.Fatal("expected negative used_bytes on create to fail")
	}

	// Update to negative rejected.
	if _, err := d.User.Update().Where(user.ID(uid)).
		SetUsedBytes(-5).
		Save(ctx); err == nil {
		t.Fatal("expected negative used_bytes on update to fail")
	}

	// Quota charge/release helpers.
	if err := RunTx(ctx, d.Client, func(tx *ent.Tx) error {
		return ChargeQuota(ctx, tx, uid, 1000)
	}); err != nil {
		t.Fatal(err)
	}
	u, err := d.User.Get(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	got := u.UsedBytes
	if err != nil {
		t.Fatal(err)
	}
	if got != 1000 {
		t.Fatalf("used_bytes = %d, want 1000", got)
	}

	// Release below zero is refused atomically.
	var ok bool
	err = RunTx(ctx, d.Client, func(tx *ent.Tx) error {
		var err error
		ok, err = ReleaseQuota(ctx, tx, uid, 2000)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("release below zero should be refused")
	}
	u, _ = d.User.Get(ctx, uid)
	got = u.UsedBytes
	if got != 1000 {
		t.Fatalf("used_bytes changed to %d after refused release", got)
	}

	// Exact release to zero succeeds.
	err = RunTx(ctx, d.Client, func(tx *ent.Tx) error {
		var err error
		ok, err = ReleaseQuota(ctx, tx, uid, 1000)
		return err
	})
	if err != nil || !ok {
		t.Fatalf("exact release failed: err=%v ok=%v", err, ok)
	}
}

func TestBlobRefCountNonNegative(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	uid := mustUser(t, d, "ref@example.com")
	p, err := d.StoragePolicy.Create().
		SetName("p2").SetDriverType("local").SetAllowedMimes([]string{"image/png"}).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b1, err := d.Blob.Create().
		SetSha256("bb").SetPrimaryKey("k").SetMimeType("image/png").
		SetSizeBytes(1).SetWidth(1).SetHeight(1).SetStoragePolicyID(p.ID).
		SetRefCount(1).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Blob.Update().Where(blob.ID(b1.ID)).
		SetRefCount(-1).
		Save(ctx); err == nil {
		t.Fatal("expected negative ref_count to fail")
	}
	_ = uid
}
