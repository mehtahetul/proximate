// Package ratelimit counts actions per person in Redis. Both the HTTP
// middleware and the WebSocket handler use it.
package ratelimit

import (
	"context"
	"fmt"
	"time"

	"log/slog"

	"github.com/mehtahetul/proximate/internal/db"
	"github.com/redis/go-redis/v9"
)

// Allow counts one action and reports whether `who` is still within
// `limit` actions per window. If Redis is down it allows everything.
func Allow(ctx context.Context, action, who string, limit int, window time.Duration) bool {
	key := fmt.Sprintf("ratelimit:%s:%s", action, who)

	// Both commands run as one unit. Sent separately, a crash between them
	// would leave a counter that never expires, locking the person out for
	// good. NX means "only if no expiry is set", so the window isn't extended.
	var count *redis.IntCmd
	_, err := db.RedisClient.TxPipelined(ctx, func(p redis.Pipeliner) error {
		count = p.Incr(ctx, key)
		p.ExpireNX(ctx, key, window)
		return nil
	})
	if err != nil {
		slog.Warn("rate limit skipped, Redis failed", "action", action, "error", err)
		return true
	}
	return count.Val() <= int64(limit)
}
