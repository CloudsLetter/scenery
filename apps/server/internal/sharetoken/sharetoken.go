// Package sharetoken implements the code-scoped share unlock cookie:
// value = "<unix-exp>|<hmac(secret, code|exp)>", HttpOnly, 12h.
package sharetoken

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// TTL of one unlock.
const TTL = 12 * time.Hour

// CookieName is the per-code cookie name.
func CookieName(code string) string { return "scenery_share_" + code }

// Issue writes the unlock cookie for the share code.
func Issue(w http.ResponseWriter, r *http.Request, secret []byte, code string, trustProxy bool) {
	exp := time.Now().UTC().Add(TTL)
	mac := hmac.New(sha256.New, secret)
	fmt.Fprintf(mac, "%s|%d", code, exp.Unix())
	value := fmt.Sprintf("%d|%s", exp.Unix(), hex.EncodeToString(mac.Sum(nil)))
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName(code),
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || (trustProxy && r.Header.Get("X-Forwarded-Proto") == "https"),
		MaxAge:   int(TTL.Seconds()),
	})
}

// Verify reports whether the request carries a valid unlock for the code.
func Verify(secret []byte, r *http.Request, code string) bool {
	c, err := r.Cookie(CookieName(code))
	if err != nil {
		return false
	}
	expRaw, sig, ok := split(c.Value)
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil {
		return false
	}
	if time.Now().UTC().Unix() > exp {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	fmt.Fprintf(mac, "%s|%d", code, exp)
	return hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(sig))
}

func split(v string) (string, string, bool) {
	for i := 0; i < len(v); i++ {
		if v[i] == '|' {
			return v[:i], v[i+1:], true
		}
	}
	return "", "", false
}
