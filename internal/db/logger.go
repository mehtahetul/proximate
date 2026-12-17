package db

import (
	"context"
	"log/slog"
	"time"

	"gorm.io/gorm/logger"
)

const slowQuery = 200 * time.Millisecond

// queryLogger replaces GORM's default logger, which prints failed queries
// with their values filled in: emails, refresh tokens, coordinates.
// This one only reports slow queries, with placeholders instead of values.
// Failed queries are logged by the code that ran them.
type queryLogger struct{}

func (l queryLogger) LogMode(logger.LogLevel) logger.Interface { return l }
func (queryLogger) Info(context.Context, string, ...any)       {}
func (queryLogger) Warn(context.Context, string, ...any)       {}
func (queryLogger) Error(context.Context, string, ...any)      {}

func (queryLogger) Trace(ctx context.Context, begin time.Time, query func() (string, int64), _ error) {
	took := time.Since(begin)
	if took < slowQuery {
		return
	}
	sql, rows := query()
	slog.WarnContext(ctx, "slow query", "sql", sql, "rows", rows, "duration_ms", took.Milliseconds())
}

// ParamsFilter is GORM's hook for dropping the values from logged SQL.
func (queryLogger) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}
