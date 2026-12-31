package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// SystemSetting is one row of the key/value system configuration store. Values
// are JSON; see internal/admin/settings.go for the typed accessors.
type SystemSetting struct{ ent.Schema }

func (SystemSetting) Fields() []ent.Field {
	return []ent.Field{
		// The configuration key doubles as the primary key (column name
		// "key"); generated code exposes it as ID.
		field.String("id").MaxLen(64).Immutable().StorageKey("key"),
		// Raw JSON value; typed accessors live in internal/admin/settings.go.
		field.String("value_json").MaxLen(4096),
		field.String("updated_by").MaxLen(36).Optional().Nillable(),
		field.Time("updated_at").Default(nowUTC).UpdateDefault(nowUTC),
	}
}
