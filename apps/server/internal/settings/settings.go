// Package settings is the typed accessor for the system_settings table.
// Values are stored as JSON strings; keys and defaults are defined here so
// they stay in one place (frontend admin page maps onto the same keys).
package settings

import (
	"context"
	"encoding/json"
	"fmt"

	"scenery/server/ent"
	"scenery/server/ent/systemsetting"
)

// Keys.
const (
	KeySiteName           = "site_name"
	KeyRegistrationOpen   = "registration_enabled"
	KeyTrashRetentionDays = "trash_retention_days"
	KeyWebPQuality        = "webp_quality"
	KeyAVIFEnabled        = "avif_enabled"
	KeyKeepOriginal       = "keep_original"
)

// Defaults.
const (
	DefaultSiteName           = "Scenery"
	DefaultTrashRetentionDays = 30
	DefaultWebPQuality        = 82
)

// Store wraps the ent client with typed settings accessors.
type Store struct{ client *ent.Client }

func New(client *ent.Client) *Store { return &Store{client: client} }

// raw reads one row's JSON value.
func (s *Store) raw(ctx context.Context, key string) (any, bool, error) {
	row, err := s.client.SystemSetting.Query().
		Where(systemsetting.ID(key)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read setting %s: %w", key, err)
	}
	var v any
	if err := json.Unmarshal([]byte(row.ValueJSON), &v); err != nil {
		return nil, false, fmt.Errorf("parse setting %s: %w", key, err)
	}
	return v, true, nil
}

// Set upserts one setting.
func (s *Store) Set(ctx context.Context, key string, value any, updatedBy string) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	create := s.client.SystemSetting.Create().
		SetID(key).
		SetValueJSON(string(raw))
	if updatedBy != "" {
		create = create.SetUpdatedBy(updatedBy)
	}
	if _, serr := create.Save(ctx); serr != nil {
		if !ent.IsConstraintError(serr) {
			return serr
		}
		upd := s.client.SystemSetting.UpdateOneID(key).
			SetValueJSON(string(raw))
		if updatedBy != "" {
			upd = upd.SetUpdatedBy(updatedBy)
		}
		_, err = upd.Save(ctx)
	}
	return err
}

// Typed getters (with defaults).

func (s *Store) SiteName(ctx context.Context) string {
	v, ok, err := s.raw(ctx, KeySiteName)
	if err != nil || !ok {
		return DefaultSiteName
	}
	str, _ := v.(string)
	if str == "" {
		return DefaultSiteName
	}
	return str
}

func (s *Store) RegistrationOpen(ctx context.Context) bool {
	v, ok, err := s.raw(ctx, KeyRegistrationOpen)
	if err != nil || !ok {
		return false
	}
	b, _ := v.(bool)
	return b
}

func (s *Store) TrashRetentionDays(ctx context.Context) int {
	v, ok, err := s.raw(ctx, KeyTrashRetentionDays)
	if err != nil || !ok {
		return DefaultTrashRetentionDays
	}
	f, _ := v.(float64)
	d := int(f)
	if d < 1 {
		return DefaultTrashRetentionDays
	}
	return d
}

func (s *Store) WebPQuality(ctx context.Context) int {
	v, ok, err := s.raw(ctx, KeyWebPQuality)
	if err != nil || !ok {
		return DefaultWebPQuality
	}
	f, _ := v.(float64)
	q := int(f)
	if q < 30 || q > 100 {
		return DefaultWebPQuality
	}
	return q
}

func (s *Store) AVIFEnabled(ctx context.Context) bool {
	v, ok, err := s.raw(ctx, KeyAVIFEnabled)
	if err != nil || !ok {
		return false
	}
	b, _ := v.(bool)
	return b
}

func (s *Store) KeepOriginal(ctx context.Context) bool {
	v, ok, err := s.raw(ctx, KeyKeepOriginal)
	if err != nil || !ok {
		return true // sanitize-and-keep original by default
	}
	b, _ := v.(bool)
	return b
}

// All returns every setting with its current value (for the admin page).
func (s *Store) All(ctx context.Context) (map[string]any, error) {
	out := map[string]any{
		KeySiteName:           s.SiteName(ctx),
		KeyRegistrationOpen:   s.RegistrationOpen(ctx),
		KeyTrashRetentionDays: s.TrashRetentionDays(ctx),
		KeyWebPQuality:        s.WebPQuality(ctx),
		KeyAVIFEnabled:        s.AVIFEnabled(ctx),
		KeyKeepOriginal:       s.KeepOriginal(ctx),
	}
	return out, nil
}
