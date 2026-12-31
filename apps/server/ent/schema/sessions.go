package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Session is a browser login session. The cookie carries a high-entropy token;
// only its SHA-256 is stored.
type Session struct{ ent.Schema }

func (Session) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("token_hash").MaxLen(64).Unique().Immutable(),
		field.String("csrf_secret").MaxLen(64),
		field.String("ip_address").MaxLen(45).Optional(),
		field.String("user_agent").MaxLen(512).Optional(),
		field.Time("expires_at"),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.Time("revoked_at").Optional().Nillable(),
		field.String("user_id").MaxLen(36).Immutable(),
	}
}

func (Session) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("sessions").
			Field("user_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (Session) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "expires_at"),
	}
}
