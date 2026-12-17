package db

import (
	"context"
	"fmt"
	"os"

	"github.com/redis/go-redis/v9"
)

var RedisClient *redis.Client

func ConnectRedis() error {
	RedisClient = redis.NewClient(&redis.Options{
		Addr: fmt.Sprintf("%s:%s", os.Getenv("REDIS_HOST"), os.Getenv("REDIS_PORT")),
	})

	// Ping Redis to confirm the connection is alive
	if err := RedisClient.Ping(context.Background()).Err(); err != nil {
		return fmt.Errorf("connect to Redis: %w", err)
	}
	return nil
}
