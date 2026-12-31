package image

import (
	"context"

	"scenery/server/ent"
	"scenery/server/ent/album"
	"scenery/server/ent/albumimage"
	"scenery/server/ent/image"
	"scenery/server/internal/api"
)

// BatchAction runs one operation over a set of images owned by the caller.
type BatchAction struct {
	Action     string   `json:"action"`
	ShortIDs   []string `json:"short_ids"`
	Visibility string   `json:"visibility"`
	AlbumID    *string  `json:"album_id"` // target album short_id (assign_album)
}

// BatchError reports one failed item.
type BatchError struct {
	ShortID string `json:"short_id"`
	Code    string `json:"code"`
}

// BatchResult summarizes the run.
type BatchResult struct {
	Processed int          `json:"processed"`
	Failed    int          `json:"failed"`
	Errors    []BatchError `json:"errors,omitempty"`
}

var batchActions = map[string]bool{
	"move_to_trash": true, "restore": true, "delete_permanently": true,
	"set_visibility": true, "assign_album": true, "remove_from_album": true,
}

// RunBatch executes the action item by item; per-item failures never abort
// the rest.
func (s *Service) RunBatch(ctx context.Context, ownerID string, req BatchAction) (*BatchResult, error) {
	if !batchActions[req.Action] {
		return nil, api.ErrInvalid("未知的批量操作。")
	}
	if len(req.ShortIDs) == 0 || len(req.ShortIDs) > 200 {
		return nil, api.ErrInvalid("批量操作需选择 1–200 张图片。")
	}
	if req.Action == "set_visibility" && req.Visibility != "public" && req.Visibility != "private" {
		return nil, api.ErrInvalid("可见性参数不正确。")
	}

	res := &BatchResult{}
	for _, sid := range req.ShortIDs {
		var err error
		switch req.Action {
		case "move_to_trash":
			err = s.Trash(ctx, ownerID, sid)
		case "restore":
			_, err = s.Restore(ctx, ownerID, sid)
		case "delete_permanently":
			err = s.Purge(ctx, ownerID, sid)
		case "set_visibility":
			var n int
			n, err = s.DB.Image.Update().
				Where(image.ShortIDEQ(sid), image.OwnerIDEQ(ownerID), image.DeletedAtIsNil()).
				SetVisibility(image.Visibility(req.Visibility)).
				Save(ctx)
			if err == nil && n == 0 {
				err = api.ErrNotFound("")
			}
		case "assign_album":
			err = s.assignAlbum(ctx, ownerID, sid, deref(req.AlbumID))
		case "remove_from_album":
			err = s.removeFromAlbum(ctx, ownerID, sid)
		}
		if err != nil {
			res.Failed++
			code := "NOT_FOUND"
			var ae *api.Error
			if asAPIError(err, &ae) {
				code = ae.Code
			}
			res.Errors = append(res.Errors, BatchError{ShortID: sid, Code: code})
			continue
		}
		res.Processed++
	}
	return res, nil
}

func (s *Service) assignAlbum(ctx context.Context, ownerID, shortID, albumShortID string) error {
	if albumShortID == "" {
		return api.ErrInvalid("缺少目标相册。")
	}
	img, err := s.DB.Image.Query().
		Where(image.ShortIDEQ(shortID), image.OwnerIDEQ(ownerID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return api.ErrNotFound("")
	}
	if err != nil {
		return err
	}
	a, err := s.DB.Album.Query().
		Where(album.ShortIDEQ(albumShortID), album.OwnerIDEQ(ownerID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return api.ErrNotFound("目标相册不存在。")
	}
	if err != nil {
		return err
	}
	if _, err := s.DB.AlbumImage.Create().
		SetAlbumID(a.ID).SetImageID(img.ID).
		Save(ctx); err != nil {
		if ent.IsConstraintError(err) {
			return nil // already a member: idempotent
		}
		return err
	}
	return nil
}

func (s *Service) removeFromAlbum(ctx context.Context, ownerID, shortID string) error {
	img, err := s.DB.Image.Query().
		Where(image.ShortIDEQ(shortID), image.OwnerIDEQ(ownerID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return api.ErrNotFound("")
	}
	if err != nil {
		return err
	}
	_, err = s.DB.AlbumImage.Delete().
		Where(albumimage.ImageIDEQ(img.ID)).
		Exec(ctx)
	return err
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func asAPIError(err error, target **api.Error) bool {
	ae, ok := err.(*api.Error)
	if ok {
		*target = ae
	}
	return ok
}
