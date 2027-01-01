// Package delivery serves image bytes at /i/{shortId}/{filename} with
// visibility-aware authorization, short revalidating caching for public objects
// and short-lived HMAC signatures for private ones.
package delivery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	"scenery/server/ent/album"
	"scenery/server/ent/albumimage"
	"scenery/server/ent/image"
	"scenery/server/internal/api"
	"scenery/server/internal/auth"
	"scenery/server/internal/config"
	"scenery/server/internal/db"
	"scenery/server/internal/policy"
	"scenery/server/internal/sharetoken"
)

// Handler serves the delivery route.
type Handler struct {
	DB       *db.DB
	Cfg      *config.Config
	Registry *policy.Registry
}

// Route mounts GET/HEAD /i/{shortId}/{filename} on the root router.
func (h *Handler) Route(r chi.Router) {
	r.Get("/i/{shortId}/{filename}", h.Serve)
	r.Head("/i/{shortId}/{filename}", h.Serve)
}

// Variant selection: ?v=thumb|preview|webp|avif|orig (default webp).
func selectVariant(img *ent.Image, v string) (key string, mime string) {
	b := img.Edges.Blob
	byKind := map[string]string{}
	for _, vr := range b.Edges.Variants {
		byKind[string(vr.Kind)] = vr.StorageKey
	}
	switch v {
	case "orig":
		if b.OriginalKey != nil && *b.OriginalKey != "" {
			return *b.OriginalKey, b.MimeType
		}
		return b.PrimaryKey, "image/webp"
	case "thumb":
		if k, ok := byKind["thumb_400"]; ok {
			return k, "image/webp"
		}
	case "preview":
		if k, ok := byKind["preview_1200"]; ok {
			return k, "image/webp"
		}
	case "avif":
		if k, ok := byKind["avif"]; ok {
			return k, "image/avif"
		}
	}
	return b.PrimaryKey, "image/webp"
}

func (h *Handler) Serve(w http.ResponseWriter, r *http.Request) {
	shortID := chi.URLParam(r, "shortId")
	variant := r.URL.Query().Get("v")
	if variant == "" {
		variant = "webp"
	}

	img, err := h.DB.Image.Query().
		Where(image.ShortIDEQ(shortID)).
		WithBlob(func(bq *ent.BlobQuery) { bq.WithVariants().WithPolicy() }).
		Only(r.Context())
	if ent.IsNotFound(err) {
		api.WriteError(w, r, api.ErrNotFound(""))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}

	trashed := img.DeletedAt != nil
	if trashed {
		// Trashed images are only visible to their owner/admin identity.
		// Share cookies, signed URLs and anonymous requests stay 404.
		if !h.identityAuthorized(r, img) {
			api.WriteError(w, r, api.NewError(http.StatusNotFound, "NOT_FOUND", "资源不存在。"))
			return
		}
	} else if string(img.Visibility) == "private" && !h.authorized(r, img) {
		// Deliberately vague: private images are indistinguishable from
		// missing ones for strangers.
		api.WriteError(w, r, api.NewError(http.StatusNotFound, "NOT_FOUND", "资源不存在。"))
		return
	}

	key, mime := selectVariant(img, variant)
	b := img.Edges.Blob

	etag := `"` + b.Sha256[:16] + "-" + variant + "-" + string(img.Visibility) + "-" + strconv.FormatInt(img.UpdatedAt.UnixNano(), 10) + `"`
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Content-Type", mime)

	if string(img.Visibility) == "public" && !trashed {
		// Public objects are revalidated after a short TTL so visibility
		// changes and trash operations take effect promptly (no immutable
		// one-year cache bypass).
		w.Header().Set("Cache-Control", "public, max-age=300, must-revalidate")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("ETag", etag)

	driver, err := h.Registry.DriverFor(r.Context(), b.Edges.Policy)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	body, stat, err := driver.Open(r.Context(), key)
	if err != nil {
		api.WriteError(w, r, api.ErrNotFound(""))
		return
	}
	defer body.Close()
	if stat.SizeBytes > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(stat.SizeBytes, 10))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, body)
}

// identityAuthorized checks owner/admin authority carried by the request
// identity itself (session or bearer token), without share or signed URLs.
func (h *Handler) identityAuthorized(r *http.Request, img *ent.Image) bool {
	id := auth.FromContext(r.Context())
	if id == nil {
		return false
	}
	if id.AuthType == auth.AuthTypeSession {
		return id.IsAdmin() || id.UserID == img.OwnerID
	}
	if id.HasScope(auth.ScopeImagesRead) {
		// Bearer tokens need images:read; reading across owners needs the
		// admin scope on top of the admin role.
		return id.UserID == img.OwnerID || id.HasScope(auth.ScopeAdmin)
	}
	return false
}

// authorized decides private-image access: owner/admin session or token,
// valid HMAC signature, or a share cookie covering an album of the image.
func (h *Handler) authorized(r *http.Request, img *ent.Image) bool {
	if h.identityAuthorized(r, img) {
		return true
	}
	if sig := r.URL.Query().Get("s"); sig != "" {
		if exp, err := strconv.ParseInt(r.URL.Query().Get("e"), 10, 64); err == nil {
			if VerifySignature(h.Cfg.SecretKey, img.ShortID, currentVariant(r), exp, sig) {
				return true
			}
		}
	}
	// Share cookies: any album of this image unlocked in this browser.
	codes, err := h.DB.AlbumImage.Query().
		Where(albumimage.ImageIDEQ(img.ID)).
		QueryAlbum().
		Where(album.ShareCodeNotNil()).
		All(r.Context())
	if err != nil {
		return false
	}
	now := time.Now().UTC()
	for _, a := range codes {
		if a.ShareCode == nil || *a.ShareCode == "" {
			continue
		}
		if a.ShareExpiresAt != nil && !a.ShareExpiresAt.After(now) {
			continue
		}
		// An unprotected share link makes its album's images readable; a
		// password-protected share requires the unlocked share cookie.
		if a.SharePasswordHash == nil || *a.SharePasswordHash == "" {
			return true
		}
		if sharetoken.Verify(h.Cfg.SecretKey, r, *a.ShareCode) {
			return true
		}
	}
	return false
}

func currentVariant(r *http.Request) string {
	v := r.URL.Query().Get("v")
	if v == "" {
		return "webp"
	}
	return v
}

// SignURL builds a short-lived HMAC-signed delivery URL for a private image.
func SignURL(secret []byte, base, shortID, slug, variant string, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	exp := time.Now().UTC().Add(ttl)
	sig := signPayload(secret, shortID, variant, exp.Unix())
	url := fmt.Sprintf("%s/i/%s/%s?v=%s&e=%d&s=%s",
		strings.TrimRight(base, "/"), shortID, slug, variant, exp.Unix(), sig)
	return url, exp, nil
}

func signPayload(secret []byte, shortID, variant string, exp int64) string {
	mac := hmac.New(sha256.New, secret)
	fmt.Fprintf(mac, "%s|%s|%d", shortID, variant, exp)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature checks a signed URL parameter set.
func VerifySignature(secret []byte, shortID, variant string, exp int64, sig string) bool {
	if time.Now().UTC().Unix() > exp {
		return false
	}
	want := signPayload(secret, shortID, variant, exp)
	return hmac.Equal([]byte(want), []byte(sig))
}
