package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

// Group bundles workspace permissions and can be assigned to users.
type Group struct{ ent.Schema }

func (Group) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("name").MaxLen(64).Unique(),
		field.String("description").MaxLen(255).Default(""),
		field.JSON("permissions", []string{}),
		field.Time("created_at").Immutable().Default(nowUTC),
		field.Time("updated_at").Default(nowUTC).UpdateDefault(nowUTC),
	}
}

func (Group) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("users", User.Type).Ref("groups"),
	}
}
