package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

// User is an account: admin or member with a storage quota.
type User struct{ ent.Schema }

func (User) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("email").MaxLen(255).Unique().Immutable(),
		field.String("username").MaxLen(32).Unique().Immutable(),
		field.String("password_hash").MaxLen(255).Sensitive(),
		field.Enum("role").Values("admin", "member").Default("member"),
		field.Enum("status").Values("active", "disabled").Default("active"),
		field.Int64("quota_bytes").Default(5 * 1024 * 1024 * 1024),
		field.Int64("used_bytes").Default(0).Min(0),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.Time("last_login_at").Optional().Nillable(),
		// Explicit FK column for the optional default storage policy.
		field.String("default_policy_id").MaxLen(36).Optional().Nillable(),
	}
}

func (User) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("sessions", Session.Type),
		edge.To("api_tokens", APIToken.Type),
		edge.To("images", Image.Type),
		edge.To("albums", Album.Type),
		edge.To("audit_logs", AuditLog.Type),
		edge.From("default_policy", StoragePolicy.Type).
			Ref("users").
			Field("default_policy_id").
			Unique(),
	}
}

func (User) Hooks() []ent.Hook {
	return []ent.Hook{nonNegative("used_bytes")}
}
