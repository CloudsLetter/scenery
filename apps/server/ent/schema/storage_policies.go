package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

// StoragePolicy is a configured storage destination. Driver secrets are
// AES-256-GCM encrypted with the instance SECRET_KEY before landing in
// config_encrypted.
type StoragePolicy struct{ ent.Schema }

func (StoragePolicy) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("name").MaxLen(64).Unique(),
		field.Enum("driver_type").Values("local", "s3"),
		field.Bool("is_default").Default(false),
		field.String("custom_domain").MaxLen(255).Optional().Nillable(),
		field.Int64("max_file_bytes").Default(25 * 1024 * 1024),
		field.JSON("allowed_mimes", []string{}),
		field.Bytes("config_encrypted").Optional().Nillable(),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.Time("updated_at").Default(nowUTC).UpdateDefault(nowUTC),
	}
}

func (StoragePolicy) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("users", User.Type),
		edge.To("blobs", Blob.Type),
	}
}
