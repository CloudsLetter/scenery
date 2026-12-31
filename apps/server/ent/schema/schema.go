// Package schema contains the Ent schema definitions (11 core tables).
package schema

import (
	"context"
	"errors"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// UUIDv7 primary keys are generated in the Go layer and stored as strings to
// stay dialect-portable between SQLite and PostgreSQL.
func idField() ent.Field {
	return field.String("id").
		MaxLen(36).
		Immutable().
		DefaultFunc(func() string { return uuid.Must(uuid.NewV7()).String() })
}

func nowUTC() time.Time { return time.Now().UTC() }

// nonNegative guards a named int64 field (never below zero).
func nonNegative(name string) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if v, ok := m.Field(name); ok {
				if n, ok := v.(int64); ok && n < 0 {
					return nil, errors.New(name + " must be non-negative")
				}
			}
			return next.Mutate(ctx, m)
		})
	}
}

// nonNegativeInt guards a named int field (never below zero).
func nonNegativeInt(name string) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if v, ok := m.Field(name); ok {
				if n, ok := v.(int); ok && n < 0 {
					return nil, errors.New(name + " must be non-negative")
				}
			}
			return next.Mutate(ctx, m)
		})
	}
}
