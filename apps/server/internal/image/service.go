// Package image implements the upload state machine (the eight-step defense
// pipeline), physical dedup with per-user quota isolation, trash lifecycle,
// batch operations and link building.
package image

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"strings"

	"scenery/server/ent"
	"scenery/server/ent/album"
	"scenery/server/ent/blob"
	"scenery/server/ent/blobvariant"
	"scenery/server/ent/image"
	"scenery/server/ent/storagepolicy"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/db"
	"scenery/server/internal/policy"
	"scenery/server/internal/settings"
	"scenery/server/internal/storage"

	"scenery/server/internal/vipsengine"
)

// Service carries the upload pipeline dependencies.
type Service struct {
	DB       *db.DB
	Engine   vipsengine.Engine
	Settings *settings.Store
	Registry *policy.Registry
}

// UploadInput is one upload request.
type UploadInput struct {
	OwnerID      string
	Filename     string // original client filename (cosmetic only)
	Data         io.Reader
	SizeLimit    int64           // policy max_file_bytes
	AllowedMimes map[string]bool // policy allowed mimes
	Visibility   string          // public | private
	AlbumShortID string          // optional album short_id
}

var (
	errQuota = api.NewError(413, "QUOTA_EXCEEDED", "存储配额不足，请清理回收站或联系管理员调整额度。")
)

// Upload executes the eight-step pipeline. Returned errors are already
// api.Error instances where they map onto user-visible conditions.
func (s *Service) Upload(ctx context.Context, in UploadInput) (*ent.Image, error) {
	// Step 2 (early): stream the body with a hard limit and hash it.
	limited := io.LimitReader(in.Data, in.SizeLimit+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, api.ErrInvalid("读取上传内容失败。")
	}
	if int64(len(data)) > in.SizeLimit {
		return nil, api.ErrPayloadTooLarge("PAYLOAD_TOO_LARGE", "文件超过单文件大小上限。")
	}
	if len(data) == 0 {
		return nil, api.ErrInvalid("上传内容为空。")
	}

	// Step 2b: magic-byte whitelist — client Content-Type is never trusted.
	format, ok := vipsengine.SniffFormat(data)
	if !ok || !in.AllowedMimes[vipsengine.MimeFor(format)] {
		audit.Write(ctx, s.DB.Client, audit.Entry{
			ActorID: in.OwnerID, ActorAuthType: audit.AuthSession,
			Action:     audit.ActionImageRejected,
			TargetType: "image", Detail: map[string]any{
				"filename": sanitizeName(in.Filename), "reason": "magic_bytes",
			},
		})
		return nil, api.NewError(415, "IMAGE_UNSUPPORTED_MEDIA_TYPE",
			"系统默认拒绝未经处理的 SVG 及主动内容文件，请上传 JPEG、PNG、WebP 或 GIF 图片。")
	}

	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])

	// Steps 1+3: policy + quota precheck.
	policy, owner, err := s.resolvePolicyAndOwner(ctx, in.OwnerID)
	if err != nil {
		return nil, err
	}
	if err := s.checkQuotaHeadroom(owner, int64(len(data))); err != nil {
		audit.Write(ctx, s.DB.Client, audit.Entry{
			ActorID: in.OwnerID, ActorAuthType: audit.AuthSession,
			Action: audit.ActionImageQuota, Detail: map[string]any{"size": len(data)},
		})
		return nil, err
	}
	driver, err := s.Registry.DriverFor(ctx, policy)
	if err != nil {
		return nil, err
	}

	slug := SlugFilename(in.Filename, format)
	visibility := in.Visibility
	if visibility != "private" {
		visibility = "public"
	}

	// Step 4: physical dedup short-circuit. Note: dedup skips decoding, so
	// no camera metadata is available for the deduped Image row.
	existing, err := s.DB.Blob.Query().
		Where(blob.StoragePolicyID(policy.ID), blob.Sha256EQ(shaHex)).
		Only(ctx)
	if err == nil {
		img, err := s.commitImage(ctx, existing, owner, in, slug, visibility, nil)
		if err != nil {
			return nil, err
		}
		audit.Write(ctx, s.DB.Client, audit.Entry{
			ActorID: in.OwnerID, ActorAuthType: audit.AuthSession,
			Action: audit.ActionImageDedupHit, TargetType: "image", TargetID: img.ShortID,
			Detail: map[string]any{"sha256": shaHex},
		})
		return img, nil
	}
	if !ent.IsNotFound(err) {
		return nil, err
	}

	// Step 5: header limits guard (pure Go, before any decode).
	if _, err := s.Engine.Probe(data); err != nil {
		if errors.Is(err, vipsengine.ErrDecodeLimit) {
			audit.Write(ctx, s.DB.Client, audit.Entry{
				ActorID: in.OwnerID, ActorAuthType: audit.AuthSession,
				Action: audit.ActionImagePurgeLimit, Detail: map[string]any{"sha256": shaHex},
			})
			return nil, api.NewError(422, "IMAGE_DECODE_LIMIT", "图片尺寸或帧数超出解码安全限制。")
		}
		return nil, api.NewError(415, "IMAGE_UNSUPPORTED_MEDIA_TYPE", "无法安全解码该图片文件。")
	}

	// Step 6: sanitize + variants. AVIF follows the admin setting; when the
	// runtime lacks a HEIF encoder we degrade gracefully to WebP-only output.
	wantAVIF := s.Settings.AVIFEnabled(ctx)
	opts := vipsengine.Options{
		WebPQuality:  s.Settings.WebPQuality(ctx),
		MakeAVIF:     wantAVIF,
		KeepOriginal: s.Settings.KeepOriginal(ctx),
	}
	proc, err := s.Engine.Process(data, opts)
	if err != nil && wantAVIF && (strings.Contains(strings.ToLower(err.Error()), "avif") || strings.Contains(strings.ToLower(err.Error()), "heif")) {
		opts.MakeAVIF = false
		proc, err = s.Engine.Process(data, opts)
	}
	if err != nil {
		return nil, api.NewError(422, "IMAGE_DECODE_LIMIT", "图片处理失败，文件可能已损坏。")
	}

	// Step 7: write objects with compensation on failure.
	objects := []storage.PutInput{
		{
			Key: PrimaryKey(shaHex), Body: bytes.NewReader(proc.Primary.Data),
			SizeBytes: int64(len(proc.Primary.Data)), ContentType: "image/webp",
			CacheControl: "public, max-age=31536000, immutable",
		},
		{
			Key: ThumbKey(shaHex), Body: bytes.NewReader(proc.Thumb.Data),
			SizeBytes: int64(len(proc.Thumb.Data)), ContentType: "image/webp",
			CacheControl: "public, max-age=31536000, immutable",
		},
	}
	variants := []variantRow{
		{Kind: "webp", StorageKey: PrimaryKey(shaHex), MimeType: "image/webp",
			Width: proc.Primary.Width, Height: proc.Primary.Height, SizeBytes: int64(len(proc.Primary.Data))},
		{Kind: "thumb_400", StorageKey: ThumbKey(shaHex), MimeType: "image/webp",
			Width: proc.Thumb.Width, Height: proc.Thumb.Height, SizeBytes: int64(len(proc.Thumb.Data))},
	}
	if len(proc.AVIF.Data) > 0 {
		objects = append(objects, storage.PutInput{
			Key: AVIFKey(shaHex), Body: bytes.NewReader(proc.AVIF.Data),
			SizeBytes: int64(len(proc.AVIF.Data)), ContentType: "image/avif",
			CacheControl: "public, max-age=31536000, immutable",
		})
		variants = append(variants, variantRow{Kind: "avif", StorageKey: AVIFKey(shaHex),
			MimeType: "image/avif", Width: proc.AVIF.Width, Height: proc.AVIF.Height,
			SizeBytes: int64(len(proc.AVIF.Data))})
	}
	if len(proc.Preview.Data) > 0 {
		objects = append(objects, storage.PutInput{
			Key: PreviewKey(shaHex), Body: bytes.NewReader(proc.Preview.Data),
			SizeBytes: int64(len(proc.Preview.Data)), ContentType: "image/webp",
			CacheControl: "public, max-age=31536000, immutable",
		})
		variants = append(variants, variantRow{Kind: "preview_1200", StorageKey: PreviewKey(shaHex),
			MimeType: "image/webp", Width: proc.Preview.Width, Height: proc.Preview.Height,
			SizeBytes: int64(len(proc.Preview.Data))})
	}
	originalKey := ""
	if len(proc.Original.Data) > 0 {
		originalKey = OriginalKey(shaHex, format)
		objects = append(objects, storage.PutInput{
			Key: originalKey, Body: bytes.NewReader(proc.Original.Data),
			SizeBytes: int64(len(proc.Original.Data)), ContentType: proc.Original.MimeType,
			CacheControl: "private, max-age=31536000",
		})
	}

	var written []string
	for _, o := range objects {
		if err := driver.Put(ctx, o); err != nil {
			s.compensate(ctx, driver, written)
			return nil, fmt.Errorf("storage write: %w", err)
		}
		written = append(written, o.Key)
	}

	total := int64(0)
	for _, o := range objects {
		total += o.SizeBytes
	}

	// Step 8: millisecond-scale short transaction.
	var created *ent.Image
	err = db.RunTx(ctx, s.DB.Client, func(tx *ent.Tx) error {
		b, err := tx.Blob.Create().
			SetSha256(shaHex).
			SetPrimaryKey(PrimaryKey(shaHex)).
			SetNillableOriginalKey(nilIfEmpty(originalKey)).
			SetMimeType(vipsengine.MimeFor(format)).
			SetSizeBytes(total).
			SetWidth(proc.Primary.Width).
			SetHeight(proc.Primary.Height).
			SetNillableDominantColor(nilIfEmpty(proc.DominantColor)).
			SetRefCount(1).
			SetStoragePolicyID(policy.ID).
			Save(ctx)
		if err != nil {
			return err
		}
		for _, v := range variants {
			if _, err := tx.BlobVariant.Create().
				SetKind(blobvariant.Kind(v.Kind)).
				SetStorageKey(v.StorageKey).
				SetMimeType(v.MimeType).
				SetWidth(v.Width).SetHeight(v.Height).
				SetSizeBytes(v.SizeBytes).
				SetBlobID(b.ID).
				Save(ctx); err != nil {
				return err
			}
		}
		if err := db.ChargeQuota(ctx, tx, owner.ID, total); err != nil {
			return err
		}
		img, err := s.createImageRow(ctx, tx, b, owner, in, slug, visibility, total, proc.Camera)
		if err != nil {
			return err
		}
		created = img
		return nil
	})
	if err != nil {
		if ent.IsConstraintError(err) {
			// A concurrent upload created the same blob: clean our objects
			// and attach to the existing one.
			s.compensate(ctx, driver, written)
			existing, gerr := s.DB.Blob.Query().
				Where(blob.StoragePolicyID(policy.ID), blob.Sha256EQ(shaHex)).Only(ctx)
			if gerr != nil {
				return nil, err
			}
			return s.commitImage(ctx, existing, owner, in, slug, visibility, nil)
		}
		s.compensate(ctx, driver, written)
		return nil, err
	}

	audit.Write(ctx, s.DB.Client, audit.Entry{
		ActorID: in.OwnerID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionImageUpload, TargetType: "image", TargetID: created.ShortID,
		Detail: map[string]any{"sha256": shaHex, "size_bytes": total, "format": format},
	})
	return s.reloadView(ctx, created.ID)
}

// reloadView re-reads one image with every edge the view needs (blob,
// variants, policy and album links) so callers never see partial edges.
func (s *Service) reloadView(ctx context.Context, id string) (*ent.Image, error) {
	return s.DB.Image.Query().
		Where(image.IDEQ(id)).
		WithBlob(func(bq *ent.BlobQuery) { bq.WithVariants().WithPolicy() }).
		WithAlbumLinks(func(aq *ent.AlbumImageQuery) { aq.WithAlbum() }).
		Only(ctx)
}

// commitImage attaches a new logical Image to an existing physical Blob
// (dedup path and race-recovery path) and charges the owner's quota.
func (s *Service) commitImage(ctx context.Context, b *ent.Blob, owner *ent.User, in UploadInput,
	slug, visibility string, camera map[string]any) (*ent.Image, error) {
	var out *ent.Image
	err := db.RunTx(ctx, s.DB.Client, func(tx *ent.Tx) error {
		if _, err := tx.Blob.UpdateOneID(b.ID).AddRefCount(1).Save(ctx); err != nil {
			return err
		}
		if err := db.ChargeQuota(ctx, tx, owner.ID, b.SizeBytes); err != nil {
			return err
		}
		img, err := s.createImageRow(ctx, tx, b, owner, in, slug, visibility, b.SizeBytes, camera)
		if err != nil {
			return err
		}
		out = img
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.reloadView(ctx, out.ID)
}

func (s *Service) createImageRow(ctx context.Context, tx *ent.Tx, b *ent.Blob, owner *ent.User,
	in UploadInput, slug, visibility string, charged int64, camera map[string]any) (*ent.Image, error) {

	create := tx.Image.Create().
		SetShortID(NewShortID()).
		SetTitle(titleFromFilename(in.Filename)).
		SetOriginalFilename(sanitizeName(in.Filename)).
		SetSlugFilename(slug).
		SetVisibility(image.Visibility(visibility)).
		SetQuotaChargedBytes(charged).
		SetOwnerID(owner.ID).
		SetBlobID(b.ID)
	if len(camera) > 0 {
		create = create.SetCameraSummary(camera)
	}

	img, err := create.Save(ctx)
	if err != nil {
		return nil, err
	}

	if in.AlbumShortID != "" {
		a, err := tx.Album.Query().
			Where(album.ShortIDEQ(in.AlbumShortID), album.OwnerIDEQ(owner.ID)).
			Only(ctx)
		if err != nil {
			return nil, api.ErrNotFound("目标相册不存在。")
		}
		if _, err := tx.AlbumImage.Create().
			SetAlbumID(a.ID).SetImageID(img.ID).Save(ctx); err != nil {
			return nil, err
		}
	}
	return img, nil
}

func (s *Service) resolvePolicyAndOwner(ctx context.Context, ownerID string) (*ent.StoragePolicy, *ent.User, error) {
	u, err := s.DB.User.Get(ctx, ownerID)
	if ent.IsNotFound(err) {
		return nil, nil, api.ErrUnauthorized("")
	}
	if err != nil {
		return nil, nil, err
	}
	if u.Status != "active" {
		return nil, nil, api.ErrForbidden("该账号已被停用。")
	}

	var p *ent.StoragePolicy
	if u.DefaultPolicyID != nil {
		p, err = s.DB.StoragePolicy.Get(ctx, *u.DefaultPolicyID)
	} else {
		p, err = s.DB.StoragePolicy.Query().
			Where(storagepolicy.IsDefault(true)).Only(ctx)
	}
	if ent.IsNotFound(err) || p == nil {
		return nil, nil, api.NewError(500, "INTERNAL", "未配置默认存储策略。")
	}
	if err != nil {
		return nil, nil, err
	}
	return p, u, nil
}

func (s *Service) checkQuotaHeadroom(u *ent.User, incoming int64) error {
	if u.QuotaBytes < 0 {
		return nil
	}
	if u.UsedBytes+incoming > u.QuotaBytes {
		return errQuota
	}
	return nil
}

// compensate removes objects written before a failure.
func (s *Service) compensate(ctx context.Context, driver storage.StorageDriver, keys []string) {
	for _, k := range keys {
		_ = driver.Delete(ctx, k)
	}
}

// ---- keys ---------------------------------------------------------------

// PrimaryKey is the default distribution object (sanitized webp).
func PrimaryKey(sha string) string { return shardedKey(sha, "primary.webp") }

// ThumbKey is the 400px webp thumbnail.
func ThumbKey(sha string) string { return shardedKey(sha, "thumb_400.webp") }

// PreviewKey is the 1200px webp preview.
func PreviewKey(sha string) string { return shardedKey(sha, "preview_1200.webp") }

// AVIFKey is the optional AVIF distribution object.
func AVIFKey(sha string) string { return shardedKey(sha, "primary.avif") }

// OriginalKey is the sanitized original-resolution object.
func OriginalKey(sha, format string) string {
	return shardedKey(sha, "orig."+extFor(format))
}

func shardedKey(sha, suffix string) string {
	return fmt.Sprintf("blobs/%s/%s/%s_%s", sha[0:2], sha[2:4], sha, suffix)
}

func extFor(format string) string {
	switch format {
	case "jpeg":
		return "jpg"
	case "png":
		return "png"
	case "webp":
		return "webp"
	case "gif":
		return "gif"
	case "avif":
		return "avif"
	case "heic":
		return "heic"
	}
	return "bin"
}

// ---- naming ---------------------------------------------------------------

// shortIDCharset avoids ambiguous characters in URLs and copy-paste.
const shortIDCharset = "23456789abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ"

// NewShortID generates a 10-char public identifier (checked for uniqueness
// by the unique index; the caller retries on constraint errors).
func NewShortID() string {
	b := make([]byte, 10)
	for i := range b {
		b[i] = shortIDCharset[rand.Intn(len(shortIDCharset))]
	}
	return string(b)
}

// SlugFilename turns a client filename into a URL-safe display name with the
// canonical extension. Never used as a storage key (defense against path
// traversal / unicode tricks).
func SlugFilename(original, format string) string {
	base := original
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	var sb strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(base) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			sb.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && sb.Len() > 0 {
				sb.WriteByte('-')
				lastDash = true
			}
		}
	}
	slug := strings.Trim(sb.String(), "-")
	if slug == "" {
		slug = "image"
	}
	if len(slug) > 80 {
		slug = slug[:80]
	}
	return slug + "." + extFor(format)
}

func sanitizeName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndexByte(strings.ReplaceAll(name, "\\", "/"), '/'); i >= 0 {
		name = name[i+1:]
	}
	if len(name) > 200 {
		name = name[len(name)-200:]
	}
	return name
}

func titleFromFilename(name string) string {
	base := sanitizeName(name)
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	if len(base) > 255 {
		base = base[:255]
	}
	return base
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type variantRow struct {
	Kind       string
	StorageKey string
	MimeType   string
	Width      int
	Height     int
	SizeBytes  int64
}
