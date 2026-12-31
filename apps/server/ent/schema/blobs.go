package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Blob is a physical deduplicated object, content-addressed by SHA-256 within
// one storage policy. Multiple user-owned Images may reference one Blob.
type Blob struct{ ent.Schema }

func (Blob) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("sha256").MaxLen(64).Immutable(),
		field.String("primary_key").MaxLen(512),
		field.String("original_key").MaxLen(512).Optional().Nillable(),
		field.String("mime_type").MaxLen(64),
		field.Int64("size_bytes"),
		field.Int("width").Min(0),
		field.Int("height").Min(0),
		field.String("dominant_color").MaxLen(7).Optional().Nillable(),
		field.Int("ref_count").Default(0).Min(0),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.String("storage_policy_id").MaxLen(36).Immutable(),
	}
}

func (Blob) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("policy", StoragePolicy.Type).
			Ref("blobs").
			Field("storage_policy_id").
			Unique().
			Required().
			Immutable(),
		edge.To("variants", BlobVariant.Type),
		edge.To("images", Image.Type),
	}
}

func (Blob) Hooks() []ent.Hook {
	return []ent.Hook{nonNegativeInt("ref_count")}
}

func (Blob) Indexes() []ent.Index {
	return []ent.Index{
		// One physical object per (policy, sha256).
		index.Fields("storage_policy_id", "sha256").Unique(),
		index.Fields("ref_count"),
	}
}
