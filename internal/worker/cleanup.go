// Package worker holds jobs that run in the background, outside any request.
package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mehtahetul/proximate/internal/repository"
	"gorm.io/gorm"
)

// jobTimeout stops one stuck query from blocking every later run.
const jobTimeout = 30 * time.Second

// RunCleanup cleans up once immediately, then every interval, until ctx is
// cancelled. Running at startup matters: if the server restarts more often
// than the interval, the ticker alone might never fire.
func RunCleanup(ctx context.Context, db *gorm.DB, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		runJob(ctx, db, "delete_expired_refresh_tokens", repository.DeleteExpiredRefreshTokens)
		runJob(ctx, db, "erase_old_locations", repository.EraseOldLocations)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// runJob logs a failure instead of returning it, so one failing job doesn't
// stop the other. The next run is the retry.
func runJob(ctx context.Context, db *gorm.DB, name string, job func(*gorm.DB) (int64, error)) {
	ctx, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()

	start := time.Now()
	rows, err := job(db.WithContext(ctx))
	took := time.Since(start).Milliseconds()
	if errors.Is(err, context.Canceled) {
		return // the server is stopping; the next start runs it again
	}
	if err != nil {
		slog.Error("cleanup failed", "job", name, "duration_ms", took, "error", err)
		return
	}
	slog.Info("cleanup done", "job", name, "rows", rows, "duration_ms", took)
}
