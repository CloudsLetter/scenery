package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"scenery/server/ent/album"
)

// A browser holding a long-lived session cookie must still be able to sign in
// again from /login without a CSRF header, and /auth/me must hand back the
// current session's CSRF token so a new tab can recover it.
func TestLoginWithExistingSessionAndMeCSRF(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	// Re-login with the old session cookie but no X-CSRF-Token header.
	relogin := a.do(t, "POST", "/api/v1/auth/login", map[string]any{
		"identifier": "admin@example.com", "password": "password-12345",
	}, nil, c)
	assertStatus(t, "re-login without csrf", relogin.status, 200, relogin.body)

	// /auth/me returns csrf_token for the active session.
	me := a.do(t, "GET", "/api/v1/auth/me", nil, nil, c)
	assertStatus(t, "me", me.status, 200, me.body)
	got, _ := me.data(t)["csrf_token"].(string)
	if got == "" {
		t.Fatalf("me missing csrf_token: %s", me.body)
	}

	// CSRF still protects state-changing requests (logout without header).
	noCSRF := a.do(t, "POST", "/api/v1/auth/logout", nil, nil, c)
	if noCSRF.status != 403 || noCSRF.errCode(t) != "CSRF_FAILED" {
		t.Fatalf("logout without csrf: %d %s", noCSRF.status, noCSRF.body)
	}
	withCSRF := a.do(t, "POST", "/api/v1/auth/logout", nil, csrfHeader(got), c)
	assertStatus(t, "logout with csrf from me", withCSRF.status, 200, withCSRF.body)

	// Session user token on /me still works with csrf; old csrf variable unused.
	_ = csrf
}

func TestEmailNormalizedLowercase(t *testing.T) {
	a := newApp(t)
	a.setup(t, "admin")
	settingsSet(t, a, "registration_enabled", true)
	c := a.client(t)
	reg := a.do(t, "POST", "/api/v1/auth/register", map[string]any{
		"username": "dave", "email": "Dave@Example.COM", "password": "password-12345",
	}, nil, c)
	assertStatus(t, "register mixed-case email", reg.status, 201, reg.body)
	if reg.data(t)["user"].(map[string]any)["email"] != "dave@example.com" {
		t.Fatalf("email not lowercased: %v", reg.data(t))
	}
	login := a.do(t, "POST", "/api/v1/auth/login", map[string]any{
		"identifier": "dave@example.com", "password": "password-12345",
	}, nil, a.client(t))
	assertStatus(t, "login lowercase", login.status, 200, login.body)
}

// createToken issues an API token through the admin session.
func (a *app) createToken(t *testing.T, c *http.Client, csrf string, scopes []string) string {
	t.Helper()
	r := a.do(t, "POST", "/api/v1/tokens", map[string]any{
		"name": "regression", "scopes": scopes,
	}, csrfHeader(csrf), c)
	assertStatus(t, "create token", r.status, 201, r.body)
	return r.data(t)["plain_token"].(string)
}

func (a *app) deliver(shortID, slug string, auth string) resp {
	req, _ := http.NewRequest("GET", a.ts.URL+"/i/"+shortID+"/"+slug+"?v=webp", nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := a.ts.Client().Do(req)
	if err != nil {
		return resp{status: 0}
	}
	defer res.Body.Close()
	return resp{status: res.StatusCode}
}

// Private delivery must enforce token scopes and share expiry.
func TestPrivateDeliveryScopeAndShareExpiry(t *testing.T) {
	a := newApp(t)
	adminClient, adminCSRF := a.setup(t, "admin")

	// Admin private image.
	upAdmin := a.upload(t, adminClient, adminCSRF, "admin-private.jpg", fixture(t, "jpeg_gps.jpg"), map[string]string{"visibility": "private"})
	assertStatus(t, "admin upload", upAdmin.status, 201, upAdmin.body)
	imgA := upAdmin.data(t)
	shortA, slugA := imgA["short_id"].(string), imgA["slug_filename"].(string)

	// A write-only token cannot read the private original.
	writeTok := a.createToken(t, adminClient, adminCSRF, []string{"images:write"})
	if r := a.deliver(shortA, slugA, "Bearer "+writeTok); r.status != 404 {
		t.Fatalf("write-only token private delivery: %d", r.status)
	}
	readTok := a.createToken(t, adminClient, adminCSRF, []string{"images:read"})
	if r := a.deliver(shortA, slugA, "Bearer "+readTok); r.status != 200 {
		t.Fatalf("read token private delivery: %d", r.status)
	}

	// Member private image: admin's images:read token (no admin scope) is denied.
	settingsSet(t, a, "registration_enabled", true)
	memberClient, memberCSRF := a.register(t, "erin")
	upMember := a.upload(t, memberClient, memberCSRF, "member-private.jpg", fixture(t, "jpeg_orient6.jpg"), map[string]string{"visibility": "private"})
	assertStatus(t, "member upload", upMember.status, 201, upMember.body)
	imgM := upMember.data(t)
	shortM, slugM := imgM["short_id"].(string), imgM["slug_filename"].(string)
	if r := a.deliver(shortM, slugM, "Bearer "+readTok); r.status != 404 {
		t.Fatalf("non-admin scoped token cross-owner: %d", r.status)
	}
	if r := a.deliver(shortM, slugM, "Bearer "+adminClientAuth(t, a, adminClient, adminCSRF, []string{"images:read", "admin"})); r.status != 200 {
		t.Fatalf("admin-scoped token cross-owner: %d", r.status)
	}

	// Share expiry: unprotected album share grants access until expiry.
	rc := a.do(t, "POST", "/api/v1/albums", map[string]any{
		"name": "Share", "visibility": "public",
	}, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "album", rc.status, 201, rc.body)
	albumShort := rc.data(t)["short_id"].(string)
	albumID := rc.data(t)["id"].(string)
	rb := a.do(t, "POST", "/api/v1/images/batch", map[string]any{
		"action": "assign_album", "short_ids": []string{shortA}, "album_id": albumShort,
	}, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "assign", rb.status, 200, rb.body)
	rp := a.do(t, "PATCH", "/api/v1/albums/"+albumShort, map[string]any{
		"share": map[string]any{"enabled": true},
	}, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "share", rp.status, 200, rp.body)

	if r := a.deliver(shortA, slugA, ""); r.status != 200 {
		t.Fatalf("shared private image before expiry: %d", r.status)
	}
	past := time.Now().UTC().Add(-time.Hour)
	if _, err := a.db.Album.Update().Where(album.IDEQ(albumID)).SetShareExpiresAt(past).Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := a.deliver(shortA, slugA, ""); r.status != 404 {
		t.Fatalf("expired share private image: %d, want 404", r.status)
	}
}

func adminClientAuth(t *testing.T, a *app, c *http.Client, csrf string, scopes []string) string {
	t.Helper()
	return a.createToken(t, c, csrf, scopes)
}

// Admin policy validation, default-policy guard and list search/pagination.
func TestAdminPolicyAndPagination(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	// S3 policy missing secret must return a structured 400, not empty 200.
	badS3 := a.do(t, "POST", "/api/v1/admin/storage-policies", map[string]any{
		"name": "bad-s3", "driver_type": "s3",
		"s3": map[string]any{"endpoint": "http://127.0.0.1:9000", "bucket": "b", "access_key_id": "a"},
	}, csrfHeader(csrf), c)
	if badS3.status != 400 || badS3.errCode(t) != "VALIDATION_FAILED" {
		t.Fatalf("s3 missing secret: %d %s", badS3.status, badS3.body)
	}

	// Local root escaping the data dir is rejected.
	trav := a.do(t, "POST", "/api/v1/admin/storage-policies", map[string]any{
		"name": "trav", "driver_type": "local", "local": map[string]any{"root": "../escape"},
	}, csrfHeader(csrf), c)
	if trav.status != 400 {
		t.Fatalf("local root traversal: %d %s", trav.status, trav.body)
	}

	// Distinct local roots are accepted; the default cannot be unset while it
	// is the only default.
	pol := a.do(t, "POST", "/api/v1/admin/storage-policies", map[string]any{
		"name": "local-two", "driver_type": "local", "local": map[string]any{"root": "uploads-two"},
	}, csrfHeader(csrf), c)
	assertStatus(t, "create local policy", pol.status, 201, pol.body)
	if pol.data(t)["local"].(map[string]any)["root"] != "uploads-two" {
		t.Fatalf("local root not persisted: %v", pol.data(t))
	}
	list := a.do(t, "GET", "/api/v1/admin/storage-policies", nil, nil, c)
	var defID string
	for _, it := range list.dataList(t) {
		m := it.(map[string]any)
		if m["is_default"] == true {
			defID = m["id"].(string)
		}
	}
	if defID == "" {
		t.Fatal("no default policy")
	}
	unset := a.do(t, "PATCH", "/api/v1/admin/storage-policies/"+defID, map[string]any{
		"name": "Default", "driver_type": "local", "is_default": false,
		"local": map[string]any{"root": ""},
	}, csrfHeader(csrf), c)
	if unset.status != 409 {
		t.Fatalf("unset default policy: %d %s", unset.status, unset.body)
	}

	// Users search and paging meta.
	users := a.do(t, "GET", "/api/v1/admin/users?q=admin", nil, nil, c)
	assertStatus(t, "users search", users.status, 200, users.body)
	if len(users.dataList(t)) != 1 {
		t.Fatalf("q filter failed: %v", users.body)
	}
	if _, ok := users.json(t)["meta"].(map[string]any); !ok {
		t.Fatalf("users missing meta: %s", users.body)
	}
	// Audit logs paging meta.
	logs := a.do(t, "GET", "/api/v1/admin/audit-logs?limit=1", nil, nil, c)
	assertStatus(t, "audit logs", logs.status, 200, logs.body)
	if meta, ok := logs.json(t)["meta"].(map[string]any); !ok || meta["has_more"] == nil {
		t.Fatalf("audit logs missing meta: %s", logs.body)
	}
	if len(logs.dataList(t)) != 1 {
		t.Fatalf("audit limit ignored: %d", len(logs.dataList(t)))
	}
}

// HEAD /i/{shortId}/{filename} must return the same headers as GET without a
// response body (external link probes, CDN cache validation).
func TestDeliveryHead(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	up := a.upload(t, c, csrf, "head-probe.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload", up.status, 201, up.body)
	img := up.data(t)
	short, slug := img["short_id"].(string), img["slug_filename"].(string)

	req, _ := http.NewRequest("HEAD", a.ts.URL+"/i/"+short+"/"+slug+"?v=webp", nil)
	res, err := a.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("HEAD delivery status: %d", res.StatusCode)
	}
	if res.Header.Get("Content-Length") == "" || res.Header.Get("ETag") == "" {
		t.Fatalf("HEAD missing headers: %v", res.Header)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("HEAD missing nosniff: %v", res.Header)
	}
	buf := make([]byte, 1)
	n, _ := res.Body.Read(buf)
	if n != 0 {
		t.Fatalf("HEAD returned body bytes: %d", n)
	}
}

// A policy that already holds blobs must not switch driver or move its local
// root, otherwise existing physical objects become unreachable.
func TestPolicyLockedPathsWhenReferenced(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	up := a.upload(t, c, csrf, "policy-ref.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "upload", up.status, 201, up.body)

	list := a.do(t, "GET", "/api/v1/admin/storage-policies", nil, nil, c)
	assertStatus(t, "list policies", list.status, 200, list.body)
	var defID string
	for _, it := range list.dataList(t) {
		m := it.(map[string]any)
		if m["is_default"] == true {
			defID = m["id"].(string)
		}
	}
	if defID == "" {
		t.Fatal("no default policy")
	}

	switchDriver := a.do(t, "PATCH", "/api/v1/admin/storage-policies/"+defID, map[string]any{
		"name": "Default", "driver_type": "s3", "is_default": true,
	}, csrfHeader(csrf), c)
	if switchDriver.status != 409 || switchDriver.errCode(t) != "STILL_REFERENCED" {
		t.Fatalf("switch referenced driver: %d %s", switchDriver.status, switchDriver.body)
	}

	moveRoot := a.do(t, "PATCH", "/api/v1/admin/storage-policies/"+defID, map[string]any{
		"name": "Default", "driver_type": "local", "is_default": true,
		"local": map[string]any{"root": "moved-root"},
	}, csrfHeader(csrf), c)
	if moveRoot.status != 409 || moveRoot.errCode(t) != "STILL_REFERENCED" {
		t.Fatalf("move referenced root: %d %s", moveRoot.status, moveRoot.body)
	}

	rename := a.do(t, "PATCH", "/api/v1/admin/storage-policies/"+defID, map[string]any{
		"name": "Default", "driver_type": "local", "is_default": true,
		"local": map[string]any{"root": ""},
	}, csrfHeader(csrf), c)
	assertStatus(t, "same root update", rename.status, 200, rename.body)
}
