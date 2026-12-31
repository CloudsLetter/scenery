package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AuditLog records security-relevant actions. detail_json must be sanitized:
// never passwords, tokens or secrets.
type AuditLog struct{ ent.Schema }

func (AuditLog) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.Enum("actor_auth_type").
			Values("session", "api_token", "anonymous").
			Default("anonymous"),
		field.String("action").MaxLen(64),
		field.String("target_type").MaxLen(32).Optional().Nillable(),
		field.String("target_id").MaxLen(64).Optional().Nillable(),
		field.String("ip_address").MaxLen(45).Optional().Nillable(),
		field.String("user_agent").MaxLen(512).Optional().Nillable(),
		field.JSON("detail_json", map[string]any{}).Optional(),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.String("actor_id").MaxLen(36).Optional().Nillable(),
	}
}

func (AuditLog) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("actor", User.Type).
			Ref("audit_logs").
			Field("actor_id").
			Unique(),
	}
}

func (AuditLog) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("created_at"),
		index.Fields("actor_id", "created_at"),
		index.Fields("action"),
	}
}
