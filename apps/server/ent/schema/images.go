package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Image is a user's logical asset referencing a physical Blob. Visibility,
// naming, trash lifecycle and quota accounting are per-Image, fully isolated
// between users even when they share one physical Blob.
type Image struct{ ent.Schema }

func (Image) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		// Public 10-char identifier used in /i/{shortId}/{filename} URLs.
		field.String("short_id").MaxLen(10).Unique().Immutable(),
		field.String("title").MaxLen(255),
		field.String("original_filename").MaxLen(512),
		field.String("slug_filename").MaxLen(512),
		field.Enum("visibility").Values("public", "private").Default("public"),
		field.Int64("quota_charged_bytes").Default(0).Min(0),
		// Sanitized shooting parameters (aperture/shutter/focal/ISO) — never
		// GPS or serial numbers.
		field.JSON("camera_summary", map[string]any{}).Optional(),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.Time("deleted_at").Optional().Nillable(),
		field.Time("purge_after").Optional().Nillable(),
		field.Time("updated_at").Default(nowUTC).UpdateDefault(nowUTC),
		field.String("owner_id").MaxLen(36).Immutable(),
		field.String("blob_id").MaxLen(36).Immutable(),
	}
}

func (Image) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("owner", User.Type).
			Ref("images").
			Field("owner_id").
			Unique().
			Required().
			Immutable(),
		edge.From("blob", Blob.Type).
			Ref("images").
			Field("blob_id").
			Unique().
			Required().
			Immutable(),
		edge.To("album_links", AlbumImage.Type),
		edge.To("cover_of_albums", Album.Type),
	}
}

func (Image) Indexes() []ent.Index {
	return []ent.Index{
		// Gallery cursor pagination and trash queries.
		index.Fields("owner_id", "deleted_at", "created_at"),
		index.Fields("blob_id"),
	}
}
