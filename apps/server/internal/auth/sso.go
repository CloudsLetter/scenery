package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"scenery/server/ent"
	entgroup "scenery/server/ent/group"
	"scenery/server/ent/user"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
)

type ssoUserError struct{ msg string }

func (e ssoUserError) Error() string { return e.msg }

func newSSOError(msg string) error { return ssoUserError{msg: msg} }

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func normalizeSSOUsername(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 32 {
		out = strings.TrimRight(out[:32], "-")
	}
	if len(out) < 3 {
		out = "user"
	}
	return out
}

func uniqueSSOUsername(ctx context.Context, client *ent.Client, raw string) (string, error) {
	base := normalizeSSOUsername(raw)
	candidate := base
	for attempt := 0; attempt < 5; attempt++ {
		exists, err := client.User.Query().Where(user.Username(candidate)).Exist(ctx)
		if err != nil {
			return "", err
		}
		if !exists {
			if err := ValidateUsername(candidate); err == nil {
				return candidate, nil
			}
		}
		suffixHex, err := randomHex(2)
		if err != nil {
			return "", err
		}
		suffix := "-" + suffixHex
		trimmed := base
		if len(trimmed)+len(suffix) > 32 {
			trimmed = trimmed[:32-len(suffix)]
		}
		candidate = trimmed + suffix
	}
	return "", errors.New("could not allocate sso username")
}

func allowedEmailDomain(email string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	idx := strings.LastIndex(email, "@")
	if idx < 0 {
		return false
	}
	domain := strings.ToLower(email[idx+1:])
	for _, d := range allowed {
		if strings.EqualFold(domain, d) {
			return true
		}
	}
	return false
}

func (h *Handlers) matchedOIDCGroupIDs(ctx context.Context, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		clean = append(clean, name)
	}
	if len(clean) == 0 {
		return nil, nil
	}
	groups, err := h.DB.Group.Query().Where(entgroup.NameIn(clean...)).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	return ids, nil
}

func (h *Handlers) provisionOIDCUser(ctx context.Context, claims *oidcClaims) (*ent.User, bool, error) {
	if h.OIDC == nil {
		return nil, false, errors.New("oidc not configured")
	}
	return h.provisionOIDCUserWithProvider(ctx, h.OIDC, claims)
}

func (h *Handlers) provisionOIDCUserWithProvider(ctx context.Context, provider *OIDCProvider, claims *oidcClaims) (*ent.User, bool, error) {
	if provider == nil {
		return nil, false, errors.New("oidc not configured")
	}
	client := h.DB.Client
	issuer := strings.TrimRight(provider.cfg.Issuer, "/")
	now := time.Now().UTC()

	found, err := client.User.Query().
		Where(user.SSOIssuer(issuer), user.SSOSubject(claims.Subject)).
		WithGroups().
		Only(ctx)
	if err == nil {
		if found.Status != "active" {
			return nil, false, newSSOError("该账号已被停用，请联系管理员。")
		}
		upd := client.User.UpdateOneID(found.ID).SetLastLoginAt(now)
		if provider.cfg.SyncGroups {
			ids, err := h.matchedOIDCGroupIDs(ctx, claims.Groups)
			if err != nil {
				return nil, false, err
			}
			upd = upd.ClearGroups()
			if len(ids) > 0 {
				upd = upd.AddGroupIDs(ids...)
			}
		}
		if _, err := upd.Save(ctx); err != nil {
			return nil, false, err
		}
		return found, false, nil
	}
	if !ent.IsNotFound(err) {
		return nil, false, err
	}

	email, err := ValidateEmail(claims.Email)
	if err != nil {
		return nil, false, newSSOError("SSO 未返回有效邮箱，无法登录。")
	}
	if !allowedEmailDomain(email, provider.cfg.AllowedDomains) {
		return nil, false, newSSOError("当前邮箱域名不允许通过 SSO 登录。")
	}

	existing, err := client.User.Query().Where(user.Email(email)).Only(ctx)
	if err == nil {
		if existing.SSOIssuer != nil && *existing.SSOIssuer != "" {
			if *existing.SSOIssuer != issuer || existing.SSOSubject == nil || *existing.SSOSubject != claims.Subject {
				return nil, false, newSSOError("该邮箱已关联其他 SSO 身份，请联系管理员。")
			}
		}
		if !bool(claims.EmailVerified) {
			return nil, false, newSSOError("SSO 邮箱尚未验证，无法关联已有账号。")
		}
		upd := client.User.UpdateOneID(existing.ID).
			SetSSOIssuer(issuer).
			SetSSOSubject(claims.Subject).
			SetLastLoginAt(now)
		if provider.cfg.SyncGroups {
			ids, err := h.matchedOIDCGroupIDs(ctx, claims.Groups)
			if err != nil {
				return nil, false, err
			}
			upd = upd.ClearGroups()
			if len(ids) > 0 {
				upd = upd.AddGroupIDs(ids...)
			}
		}
		updated, err := upd.Save(ctx)
		if err != nil {
			return nil, false, err
		}
		return updated, false, nil
	}
	if !ent.IsNotFound(err) {
		return nil, false, err
	}

	if !provider.cfg.AutoCreate {
		return nil, false, newSSOError("SSO 账号尚未开通，请联系管理员。")
	}

	usernameSeed := claims.PreferredUsername
	if usernameSeed == "" {
		if idx := strings.Index(email, "@"); idx > 0 {
			usernameSeed = email[:idx]
		}
	}
	username, err := uniqueSSOUsername(ctx, client, usernameSeed)
	if err != nil {
		return nil, false, err
	}
	randomPassword, err := randomToken(32)
	if err != nil {
		return nil, false, err
	}
	hash, err := HashPassword(randomPassword)
	if err != nil {
		return nil, false, err
	}
	create := client.User.Create().
		SetEmail(email).
		SetUsername(username).
		SetPasswordHash(hash).
		SetRole(user.RoleMember).
		SetSSOIssuer(issuer).
		SetSSOSubject(claims.Subject).
		SetLastLoginAt(now)
	if provider.cfg.SyncGroups {
		ids, err := h.matchedOIDCGroupIDs(ctx, claims.Groups)
		if err != nil {
			return nil, false, err
		}
		if len(ids) > 0 {
			create = create.AddGroupIDs(ids...)
		}
	}
	created, err := create.Save(ctx)
	if err != nil {
		return nil, false, err
	}
	return created, true, nil
}

func clearOIDCStateCookie(w http.ResponseWriter, r *http.Request, trustProxy bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookieName,
		Value:    "",
		Path:     "/api/v1/auth/sso",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r, trustProxy),
		MaxAge:   -1,
	})
}

func ssoFail(w http.ResponseWriter, r *http.Request, trustProxy bool, msg string) {
	clearOIDCStateCookie(w, r, trustProxy)
	http.Redirect(w, r, "/login?sso_error="+url.QueryEscape(msg), http.StatusFound)
}

func (h *Handlers) ssoProvider(ctx context.Context) (*OIDCProvider, error) {
	if h.SSO == nil {
		return h.OIDC, nil
	}
	eff, err := h.SSO.Effective(ctx)
	if err != nil {
		return nil, err
	}
	if !eff.Config.Enabled {
		return nil, nil
	}
	return NewOIDCProvider(eff.Config, h.SSO.Key()), nil
}

func (h *Handlers) ssoStart(w http.ResponseWriter, r *http.Request) {
	provider, err := h.ssoProvider(r.Context())
	if err != nil {
		if h.Log != nil {
			h.Log.Warn("resolve sso config failed", "err", err)
		}
		ssoFail(w, r, h.trustProxy(), "SSO 配置不可用，请稍后重试。")
		return
	}
	if provider == nil {
		ssoFail(w, r, h.trustProxy(), "SSO 未启用。")
		return
	}
	state, err := randomToken(24)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	nonce, err := randomToken(24)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	verifier, err := randomToken(32)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	signed, err := signOIDCState(provider.secret, oidcState{
		State:    state,
		Nonce:    nonce,
		Verifier: verifier,
		Expires:  time.Now().Add(10 * time.Minute).Unix(),
	})
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookieName,
		Value:    signed,
		Path:     "/api/v1/auth/sso",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r, h.trustProxy()),
		MaxAge:   600,
	})
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	redirectURI := strings.TrimRight(h.PublicURL, "/") + "/api/v1/auth/sso/callback"
	authURL, err := provider.AuthCodeURL(r.Context(), state, nonce, challenge, redirectURI)
	if err != nil {
		h.Log.Warn("oidc discovery failed", "err", err)
		ssoFail(w, r, h.trustProxy(), "SSO 服务暂不可用，请稍后重试。")
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (h *Handlers) ssoCallback(w http.ResponseWriter, r *http.Request) {
	provider, err := h.ssoProvider(r.Context())
	if err != nil {
		if h.Log != nil {
			h.Log.Warn("resolve sso config failed", "err", err)
		}
		ssoFail(w, r, h.trustProxy(), "SSO 配置不可用，请稍后重试。")
		return
	}
	if provider == nil {
		ssoFail(w, r, h.trustProxy(), "SSO 未启用。")
		return
	}
	clearOIDCStateCookie(w, r, h.trustProxy())
	q := r.URL.Query()
	if q.Get("error") != "" {
		ssoFail(w, r, h.trustProxy(), "SSO 登录已取消或失败。")
		return
	}
	cookie, err := r.Cookie(oidcStateCookieName)
	if err != nil {
		ssoFail(w, r, h.trustProxy(), "SSO 会话已过期，请重新登录。")
		return
	}
	st, err := verifyOIDCState(provider.secret, cookie.Value)
	if err != nil {
		ssoFail(w, r, h.trustProxy(), "SSO 会话无效，请重新登录。")
		return
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(q.Get("state"))) != 1 {
		ssoFail(w, r, h.trustProxy(), "SSO 状态校验失败，请重新登录。")
		return
	}
	code := q.Get("code")
	if code == "" {
		ssoFail(w, r, h.trustProxy(), "SSO 回调缺少授权码。")
		return
	}
	redirectURI := strings.TrimRight(h.PublicURL, "/") + "/api/v1/auth/sso/callback"
	tokenResp, err := provider.ExchangeCode(r.Context(), code, redirectURI, st.Verifier)
	if err != nil {
		h.Log.Warn("oidc token exchange failed", "err", err)
		ssoFail(w, r, h.trustProxy(), "SSO 登录失败，请重试。")
		return
	}
	claims, err := provider.VerifyIDToken(r.Context(), tokenResp.IDToken, st.Nonce)
	if err != nil {
		h.Log.Warn("oidc id_token rejected", "err", err)
		ssoFail(w, r, h.trustProxy(), "SSO 身份校验失败，请重试。")
		return
	}
	if claims.Email == "" || (provider.cfg.SyncGroups && len(claims.Groups) == 0) {
		if err := provider.FetchUserInfo(r.Context(), tokenResp.AccessToken, claims); err != nil {
			h.Log.Warn("oidc userinfo failed", "err", err)
		}
	}
	u, created, err := h.provisionOIDCUserWithProvider(r.Context(), provider, claims)
	if err != nil {
		h.Log.Warn("oidc provisioning rejected", "err", err)
		var userErr ssoUserError
		if errors.As(err, &userErr) {
			ssoFail(w, r, h.trustProxy(), userErr.msg)
		} else {
			ssoFail(w, r, h.trustProxy(), "SSO 登录处理失败，请稍后重试。")
		}
		return
	}
	ip := api.ClientIP(r, h.trustProxy(), h.TrustProxyHops)
	ua := r.UserAgent()
	sess, err := h.Sessions.Create(r.Context(), u.ID, ip, ua)
	if err != nil {
		h.Log.Error("create session for sso failed", "err", err)
		ssoFail(w, r, h.trustProxy(), "创建登录会话失败，请重试。")
		return
	}
	SetCookie(w, r, sess.Token, sess.ExpiresAt, h.trustProxy())
	action := audit.ActionSSOLogin
	if created {
		action = audit.ActionSSORegister
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: u.ID, ActorAuthType: audit.AuthSession, Action: action,
		IP: ip, UserAgent: ua,
		Detail: map[string]any{"provider": provider.cfg.Issuer},
	})
	http.Redirect(w, r, "/gallery", http.StatusFound)
}

// SSOStart exposes the OIDC login initiation handler.
func (h *Handlers) SSOStart() http.HandlerFunc { return h.ssoStart }

// SSOCallback exposes the OIDC callback handler.
func (h *Handlers) SSOCallback() http.HandlerFunc { return h.ssoCallback }
