// Package gc runs the in-process cleanup loop: expired trash, zero-reference
// blob reclamation and old session rows.
package gc

import (
	"context"
	"log/slog"
	"time"

	"scenery/server/ent/session"
	"scenery/server/internal/db"
	"scenery/server/internal/image"
)

// Run blocks until ctx is done, sweeping periodically.
func Run(ctx context.Context, database *db.DB, images *image.Service, log *slog.Logger) {
	interval := 30 * time.Second
	log.Info("gc loop started", "interval", interval)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			sweep(ctx, database, images, log)
		}
	}
}

func sweep(ctx context.Context, database *db.DB, images *image.Service, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	if n, err := images.PurgeExpired(ctx); err != nil {
		log.Warn("gc: purge expired failed", "err", err)
	} else if n > 0 {
		log.Info("gc: purged expired trash", "count", n)
	}

	// Sessions: expired or revoked for more than 30 days.
	cutoff := time.Now().UTC().AddDate(0, 0, -30)
	if _, err := database.Session.Delete().
		Where(session.ExpiresAtLT(cutoff)).
		Exec(ctx); err != nil {
		log.Warn("gc: session cleanup failed", "err", err)
	}
}
