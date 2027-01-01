package image

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	"scenery/server/ent/image"
	"scenery/server/internal/api"
	"scenery/server/internal/auth"
	"scenery/server/internal/config"
	"scenery/server/internal/delivery"
	"scenery/server/internal/policy"
)

// Handlers exposes the image REST endpoints.
type Handlers struct {
	*Service
	Cfg      *config.Config
	Registry *policy.Registry
}

// Route mounts the endpoints under an already scope-guarded group.
func (h *Handlers) Route(r chi.Router) {
	r.Post("/images", h.upload)
	r.Get("/images", h.list)
	r.Post("/images/batch", h.batch)
	r.Get("/images/{shortId}", h.get)
	r.Patch("/images/{shortId}", h.update)
	r.Delete("/images/{shortId}", h.delete)
	r.Post("/images/{shortId}/sign", h.sign)
	r.Get("/trash/images", h.trashList)
	r.Post("/trash/images/{shortId}/restore", h.restore)
}

// Exported handler accessors for middleware-wrapped mounting in the router.

func (h *Handlers) Upload() http.HandlerFunc     { return h.upload }
func (h *Handlers) ListImages() http.HandlerFunc { return h.list }
func (h *Handlers) Get() http.HandlerFunc        { return h.get }
func (h *Handlers) Update() http.HandlerFunc     { return h.update }
func (h *Handlers) Delete() http.HandlerFunc     { return h.delete }
func (h *Handlers) Batch() http.HandlerFunc      { return h.batch }
func (h *Handlers) Sign() http.HandlerFunc       { return h.sign }
func (h *Handlers) TrashList() http.HandlerFunc  { return h.trashList }
func (h *Handlers) Restore() http.HandlerFunc    { return h.restore }

const MaxUploadFileBytes = 100 * 1024 * 1024

// ResolvePolicyForOwner exposes the policy used for an owner (the upload
// handler needs the byte limit before parsing the multipart body).
func (s *Service) ResolvePolicyForOwner(ctx context.Context, ownerID string) (*ent.StoragePolicy, error) {
	p, _, err := s.resolvePolicyAndOwner(ctx, ownerID)
	return p, err
}

func (h *Handlers) upload(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	if id == nil {
		api.WriteError(w, r, api.ErrUnauthorized(""))
		return
	}

	policyRow, err := h.Service.ResolvePolicyForOwner(r.Context(), id.UserID)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	allowed := make(map[string]bool, len(policyRow.AllowedMimes))
	for _, m := range policyRow.AllowedMimes {
		allowed[m] = true
	}
	limit := policyRow.MaxFileBytes
	if limit <= 0 || limit > MaxUploadFileBytes {
		limit = MaxUploadFileBytes
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(strings.ToLower(ct), "multipart/form-data") {
		api.WriteError(w, r, api.ErrInvalid("上传请求必须为 multipart/form-data。"))
		return
	}
	// Hard byte cap (policy limit + bounded multipart overhead) before parsing.
	r.Body = http.MaxBytesReader(w, r.Body, limit+(128<<10))

	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			api.WriteError(w, r, api.ErrPayloadTooLarge("PAYLOAD_TOO_LARGE", "请求体超过大小上限。"))
		} else {
			api.WriteError(w, r, api.ErrInvalid("上传表单格式不正确。"))
		}
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()

	form := r.MultipartForm
	if len(form.File) != 1 || len(form.File["file"]) != 1 {
		api.WriteError(w, r, api.ErrInvalid("上传表单必须且只能包含一个 file 字段。"))
		return
	}
	for k, vals := range form.Value {
		if k != "visibility" && k != "album_id" {
			api.WriteError(w, r, api.ErrInvalid("上传表单包含不支持的字段。"))
			return
		}
		if len(vals) > 1 {
			api.WriteError(w, r, api.ErrInvalid("上传表单字段重复。"))
			return
		}
		if len(vals[0]) > 128 {
			api.WriteError(w, r, api.ErrInvalid("上传表单字段过长。"))
			return
		}
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		api.WriteError(w, r, api.ErrInvalid("缺少 file 字段。"))
		return
	}
	defer file.Close()

	visibility := r.FormValue("visibility")
	albumID := r.FormValue("album_id")

	img, err := h.Service.Upload(r.Context(), UploadInput{
		OwnerID:      id.UserID,
		Filename:     header.Filename,
		Data:         file,
		Visibility:   visibility,
		AlbumShortID: albumID,
		SizeLimit:    limit,
		AllowedMimes: allowed,
	})
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": h.viewFor(r, img)})
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	images, next, hasMore, total, err := h.Service.List(r.Context(), ListQuery{
		OwnerID:      id.UserID,
		Q:            r.URL.Query().Get("q"),
		Format:       r.URL.Query().Get("format"),
		Visibility:   r.URL.Query().Get("visibility"),
		AlbumShortID: r.URL.Query().Get("album_id"),
		Sort:         r.URL.Query().Get("sort"),
		Cursor:       r.URL.Query().Get("cursor"),
		Limit:        intQuery(r, "limit", 40),
	})
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	views := make([]View, 0, len(images))
	for _, img := range images {
		views = append(views, h.viewFor(r, img))
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"data": views,
		"meta": map[string]any{"next_cursor": next, "has_more": hasMore, "total": total},
	})
}

func (h *Handlers) trashList(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	images, next, hasMore, total, err := h.Service.List(r.Context(), ListQuery{
		OwnerID: id.UserID,
		Trash:   true,
		Cursor:  r.URL.Query().Get("cursor"),
		Limit:   intQuery(r, "limit", 40),
	})
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	views := make([]View, 0, len(images))
	for _, img := range images {
		v := h.viewFor(r, img)
		if img.PurgeAfter != nil {
			days := int(time.Until(*img.PurgeAfter).Hours()/24) + 1
			if days < 0 {
				days = 0
			}
			v.DaysLeft = &days
		}
		views = append(views, v)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"data": views,
		"meta": map[string]any{"next_cursor": next, "has_more": hasMore, "total": total},
	})
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	img, err := h.ownedImage(r, chi.URLParam(r, "shortId"), id.UserID)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": h.viewFor(r, img)})
}

type updateRequest struct {
	Title      *string `json:"title"`
	Visibility *string `json:"visibility"`
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	shortID := chi.URLParam(r, "shortId")

	var req updateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	upd := h.DB.Image.Update().
		Where(image.ShortIDEQ(shortID), image.OwnerIDEQ(id.UserID), image.DeletedAtIsNil())
	if req.Title != nil {
		if len(*req.Title) > 255 {
			api.WriteError(w, r, api.ErrInvalid("标题过长。"))
			return
		}
		upd = upd.SetTitle(*req.Title)
	}
	if req.Visibility != nil {
		if *req.Visibility != "public" && *req.Visibility != "private" {
			api.WriteError(w, r, api.ErrInvalid("可见性参数不正确。"))
			return
		}
		upd = upd.SetVisibility(image.Visibility(*req.Visibility))
	}
	rows, err := upd.Save(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	if rows == 0 {
		api.WriteError(w, r, api.ErrNotFound(""))
		return
	}
	img, err := h.ownedImage(r, shortID, id.UserID)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": h.viewFor(r, img)})
}

func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	shortID := chi.URLParam(r, "shortId")

	var err error
	if r.URL.Query().Get("permanent") == "true" {
		err = h.Service.Purge(r.Context(), id.UserID, shortID)
	} else {
		err = h.Service.Trash(r.Context(), id.UserID, shortID)
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) batch(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	var req BatchAction
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	res, err := h.Service.RunBatch(r.Context(), id.UserID, req)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": res})
}

func (h *Handlers) restore(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	img, err := h.Service.Restore(r.Context(), id.UserID, chi.URLParam(r, "shortId"))
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": h.viewFor(r, img)})
}

type signRequest struct {
	Variant    string `json:"variant"`
	TTLMinutes int    `json:"ttl_minutes"`
}

func (h *Handlers) sign(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	img, err := h.ownedImage(r, chi.URLParam(r, "shortId"), id.UserID)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	var req signRequest
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req)
	if req.Variant == "" {
		req.Variant = "webp"
	}
	ttl := req.TTLMinutes
	if ttl <= 0 || ttl > 1440 {
		ttl = 30
	}
	url, exp, err := delivery.SignURL(h.Cfg.SecretKey, h.Cfg.PublicURL, img.ShortID, img.SlugFilename, req.Variant, time.Duration(ttl)*time.Minute)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"url": url, "expires_at": exp.Format(time.RFC3339),
	}})
}

// ownedImage loads one image with all edges (owner scope).
func (h *Handlers) ownedImage(r *http.Request, shortID, ownerID string) (*ent.Image, error) {
	img, err := h.DB.Image.Query().
		Where(image.ShortIDEQ(shortID), image.OwnerIDEQ(ownerID)).
		WithBlob(func(bq *ent.BlobQuery) { bq.WithVariants().WithPolicy() }).
		WithAlbumLinks(func(aq *ent.AlbumImageQuery) { aq.WithAlbum() }).
		Only(r.Context())
	if ent.IsNotFound(err) {
		return nil, api.ErrNotFound("")
	}
	return img, err
}

// viewFor assembles the API view with the correct link base (custom domain
// of the image's storage policy or the configured public URL).
func (h *Handlers) viewFor(r *http.Request, img *ent.Image) View {
	if img == nil {
		return View{}
	}
	base := h.Cfg.PublicURL
	if b := img.Edges.Blob; b != nil && b.Edges.Policy != nil && b.Edges.Policy.CustomDomain != nil && *b.Edges.Policy.CustomDomain != "" {
		base = normalizeDomain(*b.Edges.Policy.CustomDomain)
	}
	v := BuildView(img, base)
	return v
}

func normalizeDomain(d string) string {
	if len(d) > 8 && (d[:8] == "https://" || (len(d) > 7 && d[:7] == "http://")) {
		return d
	}
	return "https://" + d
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
		if n > 1000 {
			return fallback
		}
	}
	if n == 0 {
		return fallback
	}
	return n
}
