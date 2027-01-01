package api_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"scenery/server/ent/auditlog"
	"scenery/server/ent/blob"
	entimage "scenery/server/ent/image"
	"scenery/server/ent/storagepolicy"
	"scenery/server/ent/user"
	"scenery/server/internal/config"
)

func TestTrashedDeliveryPermissionsAndCache(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	settingsSet(t, a, "registration_enabled", true)
	memberC, _ := a.register(t, "member1")

	up := a.upload(t, c, csrf, "trash-me.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload public", up.status, 201, up.body)
	img := up.data(t)
	short, slug := img["short_id"].(string), img["slug_filename"].(string)

	// Public image initially gets the short revalidating cache.
	pub := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, nil)
	assertStatus(t, "public deliver", pub.status, 200, pub.body)
	if cc := pub.header.Get("Cache-Control"); !strings.Contains(cc, "max-age=300") || !strings.Contains(cc, "must-revalidate") {
		t.Fatalf("public cache-control = %q", cc)
	}

	// Put in album with an unprotected share so we can check trash hiding.
	ra := a.do(t, "POST", "/api/v1/albums", map[string]any{"name": "Cover Album"}, csrfHeader(csrf), c)
	assertStatus(t, "album create", ra.status, 201, ra.body)
	albumShort := ra.data(t)["short_id"].(string)
	rb := a.do(t, "POST", "/api/v1/images/batch", map[string]any{
		"action": "assign_album", "short_ids": []string{short}, "album_id": albumShort,
	}, csrfHeader(csrf), c)
	assertStatus(t, "assign", rb.status, 200, rb.body)
	rp := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"cover_short_id": short,
		"share":          map[string]any{"enabled": true},
	}, csrfHeader(csrf), c)
	assertStatus(t, "share", rp.status, 200, rp.body)
	shareCode := rp.data(t)["share_code"].(string)

	// Soft delete.
	rd := a.do(t, "DELETE", "/api/v1/images/"+short, nil, csrfHeader(csrf), c)
	assertStatus(t, "trash", rd.status, 204, rd.body)

	// Owner sees trashed preview through /i with private, no-store.
	owner := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, c)
	assertStatus(t, "owner trashed deliver", owner.status, 200, owner.body)
	if len(owner.body) == 0 {
		t.Fatal("owner trashed body empty")
	}
	if cc := owner.header.Get("Cache-Control"); !strings.Contains(cc, "private") || !strings.Contains(cc, "no-store") {
		t.Fatalf("trashed cache-control = %q", cc)
	}
	// Anonymous and another user must still get 404.
	anon := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, nil)
	assertStatus(t, "anon trashed deliver", anon.status, 404, anon.body)
	other := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, memberC)
	assertStatus(t, "other trashed deliver", other.status, 404, other.body)

	// Shared album list hides trashed images; album cover pointing at trashed
	// image is not exposed.
	si := a.do(t, "GET", "/api/v1/shares/"+shareCode+"/images", nil, nil, nil)
	assertStatus(t, "share images", si.status, 200, si.body)
	if n := len(si.dataList(t)); n != 0 {
		t.Fatalf("share images include trashed image: %d", n)
	}
	ga := a.do(t, "GET", "/api/v1/albums/"+albumShort, nil, nil, c)
	assertStatus(t, "album get", ga.status, 200, ga.body)
	if ga.data(t)["cover"] != nil {
		t.Fatalf("album cover still exposes trashed image: %v", ga.data(t)["cover"])
	}

	// Restore restores public delivery/cache.
	rr := a.do(t, "POST", "/api/v1/trash/images/"+short+"/restore", nil, csrfHeader(csrf), c)
	assertStatus(t, "restore", rr.status, 200, rr.body)
	back := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, nil)
	assertStatus(t, "restored public deliver", back.status, 200, back.body)
	if cc := back.header.Get("Cache-Control"); !strings.Contains(cc, "max-age=300") {
		t.Fatalf("restored cache-control = %q", cc)
	}

	// Close the album share before the visibility check so anonymous access
	// is governed purely by image visibility.
	closeShare := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": false},
	}, csrfHeader(csrf), c)
	assertStatus(t, "close share", closeShare.status, 200, closeShare.body)

	// Visibility change: old public URL 404 for anonymous, owner no-store, ETag changes.
	beforeETag := back.header.Get("ETag")
	rpriv := a.do(t, "PATCH", "/api/v1/images/"+short, map[string]any{"visibility": "private"}, csrfHeader(csrf), c)
	assertStatus(t, "make private", rpriv.status, 200, rpriv.body)
	anonPriv := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, nil)
	assertStatus(t, "anon after private", anonPriv.status, 404, anonPriv.body)
	ownerPriv := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, c)
	assertStatus(t, "owner private deliver", ownerPriv.status, 200, ownerPriv.body)
	if cc := ownerPriv.header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("private cache-control = %q", cc)
	}
	if ownerPriv.header.Get("ETag") == beforeETag {
		t.Fatal("ETag did not change when visibility changed")
	}
}

func TestQuotaAtomicVariantsConcurrencyAndDedup(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	settingsSet(t, a, "registration_enabled", true)
	data := fixture(t, "jpeg_plain.jpg")

	// Determine the real stored-byte total for this content.
	up := a.upload(t, c, csrf, "seed.jpg", data, nil)
	assertStatus(t, "seed upload", up.status, 201, up.body)
	blobs := allBlobs(a)
	if len(blobs) != 1 {
		t.Fatalf("seed blobs = %d", len(blobs))
	}
	total := blobs[0].SizeBytes
	if total <= int64(len(data)) {
		t.Fatalf("expected derived variants to exceed input length: total=%d input=%d", total, len(data))
	}

	// Remove the seed permanently, then set quota to total-1: the real stored
	// size exceeds quota even though the raw input fits -> 413, no residue.
	short := up.data(t)["short_id"].(string)
	rp := a.do(t, "DELETE", "/api/v1/images/"+short+"?permanent=true", nil, csrfHeader(csrf), c)
	assertStatus(t, "purge seed", rp.status, 204, rp.body)
	if _, err := a.db.User.Update().Where(user.UsernameEQ("admin")).
		SetQuotaBytes(total - 1).SetUsedBytes(0).Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	over := a.upload(t, c, csrf, "over.jpg", data, nil)
	assertStatus(t, "variant total over quota", over.status, 413, over.body)
	if over.errCode(t) != "QUOTA_EXCEEDED" {
		t.Fatalf("code = %s", over.errCode(t))
	}
	if n := len(allBlobs(a)); n != 0 {
		t.Fatalf("quota failure left blobs: %d", n)
	}
	blobFiles := 0
	_ = filepathWalk(a, func(path string) bool {
		if strings.Contains(path, string(filepath.Separator)+"blobs"+string(filepath.Separator)) {
			blobFiles++
		}
		return false
	})
	if blobFiles != 0 {
		t.Fatalf("quota failure left %d blob files", blobFiles)
	}
	admin, _ := a.db.User.Query().Where(user.UsernameEQ("admin")).Only(context.Background())
	if admin.UsedBytes != 0 {
		t.Fatalf("used_bytes after failed upload = %d", admin.UsedBytes)
	}

	// Concurrent quota=1x uploads: exactly one succeeds, charged <= quota.
	if _, err := a.db.User.Update().Where(user.UsernameEQ("admin")).
		SetQuotaBytes(total).SetUsedBytes(0).Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	const n = 5
	statuses := make(chan int, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			r := a.upload(t, c, csrf, fmt.Sprintf("q%d.jpg", i), data, nil)
			statuses <- r.status
		}(i)
	}
	okCount, quotaCount := 0, 0
	for i := 0; i < n; i++ {
		switch s := <-statuses; s {
		case 201:
			okCount++
		case 413:
			quotaCount++
		default:
			t.Fatalf("unexpected quota concurrent status %d", s)
		}
	}
	if okCount != 1 || quotaCount != n-1 {
		t.Fatalf("quota concurrency: ok=%d 413=%d", okCount, quotaCount)
	}
	admin, _ = a.db.User.Query().Where(user.UsernameEQ("admin")).Only(context.Background())
	if admin.UsedBytes != total || admin.UsedBytes > admin.QuotaBytes {
		t.Fatalf("quota invariant: used=%d quota=%d", admin.UsedBytes, admin.QuotaBytes)
	}

	// Dedup path also enforces quota: another user with quota < blob size
	// cannot attach to the existing physical blob.
	memberC, memberCSRF := a.register(t, "quota-member")
	if _, err := a.db.User.Update().Where(user.UsernameEQ("quota-member")).
		SetQuotaBytes(total - 1).Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	dedupOver := a.upload(t, memberC, memberCSRF, "dedup-over.jpg", data, nil)
	assertStatus(t, "dedup over quota", dedupOver.status, 413, dedupOver.body)
	if dedupOver.errCode(t) != "QUOTA_EXCEEDED" {
		t.Fatalf("dedup code = %s", dedupOver.errCode(t))
	}
	if blobs := allBlobs(a); len(blobs) != 1 || blobs[0].RefCount != 1 {
		t.Fatalf("failed dedup changed blob: %+v", blobs)
	}
	// Existing owner's image still delivers (files intact).
	rme := a.do(t, "GET", "/api/v1/images", nil, nil, c)
	items := rme.dataList(t)
	if len(items) != 1 {
		t.Fatalf("owner images = %d", len(items))
	}
	ownerImg := items[0].(map[string]any)
	del := a.do(t, "GET", "/i/"+ownerImg["short_id"].(string)+"/"+ownerImg["slug_filename"].(string), nil, nil, nil)
	assertStatus(t, "owner deliver after failed dedup", del.status, 200, del.body)
	if len(del.body) == 0 {
		t.Fatal("empty body after failed dedup")
	}
}

func TestAnimatedAndAvifDecodeLimits(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	cases := []struct {
		name string
		file string
	}{
		{"webp 101 frames", "webp_anim_101.webp"},
		{"apng 101 frames", "apng_101.png"},
		{"avif huge ispe", "avif_huge_header.avif"},
		{"avif animated 101", "avif_anim_101.avif"},
	}
	for _, tc := range cases {
		r := a.upload(t, c, csrf, tc.name+".bin", fixture(t, tc.file), nil)
		if r.status != 422 || r.errCode(t) != "IMAGE_DECODE_LIMIT" {
			t.Fatalf("%s: status=%d body=%s", tc.name, r.status, r.body)
		}
	}
	if n := len(allBlobs(a)); n != 0 {
		t.Fatalf("rejected fixtures created blobs: %d", n)
	}
}

func TestAVIFCapabilityReporting(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	available := testEngine.Capabilities().AVIFAvailable()

	boot := a.do(t, "GET", "/api/v1/system/bootstrap", nil, nil, nil)
	assertStatus(t, "bootstrap", boot.status, 200, boot.body)
	if got := boot.data(t)["avif_available"]; got != available {
		t.Fatalf("bootstrap avif_available = %v want %v", got, available)
	}
	gs := a.do(t, "GET", "/api/v1/admin/settings", nil, nil, c)
	assertStatus(t, "get settings", gs.status, 200, gs.body)
	if got := gs.data(t)["avif_available"]; got != available {
		t.Fatalf("settings avif_available = %v want %v", got, available)
	}
	enable := a.do(t, "PATCH", "/api/v1/admin/settings", map[string]any{"avif_enabled": true}, csrfHeader(csrf), c)
	if !available {
		if enable.status != 400 || enable.errCode(t) != "AVIF_UNAVAILABLE" {
			t.Fatalf("unavailable AVIF enable: %d %s", enable.status, enable.body)
		}
	} else {
		assertStatus(t, "enable AVIF", enable.status, 200, enable.body)
		pol, err := a.db.StoragePolicy.Query().Where(storagepolicy.IsDefault(true)).Only(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, m := range pol.AllowedMimes {
			if m == "image/avif" {
				found = true
			}
		}
		if !found {
			t.Fatalf("default policy missing image/avif after enable: %v", pol.AllowedMimes)
		}
	}
}

func TestConcurrentSetupSingleWinner(t *testing.T) {
	a := newApp(t)
	type res struct {
		status int
		code   string
	}
	out := make(chan res, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := a.do(t, "POST", "/api/v1/system/setup", map[string]any{
				"username": fmt.Sprintf("admin%d", i),
				"email":    fmt.Sprintf("admin%d@example.com", i),
				"password": "password-12345",
			}, nil, nil)
			code := ""
			if r.status != 201 {
				code = r.errCode(t)
			}
			out <- res{status: r.status, code: code}
		}(i)
	}
	wg.Wait()
	close(out)
	created, conflict := 0, 0
	for r := range out {
		switch r.status {
		case 201:
			created++
		case 409:
			if r.code != "SETUP_COMPLETED" {
				t.Fatalf("conflict code = %s", r.code)
			}
			conflict++
		default:
			t.Fatalf("unexpected setup status %d code=%s", r.status, r.code)
		}
	}
	if created != 1 || conflict != 1 {
		t.Fatalf("setup race: created=%d conflict=%d", created, conflict)
	}
	ctx := context.Background()
	if n, _ := a.db.User.Query().Where(user.RoleEQ("admin")).Count(ctx); n != 1 {
		t.Fatalf("admin count = %d", n)
	}
	if n, _ := a.db.StoragePolicy.Query().Where(storagepolicy.IsDefault(true)).Count(ctx); n != 1 {
		t.Fatalf("default policy count = %d", n)
	}
	// Subsequent setup is permanently 409.
	again := a.do(t, "POST", "/api/v1/system/setup", map[string]any{
		"username": "admin3", "email": "admin3@example.com", "password": "password-12345",
	}, nil, nil)
	if again.status != 409 || again.errCode(t) != "SETUP_COMPLETED" {
		t.Fatalf("subsequent setup: %d %s", again.status, again.body)
	}
}

func TestRateLimitsAndLoginBackoff(t *testing.T) {
	// Register per-IP limiter (budget 5/min).
	a := newApp(t)
	a.setup(t, "admin")
	settingsSet(t, a, "registration_enabled", true)
	saw429 := false
	for i := 0; i < 6; i++ {
		r := a.do(t, "POST", "/api/v1/auth/register", map[string]any{
			"username": fmt.Sprintf("reg%d", i),
			"email":    fmt.Sprintf("reg%d@example.com", i),
			"password": "password-12345",
		}, nil, a.client(t))
		if i < 5 && r.status != 201 {
			t.Fatalf("register %d status %d: %s", i, r.status, r.body)
		}
		if r.status == 429 {
			saw429 = true
			if r.errCode(t) != "RATE_LIMITED" || r.header.Get("Retry-After") == "" {
				t.Fatalf("register 429 envelope/header: %s %v", r.body, r.header)
			}
		}
	}
	if !saw429 {
		t.Fatal("register limiter never returned 429")
	}

	// Setup per-IP limiter (budget 5/min): first request creates, 2-5 hit
	// SETUP_COMPLETED, 6th is rate limited with Retry-After.
	b := newApp(t)
	setup429 := false
	for i := 0; i < 6; i++ {
		r := b.do(t, "POST", "/api/v1/system/setup", map[string]any{
			"username": "admin", "email": "admin@example.com", "password": "password-12345",
		}, nil, nil)
		if r.status == 429 {
			setup429 = true
			if r.header.Get("Retry-After") == "" {
				t.Fatal("setup 429 missing Retry-After")
			}
		}
	}
	if !setup429 {
		t.Fatal("setup limiter never returned 429")
	}

	// Login identifier+IP failure backoff after 5 wrong passwords.
	c := newApp(t)
	c.setup(t, "admin")
	for i := 0; i < 5; i++ {
		r := c.do(t, "POST", "/api/v1/auth/login", map[string]any{
			"identifier": "admin@example.com", "password": "wrong-password-x",
		}, nil, nil)
		if r.status != 401 {
			t.Fatalf("wrong login %d status %d", i, r.status)
		}
	}
	locked := c.do(t, "POST", "/api/v1/auth/login", map[string]any{
		"identifier": "admin@example.com", "password": "password-12345",
	}, nil, nil)
	if locked.status != 429 || locked.header.Get("Retry-After") == "" {
		t.Fatalf("login backoff: %d %s headers=%v", locked.status, locked.body, locked.header)
	}

	// Unknown user still runs dummy Argon2 (non-zero measurable work).
	start := time.Now()
	unknown := c.do(t, "POST", "/api/v1/auth/login", map[string]any{
		"identifier": "nobody@example.com", "password": "wrong-password-x",
	}, nil, a.client(t))
	if unknown.status != 401 {
		t.Fatalf("unknown login status %d", unknown.status)
	}
	if time.Since(start) < 5*time.Millisecond {
		t.Fatalf("unknown-user login returned too fast (%v); dummy Argon2 may be skipped", time.Since(start))
	}
}

func TestAlbumShareNullContractAndClearing(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	up := a.upload(t, c, csrf, "shared.jpg", fixture(t, "jpeg_plain.jpg"), map[string]string{"visibility": "private"})
	assertStatus(t, "upload", up.status, 201, up.body)
	img := up.data(t)
	short, slug := img["short_id"].(string), img["slug_filename"].(string)
	ra := a.do(t, "POST", "/api/v1/albums", map[string]any{
		"name": "Contract", "description": "original",
	}, csrfHeader(csrf), c)
	assertStatus(t, "album create", ra.status, 201, ra.body)
	albumShort := ra.data(t)["short_id"].(string)
	rb := a.do(t, "POST", "/api/v1/images/batch", map[string]any{
		"action": "assign_album", "short_ids": []string{short}, "album_id": albumShort,
	}, csrfHeader(csrf), c)
	assertStatus(t, "assign", rb.status, 200, rb.body)

	rp := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": true, "password": "secret-pass"},
	}, csrfHeader(csrf), c)
	assertStatus(t, "share on", rp.status, 200, rp.body)
	code1 := rp.data(t)["share_code"].(string)
	if code1 == "" {
		t.Fatal("missing share code")
	}
	// Close share via explicit {"share": null}; old code must 404 and /i anon 404.
	off := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": nil,
	}, csrfHeader(csrf), c)
	assertStatus(t, "share null off", off.status, 200, off.body)
	if off.data(t)["share_code"] != nil {
		t.Fatalf("share_code not cleared: %v", off.data(t)["share_code"])
	}
	old := a.do(t, "GET", "/api/v1/shares/"+code1, nil, nil, nil)
	assertStatus(t, "old share code", old.status, 404, old.body)
	anon := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, nil)
	assertStatus(t, "private anon after close", anon.status, 404, anon.body)

	// Re-enable with password, then remove password via password:null.
	on2 := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": true, "password": "secret-pass"},
	}, csrfHeader(csrf), c)
	assertStatus(t, "share on 2", on2.status, 200, on2.body)
	code2 := on2.data(t)["share_code"].(string)
	clearPw := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": true, "password": nil},
	}, csrfHeader(csrf), c)
	assertStatus(t, "clear password", clearPw.status, 200, clearPw.body)
	if clearPw.data(t)["share_protected"] != false {
		t.Fatalf("password not cleared: %v", clearPw.data(t))
	}
	info := a.do(t, "GET", "/api/v1/shares/"+code2, nil, nil, nil)
	assertStatus(t, "share info unlocked", info.status, 200, info.body)
	if info.data(t)["locked"] != false {
		t.Fatalf("share still locked after password removal: %v", info.data(t))
	}
	anon2 := a.do(t, "GET", "/i/"+short+"/"+slug, nil, nil, nil)
	assertStatus(t, "anon after public share", anon2.status, 200, anon2.body)

	// Clear description via empty string and via JSON null.
	cd := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{"description": ""}, csrfHeader(csrf), c)
	assertStatus(t, "clear description empty", cd.status, 200, cd.body)
	if cd.data(t)["description"] != nil {
		t.Fatalf("description not cleared by empty: %v", cd.data(t)["description"])
	}
	setDesc := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{"description": "again"}, csrfHeader(csrf), c)
	assertStatus(t, "set description", setDesc.status, 200, setDesc.body)
	cnd := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{"description": nil}, csrfHeader(csrf), c)
	assertStatus(t, "clear description null", cnd.status, 200, cnd.body)
	if cnd.data(t)["description"] != nil {
		t.Fatalf("description not cleared by null: %v", cnd.data(t)["description"])
	}
	// cover_short_id null clears cover.
	if rc := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{"cover_short_id": short}, csrfHeader(csrf), c); rc.status != 200 {
		t.Fatalf("set cover: %d %s", rc.status, rc.body)
	}
	clr := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{"cover_short_id": nil}, csrfHeader(csrf), c)
	assertStatus(t, "clear cover null", clr.status, 200, clr.body)
	if clr.data(t)["cover"] != nil {
		t.Fatalf("cover not cleared: %v", clr.data(t)["cover"])
	}
}

func TestShareLockoutRecoveryAndPagination(t *testing.T) {
	a := newAppWithConfig(t, func(c *config.Config) { c.ShareLockout = time.Second })
	c, csrf := a.setup(t, "admin")

	ra := a.do(t, "POST", "/api/v1/albums", map[string]any{
		"name": "Big Share", "description": "Visible after unlock",
	}, csrfHeader(csrf), c)
	assertStatus(t, "album create", ra.status, 201, ra.body)
	albumShort := ra.data(t)["short_id"].(string)
	albumID := ra.data(t)["id"].(string)

	// Seed 250 images in the album efficiently: upload one via API then clone
	// logical rows referencing the same blob (upload rate is 60/min/user).
	data := fixture(t, "jpeg_plain.jpg")
	up := a.upload(t, c, csrf, "base.jpg", data, map[string]string{"album_id": albumShort})
	assertStatus(t, "base upload", up.status, 201, up.body)
	ctx := context.Background()
	baseShort := up.data(t)["short_id"].(string)
	imgRow, err := a.db.Image.Query().Where(entimage.ShortIDEQ(baseShort)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	blobRow, err := a.db.Blob.Query().Where(blob.IDEQ(imgRow.BlobID)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < 250; i++ {
		short := fmt.Sprintf("s%09d", i)
		row, err := a.db.Image.Create().
			SetShortID(short).SetTitle(fmt.Sprintf("bulk-%d", i)).
			SetOriginalFilename("bulk.jpg").SetSlugFilename("bulk.jpg").
			SetVisibility("public").SetQuotaChargedBytes(0).
			SetOwnerID(imgRow.OwnerID).SetBlobID(blobRow.ID).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.db.AlbumImage.Create().SetAlbumID(albumID).SetImageID(row.ID).Save(ctx); err != nil {
			t.Fatal(err)
		}
	}

	rp := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": true, "password": "share-pass-1"},
	}, csrfHeader(csrf), c)
	assertStatus(t, "share config", rp.status, 200, rp.body)
	code := rp.data(t)["share_code"].(string)

	jar, _ := cookiejar.New(nil)
	shareClient := &http.Client{Jar: jar}
	for i := 0; i < 5; i++ {
		r := a.do(t, "POST", "/api/v1/shares/"+code+"/unlock", map[string]any{"password": "wrong"}, nil, shareClient)
		if r.status != 403 {
			t.Fatalf("wrong unlock %d status %d: %s", i, r.status, r.body)
		}
	}
	locked := a.do(t, "POST", "/api/v1/shares/"+code+"/unlock", map[string]any{"password": "share-pass-1"}, nil, shareClient)
	if locked.status != 429 || locked.errCode(t) != "SHARE_LOCKOUT" || locked.header.Get("Retry-After") == "" {
		t.Fatalf("lockout: %d %s headers=%v", locked.status, locked.body, locked.header)
	}
	time.Sleep(1200 * time.Millisecond)
	unlock := a.do(t, "POST", "/api/v1/shares/"+code+"/unlock", map[string]any{"password": "share-pass-1"}, nil, shareClient)
	assertStatus(t, "unlock after lockout expiry", unlock.status, 200, unlock.body)

	info := a.do(t, "GET", "/api/v1/shares/"+code, nil, nil, shareClient)
	assertStatus(t, "share info after unlock", info.status, 200, info.body)
	if info.data(t)["description"] != "Visible after unlock" {
		t.Fatalf("description missing after unlock: %v", info.data(t))
	}

	// Walk all 250 images with limit=40 cursor pagination: no duplicates/loss.
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		path := "/api/v1/shares/" + code + "/images?limit=40"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		r := a.do(t, "GET", path, nil, nil, shareClient)
		assertStatus(t, "share page", r.status, 200, r.body)
		if pages == 0 {
			meta := r.json(t)["meta"].(map[string]any)
			if int(meta["total"].(float64)) != 250 {
				t.Fatalf("share total = %v", meta["total"])
			}
		}
		for _, it := range r.dataList(t) {
			sid := it.(map[string]any)["short_id"].(string)
			if seen[sid] {
				t.Fatalf("duplicate image across pages: %s", sid)
			}
			seen[sid] = true
		}
		pages++
		meta := r.json(t)["meta"].(map[string]any)
		next, _ := meta["next_cursor"].(string)
		if meta["has_more"] != true || next == "" {
			break
		}
		cursor = next
		if pages > 10 {
			t.Fatal("pagination runaway")
		}
	}
	if len(seen) != 250 {
		t.Fatalf("share pagination saw %d unique, want 250", len(seen))
	}
	if pages != 7 { // 40*6 + 10
		t.Fatalf("share pages = %d, want 7", pages)
	}
}

func TestPaginationTotalsAndQueryBatch(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	ctx := context.Background()

	// Seed 105 images via API + DB clone; trash them all. Trash pages use
	// cursor and meta.total.
	up := a.upload(t, c, csrf, "bulk.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload", up.status, 201, up.body)
	baseShort := up.data(t)["short_id"].(string)
	imgRow, err := a.db.Image.Query().Where(entimage.ShortIDEQ(baseShort)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < 105; i++ {
		if _, err := a.db.Image.Create().
			SetShortID(fmt.Sprintf("t%09d", i)).SetTitle(fmt.Sprintf("trash-%d", i)).
			SetOriginalFilename("bulk.jpg").SetSlugFilename("bulk.jpg").
			SetVisibility("public").SetQuotaChargedBytes(0).
			SetOwnerID(imgRow.OwnerID).SetBlobID(imgRow.BlobID).Save(ctx); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	if _, err := a.db.Image.Update().SetDeletedAt(now).SetPurgeAfter(now.Add(48 * time.Hour)).Save(ctx); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		path := "/api/v1/trash/images?limit=40"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		r := a.do(t, "GET", path, nil, nil, c)
		assertStatus(t, "trash page", r.status, 200, r.body)
		meta := r.json(t)["meta"].(map[string]any)
		if int(meta["total"].(float64)) != 105 {
			t.Fatalf("trash total = %v", meta["total"])
		}
		for _, it := range r.dataList(t) {
			sid := it.(map[string]any)["short_id"].(string)
			if seen[sid] {
				t.Fatalf("trash duplicate %s", sid)
			}
			seen[sid] = true
		}
		pages++
		next, _ := meta["next_cursor"].(string)
		if meta["has_more"] != true || next == "" {
			break
		}
		cursor = next
	}
	if len(seen) != 105 || pages != 3 {
		t.Fatalf("trash pagination unique=%d pages=%d", len(seen), pages)
	}

	// Gallery total (restore all first? list deleted excluded -> total 0).
	gal := a.do(t, "GET", "/api/v1/images?limit=40", nil, nil, c)
	assertStatus(t, "gallery", gal.status, 200, gal.body)
	if int(gal.json(t)["meta"].(map[string]any)["total"].(float64)) != 0 {
		t.Fatalf("gallery total after trash = %v", gal.json(t)["meta"])
	}

	// Admin users >50 pagination.
	for i := 0; i < 55; i++ {
		if _, err := a.db.User.Create().
			SetUsername(fmt.Sprintf("bulkuser%02d", i)).
			SetEmail(fmt.Sprintf("bulk%02d@example.com", i)).
			SetPasswordHash("x").Save(ctx); err != nil {
			t.Fatal(err)
		}
	}
	userSeen := map[string]bool{}
	cursor = ""
	for pages = 0; ; pages++ {
		path := "/api/v1/admin/users"
		if cursor != "" {
			path += "?cursor=" + cursor
		}
		r := a.do(t, "GET", path, nil, nil, c)
		assertStatus(t, "users page", r.status, 200, r.body)
		for _, it := range r.dataList(t) {
			uid := it.(map[string]any)["id"].(string)
			if userSeen[uid] {
				t.Fatalf("user duplicate %s", uid)
			}
			userSeen[uid] = true
		}
		meta := r.json(t)["meta"].(map[string]any)
		next, _ := meta["next_cursor"].(string)
		if meta["has_more"] != true || next == "" {
			break
		}
		cursor = next
	}
	if len(userSeen) != 56 || pages != 1 {
		t.Fatalf("users pagination unique=%d pages=%d", len(userSeen), pages)
	}

	// Audit logs >50 pagination + batch username resolution.
	admin, err := a.db.User.Query().Where(user.RoleEQ("admin")).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 65; i++ {
		if _, err := a.db.AuditLog.Create().
			SetActorAuthType(auditlog.ActorAuthTypeSession).
			SetAction("test.bulk").
			SetActorID(admin.ID).Save(ctx); err != nil {
			t.Fatal(err)
		}
	}
	auditSeen := map[string]bool{}
	cursor = ""
	auditPages := 0
	sawUsername := false
	for {
		path := "/api/v1/admin/audit-logs?limit=25"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		r := a.do(t, "GET", path, nil, nil, c)
		assertStatus(t, "audit page", r.status, 200, r.body)
		for _, it := range r.dataList(t) {
			m := it.(map[string]any)
			id := m["id"].(string)
			if auditSeen[id] {
				t.Fatalf("audit duplicate %s", id)
			}
			auditSeen[id] = true
			if m["actor_username"] == "admin" {
				sawUsername = true
			}
		}
		auditPages++
		meta := r.json(t)["meta"].(map[string]any)
		next, _ := meta["next_cursor"].(string)
		if meta["has_more"] != true || next == "" {
			break
		}
		cursor = next
	}
	if len(auditSeen) < 65 || auditPages < 3 || !sawUsername {
		t.Fatalf("audit pagination unique=%d pages=%d username=%v", len(auditSeen), auditPages, sawUsername)
	}
}

func TestPolicyS3AddressingLockAndSingleDefault(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	ctx := context.Background()

	// Only policy cannot be deleted (LAST_POLICY).
	list := a.do(t, "GET", "/api/v1/admin/storage-policies", nil, nil, c)
	onlyID := list.dataList(t)[0].(map[string]any)["id"].(string)
	delOnly := a.do(t, "DELETE", "/api/v1/admin/storage-policies/"+onlyID, nil, csrfHeader(csrf), c)
	if delOnly.status != 409 || delOnly.errCode(t) != "LAST_POLICY" {
		t.Fatalf("delete last policy: %d %s", delOnly.status, delOnly.body)
	}

	// S3 referenced policy locks addressing fields but allows credential change.
	fake := newS3Fake(t)
	cp := a.do(t, "POST", "/api/v1/admin/storage-policies", map[string]any{
		"name": "fake-s3-lock", "driver_type": "s3", "is_default": true,
		"s3": map[string]any{
			"endpoint": fake.Endpoint(), "region": "auto", "bucket": fake.Bucket,
			"use_path_style": true, "access_key_id": "k", "secret_access_key": "s",
		},
	}, csrfHeader(csrf), c)
	assertStatus(t, "create s3 default", cp.status, 201, cp.body)
	polID := cp.data(t)["id"].(string)
	up := a.upload(t, c, csrf, "s3.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload s3", up.status, 201, up.body)
	for name, s3 := range map[string]map[string]any{
		"bucket":         {"batch": fake.Bucket + "2"},
		"endpoint":       {"endpoint": "http://127.0.0.1:1"},
		"base_path":      {"base_path": "moved"},
		"use_path_style": {"use_path_style": false},
	} {
		body := map[string]any{
			"name": "fake-s3-lock", "driver_type": "s3", "is_default": true,
			"s3": map[string]any{
				"endpoint": fake.Endpoint(), "region": "auto", "bucket": fake.Bucket,
				"use_path_style": true, "access_key_id": "k",
			},
		}
		inner := body["s3"].(map[string]any)
		for k, v := range s3 {
			if k == "batch" {
				inner["bucket"] = v
			} else {
				inner[k] = v
			}
		}
		r := a.do(t, "PATCH", "/api/v1/admin/storage-policies/"+polID, body, csrfHeader(csrf), c)
		if r.status != 409 || r.errCode(t) != "STILL_REFERENCED" {
			t.Fatalf("locked s3 %s: %d %s", name, r.status, r.body)
		}
	}
	// Credential change with same addressing succeeds.
	cred := a.do(t, "PATCH", "/api/v1/admin/storage-policies/"+polID, map[string]any{
		"name": "fake-s3-lock", "driver_type": "s3", "is_default": true,
		"s3": map[string]any{
			"endpoint": fake.Endpoint(), "region": "auto", "bucket": fake.Bucket,
			"use_path_style": true, "access_key_id": "k", "secret_access_key": "s2",
		},
	}, csrfHeader(csrf), c)
	assertStatus(t, "credential-only s3 update", cred.status, 200, cred.body)

	// Concurrent default policy creation leaves exactly one default and upload works.
	b := newApp(t)
	bc, bcsrf := b.setup(t, "admin")
	var wg sync.WaitGroup
	statuses := make(chan int, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := b.do(t, "POST", "/api/v1/admin/storage-policies", map[string]any{
				"name": fmt.Sprintf("default-%d", i), "driver_type": "local",
				"is_default": true, "local": map[string]any{"root": fmt.Sprintf("root-%d", i)},
			}, csrfHeader(bcsrf), bc)
			statuses <- r.status
		}(i)
	}
	wg.Wait()
	close(statuses)
	for s := range statuses {
		if s >= 500 || s == 0 {
			t.Fatalf("concurrent default policy status %d", s)
		}
		if s != 201 && s != 409 {
			t.Fatalf("unexpected concurrent policy status %d", s)
		}
	}
	n, err := b.db.StoragePolicy.Query().Where(storagepolicy.IsDefault(true)).Count(ctx)
	if err != nil || n != 1 {
		t.Fatalf("default policy count = %d err=%v", n, err)
	}
	bup := b.upload(t, bc, bcsrf, "after-defaults.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload after concurrent defaults", bup.status, 201, bup.body)
}

func TestMixedConcurrentLoadNoBusy(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	ctx := context.Background()

	// Seed one blob via API then create extra logical rows referencing it.
	up := a.upload(t, c, csrf, "load.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "seed", up.status, 201, up.body)
	baseShort := up.data(t)["short_id"].(string)
	imgRow, err := a.db.Image.Query().Where(entimage.ShortIDEQ(baseShort)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < 8; i++ {
		if _, err := a.db.Image.Create().
			SetShortID(fmt.Sprintf("d%09d", i)).SetTitle(fmt.Sprintf("del-%d", i)).
			SetOriginalFilename("load.jpg").SetSlugFilename("load.jpg").
			SetVisibility("public").SetQuotaChargedBytes(imgRow.QuotaChargedBytes).
			SetOwnerID(imgRow.OwnerID).SetBlobID(imgRow.BlobID).Save(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.db.Blob.Update().Where(blob.IDEQ(imgRow.BlobID)).SetRefCount(8).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.User.Update().Where(user.UsernameEQ("admin")).SetUsedBytes(8 * imgRow.QuotaChargedBytes).Save(ctx); err != nil {
		t.Fatal(err)
	}

	var failures atomic.Int64
	var wg sync.WaitGroup
	// 8 uploads (dedup same hash), 8 deletes, 8 list requests.
	for i := 0; i < 8; i++ {
		wg.Add(3)
		go func(i int) {
			defer wg.Done()
			r := a.upload(t, c, csrf, fmt.Sprintf("l%d.jpg", i), fixture(t, "jpeg_plain.jpg"), nil)
			if r.status >= 500 || strings.Contains(string(r.body), "SQLITE_BUSY") {
				failures.Add(1)
				t.Errorf("upload mixed status %d body=%s", r.status, r.body)
			}
		}(i)
		go func(i int) {
			defer wg.Done()
			short := fmt.Sprintf("d%09d", i)
			r := a.do(t, "DELETE", "/api/v1/images/"+short+"?permanent=true", nil, csrfHeader(csrf), c)
			if r.status >= 500 || strings.Contains(string(r.body), "SQLITE_BUSY") {
				failures.Add(1)
				t.Errorf("delete mixed status %d body=%s", r.status, r.body)
			}
		}(i)
		go func() {
			defer wg.Done()
			r := a.do(t, "GET", "/api/v1/images?limit=20", nil, nil, c)
			if r.status != 200 || strings.Contains(string(r.body), "SQLITE_BUSY") {
				failures.Add(1)
				t.Errorf("list mixed status %d body=%s", r.status, r.body)
			}
		}()
	}
	wg.Wait()
	if failures.Load() > 0 {
		t.Fatalf("mixed concurrent load had %d failures", failures.Load())
	}

	// Invariants: ref_count matches image count; used_bytes matches sum.
	blobs, err := a.db.Blob.Query().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range blobs {
		cnt, err := a.db.Image.Query().Where(entimage.BlobIDEQ(b.ID)).Count(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if b.RefCount != cnt {
			t.Fatalf("blob %s ref_count=%d imageCount=%d", b.ID, b.RefCount, cnt)
		}
	}
	admin, err := a.db.User.Query().Where(user.UsernameEQ("admin")).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	imgs, err := a.db.Image.Query().Where(entimage.OwnerIDEQ(admin.ID)).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, im := range imgs {
		sum += im.QuotaChargedBytes
	}
	if admin.UsedBytes != sum {
		t.Fatalf("used_bytes=%d sum=%d", admin.UsedBytes, sum)
	}
}

func TestUploadTempCleanupAndLargeConcurrency(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	base := fixture(t, "jpeg_plain.jpg")
	const n = 10
	statuses := make(chan int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			padded := withJPEGComment(base, bytes.Repeat([]byte{byte('a' + i)}, 512*1024))
			r := a.upload(t, c, csrf, fmt.Sprintf("big%d.jpg", i), padded, nil)
			statuses <- r.status
		}(i)
	}
	wg.Wait()
	close(statuses)
	for s := range statuses {
		if s != 201 {
			t.Fatalf("large concurrent upload status %d", s)
		}
	}
	tempLeft := 0
	_ = filepathWalk(a, func(path string) bool {
		if strings.HasPrefix(filepath.Base(path), ".upload-") {
			tempLeft++
		}
		return false
	})
	if tempLeft != 0 {
		t.Fatalf("upload temp files left behind: %d", tempLeft)
	}
	if blobs := allBlobs(a); len(blobs) != n {
		t.Fatalf("large uploads blobs = %d want %d", len(blobs), n)
	}
	// A failing upload also leaves no temp file.
	bad := a.upload(t, c, csrf, "bad.jpg", fixture(t, "disguised_svg.jpg"), nil)
	assertStatus(t, "bad upload", bad.status, 415, bad.body)
	tempLeft = 0
	_ = filepathWalk(a, func(path string) bool {
		if strings.HasPrefix(filepath.Base(path), ".upload-") {
			tempLeft++
		}
		return false
	})
	if tempLeft != 0 {
		t.Fatalf("failed upload temp files left behind: %d", tempLeft)
	}
}

// withJPEGComment inserts a COM segment before SOS so each payload has a
// distinct SHA while remaining a valid decodable JPEG (the sanitizer removes
// COM segments from the kept original).
func withJPEGComment(jpeg, comment []byte) []byte {
	idx := bytes.Index(jpeg, []byte{0xFF, 0xDA})
	if idx < 0 {
		return jpeg
	}
	if len(comment) > 65533 {
		comment = comment[:65533]
	}
	seg := make([]byte, 0, len(comment)+4)
	seg = append(seg, 0xFF, 0xFE, 0, 0)
	binary.BigEndian.PutUint16(seg[2:4], uint16(len(comment)+2))
	seg = append(seg, comment...)
	out := make([]byte, 0, len(jpeg)+len(seg))
	out = append(out, jpeg[:idx]...)
	out = append(out, seg...)
	out = append(out, jpeg[idx:]...)
	return out
}
