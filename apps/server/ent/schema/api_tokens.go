package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// APIToken is a scoped API credential (scn_live_…). Only the SHA-256 of the
// plain token is stored; the plaintext is returned exactly once on creation.
type APIToken struct{ ent.Schema }

func (APIToken) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("name").MaxLen(64),
		field.String("token_prefix").MaxLen(24),
		field.String("token_hash").MaxLen(64).Unique().Immutable(),
		field.JSON("scopes", []string{}),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.Time("last_used_at").Optional().Nillable(),
		field.Time("expires_at").Optional().Nillable(),
		field.Time("revoked_at").Optional().Nillable(),
		field.String("user_id").MaxLen(36).Immutable(),
	}
}

func (APIToken) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("api_tokens").
			Field("user_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (APIToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id"),
	}
}
