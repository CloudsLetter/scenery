package image

import (
	"fmt"
	"time"

	"scenery/server/ent"
)

// View is the API representation of one image (contract: components.Image).
type View struct {
	ID               string         `json:"id"`
	ShortID          string         `json:"short_id"`
	Title            string         `json:"title"`
	OriginalFilename string         `json:"original_filename"`
	SlugFilename     string         `json:"slug_filename"`
	Visibility       string         `json:"visibility"`
	Format           string         `json:"format"`
	Width            int            `json:"width"`
	Height           int            `json:"height"`
	SizeBytes        int64          `json:"size_bytes"`
	SHA256           string         `json:"sha256"`
	DominantColor    *string        `json:"dominant_color"`
	CameraSummary    map[string]any `json:"camera_summary"`
	CreatedAt        string         `json:"created_at"`
	UpdatedAt        string         `json:"updated_at"`
	DeletedAt        *string        `json:"deleted_at"`
	PurgeAfter       *string        `json:"purge_after"`
	DaysLeft         *int           `json:"days_left"`
	Variants         []VariantView  `json:"variants"`
	Links            LinkSet        `json:"links"`
	Albums           []AlbumRef     `json:"albums"`
}

// VariantView describes one rendition with its delivery URL.
type VariantView struct {
	Kind      string `json:"kind"`
	MimeType  string `json:"mime_type"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	SizeBytes int64  `json:"size_bytes"`
	URL       string `json:"url"`
}

// AlbumRef is the album membership summary embedded in image views.
type AlbumRef struct {
	ShortID string `json:"short_id"`
	Name    string `json:"name"`
}

func iso(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func isoPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := iso(*t)
	return &s
}

// mimeToFormat converts a storage mime to the canonical format name.
func mimeToFormat(m string) string {
	switch m {
	case "image/jpeg":
		return "jpeg"
	case "image/png":
		return "png"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	case "image/avif":
		return "avif"
	case "image/heic":
		return "heic"
	}
	return "bin"
}

// BuildView assembles the view. img must be loaded with the blob (+variants)
// and album_links (+album) edges.
// BaseFor resolves the link base for an image: the storage policy's custom
// domain when configured, otherwise the instance public URL.
func BaseFor(img *ent.Image, fallback string) string {
	if b := img.Edges.Blob; b != nil && b.Edges.Policy != nil && b.Edges.Policy.CustomDomain != nil && *b.Edges.Policy.CustomDomain != "" {
		return normalizeDomain(*b.Edges.Policy.CustomDomain)
	}
	return fallback
}

func BuildView(img *ent.Image, base string) View {
	if img == nil {
		return View{}
	}
	b := img.Edges.Blob
	if b == nil {
		// A view is only meaningful with its blob edge loaded; degrade
		// gracefully instead of panicking if a caller forgot to preload.
		b = &ent.Blob{}
	}
	v := View{
		ID:               img.ID,
		ShortID:          img.ShortID,
		Title:            img.Title,
		OriginalFilename: img.OriginalFilename,
		SlugFilename:     img.SlugFilename,
		Visibility:       string(img.Visibility),
		Format:           mimeToFormat(b.MimeType),
		Width:            b.Width,
		Height:           b.Height,
		SizeBytes:        b.SizeBytes,
		SHA256:           b.Sha256,
		DominantColor:    b.DominantColor,
		CameraSummary:    img.CameraSummary,
		CreatedAt:        iso(img.CreatedAt),
		UpdatedAt:        iso(img.UpdatedAt),
		DeletedAt:        isoPtr(img.DeletedAt),
		PurgeAfter:       isoPtr(img.PurgeAfter),
		Variants:         []VariantView{},
		Albums:           []AlbumRef{},
		Links:            BuildLinks(base, img.ShortID, img.SlugFilename),
	}
	if v.CameraSummary == nil {
		v.CameraSummary = map[string]any{}
	}

	url := func(variant string) string {
		return fmt.Sprintf("%s/i/%s/%s?v=%s", base, img.ShortID, img.SlugFilename, variant)
	}

	// Per-variant byte sizes come from the BlobVariant rows; older rows that
	// predate the webp/orig records fall back to the blob total.
	sizes := map[string]int64{}
	for _, vr := range b.Edges.Variants {
		sizes[string(vr.Kind)] = vr.SizeBytes
	}
	webpSize := b.SizeBytes
	if sz, ok := sizes["webp"]; ok {
		webpSize = sz
	}
	v.Variants = append(v.Variants, VariantView{
		Kind: "webp", MimeType: "image/webp",
		Width: b.Width, Height: b.Height, SizeBytes: webpSize, URL: url("webp"),
	})
	for _, vr := range b.Edges.Variants {
		kind := string(vr.Kind)
		param := map[string]string{"thumb_400": "thumb", "preview_1200": "preview", "avif": "avif"}[kind]
		if param == "" {
			continue
		}
		v.Variants = append(v.Variants, VariantView{
			Kind: kind, MimeType: vr.MimeType,
			Width: vr.Width, Height: vr.Height, SizeBytes: vr.SizeBytes, URL: url(param),
		})
	}
	if b.OriginalKey != nil && *b.OriginalKey != "" {
		// The original's size is the remainder not attributed to derived
		// variants (webp primary / thumb / preview / avif).
		var derived int64
		for _, sz := range sizes {
			derived += sz
		}
		origSize := b.SizeBytes - derived
		if origSize <= 0 || origSize > b.SizeBytes {
			origSize = b.SizeBytes
		}
		v.Variants = append(v.Variants, VariantView{
			Kind: "orig", MimeType: b.MimeType,
			Width: b.Width, Height: b.Height, SizeBytes: origSize, URL: url("orig"),
		})
	}
	for _, link := range img.Edges.AlbumLinks {
		if a := link.Edges.Album; a != nil {
			v.Albums = append(v.Albums, AlbumRef{ShortID: a.ShortID, Name: a.Name})
		}
	}
	return v
}
