package image

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"scenery/server/ent"
	"scenery/server/ent/album"
	"scenery/server/ent/albumimage"
	"scenery/server/ent/blob"
	"scenery/server/ent/image"
	"scenery/server/ent/predicate"
)

// ListQuery carries the gallery filters.
type ListQuery struct {
	OwnerID      string
	Q            string
	Format       string // jpeg|png|webp|avif|gif|heic
	Visibility   string
	AlbumShortID string // "unset_album" selects unfiled images
	Sort         string // newest|oldest|largest
	Cursor       string
	Limit        int
	Trash        bool
}

// LoadEdges is the eager-loading recipe for view assembly.
func LoadEdges(q *ent.ImageQuery) *ent.ImageQuery {
	return q.WithBlob(func(bq *ent.BlobQuery) { bq.WithVariants().WithPolicy() }).
		WithAlbumLinks(func(aq *ent.AlbumImageQuery) { aq.WithAlbum() })
}

// List returns one page plus the opaque cursor for the next one and the
// total number of matching rows (before cursor/limit).
func (s *Service) List(ctx context.Context, q ListQuery) ([]*ent.Image, string, bool, int, error) {
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 40
	}

	preds := []predicate.Image{image.OwnerIDEQ(q.OwnerID)}
	if q.Trash {
		preds = append(preds, image.DeletedAtNotNil())
	} else {
		preds = append(preds, image.DeletedAtIsNil())
	}
	if q.Q != "" {
		preds = append(preds, image.Or(
			image.TitleContainsFold(q.Q),
			image.OriginalFilenameContainsFold(q.Q),
		))
	}
	if q.Visibility == "public" || q.Visibility == "private" {
		preds = append(preds, image.VisibilityEQ(image.Visibility(q.Visibility)))
	}
	if q.Format != "" {
		preds = append(preds, image.HasBlobWith(blob.MimeTypeEQ("image/"+q.Format)))
	}
	switch {
	case q.AlbumShortID == "unset_album":
		preds = append(preds, image.Not(
			image.HasAlbumLinksWith()))
	case q.AlbumShortID != "":
		preds = append(preds, image.HasAlbumLinksWith(
			albumimage.HasAlbumWith(album.ShortIDEQ(q.AlbumShortID), album.OwnerIDEQ(q.OwnerID))))
	}

	sortCol := image.FieldCreatedAt
	if q.Sort == "largest" {
		sortCol = image.FieldQuotaChargedBytes
	}
	asc := q.Sort == "oldest"

	total, err := s.DB.Image.Query().Where(preds...).Count(ctx)
	if err != nil {
		return nil, "", false, 0, err
	}
	if cur, err := decodeCursor(q.Cursor); err == nil && cur != nil {
		if asc {
			preds = append(preds, image.Or(
				sortColGt(sortCol, cur.Value),
				image.And(sortColEq(sortCol, cur.Value), image.IDGT(cur.ID)),
			))
		} else {
			preds = append(preds, image.Or(
				sortColLt(sortCol, cur.Value),
				image.And(sortColEq(sortCol, cur.Value), image.IDLT(cur.ID)),
			))
		}
	}

	query := LoadEdges(s.DB.Image.Query().Where(preds...))
	if asc {
		query = query.Order(ent.Asc(sortCol), ent.Asc(image.FieldID))
	} else {
		query = query.Order(ent.Desc(sortCol), ent.Desc(image.FieldID))
	}

	rows, err := query.Limit(q.Limit + 1).All(ctx)
	if err != nil {
		return nil, "", false, 0, err
	}
	hasMore := len(rows) > q.Limit
	if hasMore {
		rows = rows[:q.Limit]
	}
	var next string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		next = encodeCursor(cursor{ID: last.ID, Value: cursorValue(sortCol, last)})
	}
	return rows, next, hasMore, total, nil
}

type cursor struct {
	ID    string `json:"id"`
	Value string `json:"v"`
}

func cursorValue(col string, img *ent.Image) string {
	switch col {
	case image.FieldQuotaChargedBytes:
		return strconv.FormatInt(img.QuotaChargedBytes, 10)
	default:
		return img.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
}

func sortColLt(col string, v string) predicate.Image {
	switch col {
	case image.FieldQuotaChargedBytes:
		n, _ := strconv.ParseInt(v, 10, 64)
		return image.QuotaChargedBytesLT(n)
	default:
		t, _ := time.Parse(time.RFC3339Nano, v)
		return image.CreatedAtLT(t)
	}
}

func sortColGt(col string, v string) predicate.Image {
	switch col {
	case image.FieldQuotaChargedBytes:
		n, _ := strconv.ParseInt(v, 10, 64)
		return image.QuotaChargedBytesGT(n)
	default:
		t, _ := time.Parse(time.RFC3339Nano, v)
		return image.CreatedAtGT(t)
	}
}

func sortColEq(col string, v string) predicate.Image {
	switch col {
	case image.FieldQuotaChargedBytes:
		n, _ := strconv.ParseInt(v, 10, 64)
		return image.QuotaChargedBytesEQ(n)
	default:
		t, _ := time.Parse(time.RFC3339Nano, v)
		return image.CreatedAtEQ(t)
	}
}

func encodeCursor(c cursor) string {
	raw := fmt.Sprintf(`{"id":%q,"v":%q}`, c.ID, c.Value)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(s string) (*cursor, error) {
	if s == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, err
	}
	var c cursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if c.ID == "" {
		return nil, fmt.Errorf("bad cursor")
	}
	return &c, nil
}
