// Package share serves public/protected album share pages: metadata, the
// password unlock flow (Argon2id + per-code lockout) and image listing.
package share

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"math"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	"scenery/server/ent/album"
	"scenery/server/ent/albumimage"
	entimage "scenery/server/ent/image"
	"scenery/server/ent/predicate"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/auth"
	"scenery/server/internal/config"
	"scenery/server/internal/db"
	"scenery/server/internal/image"
	"scenery/server/internal/sharetoken"
)

const (
	shareCookieTTL   = 12 * time.Hour
	maxFailures      = 5
	shareCodeCharset = "abcdefghjkmnpqrstuvwxyz23456789"
)

// Handlers implements the share endpoints.
type Handlers struct {
	DB  *db.DB
	Cfg *config.Config

	TrustProxy     bool
	TrustProxyHops int
	lockout        time.Duration

	mu       sync.Mutex
	failures map[string]*failState // key: code|ip
}

type failState struct {
	count       int
	lockedUntil time.Time
}

// NewHandlers builds the handler set.
func NewHandlers(dbp *db.DB, cfg *config.Config, trustProxy bool) *Handlers {
	lockout := 15 * time.Minute
	hops := 1
	if cfg != nil {
		if cfg.ShareLockout > 0 {
			lockout = cfg.ShareLockout
		}
		if cfg.TrustProxyHops > 0 {
			hops = cfg.TrustProxyHops
		}
	}
	return &Handlers{
		DB: dbp, Cfg: cfg, TrustProxy: trustProxy, TrustProxyHops: hops,
		lockout: lockout, failures: map[string]*failState{},
	}
}

// Route mounts the public share endpoints (rate limiting at the router).
func (h *Handlers) Route(r chi.Router) {
	r.Get("/shares/{code}", h.info)
	r.Post("/shares/{code}/unlock", h.unlock)
	r.Get("/shares/{code}/images", h.images)
}

// Info returns the share metadata handler.
func (h *Handlers) Info() http.HandlerFunc { return h.info }

// Unlock returns the password unlock handler.
func (h *Handlers) Unlock() http.HandlerFunc { return h.unlock }

// Images returns the share image listing handler.
func (h *Handlers) Images() http.HandlerFunc { return h.images }

// NewShareCode generates a 12-char share code.
func NewShareCode() string {
	b := make([]byte, 12)
	for i := range b {
		b[i] = shareCodeCharset[randInt(len(shareCodeCharset))]
	}
	return string(b)
}

func randInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

// ---- handlers ---------------------------------------------------------------

// loadShare finds the album by share code and checks expiry.
func (h *Handlers) loadShare(r *http.Request) (*ent.Album, error) {
	code := chi.URLParam(r, "code")
	a, err := h.DB.Album.Query().
		Where(album.ShareCodeEQ(code)).
		WithOwner().
		Only(r.Context())
	if ent.IsNotFound(err) {
		return nil, api.ErrNotFound("分享链接不存在或已关闭。")
	}
	if err != nil {
		return nil, err
	}
	if a.ShareExpiresAt != nil && a.ShareExpiresAt.Before(time.Now().UTC()) {
		return nil, api.ErrNotFound("分享链接已过期。")
	}
	return a, nil
}

func (h *Handlers) info(w http.ResponseWriter, r *http.Request) {
	a, err := h.loadShare(r)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	count, _ := h.DB.AlbumImage.Query().
		Where(albumimage.AlbumIDEQ(a.ID), albumimage.HasImageWith(entimage.DeletedAtIsNil())).
		Count(r.Context())

	protected := a.SharePasswordHash != nil && *a.SharePasswordHash != ""
	unlocked := !protected || sharetoken.Verify(h.Cfg.SecretKey, r, *a.ShareCode)

	dto := map[string]any{
		"name":              a.Name,
		"image_count":       count,
		"requires_password": protected,
		"locked":            !unlocked,
		"owner_username":    a.Edges.Owner.Username,
	}
	if unlocked {
		dto["description"] = strPtr(a.Description)
		dto["expires_at"] = strPtrTime(a.ShareExpiresAt)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": dto})
}

func (h *Handlers) unlock(w http.ResponseWriter, r *http.Request) {
	a, err := h.loadShare(r)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	code := *a.ShareCode
	ip := api.ClientIP(r, h.TrustProxy, h.TrustProxyHops)

	// Lockout check.
	h.mu.Lock()
	key := code + "|" + ip
	if fs, ok := h.failures[key]; ok {
		if now := time.Now().UTC(); now.Before(fs.lockedUntil) {
			remaining := int(math.Ceil(fs.lockedUntil.Sub(now).Seconds()))
			if remaining < 1 {
				remaining = 1
			}
			h.mu.Unlock()
			api.RetryAfterHeader(w, remaining)
			api.WriteError(w, r, api.NewError(http.StatusTooManyRequests, "SHARE_LOCKOUT",
				"密码错误次数过多，请稍后重试。"))
			return
		}
	}
	h.mu.Unlock()

	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}

	hash := ""
	if a.SharePasswordHash != nil {
		hash = *a.SharePasswordHash
	}
	ok, err := auth.VerifyPassword(req.Password, hash)
	if err != nil || !ok {
		h.recordFailure(code, ip)
		audit.Write(r.Context(), h.DB.Client, audit.Entry{
			ActorAuthType: audit.AuthAnon, Action: audit.ActionShareFailed,
			TargetType: "album", TargetID: a.ShortID, IP: ip, UserAgent: r.UserAgent(),
		})
		api.WriteError(w, r, api.ErrForbidden("相册访问密码不正确。"))
		return
	}
	h.clearFailure(code, ip)

	sharetoken.Issue(w, r, h.Cfg.SecretKey, code, h.TrustProxy)
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorAuthType: audit.AuthAnon, Action: audit.ActionShareUnlocked,
		TargetType: "album", TargetID: a.ShortID, IP: ip, UserAgent: r.UserAgent(),
	})
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]bool{"ok": true}})
}

func (h *Handlers) images(w http.ResponseWriter, r *http.Request) {
	a, err := h.loadShare(r)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	protected := a.SharePasswordHash != nil && *a.SharePasswordHash != ""
	if protected && !sharetoken.Verify(h.Cfg.SecretKey, r, *a.ShareCode) {
		api.WriteError(w, r, api.ErrForbidden("请先输入访问密码。"))
		return
	}

	limit := 40
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		n := 0
		valid := true
		for _, c := range v {
			if c < '0' || c > '9' {
				valid = false
				break
			}
			n = n*10 + int(c-'0')
			if n > 100 {
				valid = false
				break
			}
		}
		if valid && n > 0 {
			limit = n
		}
	}

	basePreds := []predicate.Image{
		entimage.HasAlbumLinksWith(albumimage.AlbumIDEQ(a.ID)),
		entimage.DeletedAtIsNil(),
	}
	total, err := h.DB.Image.Query().Where(basePreds...).Count(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	preds := append([]predicate.Image{}, basePreds...)
	if cur := decodeShareCursor(r.URL.Query().Get("cursor")); cur != nil {
		preds = append(preds, entimage.Or(
			entimage.CreatedAtLT(cur.Time),
			entimage.And(entimage.CreatedAtEQ(cur.Time), entimage.IDLT(cur.ID)),
		))
	}
	rows, err := h.DB.Image.Query().
		Where(preds...).
		WithBlob(func(bq *ent.BlobQuery) { bq.WithVariants().WithPolicy() }).
		WithAlbumLinks(func(aq *ent.AlbumImageQuery) { aq.WithAlbum() }).
		Order(ent.Desc(entimage.FieldCreatedAt), ent.Desc(entimage.FieldID)).
		Limit(limit + 1).
		All(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	var next any
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		next = encodeShareCursor(last.CreatedAt, last.ID)
	}

	views := make([]image.View, 0, len(rows))
	for _, img := range rows {
		v := image.BuildView(img, image.BaseFor(img, h.Cfg.PublicURL))
		// Share viewers see the share URL, not management fields.
		v.DeletedAt = nil
		v.PurgeAfter = nil
		v.DaysLeft = nil
		views = append(views, v)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"data": views,
		"meta": map[string]any{"next_cursor": next, "has_more": hasMore, "total": total},
	})
}

type shareCursor struct {
	Time time.Time
	ID   string
}

func encodeShareCursor(t time.Time, id string) string {
	raw := t.UTC().Format(time.RFC3339Nano) + "|" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeShareCursor(raw string) *shareCursor {
	if raw == "" {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 || parts[1] == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return nil
	}
	return &shareCursor{Time: t, ID: parts[1]}
}

// ---- lockout bookkeeping ---------------------------------------------------

func (h *Handlers) recordFailure(code, ip string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := code + "|" + ip
	if len(h.failures) > 1024 {
		now := time.Now().UTC()
		for k, v := range h.failures {
			if !now.Before(v.lockedUntil) && v.count == 0 {
				delete(h.failures, k)
			}
		}
	}
	fs, ok := h.failures[key]
	if !ok {
		fs = &failState{}
		h.failures[key] = fs
	}
	fs.count++
	if fs.count >= maxFailures {
		fs.lockedUntil = time.Now().UTC().Add(h.lockout)
		fs.count = 0
	}
}

func (h *Handlers) clearFailure(code, ip string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.failures, code+"|"+ip)
}

func strPtr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func strPtrTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}
