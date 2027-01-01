package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"scenery/server/ent"
	"scenery/server/ent/session"
	"scenery/server/ent/user"
)

// SessionCookieName is the browser session cookie.
const SessionCookieName = "scenery_session"

// SessionTTL is the browser session lifetime.
const SessionTTL = 7 * 24 * time.Hour

var errSessionInvalid = errors.New("session invalid")

// HashToken is the storage form of any secret token (sessions, API tokens).
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// randomToken returns a URL-safe random token of n bytes entropy.
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Manager owns session lifecycle.
type Manager struct{ client *ent.Client }

func NewManager(client *ent.Client) *Manager { return &Manager{client: client} }

// CreatedSession is the result of issuing a session.
type CreatedSession struct {
	Token     string // cookie value; never stored in plaintext form anywhere
	CSRFToken string // echoed by clients on state-changing requests
	ExpiresAt time.Time
}

// Create issues a new session for the user.
func (m *Manager) Create(ctx context.Context, userID, ip, userAgent string) (*CreatedSession, error) {
	token, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	csrfSecret, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	expires := time.Now().UTC().Add(SessionTTL)

	create := m.client.Session.Create().
		SetTokenHash(HashToken(token)).
		SetCsrfSecret(csrfSecret).
		SetExpiresAt(expires).
		SetUserID(userID)
	if ip != "" {
		create = create.SetIPAddress(ip)
	}
	if ua := truncate(userAgent, 512); ua != "" {
		create = create.SetUserAgent(ua)
	}
	if _, err := create.Save(ctx); err != nil {
		return nil, err
	}
	return &CreatedSession{Token: token, CSRFToken: csrfSecret, ExpiresAt: expires}, nil
}

// Validate resolves a session token to its (non-expired, non-revoked)
// session row.
func (m *Manager) Validate(ctx context.Context, token string) (*ent.Session, error) {
	s, err := m.client.Session.Query().
		Where(session.TokenHash(HashToken(token))).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, errSessionInvalid
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if s.ExpiresAt.Before(now) {
		return nil, errSessionInvalid
	}
	if s.RevokedAt != nil {
		return nil, errSessionInvalid
	}
	return s, nil
}

// Revoke invalidates the session (logout).
func (m *Manager) Revoke(ctx context.Context, token string) error {
	now := time.Now().UTC()
	_, err := m.client.Session.Update().
		Where(session.TokenHash(HashToken(token))).
		SetRevokedAt(now).
		Save(ctx)
	return err
}

// IdentityFromSession loads the user and builds the request identity.
func (m *Manager) IdentityFromSession(ctx context.Context, s *ent.Session) (*Identity, error) {
	u, err := m.client.User.Query().Where(user.ID(s.UserID)).WithGroups().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, errSessionInvalid
	}
	if err != nil {
		return nil, err
	}
	if u.Status != "active" {
		return nil, errSessionInvalid
	}
	return &Identity{
		AuthType:         AuthTypeSession,
		UserID:           u.ID,
		Username:         u.Username,
		Email:            u.Email,
		Role:             string(u.Role),
		Status:           string(u.Status),
		Permissions:      EffectivePermissions(string(u.Role), u.Edges.Groups),
		SessionTokenHash: s.TokenHash,
		CSRFSecret:       s.CsrfSecret,
		QuotaBytes:       u.QuotaBytes,
		UsedBytes:        u.UsedBytes,
	}, nil
}

// SetCookie writes the session cookie on the response.
func SetCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time, trustProxy bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r, trustProxy),
		Expires:  expires,
	})
}

// ClearCookie removes the session cookie.
func ClearCookie(w http.ResponseWriter, r *http.Request, trustProxy bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r, trustProxy),
		MaxAge:   -1,
	})
}

// CSRFTokenFromRequest extracts the session token (cookie) for CSRF checks.
func CSRFTokenFromRequest(r *http.Request) string {
	c, err := r.Cookie(SessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func isHTTPS(r *http.Request, trustProxy bool) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	return trustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
