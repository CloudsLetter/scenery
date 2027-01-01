package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"scenery/server/ent"
	"scenery/server/ent/user"
	"scenery/server/internal/config"
)

type fakeOIDC struct {
	t      *testing.T
	server *httptest.Server
	key    *rsa.PrivateKey
	mu     sync.Mutex
	nonce  string
	claims map[string]any
	fail   bool
}

func newFakeOIDC(t *testing.T) *fakeOIDC {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeOIDC{
		t: t, key: key,
		claims: map[string]any{
			"sub": "sub-1", "email": "sso@example.com", "email_verified": true,
			"preferred_username": "sso-user", "groups": []string{"Editors"},
		},
	}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": base, "authorization_endpoint": base + "/authorize",
				"token_endpoint": base + "/token", "jwks_uri": base + "/jwks",
				"userinfo_endpoint": base + "/userinfo",
			})
		case "/jwks":
			e := big.NewInt(int64(key.PublicKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
				"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
				"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(e),
			}}})
		case "/token":
			_ = r.ParseForm()
			f.mu.Lock()
			fail := f.fail
			n := f.nonce
			claims := map[string]any{}
			for k, v := range f.claims {
				claims[k] = v
			}
			f.mu.Unlock()
			if fail || r.Form.Get("code") == "" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			claims["iss"] = base
			claims["aud"] = "scenery"
			claims["exp"] = time.Now().Add(time.Hour).Unix()
			claims["iat"] = time.Now().Unix()
			claims["nonce"] = n
			header, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "k1", "typ": "JWT"})
			payload, _ := json.Marshal(claims)
			input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
			h := sha256.Sum256([]byte(input))
			sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "at", "token_type": "Bearer",
				"id_token": input + "." + base64.RawURLEncoding.EncodeToString(sig),
			})
		case "/userinfo":
			f.mu.Lock()
			email, _ := f.claims["email"].(string)
			groups, _ := f.claims["groups"].([]string)
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub": "sub-1", "email": email, "email_verified": true,
				"preferred_username": "userinfo-name", "groups": groups,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeOIDC) setNonce(n string) {
	f.mu.Lock()
	f.nonce = n
	f.mu.Unlock()
}

func (f *fakeOIDC) setClaim(k string, v any) {
	f.mu.Lock()
	f.claims[k] = v
	f.mu.Unlock()
}

func (f *fakeOIDC) setFail(v bool) {
	f.mu.Lock()
	f.fail = v
	f.mu.Unlock()
}

func newTestSSOProvider(f *fakeOIDC, extra func(*config.OIDCConfig)) *OIDCProvider {
	cfg := config.OIDCConfig{
		Enabled: true, Issuer: f.server.URL, ClientID: "scenery",
		Scopes: "openid email profile", DisplayName: "SSO", AutoCreate: true,
	}
	if extra != nil {
		extra(&cfg)
	}
	return NewOIDCProvider(cfg, []byte("0123456789abcdef0123456789abcdef"))
}

func TestOIDCProviderProtocol(t *testing.T) {
	if NewOIDCProvider(config.OIDCConfig{}, nil) != nil {
		t.Fatal("disabled config must return nil provider")
	}
	fake := newFakeOIDC(t)
	provider := newTestSSOProvider(fake, nil)
	ctx := context.Background()

	disc, err := provider.Discovery(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if disc.TokenEndpoint != fake.server.URL+"/token" {
		t.Fatalf("discovery: %+v", disc)
	}
	if _, err := provider.Discovery(ctx); err != nil {
		t.Fatal(err)
	}
	authURL, err := provider.AuthCodeURL(ctx, "state", "nonce", "challenge", "http://cb")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != "scenery" || q.Get("state") != "state" || q.Get("nonce") != "nonce" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("auth url: %s", authURL)
	}

	fake.setNonce("nonce")
	tr, err := provider.ExchangeCode(ctx, "code", "http://cb", "verifier")
	if err != nil {
		t.Fatal(err)
	}
	claims, err := provider.VerifyIDToken(ctx, tr.IDToken, "nonce")
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != "sub-1" || !bool(claims.EmailVerified) {
		t.Fatalf("claims: %+v", claims)
	}
	if err := provider.FetchUserInfo(ctx, tr.AccessToken, claims); err != nil {
		t.Fatal(err)
	}
	if claims.Email != "sso@example.com" || len(claims.Groups) != 1 {
		t.Fatalf("userinfo merge: %+v", claims)
	}

	fake.setFail(true)
	if _, err := provider.ExchangeCode(ctx, "code", "http://cb", "verifier"); err == nil {
		t.Fatal("expected exchange failure")
	}
}

func TestPermissionsAndSessionIdentity(t *testing.T) {
	if _, err := NormalizeGroupPermissions([]string{"admin"}); err == nil {
		t.Fatal("admin permission must be rejected in groups")
	}
	perms, err := NormalizeGroupPermissions([]string{"albums:read", "images:read", "albums:read", " "})
	if err != nil {
		t.Fatal(err)
	}
	if len(perms) != 2 || perms[0] != ScopeImagesRead || perms[1] != ScopeAlbumsRead {
		t.Fatalf("normalized: %v", perms)
	}
	if got := EffectivePermissions("admin", nil); len(got) == 0 || !contains(got, ScopeAdmin) {
		t.Fatalf("admin perms: %v", got)
	}
	if got := EffectivePermissions("member", nil); len(got) != len(MemberScopes) {
		t.Fatalf("default member perms: %v", got)
	}
	groups := []*ent.Group{
		{Permissions: []string{ScopeImagesRead, "unknown"}},
		{Permissions: []string{ScopeAlbumsRead}},
	}
	got := EffectivePermissions("member", groups)
	if len(got) != 2 || !contains(got, ScopeImagesRead) || !contains(got, ScopeAlbumsRead) {
		t.Fatalf("union perms: %v", got)
	}

	d := testClient(t)
	ctx := context.Background()
	u, err := CreateUser(ctx, d.Client, "sessionuser", "sess@example.com", "password12345", "member")
	if err != nil {
		t.Fatal(err)
	}
	group, err := d.Client.Group.Create().
		SetName("Readers").SetPermissions([]string{ScopeImagesRead}).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Client.User.UpdateOneID(u.ID).AddGroupIDs(group.ID).Save(ctx); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(d.Client)
	sess, err := mgr.Create(ctx, u.ID, "127.0.0.1", "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	row, err := mgr.Validate(ctx, sess.Token)
	if err != nil {
		t.Fatal(err)
	}
	id, err := mgr.IdentityFromSession(ctx, row)
	if err != nil {
		t.Fatal(err)
	}
	if !id.HasScope(ScopeImagesRead) || id.HasScope(ScopeImagesWrite) || id.HasScope(ScopeAdmin) {
		t.Fatalf("group session scopes: %+v", id.Permissions)
	}
	if err := mgr.Revoke(ctx, sess.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Validate(ctx, sess.Token); err == nil {
		t.Fatal("revoked session still valid")
	}
}

func TestSSOHandlersAndProvisioning(t *testing.T) {
	fake := newFakeOIDC(t)
	provider := newTestSSOProvider(fake, func(c *config.OIDCConfig) {
		c.SyncGroups = true
		c.AllowedDomains = []string{"example.com"}
	})
	d := testClient(t)
	ctx := context.Background()
	group, err := d.Client.Group.Create().
		SetName("Editors").SetPermissions([]string{ScopeImagesRead}).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handlers{
		DB:        d,
		Sessions:  NewManager(d.Client),
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicURL: "http://test.local",
		OIDC:      provider,
	}

	startReq := httptest.NewRequest("GET", "/api/v1/auth/sso/start", nil)
	startRec := httptest.NewRecorder()
	h.SSOStart()(startRec, startReq)
	if startRec.Code != http.StatusFound {
		t.Fatalf("start status %d", startRec.Code)
	}
	loc, err := url.Parse(startRec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := loc.Query().Get("state")
	nonce := loc.Query().Get("nonce")
	var stateCookie *http.Cookie
	for _, c := range startRec.Result().Cookies() {
		if c.Name == oidcStateCookieName {
			stateCookie = c
		}
	}
	if state == "" || nonce == "" || stateCookie == nil {
		t.Fatal("start did not issue state cookie")
	}
	fake.setNonce(nonce)

	cbReq := httptest.NewRequest("GET", "/api/v1/auth/sso/callback?code=code&state="+url.QueryEscape(state), nil)
	cbReq.AddCookie(stateCookie)
	cbRec := httptest.NewRecorder()
	h.SSOCallback()(cbRec, cbReq)
	if cbRec.Code != http.StatusFound || cbRec.Header().Get("Location") != "/gallery" {
		t.Fatalf("callback: %d %q %s", cbRec.Code, cbRec.Header().Get("Location"), cbRec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("callback missing session cookie")
	}
	sessRow, err := h.Sessions.Validate(ctx, sessionCookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	id, err := h.Sessions.IdentityFromSession(ctx, sessRow)
	if err != nil {
		t.Fatal(err)
	}
	if !id.HasScope(ScopeImagesRead) || id.HasScope(ScopeImagesWrite) {
		t.Fatalf("sso group permissions: %v", id.Permissions)
	}
	u, err := d.Client.User.Query().Where(user.Email("sso@example.com")).WithGroups().Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.SSOIssuer == nil || *u.SSOIssuer != fake.server.URL || len(u.Edges.Groups) != 1 || u.Edges.Groups[0].ID != group.ID {
		t.Fatalf("sso user: %+v", u)
	}

	// Second login reuses the linked account and refreshes groups.
	fake.setClaim("groups", []string{})
	startRec2 := httptest.NewRecorder()
	h.SSOStart()(startRec2, httptest.NewRequest("GET", "/api/v1/auth/sso/start", nil))
	loc2, _ := url.Parse(startRec2.Header().Get("Location"))
	nonce2 := loc2.Query().Get("nonce")
	fake.setNonce(nonce2)
	var cookie2 *http.Cookie
	for _, c := range startRec2.Result().Cookies() {
		if c.Name == oidcStateCookieName {
			cookie2 = c
		}
	}
	cbReq2 := httptest.NewRequest("GET", "/api/v1/auth/sso/callback?code=code&state="+url.QueryEscape(loc2.Query().Get("state")), nil)
	cbReq2.AddCookie(cookie2)
	cbRec2 := httptest.NewRecorder()
	h.SSOCallback()(cbRec2, cbReq2)
	if cbRec2.Code != http.StatusFound {
		t.Fatalf("second callback status %d", cbRec2.Code)
	}
	count, _ := d.Client.User.Query().Where(user.Email("sso@example.com")).Count(ctx)
	if count != 1 {
		t.Fatalf("sso user duplicated: %d", count)
	}

	// Bad state and missing cookie fail back to /login.
	badReq := httptest.NewRequest("GET", "/api/v1/auth/sso/callback?code=code&state=wrong", nil)
	badReq.AddCookie(stateCookie)
	badRec := httptest.NewRecorder()
	h.SSOCallback()(badRec, badReq)
	if !strings.HasPrefix(badRec.Header().Get("Location"), "/login?sso_error=") {
		t.Fatalf("bad state redirect: %q", badRec.Header().Get("Location"))
	}
	noCookieRec := httptest.NewRecorder()
	h.SSOCallback()(noCookieRec, httptest.NewRequest("GET", "/api/v1/auth/sso/callback?code=code&state=x", nil))
	if !strings.HasPrefix(noCookieRec.Header().Get("Location"), "/login?sso_error=") {
		t.Fatalf("missing cookie redirect: %q", noCookieRec.Header().Get("Location"))
	}
	var nilHandler Handlers
	nilRec := httptest.NewRecorder()
	nilHandler.SSOStart()(nilRec, httptest.NewRequest("GET", "/api/v1/auth/sso/start", nil))
	if !strings.HasPrefix(nilRec.Header().Get("Location"), "/login?sso_error=") {
		t.Fatalf("nil provider start: %q", nilRec.Header().Get("Location"))
	}
}

func TestProvisionOIDCLinksExistingAndValidates(t *testing.T) {
	fake := newFakeOIDC(t)
	provider := newTestSSOProvider(fake, func(c *config.OIDCConfig) {
		c.AutoCreate = false
		c.AllowedDomains = nil
	})
	d := testClient(t)
	ctx := context.Background()
	existing, err := CreateUser(ctx, d.Client, "localuser", "local@example.com", "password12345", "member")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handlers{DB: d, OIDC: provider}
	claims := &oidcClaims{
		Subject: "sub-local", Email: "local@example.com", EmailVerified: false,
		PreferredUsername: "ignored",
	}
	if _, _, err := h.provisionOIDCUser(ctx, claims); err == nil {
		t.Fatal("unverified email must not auto-link")
	}
	claims.EmailVerified = true
	u, created, err := h.provisionOIDCUser(ctx, claims)
	if err != nil {
		t.Fatal(err)
	}
	if created || u.ID != existing.ID || u.SSOIssuer == nil || *u.SSOIssuer != fake.server.URL {
		t.Fatalf("existing link failed: created=%v user=%+v", created, u)
	}
	// Unknown user with AutoCreate disabled is rejected.
	claims.Subject = "sub-other"
	claims.Email = "new@example.com"
	if _, _, err := h.provisionOIDCUser(ctx, claims); err == nil {
		t.Fatal("expected auto-create disabled rejection")
	}
	// Disallowed domain is rejected.
	provider.cfg.AutoCreate = true
	provider.cfg.AllowedDomains = []string{"allowed.example"}
	if _, _, err := h.provisionOIDCUser(ctx, claims); err == nil {
		t.Fatal("expected domain rejection")
	}
	if normalizeSSOUsername("") != "user" || normalizeSSOUsername("Alice Smith") != "alice-smith" {
		t.Fatal("username normalization failed")
	}
	if _, err := uniqueSSOUsername(ctx, d.Client, "localuser"); err != nil {
		t.Fatal(err)
	}
	if allowedEmailDomain("a@example.com", []string{"example.com"}) != true || allowedEmailDomain("bad", nil) != true {
		t.Fatal("domain helper failed")
	}
}

func TestOIDCAdditionalValidationAndES256(t *testing.T) {
	fake := newFakeOIDC(t)
	provider := newTestSSOProvider(fake, nil)
	ctx := context.Background()
	for _, raw := range []string{"x", "a.b", "a.b.c", "eyJhbGciOiJub25lIn0.e30.x"} {
		if _, err := provider.VerifyIDToken(ctx, raw, "nonce"); err == nil {
			t.Fatalf("malformed token accepted: %q", raw)
		}
	}

	// ES256 verification path.
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	header, _ := json.Marshal(map[string]any{"alg": "ES256", "kid": "ec1"})
	payload, _ := json.Marshal(map[string]any{
		"iss": fake.server.URL, "sub": "ec-user", "aud": []string{"other", "scenery"},
		"exp": time.Now().Add(time.Hour).Unix(), "nonce": "n",
	})
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, ecKey, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	esProvider := &OIDCProvider{
		cfg: provider.cfg, secret: provider.secret,
		keys:    []oidcKey{{Kid: "ec1", Alg: "ES256", Pub: &ecKey.PublicKey}},
		fetched: time.Now(),
	}
	claims, err := esProvider.VerifyIDToken(ctx, input+"."+base64.RawURLEncoding.EncodeToString(sig), "n")
	if err != nil {
		t.Fatalf("es256 token: %v", err)
	}
	if claims.Subject != "ec-user" || len(claims.Audience) != 2 {
		t.Fatalf("es claims: %+v", claims)
	}

	// Flexible claim decoding variants.
	var aud oidcAudience
	if err := json.Unmarshal([]byte(`"single"`), &aud); err != nil || len(aud) != 1 {
		t.Fatalf("audience string: %v %v", aud, err)
	}
	var fb flexBool
	if err := json.Unmarshal([]byte(`"true"`), &fb); err != nil || !bool(fb) {
		t.Fatalf("flexBool string: %v %v", fb, err)
	}
	var sl stringList
	if err := json.Unmarshal([]byte(`"group-a"`), &sl); err != nil || len(sl) != 1 {
		t.Fatalf("stringList string: %v %v", sl, err)
	}

	// Discovery failure during SSO start redirects back to /login.
	dead := newFakeOIDC(t)
	deadURL := dead.server.URL
	dead.server.Close()
	badProvider := NewOIDCProvider(config.OIDCConfig{
		Enabled: true, Issuer: deadURL, ClientID: "scenery", Scopes: "openid", DisplayName: "SSO",
	}, []byte("0123456789abcdef0123456789abcdef"))
	h := &Handlers{
		DB: testClient(t), Sessions: NewManager(testClient(t).Client),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), PublicURL: "http://test.local", OIDC: badProvider,
	}
	rec := httptest.NewRecorder()
	h.SSOStart()(rec, httptest.NewRequest("GET", "/api/v1/auth/sso/start", nil))
	if !strings.HasPrefix(rec.Header().Get("Location"), "/login?sso_error=") {
		t.Fatalf("discovery failure redirect: %q", rec.Header().Get("Location"))
	}
}
