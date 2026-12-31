package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// BlobVariant records one derived rendition (thumb_400 / preview_1200 /
// webp / avif) of a Blob with its exact storage key and size.
type BlobVariant struct{ ent.Schema }

func (BlobVariant) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.Enum("kind").
			Values("thumb_400", "preview_1200", "webp", "avif").
			Immutable(),
		field.String("storage_key").MaxLen(512),
		field.String("mime_type").MaxLen(64),
		field.Int("width").Min(0),
		field.Int("height").Min(0),
		field.Int64("size_bytes"),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.String("blob_id").MaxLen(36).Immutable(),
	}
}

func (BlobVariant) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("blob", Blob.Type).
			Ref("variants").
			Field("blob_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (BlobVariant) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("blob_id", "kind").Unique(),
	}
}
