package cache

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// InvalidateNearby deletes every cached /nearby result for one user.
// Their keys look like nearby:<userID>:<lat>:<lng>:<radius>, and we don't
// know which lat/lng/radius they searched with, so we match the prefix.
//
// SCAN, not KEYS: KEYS walks the whole keyspace in one blocking call and
// freezes Redis for everyone while it runs. SCAN walks it in small
// batches, so other requests keep being served in between.
func InvalidateNearby(ctx context.Context, client *redis.Client, userID string) {
	pattern := fmt.Sprintf("nearby:%s:*", userID)
	iter := client.Scan(ctx, 0, pattern, 100).Iterator()
	for iter.Next(ctx) {
		client.Del(ctx, iter.Val())
	}
	// Errors are ignored on purpose: worst case, a stale entry lives out
	// its 30-second TTL — same fail-open stance as the rest of the cache.
}
