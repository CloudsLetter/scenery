package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AlbumImage is the join table between albums and images with per-album
// ordering. A synthetic id is used because Ent has no composite primary keys;
// (album_id, image_id) is enforced as a unique constraint.
type AlbumImage struct{ ent.Schema }

func (AlbumImage) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.Int("sort_order").Default(0),
		field.Time("added_at").Immutable().Default(nowUTC),
		field.String("album_id").MaxLen(36).Immutable(),
		field.String("image_id").MaxLen(36).Immutable(),
	}
}

func (AlbumImage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("album", Album.Type).
			Ref("album_images").
			Field("album_id").
			Unique().
			Required().
			Immutable(),
		edge.From("image", Image.Type).
			Ref("album_links").
			Field("image_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (AlbumImage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("album_id", "image_id").Unique(),
		index.Fields("album_id", "sort_order", "added_at"),
	}
}
