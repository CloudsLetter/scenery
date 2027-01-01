package auth

import (
	"context"
	"net/http"
)

// Scope constants for API tokens.
const (
	ScopeImagesRead  = "images:read"
	ScopeImagesWrite = "images:write"
	ScopeAlbumsRead  = "albums:read"
	ScopeAlbumsWrite = "albums:write"
	ScopeAdmin       = "admin"
)

// AllScopes is the list offered when creating tokens.
var AllScopes = []string{
	ScopeImagesRead, ScopeImagesWrite, ScopeAlbumsRead, ScopeAlbumsWrite, ScopeAdmin,
}

// AuthType values for Identity.
const (
	AuthTypeSession = "session"
	AuthTypeToken   = "api_token"
)

// Identity is the authenticated principal attached to a request.
type Identity struct {
	AuthType         string // session | api_token
	UserID           string
	Username         string
	Email            string
	Role             string // admin | member
	Status           string
	Scopes           []string // token scopes; nil for sessions
	Permissions      []string // effective session permissions (groups / role)
	SessionTokenHash string
	CSRFSecret       string
	QuotaBytes       int64
	UsedBytes        int64
}

// HasScope: sessions act with the user's effective permissions (admins
// always pass); tokens need the explicit scope. The admin scope additionally
// requires the admin role.
func (id *Identity) HasScope(scope string) bool {
	if id == nil {
		return false
	}
	if id.AuthType == AuthTypeSession {
		if id.Role == "admin" {
			return true
		}
		if scope == ScopeAdmin {
			return false
		}
		// Legacy/manual identities with no permission set keep full workspace
		// authority; session identities always carry a non-nil set.
		if id.Permissions == nil {
			return true
		}
		for _, p := range id.Permissions {
			if p == scope {
				return true
			}
		}
		return false
	}
	for _, s := range id.Scopes {
		if s == scope {
			if scope == ScopeAdmin && id.Role != "admin" {
				return false
			}
			return true
		}
	}
	return false
}

// IsAdmin reports the admin role.
func (id *Identity) IsAdmin() bool {
	return id != nil && id.Role == "admin"
}

type ctxKeyIdentity struct{}

// WithIdentity stores the identity in the context.
func WithIdentity(ctx context.Context, id *Identity) context.Context {
	return context.WithValue(ctx, ctxKeyIdentity{}, id)
}

// FromContext returns the identity (nil when anonymous).
func FromContext(ctx context.Context) *Identity {
	id, _ := ctx.Value(ctxKeyIdentity{}).(*Identity)
	return id
}

// Require returns the identity or false when the request is anonymous.
func Require(r *http.Request) (*Identity, bool) {
	id := FromContext(r.Context())
	return id, id != nil
}
