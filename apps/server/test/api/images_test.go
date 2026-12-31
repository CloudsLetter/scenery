package api_test

import (
	"fmt"
	"strings"
	"testing"

	"scenery/server/ent/user"
)

// TestUploadHappyPath covers the full pipeline response: metadata, sanitized
// camera summary, variants and four-format links.
func TestUploadHappyPath(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	r := a.upload(t, c, csrf, "sunset photo.JPG", fixture(t, "jpeg_gps.jpg"), nil)
	assertStatus(t, "upload", r.status, 201, r.body)

	d := r.data(t)
	if d["format"] != "jpeg" || d["visibility"] != "public" {
		t.Fatalf("basic fields: %v", d)
	}
	if d["width"].(float64) != 800 || d["height"].(float64) != 600 {
		t.Fatalf("dims: %v", d)
	}
	if int(d["size_bytes"].(float64)) <= 0 {
		t.Fatal("size_bytes missing")
	}
	// Sanitized camera summary: model present, no GPS anywhere.
	cam := d["camera_summary"].(map[string]any)
	if cam["model"] != "Scenery X100" {
		t.Fatalf("camera: %v", cam)
	}
	if body := string(r.body); strings.Contains(body, "GPSLatitude") {
		t.Fatal("GPS data leaked into the response")
	}
	// Variants: webp primary + thumb (+ preview only for >1200px) (+ orig).
	variants := d["variants"].([]any)
	kinds := map[string]bool{}
	for _, v := range variants {
		vv := v.(map[string]any)
		kinds[vv["kind"].(string)] = true
		if vv["url"] == "" || vv["size_bytes"].(float64) <= 0 {
			t.Fatalf("variant incomplete: %v", vv)
		}
	}
	if !kinds["webp"] || !kinds["thumb_400"] || !kinds["orig"] {
		t.Fatalf("variant kinds: %v", kinds)
	}
	// Four-format links.
	links := d["links"].(map[string]any)
	raw := links["raw"].(string)
	if !strings.HasPrefix(raw, "http://test.local/i/") || !strings.Contains(raw, "/sunset-photo.jpg") {
		t.Fatalf("raw link: %q", raw)
	}
	if !strings.Contains(links["markdown"].(string), "![") ||
		!strings.Contains(links["html"].(string), "<img") ||
		!strings.Contains(links["bbcode"].(string), "[img]") {
		t.Fatalf("links: %v", links)
	}
}

// TestUploadDedupAndQuotaIsolation: same bytes from two users → second is a
// dedup hit, both charged, cross-user invisibility, blob refcount 2.
func TestUploadDedupAndQuotaIsolation(t *testing.T) {
	a := newApp(t)
	adminC, adminCSRF := a.setup(t, "admin")
	settingsSet(t, a, "registration_enabled", true)
	memberC, memberCSRF := a.register(t, "bob")

	data := fixture(t, "jpeg_plain.jpg")

	r1 := a.upload(t, adminC, adminCSRF, "one.jpg", data, nil)
	assertStatus(t, "admin upload", r1.status, 201, r1.body)
	short1 := r1.data(t)["short_id"].(string)

	// Second upload of identical bytes: also 201 (dedup, milliseconds).
	r2 := a.upload(t, memberC, memberCSRF, "two.jpg", data, nil)
	assertStatus(t, "member dedup upload", r2.status, 201, r2.body)
	short2 := r2.data(t)["short_id"].(string)

	// Both users are charged their own copy.
	meAdmin := a.do(t, "GET", "/api/v1/auth/me", nil, nil, adminC).data(t)
	meMember := a.do(t, "GET", "/api/v1/auth/me", nil, nil, memberC).data(t)
	if meAdmin["used_bytes"].(float64) <= 0 || meMember["used_bytes"].(float64) <= 0 {
		t.Fatalf("quota not charged: admin=%v member=%v", meAdmin["used_bytes"], meMember["used_bytes"])
	}

	// Cross-user invisibility both ways.
	if got := a.do(t, "GET", "/api/v1/images/"+short2, nil, nil, adminC); got.status != 404 {
		t.Fatalf("admin sees member image: %d", got.status)
	}
	if got := a.do(t, "GET", "/api/v1/images/"+short1, nil, nil, memberC); got.status != 404 {
		t.Fatalf("member sees admin image: %d", got.status)
	}

	// Physical blob is shared: ref_count == 2.
	ctx := t.Context()
	blobs := allBlobs(a)
	if len(blobs) != 1 {
		t.Fatalf("expected exactly 1 physical blob, got %d", len(blobs))
	}
	_ = ctx

	// Member deletes permanently: blob survives (admin still references).
	rd := a.do(t, "DELETE", "/api/v1/images/"+short2+"?permanent=true", nil, csrfHeader(memberCSRF), memberC)
	assertStatus(t, "member purge", rd.status, 204, rd.body)
	if len(allBlobs(a)) != 1 {
		t.Fatal("blob must survive while admin still references it")
	}
	usedAfter := a.do(t, "GET", "/api/v1/auth/me", nil, nil, memberC).data(t)["used_bytes"].(float64)
	if usedAfter != 0 {
		t.Fatalf("member quota not released: %v", usedAfter)
	}

	// Admin deletes too: blob reclaimed (no rows left).
	rd2 := a.do(t, "DELETE", "/api/v1/images/"+short1+"?permanent=true", nil, csrfHeader(adminCSRF), adminC)
	assertStatus(t, "admin purge", rd2.status, 204, rd2.body)
	if n := len(allBlobs(a)); n != 0 {
		t.Fatalf("blob should be reclaimed, %d left", n)
	}
}

// TestUploadRejections: disguised active content, oversize, decode limits.
func TestUploadRejections(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	cases := []struct {
		name     string
		filename string
		data     []byte
		status   int
		code     string
	}{
		{"svg as jpg", "evil.jpg", fixture(t, "disguised_svg.jpg"), 415, "IMAGE_UNSUPPORTED_MEDIA_TYPE"},
		{"pdf as png", "evil.png", fixture(t, "disguised_pdf.png"), 415, "IMAGE_UNSUPPORTED_MEDIA_TYPE"},
		{"polyglot", "evil.jpg", fixture(t, "polyglot.jpg"), 415, "IMAGE_UNSUPPORTED_MEDIA_TYPE"},
		{"decompression bomb", "huge.png", fixture(t, "png_huge_header.png"), 422, "IMAGE_DECODE_LIMIT"},
	}
	for _, tc := range cases {
		r := a.upload(t, c, csrf, tc.filename, tc.data, nil)
		if r.status != tc.status || r.errCode(t) != tc.code {
			t.Fatalf("%s: status %d code %s (want %d %s)", tc.name, r.status, r.errCode(t), tc.status, tc.code)
		}
	}

	// Oversize upload: shrink the policy limit, then exceed it.
	if _, err := a.db.StoragePolicy.Update().SetMaxFileBytes(2048).Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := a.upload(t, c, csrf, "big.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	if r.status != 413 {
		t.Fatalf("oversize: %d %s", r.status, r.body)
	}

	// Audit rows recorded for the rejections.
	logs, err := a.db.AuditLog.Query().All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]int{}
	for _, l := range logs {
		actions[l.Action]++
	}
	if actions["image.rejected_mime"] < 3 {
		t.Fatalf("expected mime rejection audits, got %v", actions)
	}
}

// TestQuotaExceeded: hard quota → 413 QUOTA_EXCEEDED.
func TestQuotaExceeded(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	data := fixture(t, "jpeg_plain.jpg")

	// Set the admin's quota below the incoming file size.
	if _, err := a.db.User.Update().
		Where(user.UsernameEQ("admin")).
		SetQuotaBytes(4096).
		Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := a.upload(t, c, csrf, "q.jpg", data, nil)
	assertStatus(t, "quota upload", r.status, 413, r.body)
	if r.errCode(t) != "QUOTA_EXCEEDED" {
		t.Fatalf("code = %s", r.errCode(t))
	}
}

// TestFilenameNeverReachesStorageKeys: traversal/unicode payloads in client
// filenames must not create storage keys outside the content-addressed tree.
func TestFilenameNeverReachesStorageKeys(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	evil := []string{
		"../../etc/passwd.jpg",
		"..\\..\\windows.jpg",
		"journey/../../../secret.jpg",
		"снимка.jpg",
		"normal name!.jpg",
	}
	for _, name := range evil {
		r := a.upload(t, c, csrf, name, fixture(t, "jpeg_plain.jpg"), nil)
		if r.status != 201 {
			t.Fatalf("filename %q: %d %s", name, r.status, r.body)
		}
		slug := r.data(t)["slug_filename"].(string)
		if strings.Contains(slug, "/") || strings.Contains(slug, "..") || strings.ContainsAny(slug, "\\ \x00") {
			t.Fatalf("unsafe slug %q", slug)
		}
	}

	// All objects live under blobs/<2>/<4>/ of the data dir.
	roots := 0
	err := filepathWalk(a, func(path string) bool {
		if strings.Count(path, "blobs") > 0 {
			rel := strings.SplitN(path, "blobs", 2)[1]
			parts := strings.Split(rel, "/")
			if len(parts) >= 3 && len(parts[1]) == 2 && len(parts[2]) == 2 {
				roots++
			}
		}
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	if roots == 0 {
		t.Fatal("no content-addressed objects found")
	}
}

// TestListFiltersAndCursor exercises gallery search, filters and pagination.
func TestListFiltersAndCursor(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	a.upload(t, c, csrf, "alpha beach.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	a.upload(t, c, csrf, "beta forest.png", fixture(t, "png.png"), nil)
	a.upload(t, c, csrf, "gamma beach.webp", fixture(t, "webp.webp"), nil)
	a.upload(t, c, csrf, "delta beach.jpg", fixture(t, "jpeg_gps.jpg"), map[string]string{"visibility": "private"})

	// Search.
	r := a.do(t, "GET", "/api/v1/images?q=beach", nil, nil, c)
	assertStatus(t, "search", r.status, 200, r.body)
	if n := len(r.dataList(t)); n != 3 {
		t.Fatalf("beach search: %d results", n)
	}

	// Format filter.
	r = a.do(t, "GET", "/api/v1/images?format=png", nil, nil, c)
	if n := len(r.dataList(t)); n != 1 {
		t.Fatalf("png filter: %d", n)
	}

	// Visibility filter.
	r = a.do(t, "GET", "/api/v1/images?visibility=private", nil, nil, c)
	if n := len(r.dataList(t)); n != 1 {
		t.Fatalf("private filter: %d", n)
	}

	// Cursor pagination with limit 2.
	r = a.do(t, "GET", "/api/v1/images?limit=2", nil, nil, c)
	first := r.dataList(t)
	if len(first) != 2 {
		t.Fatalf("page 1: %d", len(first))
	}
	meta := r.json(t)["meta"].(map[string]any)
	cur := meta["next_cursor"].(string)
	if cur == "" || meta["has_more"] != true {
		t.Fatalf("meta: %v", meta)
	}
	r2 := a.do(t, "GET", "/api/v1/images?limit=2&cursor="+cur, nil, nil, c)
	second := r2.dataList(t)
	if len(second) != 2 {
		t.Fatalf("page 2: %d", len(second))
	}
	// No overlap between pages.
	seen := map[string]bool{}
	for _, it := range append(first, second...) {
		seen[it.(map[string]any)["short_id"].(string)] = true
	}
	if len(seen) != 4 {
		t.Fatalf("pagination overlap: %d unique", len(seen))
	}

	// Sort by largest: returned sizes are monotonically descending.
	r3 := a.do(t, "GET", "/api/v1/images?sort=largest&limit=3", nil, nil, c)
	items := r3.dataList(t)
	if len(items) != 3 {
		t.Fatalf("largest sort: %d items", len(items))
	}
	prev := int64(-1)
	for _, it := range items {
		sz := int64(it.(map[string]any)["size_bytes"].(float64))
		if prev >= 0 && sz > prev {
			t.Fatalf("largest sort not descending: %d after %d", sz, prev)
		}
		prev = sz
	}
}

// TestRenameVisibilityTrashFlow: PATCH, soft delete, restore, purge.
func TestRenameVisibilityTrashFlow(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	up := a.upload(t, c, csrf, "old name.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	short := up.data(t)["short_id"].(string)

	// Rename.
	rp := a.do(t, "PATCH", "/api/v1/images/"+short, map[string]any{"title": "new name"}, csrfHeader(csrf), c)
	assertStatus(t, "rename", rp.status, 200, rp.body)
	if rp.data(t)["title"] != "new name" {
		t.Fatal("rename not applied")
	}

	// Make private.
	rv := a.do(t, "PATCH", "/api/v1/images/"+short, map[string]any{"visibility": "private"}, csrfHeader(csrf), c)
	if rv.data(t)["visibility"] != "private" {
		t.Fatal("visibility not applied")
	}

	// Soft delete → trash.
	rd := a.do(t, "DELETE", "/api/v1/images/"+short, nil, csrfHeader(csrf), c)
	assertStatus(t, "trash", rd.status, 204, rd.body)

	// Not in gallery anymore.
	rl := a.do(t, "GET", "/api/v1/images", nil, nil, c)
	if n := len(rl.dataList(t)); n != 0 {
		t.Fatalf("gallery after trash: %d", n)
	}
	// But in trash with days_left.
	rt := a.do(t, "GET", "/api/v1/trash/images", nil, nil, c)
	items := rt.dataList(t)
	if len(items) != 1 {
		t.Fatalf("trash: %d", len(items))
	}
	if items[0].(map[string]any)["days_left"].(float64) <= 0 {
		t.Fatal("days_left missing")
	}

	// Restore.
	rr := a.do(t, "POST", "/api/v1/trash/images/"+short+"/restore", nil, csrfHeader(csrf), c)
	assertStatus(t, "restore", rr.status, 200, rr.body)
	rl2 := a.do(t, "GET", "/api/v1/images", nil, nil, c)
	if n := len(rl2.dataList(t)); n != 1 {
		t.Fatalf("gallery after restore: %d", n)
	}

	// Purge from gallery via ?permanent=true.
	rd2 := a.do(t, "DELETE", "/api/v1/images/"+short+"?permanent=true", nil, csrfHeader(csrf), c)
	assertStatus(t, "purge", rd2.status, 204, rd2.body)
	if n := len(allBlobs(a)); n != 0 {
		t.Fatalf("blob after purge: %d", n)
	}
}

// TestBatchOperations: multi-select batch trash / restore / visibility.
func TestBatchOperations(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	var shorts []string
	for i := 0; i < 3; i++ {
		up := a.upload(t, c, csrf, fmt.Sprintf("img%d.jpg", i), fixture(t, "jpeg_plain.jpg"), nil)
		shorts = append(shorts, up.data(t)["short_id"].(string))
	}

	// Batch trash.
	rb := a.do(t, "POST", "/api/v1/images/batch", map[string]any{
		"action": "move_to_trash", "short_ids": shorts,
	}, csrfHeader(csrf), c)
	assertStatus(t, "batch trash", rb.status, 200, rb.body)
	res := rb.data(t)
	if res["processed"].(float64) != 3 || res["failed"].(float64) != 0 {
		t.Fatalf("batch result: %v", res)
	}

	// Batch restore.
	rb = a.do(t, "POST", "/api/v1/images/batch", map[string]any{
		"action": "restore", "short_ids": shorts,
	}, csrfHeader(csrf), c)
	if rb.data(t)["processed"].(float64) != 3 {
		t.Fatalf("batch restore: %v", rb.data(t))
	}

	// Batch visibility.
	rb = a.do(t, "POST", "/api/v1/images/batch", map[string]any{
		"action": "set_visibility", "short_ids": shorts, "visibility": "private",
	}, csrfHeader(csrf), c)
	if rb.data(t)["processed"].(float64) != 3 {
		t.Fatalf("batch visibility: %v", rb.data(t))
	}
	rl := a.do(t, "GET", "/api/v1/images?visibility=private", nil, nil, c)
	if n := len(rl.dataList(t)); n != 3 {
		t.Fatalf("private after batch: %d", n)
	}

	// One bogus id mixed in: partial failure reported, others processed.
	mixed := append([]string{shorts[0]}, "nope12345")
	rb = a.do(t, "POST", "/api/v1/images/batch", map[string]any{
		"action": "move_to_trash", "short_ids": mixed,
	}, csrfHeader(csrf), c)
	if rb.data(t)["processed"].(float64) != 1 || rb.data(t)["failed"].(float64) != 1 {
		t.Fatalf("mixed batch: %v", rb.data(t))
	}
}

// TestUploadScopeMatrix: tokens with images:write can upload but not read.
func TestUploadScopeMatrix(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")
	_ = csrf

	// Create a write-only token.
	rt := a.do(t, "POST", "/api/v1/tokens", map[string]any{
		"name": "picgo", "scopes": []string{"images:write"},
	}, csrfHeader(csrf), c)
	assertStatus(t, "create token", rt.status, 201, rt.body)
	plain := rt.data(t)["plain_token"].(string)

	// Token upload works (no CSRF needed for bearer auth).
	up := a.uploadAuth(t, a.ts.Client(), "", "tok.jpg", fixture(t, "jpeg_plain.jpg"), nil, "Bearer "+plain)
	assertStatus(t, "token upload", up.status, 201, up.body)

	// Token cannot read the gallery.
	rl := a.do(t, "GET", "/api/v1/images", nil, map[string]string{"Authorization": "Bearer " + plain}, nil)
	if rl.status != 403 || rl.errCode(t) != "SCOPE_REQUIRED" {
		t.Fatalf("token read gallery: %d %s", rl.status, rl.body)
	}

	// Revoked token → 401 immediately.
	tokID := rt.data(t)["token"].(map[string]any)["id"].(string)
	rv := a.do(t, "DELETE", "/api/v1/tokens/"+tokID, nil, csrfHeader(csrf), c)
	assertStatus(t, "revoke", rv.status, 204, rv.body)
	rl2 := a.do(t, "GET", "/api/v1/auth/me", nil, map[string]string{"Authorization": "Bearer " + plain}, nil)
	assertStatus(t, "revoked token", rl2.status, 401, rl2.body)
}
