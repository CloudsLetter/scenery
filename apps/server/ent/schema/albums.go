package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Album groups images with optional public sharing and password protection.
type Album struct{ ent.Schema }

func (Album) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("short_id").MaxLen(10).Unique().Immutable(),
		field.String("name").MaxLen(128),
		field.String("description").MaxLen(1024).Optional().Nillable(),
		field.Enum("visibility").Values("public", "private").Default("private"),
		field.String("share_code").MaxLen(12).Unique().Optional().Nillable(),
		// Argon2id hash of the share password, when protected.
		field.String("share_password_hash").MaxLen(255).Optional().Nillable(),
		field.Time("share_expires_at").Optional().Nillable(),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.Time("updated_at").Default(nowUTC).UpdateDefault(nowUTC),
		field.String("owner_id").MaxLen(36).Immutable(),
		field.String("cover_image_id").MaxLen(36).Optional().Nillable(),
	}
}

func (Album) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("owner", User.Type).
			Ref("albums").
			Field("owner_id").
			Unique().
			Required().
			Immutable(),
		edge.From("cover_image", Image.Type).
			Ref("cover_of_albums").
			Field("cover_image_id").
			Unique(),
		edge.To("album_images", AlbumImage.Type),
	}
}

func (Album) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "created_at"),
	}
}
