package api_test

import (
	"testing"
)

// TestGroupsPermissions covers group CRUD and permission enforcement for
// member sessions, including the legacy default when a member has no groups.
func TestGroupsPermissions(t *testing.T) {
	a := newApp(t)
	adminClient, adminCSRF := a.setup(t, "admin")
	settingsSet(t, a, "registration_enabled", true)
	memberClient, memberCSRF := a.register(t, "groupmember")

	// Create a read-only images group.
	created := a.do(t, "POST", "/api/v1/admin/groups", map[string]any{
		"name":        "Readers",
		"description": "read images only",
		"permissions": []string{"images:read"},
	}, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "create group", created.status, 201, created.body)
	groupID := created.data(t)["id"].(string)
	if created.data(t)["member_count"].(float64) != 0 {
		t.Fatalf("new group member_count: %s", created.body)
	}

	// Duplicate name rejected.
	dup := a.do(t, "POST", "/api/v1/admin/groups", map[string]any{
		"name": "Readers", "permissions": []string{},
	}, csrfHeader(adminCSRF), adminClient)
	if dup.status != 409 {
		t.Fatalf("duplicate group: %d %s", dup.status, dup.body)
	}
	// Unknown permission rejected.
	bad := a.do(t, "POST", "/api/v1/admin/groups", map[string]any{
		"name": "Bad", "permissions": []string{"admin"},
	}, csrfHeader(adminCSRF), adminClient)
	if bad.status != 400 {
		t.Fatalf("invalid permission: %d %s", bad.status, bad.body)
	}

	// Find member id from admin users list.
	list := a.do(t, "GET", "/api/v1/admin/users?q=groupmember", nil, nil, adminClient)
	assertStatus(t, "list users", list.status, 200, list.body)
	members := list.dataList(t)
	if len(members) != 1 {
		t.Fatalf("member lookup: %s", list.body)
	}
	memberID := members[0].(map[string]any)["id"].(string)

	// Assign group.
	assign := a.do(t, "PATCH", "/api/v1/admin/users/"+memberID, map[string]any{
		"group_ids": []string{groupID},
	}, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "assign group", assign.status, 200, assign.body)
	gids, _ := assign.data(t)["group_ids"].([]any)
	if len(gids) != 1 || gids[0] != groupID {
		t.Fatalf("group_ids not saved: %s", assign.body)
	}

	// Member session: images:read allowed, images:write and albums denied.
	if r := a.do(t, "GET", "/api/v1/images", nil, nil, memberClient); r.status != 200 {
		t.Fatalf("member images read: %d %s", r.status, r.body)
	}
	if r := a.do(t, "GET", "/api/v1/albums", nil, nil, memberClient); r.status != 403 || r.errCode(t) != "SCOPE_REQUIRED" {
		t.Fatalf("member albums read should be denied: %d %s", r.status, r.body)
	}
	up := a.upload(t, memberClient, memberCSRF, "group.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	if up.status != 403 || up.errCode(t) != "SCOPE_REQUIRED" {
		t.Fatalf("member upload should be denied: %d %s", up.status, up.body)
	}

	// Update group permissions to include albums:read; existing session sees
	// the change on its next request.
	upd := a.do(t, "PATCH", "/api/v1/admin/groups/"+groupID, map[string]any{
		"permissions": []string{"images:read", "albums:read"},
	}, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "update group", upd.status, 200, upd.body)
	if r := a.do(t, "GET", "/api/v1/albums", nil, nil, memberClient); r.status != 200 {
		t.Fatalf("member albums read after group update: %d %s", r.status, r.body)
	}

	// Member without any group falls back to legacy full workspace permissions.
	clear := a.do(t, "PATCH", "/api/v1/admin/users/"+memberID, map[string]any{
		"group_ids": []string{},
	}, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "clear groups", clear.status, 200, clear.body)
	if r := a.do(t, "GET", "/api/v1/albums", nil, nil, memberClient); r.status != 200 {
		t.Fatalf("legacy member albums: %d %s", r.status, r.body)
	}
	up2 := a.upload(t, memberClient, memberCSRF, "legacy.jpg", fixture(t, "jpeg_plain.jpg"), nil)
	assertStatus(t, "legacy member upload", up2.status, 201, up2.body)

	// Delete group.
	del := a.do(t, "DELETE", "/api/v1/admin/groups/"+groupID, nil, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "delete group", del.status, 204, del.body)
}
