package auth

import (
	"fmt"
	"strings"

	"scenery/server/ent"
)

// GroupPermissions are the scopes that may be granted through user groups.
// The admin scope is intentionally excluded: it is tied to the admin role.
var GroupPermissions = []string{
	ScopeImagesRead, ScopeImagesWrite, ScopeAlbumsRead, ScopeAlbumsWrite,
}

// MemberScopes are the permissions for members not restricted by any group.
var MemberScopes = []string{
	ScopeImagesRead, ScopeImagesWrite, ScopeAlbumsRead, ScopeAlbumsWrite,
}

func isGroupPermission(p string) bool {
	for _, v := range GroupPermissions {
		if v == p {
			return true
		}
	}
	return false
}

// NormalizeGroupPermissions validates, deduplicates and orders permissions.
func NormalizeGroupPermissions(in []string) ([]string, error) {
	seen := map[string]bool{}
	for _, raw := range in {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if !isGroupPermission(p) {
			return nil, fmt.Errorf("未知的分组权限 %q。", p)
		}
		seen[p] = true
	}
	out := make([]string, 0, len(GroupPermissions))
	for _, p := range GroupPermissions {
		if seen[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

// EffectivePermissions resolves a user's session permissions. Admins always
// hold every scope; members without groups keep the legacy full workspace
// permissions; members with groups get the union of their groups' permissions.
func EffectivePermissions(role string, groups []*ent.Group) []string {
	if role == "admin" {
		out := append([]string{}, AllScopes...)
		return out
	}
	if len(groups) == 0 {
		return append([]string{}, MemberScopes...)
	}
	seen := map[string]bool{}
	for _, g := range groups {
		for _, p := range g.Permissions {
			if isGroupPermission(p) {
				seen[p] = true
			}
		}
	}
	out := make([]string, 0, len(GroupPermissions))
	for _, p := range GroupPermissions {
		if seen[p] {
			out = append(out, p)
		}
	}
	return out
}
