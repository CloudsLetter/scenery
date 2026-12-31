package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"time"

	"scenery/server/ent"
	"scenery/server/ent/apitoken"
	"scenery/server/ent/user"
)

// TokenPrefix scheme: scn_live_<32 chars base62>. Only the SHA-256 is stored;
// the plaintext is returned exactly once at creation time.
const (
	TokenScheme   = "scn_live_"
	tokenRandLen  = 32
	tokenPrefixSz = 12
)

var errTokenInvalid = errors.New("api token invalid")

// CreateToken issues a new API token for the user with the given scopes.
// Returns (id, prefix, plaintext, error).
func CreateToken(ctx context.Context, client *ent.Client, userID, name string, scopes []string, expiresAt *time.Time) (string, string, string, error) {
	if err := validateScopes(scopes); err != nil {
		return "", "", "", err
	}
	plain, err := randomBase62(tokenRandLen)
	if err != nil {
		return "", "", "", err
	}
	full := TokenScheme + plain
	prefix := full[:len(TokenScheme)+tokenPrefixSz]

	row, err := client.APIToken.Create().
		SetName(name).
		SetTokenPrefix(prefix).
		SetTokenHash(HashToken(full)).
		SetScopes(scopes).
		SetUserID(userID).
		SetNillableExpiresAt(expiresAt).
		Save(ctx)
	if err != nil {
		return "", "", "", err
	}
	return row.ID, prefix, full, nil
}

// ValidateToken resolves a bearer token to an identity, applying scope,
// expiry, revocation, account status and (throttled) last_used_at updates.
func ValidateToken(ctx context.Context, client *ent.Client, full string) (*Identity, error) {
	if !strings.HasPrefix(full, TokenScheme) {
		return nil, errTokenInvalid
	}
	row, err := client.APIToken.Query().
		Where(apitoken.TokenHash(HashToken(full))).
		WithUser().
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, errTokenInvalid
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if row.RevokedAt != nil {
		return nil, errTokenInvalid
	}
	if row.ExpiresAt != nil && row.ExpiresAt.Before(now) {
		return nil, errTokenInvalid
	}
	u := row.Edges.User
	if u == nil || u.Status != "active" {
		return nil, errTokenInvalid
	}

	// Update last_used_at at most once a minute to avoid write amplification.
	if row.LastUsedAt == nil || now.Sub(*row.LastUsedAt) > time.Minute {
		_ = client.APIToken.UpdateOneID(row.ID).
			SetLastUsedAt(now).
			Exec(ctx)
	}

	return &Identity{
		AuthType:   AuthTypeToken,
		UserID:     u.ID,
		Username:   u.Username,
		Email:      u.Email,
		Role:       string(u.Role),
		Status:     string(u.Status),
		Scopes:     row.Scopes,
		QuotaBytes: u.QuotaBytes,
		UsedBytes:  u.UsedBytes,
	}, nil
}

// RevokeToken revokes a token owned by userID.
func RevokeToken(ctx context.Context, client *ent.Client, userID, tokenID string) error {
	rows, err := client.APIToken.Update().
		Where(apitoken.ID(tokenID), apitoken.UserID(userID), apitoken.RevokedAtIsNil()).
		SetRevokedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrTokenNotFound
	}
	return nil
}

// ErrTokenNotFound signals a missing or already-revoked token.
var ErrTokenNotFound = errors.New("api token not found")

func validateScopes(scopes []string) error {
	if len(scopes) == 0 {
		return errors.New("at least one scope is required")
	}
	known := map[string]bool{}
	for _, s := range AllScopes {
		known[s] = true
	}
	for _, s := range scopes {
		if !known[s] {
			return errors.New("unknown scope " + s)
		}
	}
	return nil
}

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

func randomBase62(n int) (string, error) {
	out := make([]byte, n)
	max := big.NewInt(int64(len(base62)))
	for i := range out {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = base62[v.Int64()]
	}
	return string(out), nil
}

// GetUser is a small helper shared by handlers.
func GetUser(ctx context.Context, client *ent.Client, id string) (*ent.User, error) {
	return client.User.Query().Where(user.ID(id)).Only(ctx)
}
