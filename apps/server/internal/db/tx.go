package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"

	"scenery/server/ent"
	"scenery/server/ent/predicate"
	"scenery/server/ent/user"
)

// RunTx executes fn inside a short transaction. Scenery's discipline: never
// hold a write transaction across file IO or image encoding — keep fn to
// millisecond-scale metadata and counter changes. SQLite transactions use
// BEGIN IMMEDIATE (DSN _txlock=immediate) and transient BUSY errors are
// retried a bounded number of times.
func RunTx(ctx context.Context, c *ent.Client, fn func(tx *ent.Tx) error) error {
	const maxAttempts = 5
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := runTxOnce(ctx, c, fn)
		if err == nil {
			return nil
		}
		if !isBusyError(err) || attempt == maxAttempts-1 {
			return err
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 10 * time.Millisecond):
		}
	}
	return lastErr
}

func runTxOnce(ctx context.Context, c *ent.Client, fn func(tx *ent.Tx) error) error {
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

func isBusyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "sqlite_locked") ||
		strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked")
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

// ChargeQuotaLimited atomically adds delta only when the user has enough
// headroom (quota_bytes < 0 means unlimited). It returns (false, nil) when the
// update would exceed the quota; callers roll back the surrounding tx.
func ChargeQuotaLimited(ctx context.Context, tx *ent.Tx, userID string, delta int64) (bool, error) {
	if delta < 0 {
		return false, fmt.Errorf("charge delta must be positive")
	}
	rows, err := tx.User.Update().
		Where(quotaHeadroom(userID, delta)).
		AddUsedBytes(delta).
		Save(ctx)
	if err != nil {
		return false, err
	}
	return rows == 1, nil
}

func quotaHeadroom(userID string, delta int64) predicate.User {
	return func(s *entsql.Selector) {
		s.Where(entsql.EQ(s.C(user.FieldID), userID))
		s.Where(entsql.Or(
			entsql.LT(s.C(user.FieldQuotaBytes), int64(0)),
			entsql.P(func(b *entsql.Builder) {
				b.Ident(s.C(user.FieldQuotaBytes)).WriteOp(entsql.OpGTE).
					WriteString("(").Ident(s.C(user.FieldUsedBytes)).WriteString(" + ").Arg(delta).WriteString(")")
			}),
		))
	}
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
