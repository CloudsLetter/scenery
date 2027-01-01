package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"
	"time"

	"scenery/server/test/s3fake"
)

func newS3Fake(t *testing.T) *s3fake.Server {
	t.Helper()
	f := s3fake.New(t)
	t.Cleanup(f.Close)
	return f
}

// TestAlbumShareDeliveryFlow exercises the full album → share → delivery path.
func TestAlbumShareDeliveryFlow(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	up1 := a.upload(t, c, csrf, "public-one.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload public", up1.status, 201, up1.body)
	imgPublic := up1.data(t)
	shortPublic := imgPublic["short_id"].(string)

	up2 := a.upload(t, c, csrf, "private-two.jpg", fixture(t, "jpeg_gps.jpg"), map[string]string{"visibility": "private"})
	assertStatus(t, "upload private", up2.status, 201, up2.body)
	imgPrivate := up2.data(t)
	shortPrivate := imgPrivate["short_id"].(string)

	// Create album.
	rc := a.do(t, "POST", "/api/v1/albums", map[string]any{
		"name": "Trip", "description": "Summer", "visibility": "private",
	}, csrfHeader(csrf), c)
	assertStatus(t, "create album", rc.status, 201, rc.body)
	album := rc.data(t)
	albumShort := album["short_id"].(string)
	if album["name"] != "Trip" || album["image_count"].(float64) != 0 {
		t.Fatalf("album create: %v", album)
	}

	// Assign images to album.
	rb := a.do(t, "POST", "/api/v1/images/batch", map[string]any{
		"action": "assign_album", "short_ids": []string{shortPublic, shortPrivate}, "album_id": albumShort,
	}, csrfHeader(csrf), c)
	assertStatus(t, "assign", rb.status, 200, rb.body)
	if rb.data(t)["processed"].(float64) != 2 {
		t.Fatalf("assign result: %v", rb.data(t))
	}

	// Set cover + share with password.
	rp := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"cover_short_id": shortPublic,
		"share": map[string]any{
			"enabled": true, "password": "share-pass-1",
			"expires_at": time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		},
	}, csrfHeader(csrf), c)
	assertStatus(t, "album patch", rp.status, 200, rp.body)
	patched := rp.data(t)
	shareCode, _ := patched["share_code"].(string)
	if shareCode == "" || patched["share_protected"] != true {
		t.Fatalf("share not configured: %v", patched)
	}
	if patched["cover"] == nil {
		t.Fatalf("cover not set: %v", patched)
	}
	patchedCover := patched["cover"].(map[string]any)
	if u, _ := patchedCover["thumb_url"].(string); u == "" {
		t.Fatalf("cover thumb_url empty in patch response: %v", patchedCover)
	}

	// Album detail must expose the cover thumbnail URL as well.
	rg := a.do(t, "GET", "/api/v1/albums/"+albumShort, nil, nil, c)
	assertStatus(t, "album get", rg.status, 200, rg.body)
	cover, ok := rg.data(t)["cover"].(map[string]any)
	if !ok {
		t.Fatalf("album detail cover missing: %v", rg.data(t))
	}
	thumbURL, _ := cover["thumb_url"].(string)
	if thumbURL == "" {
		t.Fatalf("album detail cover thumb_url empty: %v", cover)
	}
	thumb := a.do(t, "GET", thumbURL, nil, nil, c)
	assertStatus(t, "cover thumb", thumb.status, 200, thumb.body)

	// Album listing & image listing.
	rl := a.do(t, "GET", "/api/v1/albums", nil, nil, c)
	if len(rl.dataList(t)) != 1 {
		t.Fatalf("album list: %d", len(rl.dataList(t)))
	}
	ri := a.do(t, "GET", "/api/v1/albums/"+albumShort+"/images", nil, nil, c)
	if len(ri.dataList(t)) != 2 {
		t.Fatalf("album images: %d", len(ri.dataList(t)))
	}

	// Share metadata is anonymous-friendly and locked.
	jar, _ := cookiejar.New(nil)
	shareClient := &http.Client{Jar: jar}
	info := a.do(t, "GET", "/api/v1/shares/"+shareCode, nil, nil, shareClient)
	assertStatus(t, "share info", info.status, 200, info.body)
	if info.data(t)["locked"] != true || info.data(t)["requires_password"] != true {
		t.Fatalf("share info: %v", info.data(t))
	}
	denied := a.do(t, "GET", "/api/v1/shares/"+shareCode+"/images", nil, nil, shareClient)
	assertStatus(t, "share images locked", denied.status, 403, denied.body)

	// Wrong password: lockout after 5 failures.
	for i := 0; i < 5; i++ {
		bad := a.do(t, "POST", "/api/v1/shares/"+shareCode+"/unlock", map[string]any{"password": "wrong"}, nil, shareClient)
		if i < 4 {
			assertStatus(t, "wrong unlock", bad.status, 403, bad.body)
		}
	}
	locked := a.do(t, "POST", "/api/v1/shares/"+shareCode+"/unlock", map[string]any{"password": "share-pass-1"}, nil, shareClient)
	assertStatus(t, "lockout", locked.status, 429, locked.body)
	if locked.errCode(t) != "SHARE_LOCKOUT" {
		t.Fatalf("lockout code: %s", locked.errCode(t))
	}

	// Disable and re-enable the share to obtain a fresh code (lockout is
	// keyed by code|IP) and verify the successful unlock path.
	off := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": false},
	}, csrfHeader(csrf), c)
	assertStatus(t, "disable share", off.status, 200, off.body)
	rp2 := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": true, "password": "share-pass-1"},
	}, csrfHeader(csrf), c)
	assertStatus(t, "album patch 2", rp2.status, 200, rp2.body)
	shareCode2 := rp2.data(t)["share_code"].(string)

	unlock := a.do(t, "POST", "/api/v1/shares/"+shareCode2+"/unlock", map[string]any{"password": "share-pass-1"}, nil, shareClient)
	assertStatus(t, "unlock ok", unlock.status, 200, unlock.body)
	open := a.do(t, "GET", "/api/v1/shares/"+shareCode2+"/images", nil, nil, shareClient)
	assertStatus(t, "share images open", open.status, 200, open.body)
	if len(open.dataList(t)) != 2 {
		t.Fatalf("share images count: %d", len(open.dataList(t)))
	}

	// Delivery: public image anonymous with security headers + short revalidating cache.
	pub := a.do(t, "GET", "/i/"+shortPublic+"/public-one.jpg", nil, nil, nil)
	assertStatus(t, "deliver public", pub.status, 200, pub.body)
	if pub.header.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(pub.header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("security headers missing: %v", pub.header)
	}
	cc := pub.header.Get("Cache-Control")
	if !strings.Contains(cc, "max-age=300") || !strings.Contains(cc, "must-revalidate") || strings.Contains(cc, "immutable") {
		t.Fatalf("public cache-control: %q", cc)
	}
	etag := pub.header.Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	notMod := a.do(t, "GET", "/i/"+shortPublic+"/public-one.jpg", nil, map[string]string{"If-None-Match": etag}, nil)
	if notMod.status != http.StatusNotModified {
		t.Fatalf("etag revalidation: %d", notMod.status)
	}

	// Private image: anonymous 404, owner session 200, share cookie 200.
	anonPrivate := a.do(t, "GET", "/api/v1/images/"+shortPrivate, nil, nil, nil)
	assertStatus(t, "anon api private", anonPrivate.status, 401, anonPrivate.body)
	anonDeliver := a.do(t, "GET", "/i/"+shortPrivate+"/private-two.jpg", nil, nil, nil)
	assertStatus(t, "anon deliver private", anonDeliver.status, 404, anonDeliver.body)
	ownerDeliver := a.do(t, "GET", "/i/"+shortPrivate+"/private-two.jpg", nil, nil, c)
	assertStatus(t, "owner deliver private", ownerDeliver.status, 200, ownerDeliver.body)
	shareDeliver := a.do(t, "GET", "/i/"+shortPrivate+"/private-two.jpg", nil, nil, shareClient)
	assertStatus(t, "share deliver private", shareDeliver.status, 200, shareDeliver.body)

	// Signed URL for private delivery; tampering is rejected.
	sign := a.do(t, "POST", "/api/v1/images/"+shortPrivate+"/sign", map[string]any{"variant": "thumb", "ttl_minutes": 5}, csrfHeader(csrf), c)
	assertStatus(t, "sign", sign.status, 200, sign.body)
	signedURL := sign.data(t)["url"].(string)
	signedPath := strings.TrimPrefix(signedURL, "http://test.local")
	signed := a.do(t, "GET", signedPath, nil, nil, nil)
	assertStatus(t, "signed deliver", signed.status, 200, signed.body)
	tampered := a.do(t, "GET", signedPath+"x", nil, nil, nil)
	assertStatus(t, "tampered deliver", tampered.status, 404, tampered.body)

	// Unprotected share makes its private image readable anonymously.
	rp3 := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": true, "password": ""},
	}, csrfHeader(csrf), c)
	assertStatus(t, "public share", rp3.status, 200, rp3.body)
	pubShareCode := rp3.data(t)["share_code"].(string)
	pubInfo := a.do(t, "GET", "/api/v1/shares/"+pubShareCode, nil, nil, nil)
	if pubInfo.data(t)["locked"] != false {
		t.Fatalf("public share locked: %v", pubInfo.data(t))
	}
	anonAfterShare := a.do(t, "GET", "/i/"+shortPrivate+"/private-two.jpg", nil, nil, nil)
	assertStatus(t, "anon deliver after public share", anonAfterShare.status, 200, anonAfterShare.body)

	// Delete album (images survive).
	rd := a.do(t, "DELETE", "/api/v1/albums/"+albumShort, nil, csrfHeader(csrf), c)
	assertStatus(t, "delete album", rd.status, 204, rd.body)
	still := a.do(t, "GET", "/api/v1/images/"+shortPublic, nil, nil, c)
	assertStatus(t, "image survives album delete", still.status, 200, still.body)
}

// TestTokensAndAdminEndpoints covers token management, settings, users,
// storage policies, audit search and bearer scope restrictions.
func TestTokensAndAdminEndpoints(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	// Tokens: create, list, validation, revoke.
	bad := a.do(t, "POST", "/api/v1/tokens", map[string]any{"name": "", "scopes": []string{"images:read"}}, csrfHeader(csrf), c)
	assertStatus(t, "bad token", bad.status, 400, bad.body)

	rt := a.do(t, "POST", "/api/v1/tokens", map[string]any{
		"name": "reader", "scopes": []string{"images:read", "albums:read"},
	}, csrfHeader(csrf), c)
	assertStatus(t, "create token", rt.status, 201, rt.body)
	plain := rt.data(t)["plain_token"].(string)
	tokID := rt.data(t)["token"].(map[string]any)["id"].(string)
	if !strings.HasPrefix(plain, "scn_live_") {
		t.Fatalf("token prefix: %q", plain)
	}

	lt := a.do(t, "GET", "/api/v1/tokens", nil, nil, c)
	if len(lt.dataList(t)) != 1 {
		t.Fatalf("token list: %d", len(lt.dataList(t)))
	}
	// A token cannot manage tokens.
	withTok := map[string]string{"Authorization": "Bearer " + plain}
	badTok := a.do(t, "GET", "/api/v1/tokens", nil, withTok, nil)
	if badTok.status != 403 {
		t.Fatalf("token list tokens: %d", badTok.status)
	}
	// Token reads images (allowed) but cannot write (scope missing).
	okRead := a.do(t, "GET", "/api/v1/images", nil, withTok, nil)
	assertStatus(t, "token read images", okRead.status, 200, okRead.body)
	denyWrite := a.uploadAuth(t, a.ts.Client(), "", "x.jpg", fixture(t, "jpeg_plain.jpg"), nil, "Bearer "+plain)
	if denyWrite.status != 403 || denyWrite.errCode(t) != "SCOPE_REQUIRED" {
		t.Fatalf("token write images: %d %s", denyWrite.status, denyWrite.body)
	}
	// Revoke.
	rv := a.do(t, "DELETE", "/api/v1/tokens/"+tokID, nil, csrfHeader(csrf), c)
	assertStatus(t, "revoke", rv.status, 204, rv.body)
	rv2 := a.do(t, "DELETE", "/api/v1/tokens/"+tokID, nil, csrfHeader(csrf), c)
	assertStatus(t, "revoke again", rv2.status, 404, rv2.body)
	// Member cannot use admin scope.
	settingsSet(t, a, "registration_enabled", true)
	memberC, memberCSRF := a.register(t, "carol")
	memberTok := a.do(t, "POST", "/api/v1/tokens", map[string]any{
		"name": "admin-attempt", "scopes": []string{"admin"},
	}, csrfHeader(memberCSRF), memberC)
	assertStatus(t, "member admin scope", memberTok.status, 403, memberTok.body)

	// Admin settings get/update + validation.
	gs := a.do(t, "GET", "/api/v1/admin/settings", nil, nil, c)
	assertStatus(t, "get settings", gs.status, 200, gs.body)
	up := a.do(t, "PATCH", "/api/v1/admin/settings", map[string]any{
		"site_name": "New Site", "registration_enabled": true,
		"trash_retention_days": 14, "webp_quality": 70,
		"avif_enabled": false, "keep_original": true,
	}, csrfHeader(csrf), c)
	assertStatus(t, "update settings", up.status, 200, up.body)
	if up.data(t)["site_name"] != "New Site" || up.data(t)["webp_quality"].(float64) != 70 {
		t.Fatalf("settings after update: %v", up.data(t))
	}
	badSet := a.do(t, "PATCH", "/api/v1/admin/settings", map[string]any{"webp_quality": 5}, csrfHeader(csrf), c)
	assertStatus(t, "bad settings", badSet.status, 400, badSet.body)

	// Admin users list/update; last-admin guard; member blocked from admin.
	users := a.do(t, "GET", "/api/v1/admin/users", nil, nil, c)
	assertStatus(t, "list users", users.status, 200, users.body)
	ulist := users.dataList(t)
	if len(ulist) != 2 {
		t.Fatalf("users count: %d", len(ulist))
	}
	var adminID, memberID string
	for _, u := range ulist {
		um := u.(map[string]any)
		if um["role"] == "admin" {
			adminID = um["id"].(string)
		} else {
			memberID = um["id"].(string)
		}
	}
	memberAdmin := a.do(t, "GET", "/api/v1/admin/users", nil, nil, memberC)
	assertStatus(t, "member admin denied", memberAdmin.status, 403, memberAdmin.body)
	quotaPatch := a.do(t, "PATCH", "/api/v1/admin/users/"+memberID, map[string]any{
		"quota_bytes": 1 << 20, "status": "disabled",
	}, csrfHeader(csrf), c)
	assertStatus(t, "update user", quotaPatch.status, 200, quotaPatch.body)
	if quotaPatch.data(t)["status"] != "disabled" || int64(quotaPatch.data(t)["quota_bytes"].(float64)) != 1<<20 {
		t.Fatalf("user after update: %v", quotaPatch.data(t))
	}
	demote := a.do(t, "PATCH", "/api/v1/admin/users/"+adminID, map[string]any{"role": "member"}, csrfHeader(csrf), c)
	assertStatus(t, "last admin guard", demote.status, 409, demote.body)
	disableSelf := a.do(t, "PATCH", "/api/v1/admin/users/"+adminID, map[string]any{"status": "disabled"}, csrfHeader(csrf), c)
	assertStatus(t, "self disable guard", disableSelf.status, 409, disableSelf.body)

	// Storage policies: default listed, local test ok, create/update/delete,
	// secret never echoed, referenced policy cannot be deleted.
	lp := a.do(t, "GET", "/api/v1/admin/storage-policies", nil, nil, c)
	assertStatus(t, "list policies", lp.status, 200, lp.body)
	plist := lp.dataList(t)
	if len(plist) != 1 {
		t.Fatalf("policies: %d", len(plist))
	}
	defID := plist[0].(map[string]any)["id"].(string)
	tp := a.do(t, "POST", "/api/v1/admin/storage-policies/"+defID+"/test", nil, csrfHeader(csrf), c)
	assertStatus(t, "test local policy", tp.status, 200, tp.body)
	if tp.data(t)["ok"] != true {
		t.Fatalf("local health: %v", tp.data(t))
	}

	// Create an s3 policy pointing at an unreachable endpoint: validated and
	// secret masked, connectivity false.
	cp := a.do(t, "POST", "/api/v1/admin/storage-policies", map[string]any{
		"name": "remote", "driver_type": "s3", "is_default": false,
		"s3": map[string]any{
			"endpoint": "http://127.0.0.1:1", "region": "auto", "bucket": "b",
			"use_path_style": true, "access_key_id": "ak", "secret_access_key": "super-secret",
		},
	}, csrfHeader(csrf), c)
	assertStatus(t, "create s3 policy", cp.status, 201, cp.body)
	cpd := cp.data(t)
	if strings.Contains(string(cp.body), "super-secret") {
		t.Fatal("secret leaked in policy response")
	}
	polID := cpd["id"].(string)
	if cpd["s3"].(map[string]any)["has_secret"] != true {
		t.Fatalf("s3 masked dto: %v", cpd)
	}
	tp2 := a.do(t, "POST", "/api/v1/admin/storage-policies/"+polID+"/test", nil, csrfHeader(csrf), c)
	assertStatus(t, "test bad policy", tp2.status, 200, tp2.body)
	if tp2.data(t)["ok"] != false {
		t.Fatalf("unreachable policy reported ok: %v", tp2.data(t))
	}
	upd := a.do(t, "PATCH", "/api/v1/admin/storage-policies/"+polID, map[string]any{
		"name": "remote-2", "driver_type": "s3", "is_default": false,
		"s3": map[string]any{
			"endpoint": "http://127.0.0.1:1", "region": "auto", "bucket": "b2",
			"use_path_style": true, "access_key_id": "ak",
		},
	}, csrfHeader(csrf), c)
	assertStatus(t, "update policy keeps secret", upd.status, 200, upd.body)
	if strings.Contains(string(upd.body), "super-secret") {
		t.Fatal("secret leaked on update")
	}
	// A policy used by a blob cannot be deleted.
	refUp := a.upload(t, c, csrf, "x.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload for ref", refUp.status, 201, refUp.body)
	delDef := a.do(t, "DELETE", "/api/v1/admin/storage-policies/"+defID, nil, csrfHeader(csrf), c)
	assertStatus(t, "delete referenced policy", delDef.status, 409, delDef.body)
	delS3 := a.do(t, "DELETE", "/api/v1/admin/storage-policies/"+polID, nil, csrfHeader(csrf), c)
	assertStatus(t, "delete unused policy", delS3.status, 204, delS3.body)

	// Audit log search filters.
	al := a.do(t, "GET", "/api/v1/admin/audit-logs?limit=200", nil, nil, c)
	assertStatus(t, "audit logs", al.status, 200, al.body)
	if len(al.dataList(t)) == 0 {
		t.Fatal("audit list empty")
	}
	filtered := a.do(t, "GET", "/api/v1/admin/audit-logs?action=image.upload", nil, nil, c)
	assertStatus(t, "audit filtered", filtered.status, 200, filtered.body)
	for _, row := range filtered.dataList(t) {
		if row.(map[string]any)["action"] != "image.upload" {
			t.Fatalf("audit filter mismatch: %v", row)
		}
	}
}

// TestS3PolicyEndToEnd wires a real policy row to the in-process S3 wire
// server, uploads through it, and serves bytes back through delivery.
func TestS3PolicyEndToEnd(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	fake := newS3Fake(t)

	cp := a.do(t, "POST", "/api/v1/admin/storage-policies", map[string]any{
		"name": "fake-s3", "driver_type": "s3", "is_default": true,
		"s3": map[string]any{
			"endpoint": fake.Endpoint(), "region": "auto", "bucket": fake.Bucket,
			"use_path_style": true, "access_key_id": "k", "secret_access_key": "s",
		},
	}, csrfHeader(csrf), c)
	assertStatus(t, "create s3 default", cp.status, 201, cp.body)
	polID := cp.data(t)["id"].(string)
	tp := a.do(t, "POST", "/api/v1/admin/storage-policies/"+polID+"/test", nil, csrfHeader(csrf), c)
	assertStatus(t, "s3 test", tp.status, 200, tp.body)
	if tp.data(t)["ok"] != true {
		t.Fatalf("s3 health: %v", tp.data(t))
	}

	up := a.upload(t, c, csrf, "s3.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload to s3", up.status, 201, up.body)
	short := up.data(t)["short_id"].(string)
	del := a.do(t, "GET", "/i/"+short+"/s3.jpg", nil, nil, nil)
	assertStatus(t, "deliver from s3", del.status, 200, del.body)
	if len(del.body) == 0 {
		t.Fatal("empty s3 delivery")
	}
	// Permanently delete reclaims from the bucket.
	purge := a.do(t, "DELETE", "/api/v1/images/"+short+"?permanent=true", nil, csrfHeader(csrf), c)
	assertStatus(t, "purge s3", purge.status, 204, purge.body)
}

// TestConcurrentUploadsSameBytes verifies physical dedup + quota + refcount
// invariants under concurrent uploads (SQLite single writer, no BUSY leaks).
func TestConcurrentUploadsSameBytes(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	data := fixture(t, "jpeg_plain.jpg")

	const n = 8
	var wg sync.WaitGroup
	type upResult struct {
		status int
		short  string
		slug   string
	}
	results := make(chan upResult, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := a.upload(t, c, csrf, fmt.Sprintf("c%d.jpg", i), data, nil)
			res := upResult{status: r.status}
			if r.status == 201 {
				d := r.data(t)
				res.short, _ = d["short_id"].(string)
				res.slug, _ = d["slug_filename"].(string)
			}
			results <- res
		}(i)
	}
	wg.Wait()
	close(results)
	var first upResult
	count := 0
	for r := range results {
		if r.status != 201 {
			t.Fatalf("concurrent upload status %d", r.status)
		}
		count++
		if first.short == "" {
			first = r
		}
	}
	if count != n {
		t.Fatalf("concurrent upload count %d", count)
	}
	blobs := allBlobs(a)
	if len(blobs) != 1 || blobs[0].RefCount != n {
		t.Fatalf("dedup invariant: blobs=%d refs=%v", len(blobs), blobs)
	}
	rows, err := a.db.User.Query().All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var charged int64
	for _, u := range rows {
		charged += u.UsedBytes
	}
	if charged != blobs[0].SizeBytes*int64(n) {
		t.Fatalf("quota invariant: charged=%d want %d", charged, blobs[0].SizeBytes*int64(n))
	}
	// Physical objects for every variant must still exist and /i must serve
	// non-empty bytes (regression: concurrent compensation deleted shared keys).
	var objectPath string
	if err := filepathWalk(a, func(path string) bool {
		if strings.Contains(path, blobs[0].Sha256) && strings.HasSuffix(path, "_primary.webp") {
			objectPath = path
			return true
		}
		return false
	}); err != nil {
		t.Fatal(err)
	}
	if objectPath == "" {
		t.Fatal("primary object file missing from data dir")
	}
	del := a.do(t, "GET", "/i/"+first.short+"/"+first.slug, nil, nil, nil)
	assertStatus(t, "deliver concurrent image", del.status, 200, del.body)
	if len(del.body) == 0 {
		t.Fatal("concurrent image delivery returned empty body")
	}
}
