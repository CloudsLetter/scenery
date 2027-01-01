package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"scenery/server/internal/config"
)

const oidcStateCookieName = "scenery_oidc_state"

type oidcState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Expires  int64  `json:"e"`
}

func signOIDCState(secret []byte, st oidcState) (string, error) {
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(body))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return body + "." + sig, nil
}

func verifyOIDCState(secret []byte, raw string) (*oidcState, error) {
	parts := strings.SplitN(raw, ".", 2)
	if len(parts) != 2 {
		return nil, errors.New("invalid oidc state cookie")
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(parts[0]))
	want := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || subtle.ConstantTimeCompare(want, got) != 1 {
		return nil, errors.New("invalid oidc state signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("invalid oidc state payload")
	}
	var st oidcState
	if err := json.Unmarshal(payload, &st); err != nil {
		return nil, errors.New("invalid oidc state json")
	}
	if st.Expires == 0 || time.Now().Unix() > st.Expires {
		return nil, errors.New("oidc state expired")
	}
	if st.State == "" || st.Nonce == "" || st.Verifier == "" {
		return nil, errors.New("incomplete oidc state")
	}
	return &st, nil
}

type oidcDiscovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

type oidcKey struct {
	Kid string
	Alg string
	Pub crypto.PublicKey
}

type OIDCProvider struct {
	cfg     config.OIDCConfig
	secret  []byte
	client  *http.Client
	mu      sync.Mutex
	disc    *oidcDiscovery
	keys    []oidcKey
	fetched time.Time
}

func NewOIDCProvider(cfg config.OIDCConfig, secret []byte) *OIDCProvider {
	if !cfg.Enabled {
		return nil
	}
	return &OIDCProvider{
		cfg:    cfg,
		secret: secret,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

func (p *OIDCProvider) Discovery(ctx context.Context) (*oidcDiscovery, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.discoveryLocked(ctx)
}

func (p *OIDCProvider) discoveryLocked(ctx context.Context) (*oidcDiscovery, error) {
	if p.disc != nil {
		return p.disc, nil
	}
	endpoint := p.cfg.Issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch oidc discovery: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch oidc discovery: status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var d oidcDiscovery
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("parse oidc discovery: %w", err)
	}
	if strings.TrimRight(d.Issuer, "/") != strings.TrimRight(p.cfg.Issuer, "/") {
		return nil, errors.New("oidc discovery issuer mismatch")
	}
	if d.AuthorizationEndpoint == "" || d.TokenEndpoint == "" || d.JWKSURI == "" {
		return nil, errors.New("oidc discovery missing endpoints")
	}
	p.disc = &d
	return p.disc, nil
}

func (p *OIDCProvider) AuthCodeURL(ctx context.Context, state, nonce, challenge, redirectURI string) (string, error) {
	disc, err := p.Discovery(ctx)
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", p.cfg.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", p.cfg.Scopes)
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	sep := "?"
	if strings.Contains(disc.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	return disc.AuthorizationEndpoint + sep + q.Encode(), nil
}

type oidcTokenResponse struct {
	IDToken     string `json:"id_token"`
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
	Error       string `json:"error"`
}

func (p *OIDCProvider) ExchangeCode(ctx context.Context, code, redirectURI, verifier string) (*oidcTokenResponse, error) {
	disc, err := p.Discovery(ctx)
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", p.cfg.ClientID)
	form.Set("code_verifier", verifier)
	if p.cfg.ClientSecret != "" {
		form.Set("client_secret", p.cfg.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, disc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oidc token exchange: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var tr oidcTokenResponse
	if err := json.Unmarshal(raw, &tr); err != nil {
		return nil, fmt.Errorf("parse oidc token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || tr.Error != "" {
		return nil, fmt.Errorf("oidc token exchange failed: status=%d error=%s", resp.StatusCode, tr.Error)
	}
	if tr.IDToken == "" {
		return nil, errors.New("oidc token response missing id_token")
	}
	return &tr, nil
}

func (p *OIDCProvider) fetchJWKS(ctx context.Context) ([]oidcKey, error) {
	disc, err := p.Discovery(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, disc.JWKSURI, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch oidc jwks: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch oidc jwks: status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var doc struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			Alg string `json:"alg"`
			Use string `json:"use"`
			N   string `json:"n"`
			E   string `json:"e"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse oidc jwks: %w", err)
	}
	keys := make([]oidcKey, 0, len(doc.Keys))
	for _, k := range doc.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		switch k.Kty {
		case "RSA":
			nb, err := base64.RawURLEncoding.DecodeString(k.N)
			if err != nil {
				continue
			}
			eb, err := base64.RawURLEncoding.DecodeString(k.E)
			if err != nil {
				continue
			}
			pub := &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: int(new(big.Int).SetBytes(eb).Int64())}
			if pub.N.Sign() <= 0 || pub.E < 3 {
				continue
			}
			keys = append(keys, oidcKey{Kid: k.Kid, Alg: k.Alg, Pub: pub})
		case "EC":
			xb, err := base64.RawURLEncoding.DecodeString(k.X)
			if err != nil {
				continue
			}
			yb, err := base64.RawURLEncoding.DecodeString(k.Y)
			if err != nil {
				continue
			}
			var curve elliptic.Curve
			switch k.Crv {
			case "P-256":
				curve = elliptic.P256()
			case "P-384":
				curve = elliptic.P384()
			case "P-521":
				curve = elliptic.P521()
			default:
				continue
			}
			keys = append(keys, oidcKey{Kid: k.Kid, Alg: k.Alg, Pub: &ecdsa.PublicKey{
				Curve: curve,
				X:     new(big.Int).SetBytes(xb),
				Y:     new(big.Int).SetBytes(yb),
			}})
		}
	}
	if len(keys) == 0 {
		return nil, errors.New("oidc jwks has no usable keys")
	}
	return keys, nil
}

func (p *OIDCProvider) keysFor(ctx context.Context, kid, alg string) ([]oidcKey, error) {
	p.mu.Lock()
	cached := p.keys
	fresh := len(cached) > 0 && time.Since(p.fetched) <= time.Hour
	p.mu.Unlock()
	if !fresh {
		keys, err := p.fetchJWKS(ctx)
		if err != nil {
			return nil, err
		}
		p.mu.Lock()
		p.keys = keys
		p.fetched = time.Now()
		p.mu.Unlock()
		cached = keys
	}

	match := func(list []oidcKey) []oidcKey {
		out := make([]oidcKey, 0, len(list))
		for _, k := range list {
			if kid != "" && k.Kid != "" && k.Kid != kid {
				continue
			}
			if k.Alg != "" && alg != "" && k.Alg != alg {
				continue
			}
			out = append(out, k)
		}
		return out
	}
	out := match(cached)
	if len(out) == 0 {
		// Key rotation: refresh once on cache miss.
		keys, err := p.fetchJWKS(ctx)
		if err != nil {
			return nil, err
		}
		p.mu.Lock()
		p.keys = keys
		p.fetched = time.Now()
		p.mu.Unlock()
		out = match(keys)
	}
	if len(out) == 0 {
		return nil, errors.New("oidc signing key not found")
	}
	return out, nil
}

type oidcAudience []string

func (a *oidcAudience) UnmarshalJSON(raw []byte) error {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		*a = []string{single}
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return err
	}
	*a = list
	return nil
}

type flexBool bool

func (b *flexBool) UnmarshalJSON(raw []byte) error {
	var v bool
	if err := json.Unmarshal(raw, &v); err == nil {
		*b = flexBool(v)
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		*b = flexBool(strings.EqualFold(s, "true"))
		return nil
	}
	*b = false
	return nil
}

type stringList []string

func (l *stringList) UnmarshalJSON(raw []byte) error {
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		*l = list
		return nil
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		if single == "" {
			*l = nil
		} else {
			*l = []string{single}
		}
		return nil
	}
	*l = nil
	return nil
}

type oidcClaims struct {
	Issuer            string       `json:"iss"`
	Subject           string       `json:"sub"`
	Audience          oidcAudience `json:"aud"`
	ExpiresAt         int64        `json:"exp"`
	NotBefore         int64        `json:"nbf"`
	IssuedAt          int64        `json:"iat"`
	Nonce             string       `json:"nonce"`
	Email             string       `json:"email"`
	EmailVerified     flexBool     `json:"email_verified"`
	PreferredUsername string       `json:"preferred_username"`
	Name              string       `json:"name"`
	Groups            stringList   `json:"groups"`
}

func hashForAlg(alg string) (crypto.Hash, error) {
	switch alg {
	case "RS256", "ES256":
		return crypto.SHA256, nil
	case "RS384", "ES384":
		return crypto.SHA384, nil
	case "RS512", "ES512":
		return crypto.SHA512, nil
	default:
		return 0, fmt.Errorf("unsupported jwt alg %q", alg)
	}
}

func newHash(h crypto.Hash) hash.Hash {
	switch h {
	case crypto.SHA384:
		return sha512.New384()
	case crypto.SHA512:
		return sha512.New()
	default:
		return sha256.New()
	}
}

func verifyJWTSignature(alg string, pub crypto.PublicKey, signingInput string, sig []byte) error {
	h, err := hashForAlg(alg)
	if err != nil {
		return err
	}
	hasher := newHash(h)
	hasher.Write([]byte(signingInput))
	digest := hasher.Sum(nil)
	switch {
	case strings.HasPrefix(alg, "RS"):
		rsaPub, ok := pub.(*rsa.PublicKey)
		if !ok {
			return errors.New("jwk type does not match alg")
		}
		return rsa.VerifyPKCS1v15(rsaPub, h, digest, sig)
	case strings.HasPrefix(alg, "ES"):
		ecPub, ok := pub.(*ecdsa.PublicKey)
		if !ok {
			return errors.New("jwk type does not match alg")
		}
		size := (ecPub.Curve.Params().BitSize + 7) / 8
		if len(sig) != size*2 {
			return errors.New("invalid ecdsa signature length")
		}
		r := new(big.Int).SetBytes(sig[:size])
		s := new(big.Int).SetBytes(sig[size:])
		if !ecdsa.Verify(ecPub, digest, r, s) {
			return errors.New("invalid ecdsa signature")
		}
		return nil
	default:
		return fmt.Errorf("unsupported jwt alg %q", alg)
	}
}

func (p *OIDCProvider) VerifyIDToken(ctx context.Context, raw, expectedNonce string) (*oidcClaims, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed id_token")
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, err
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return nil, err
	}
	if header.Alg == "" || header.Alg == "none" {
		return nil, errors.New("invalid id_token alg")
	}
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var claims oidcClaims
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		return nil, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, err
	}
	keys, err := p.keysFor(ctx, header.Kid, header.Alg)
	if err != nil {
		return nil, err
	}
	valid := false
	for _, k := range keys {
		if verifyJWTSignature(header.Alg, k.Pub, parts[0]+"."+parts[1], sig) == nil {
			valid = true
			break
		}
	}
	if !valid {
		return nil, errors.New("invalid id_token signature")
	}
	now := time.Now().Unix()
	if strings.TrimRight(claims.Issuer, "/") != strings.TrimRight(p.cfg.Issuer, "/") {
		return nil, errors.New("id_token issuer mismatch")
	}
	if claims.Subject == "" {
		return nil, errors.New("id_token missing subject")
	}
	audOK := false
	for _, aud := range claims.Audience {
		if aud == p.cfg.ClientID {
			audOK = true
			break
		}
	}
	if !audOK {
		return nil, errors.New("id_token audience mismatch")
	}
	if claims.ExpiresAt == 0 || now > claims.ExpiresAt+60 {
		return nil, errors.New("id_token expired")
	}
	if claims.NotBefore > 0 && now+60 < claims.NotBefore {
		return nil, errors.New("id_token not yet valid")
	}
	if expectedNonce != "" && subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(expectedNonce)) != 1 {
		return nil, errors.New("id_token nonce mismatch")
	}
	return &claims, nil
}

func (p *OIDCProvider) FetchUserInfo(ctx context.Context, accessToken string, claims *oidcClaims) error {
	if accessToken == "" {
		return nil
	}
	disc, err := p.Discovery(ctx)
	if err != nil || disc.UserinfoEndpoint == "" {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, disc.UserinfoEndpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("oidc userinfo status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var info oidcClaims
	if err := json.Unmarshal(raw, &info); err != nil {
		return err
	}
	if claims.Email == "" {
		claims.Email = info.Email
		claims.EmailVerified = info.EmailVerified
	}
	if claims.PreferredUsername == "" {
		claims.PreferredUsername = info.PreferredUsername
	}
	if claims.Name == "" {
		claims.Name = info.Name
	}
	if len(claims.Groups) == 0 {
		claims.Groups = info.Groups
	}
	return nil
}
