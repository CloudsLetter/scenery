package db

import (
	"context"
	"database/sql"
	"fmt"

	"scenery/server/ent"
	"scenery/server/ent/user"
)

// RunTx executes fn inside a short transaction. Scenery's discipline: never
// hold a write transaction across file IO or image encoding — keep fn to
// millisecond-scale metadata and counter changes.
func RunTx(ctx context.Context, c *ent.Client, fn func(tx *ent.Tx) error) error {
	tx, err := c.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	committed = true
	return nil
}

// ChargeQuota adds delta bytes to the user's used_bytes inside tx.
func ChargeQuota(ctx context.Context, tx *ent.Tx, userID string, delta int64) error {
	if delta < 0 {
		return fmt.Errorf("charge delta must be positive")
	}
	_, err := tx.User.Update().
		Where(user.ID(userID)).
		AddUsedBytes(delta).
		Save(ctx)
	return err
}

// ReleaseQuota atomically subtracts delta bytes, refusing the operation
// (returns false, no changes) if it would push used_bytes below zero.
func ReleaseQuota(ctx context.Context, tx *ent.Tx, userID string, delta int64) (bool, error) {
	if delta < 0 {
		return false, fmt.Errorf("release delta must be positive")
	}
	rows, err := tx.User.Update().
		Where(user.ID(userID), user.UsedBytesGTE(delta)).
		AddUsedBytes(-delta).
		Save(ctx)
	if err != nil {
		return false, err
	}
	return rows == 1, nil
}
