// Package album implements album CRUD, covers, share configuration and the
// per-album image listing.
package album

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	"scenery/server/ent/album"
	"scenery/server/ent/albumimage"
	entimage "scenery/server/ent/image"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/auth"
	"scenery/server/internal/db"
	"scenery/server/internal/image"
	"scenery/server/internal/share"
)

// Handlers implements the album endpoints.
type Handlers struct {
	DB     *db.DB
	Images *image.Service
	Base   string // public link base (cfg.PublicURL)
}

// Route mounts the endpoints.
func (h *Handlers) Route(r chi.Router) {
	r.Get("/albums", h.list)
	r.Post("/albums", h.create)
	r.Get("/albums/{shortId}", h.get)
	r.Patch("/albums/{shortId}", h.update)
	r.Delete("/albums/{shortId}", h.delete)
	r.Get("/albums/{shortId}/images", h.images)
}

func (h *Handlers) owned(r *http.Request, shortID string) (*ent.Album, error) {
	id := auth.FromContext(r.Context())
	a, err := h.DB.Album.Query().
		Where(album.ShortIDEQ(shortID), album.OwnerIDEQ(id.UserID)).
		WithCoverImage(func(q *ent.ImageQuery) {
			q.WithBlob()
		}).
		Only(r.Context())
	if ent.IsNotFound(err) {
		return nil, api.ErrNotFound("相册不存在。")
	}
	return a, err
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	albums, err := h.DB.Album.Query().
		Where(album.OwnerIDEQ(id.UserID)).
		WithCoverImage(func(q *ent.ImageQuery) {
			q.WithBlob()
		}).
		Order(ent.Desc(album.FieldCreatedAt)).
		All(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	// Membership counts in one pass, excluding images sitting in the trash.
	counts := map[string]int{}
	if links, err := h.DB.AlbumImage.Query().
		Where(
			albumimage.HasImageWith(entimage.DeletedAtIsNil()),
			albumimage.HasAlbumWith(album.OwnerIDEQ(id.UserID)),
		).
		All(r.Context()); err == nil {
		for _, link := range links {
			counts[link.AlbumID]++
		}
	}
	out := make([]map[string]any, 0, len(albums))
	for _, a := range albums {
		out = append(out, dtoFor(a, counts[a.ID]))
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

func dtoFor(a *ent.Album, count int) map[string]any {
	dto := map[string]any{
		"id":          a.ID,
		"short_id":    a.ShortID,
		"name":        a.Name,
		"visibility":  string(a.Visibility),
		"image_count": count,
		"created_at":  iso(a.CreatedAt),
		"updated_at":  iso(a.UpdatedAt),
	}
	if a.Description != nil {
		dto["description"] = *a.Description
	} else {
		dto["description"] = nil
	}
	if a.ShareCode != nil {
		dto["share_code"] = *a.ShareCode
	} else {
		dto["share_code"] = nil
	}
	dto["share_protected"] = a.SharePasswordHash != nil && *a.SharePasswordHash != ""
	if a.ShareExpiresAt != nil {
		dto["share_expires_at"] = iso(*a.ShareExpiresAt)
	} else {
		dto["share_expires_at"] = nil
	}
	if cov := a.Edges.CoverImage; cov != nil && cov.DeletedAt == nil {
		thumb := ""
		if b := cov.Edges.Blob; b != nil {
			thumb = "/i/" + cov.ShortID + "/" + cov.SlugFilename + "?v=thumb"
		}
		dto["cover"] = map[string]any{"short_id": cov.ShortID, "title": cov.Title, "thumb_url": thumb}
	} else {
		dto["cover"] = nil
	}
	return dto
}

func iso(t time.Time) string { return t.Format("2006-01-02T15:04:05Z07:00") }

type createRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Visibility  string  `json:"visibility"`
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	var req createRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	if len(req.Name) < 1 || len(req.Name) > 128 {
		api.WriteError(w, r, api.ErrInvalid("相册名称长度须为 1–128 个字符。"))
		return
	}
	visibility := "private"
	if req.Visibility == "public" {
		visibility = "public"
	}
	create := h.DB.Album.Create().
		SetShortID(newShortID()).
		SetName(req.Name).
		SetOwnerID(id.UserID).
		SetVisibility(album.Visibility(visibility))
	if req.Description != nil {
		create = create.SetDescription(*req.Description)
	}
	a, err := create.Save(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionAlbumUpdated, TargetType: "album", TargetID: a.ShortID,
		Detail: map[string]any{"op": "create"},
	})
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": dtoFor(a, 0)})
}

type updateRequest struct {
	Name             *string
	Description      *string
	ClearDescription bool
	Visibility       *string
	CoverShortID     *string
	ClearCover       bool
	Share            *shareCfg
	ShareSet         bool
}

// UnmarshalJSON distinguishes missing fields from explicit JSON null/empty
// values for description, cover and share (P1-5 contract semantics).
func (r *updateRequest) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	isNull := func(b json.RawMessage) bool {
		return bytes.Equal(bytes.TrimSpace(b), []byte("null"))
	}
	if v, ok := raw["name"]; ok && !isNull(v) {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return err
		}
		r.Name = &s
	}
	if v, ok := raw["description"]; ok {
		if isNull(v) {
			r.ClearDescription = true
		} else {
			var s string
			if err := json.Unmarshal(v, &s); err != nil {
				return err
			}
			if s == "" {
				r.ClearDescription = true
			} else {
				r.Description = &s
			}
		}
	}
	if v, ok := raw["visibility"]; ok && !isNull(v) {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return err
		}
		r.Visibility = &s
	}
	if v, ok := raw["cover_short_id"]; ok {
		if isNull(v) {
			r.ClearCover = true
		} else {
			var s string
			if err := json.Unmarshal(v, &s); err != nil {
				return err
			}
			if s == "" {
				r.ClearCover = true
			} else {
				r.CoverShortID = &s
			}
		}
	}
	if v, ok := raw["share"]; ok {
		r.ShareSet = true
		if !isNull(v) {
			var cfg shareCfg
			if err := json.Unmarshal(v, &cfg); err != nil {
				return err
			}
			r.Share = &cfg
		}
	}
	return nil
}

type shareCfg struct {
	Enabled     *bool
	Password    *string
	PasswordSet bool
	ExpiresAt   *string
	ExpiresSet  bool
}

func (s *shareCfg) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	isNull := func(b json.RawMessage) bool {
		return bytes.Equal(bytes.TrimSpace(b), []byte("null"))
	}
	if v, ok := raw["enabled"]; ok && !isNull(v) {
		var b bool
		if err := json.Unmarshal(v, &b); err != nil {
			return err
		}
		s.Enabled = &b
	}
	if v, ok := raw["password"]; ok {
		s.PasswordSet = true
		if isNull(v) {
			s.Password = nil
		} else {
			var p string
			if err := json.Unmarshal(v, &p); err != nil {
				return err
			}
			s.Password = &p
		}
	}
	if v, ok := raw["expires_at"]; ok {
		s.ExpiresSet = true
		if isNull(v) {
			s.ExpiresAt = nil
		} else {
			var e string
			if err := json.Unmarshal(v, &e); err != nil {
				return err
			}
			s.ExpiresAt = &e
		}
	}
	return nil
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	a, err := h.owned(r, chi.URLParam(r, "shortId"))
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	var req updateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}

	upd := h.DB.Album.UpdateOneID(a.ID)
	if req.Name != nil {
		if len(*req.Name) < 1 || len(*req.Name) > 128 {
			api.WriteError(w, r, api.ErrInvalid("相册名称长度须为 1–128 个字符。"))
			return
		}
		upd = upd.SetName(*req.Name)
	}
	if req.ClearDescription {
		upd = upd.ClearDescription()
	} else if req.Description != nil {
		if len(*req.Description) > 1024 {
			api.WriteError(w, r, api.ErrInvalid("相册描述过长。"))
			return
		}
		upd = upd.SetDescription(*req.Description)
	}
	if req.Visibility != nil {
		if *req.Visibility != "public" && *req.Visibility != "private" {
			api.WriteError(w, r, api.ErrInvalid("可见性参数不正确。"))
			return
		}
		upd = upd.SetVisibility(album.Visibility(*req.Visibility))
	}
	if req.ClearCover {
		upd = upd.ClearCoverImageID()
	} else if req.CoverShortID != nil {
		img, err := h.DB.Image.Query().
			Where(entimage.ShortIDEQ(*req.CoverShortID), entimage.OwnerIDEQ(id.UserID), entimage.DeletedAtIsNil()).
			Only(r.Context())
		if ent.IsNotFound(err) {
			api.WriteError(w, r, api.ErrNotFound("封面图片不存在。"))
			return
		}
		if err != nil {
			api.WriteError(w, r, err)
			return
		}
		upd = upd.SetCoverImageID(img.ID)
	}
	if req.ShareSet {
		if req.Share == nil || (req.Share.Enabled != nil && !*req.Share.Enabled) {
			// share:null and share.enabled=false both close and wipe the share.
			upd = upd.ClearShareCode().ClearSharePasswordHash().ClearShareExpiresAt()
		} else {
			if a.ShareCode == nil || *a.ShareCode == "" {
				code := share.NewShareCode()
				upd = upd.SetShareCode(code)
			}
			if req.Share.PasswordSet {
				if req.Share.Password == nil || *req.Share.Password == "" {
					upd = upd.ClearSharePasswordHash()
				} else {
					if len(*req.Share.Password) > 72 {
						api.WriteError(w, r, api.ErrInvalid("相册密码过长。"))
						return
					}
					hash, err := auth.HashPassword(*req.Share.Password)
					if err != nil {
						api.WriteError(w, r, err)
						return
					}
					upd = upd.SetSharePasswordHash(hash)
				}
			}
			if req.Share.ExpiresSet {
				if req.Share.ExpiresAt == nil || *req.Share.ExpiresAt == "" {
					upd = upd.ClearShareExpiresAt()
				} else {
					t, err := timeParse(*req.Share.ExpiresAt)
					if err != nil {
						api.WriteError(w, r, api.ErrInvalid("分享过期时间格式不正确。"))
						return
					}
					upd = upd.SetShareExpiresAt(t)
				}
			}
		}
	}

	if _, err := upd.Save(r.Context()); err != nil {
		api.WriteError(w, r, err)
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionAlbumUpdated, TargetType: "album", TargetID: a.ShortID,
	})
	after, err := h.owned(r, a.ShortID)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": dtoFor(after, albumCount(r, h, after.ID))})
}

func albumCount(r *http.Request, h *Handlers, albumID string) int {
	n, _ := h.DB.AlbumImage.Query().
		Where(albumimage.AlbumIDEQ(albumID), albumimage.HasImageWith(entimage.DeletedAtIsNil())).
		Count(r.Context())
	return n
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	a, err := h.owned(r, chi.URLParam(r, "shortId"))
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": dtoFor(a, albumCount(r, h, a.ID))})
}

func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	a, err := h.owned(r, chi.URLParam(r, "shortId"))
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	err = db.RunTx(r.Context(), h.DB.Client, func(tx *ent.Tx) error {
		if _, err := tx.AlbumImage.Delete().
			Where(albumimage.AlbumIDEQ(a.ID)).Exec(r.Context()); err != nil {
			return err
		}
		return tx.Album.DeleteOneID(a.ID).Exec(r.Context())
	})
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionAlbumDeleted, TargetType: "album", TargetID: a.ShortID,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) images(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	a, err := h.owned(r, chi.URLParam(r, "shortId"))
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	rows, next, hasMore, total, err := h.Images.List(r.Context(), image.ListQuery{
		OwnerID:      id.UserID,
		AlbumShortID: a.ShortID,
		Cursor:       r.URL.Query().Get("cursor"),
		Limit:        intQuery(r, "limit", 40),
	})
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	views := make([]image.View, 0, len(rows))
	for _, img := range rows {
		views = append(views, image.BuildView(img, image.BaseFor(img, h.Base)))
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"data": views,
		"meta": map[string]any{"next_cursor": next, "has_more": hasMore, "total": total},
	})
}

func intQuery(r *http.Request, key string, fallback int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return fallback
	}
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			return fallback
		}
		n = n*10 + int(c-'0')
	}
	if n == 0 || n > 100 {
		return fallback
	}
	return n
}

const shortIDCharset = "23456789abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ"

func newShortID() string {
	b := make([]byte, 10)
	for i := range b {
		b[i] = shortIDCharset[rand.Intn(len(shortIDCharset))]
	}
	return string(b)
}

func timeParse(s string) (time.Time, error) { return time.Parse(time.RFC3339, s) }

// Exported handler accessors for middleware-wrapped mounting.

// ListAlbums returns the album list handler.
func (h *Handlers) ListAlbums() http.HandlerFunc { return h.list }

// GetAlbum returns the album detail handler.
func (h *Handlers) GetAlbum() http.HandlerFunc { return h.get }

// CreateAlbum returns the create handler.
func (h *Handlers) CreateAlbum() http.HandlerFunc { return h.create }

// UpdateAlbum returns the update handler.
func (h *Handlers) UpdateAlbum() http.HandlerFunc { return h.update }

// DeleteAlbum returns the delete handler.
func (h *Handlers) DeleteAlbum() http.HandlerFunc { return h.delete }

// ListAlbumImages returns the in-album image list handler.
func (h *Handlers) ListAlbumImages() http.HandlerFunc { return h.images }
