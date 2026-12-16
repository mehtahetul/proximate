package middleware

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/mehtahetul/proximate/internal/ratelimit"
)

func RateLimit(endpoint string, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		who := c.GetString("user_id")
		if who == "" {
			// For public endpoints (login, register), fall back to IP address
			who = c.ClientIP()
		}

		if !ratelimit.Allow(c.Request.Context(), endpoint, who, limit, window) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "too many requests, slow down",
			})
			return
		}

		c.Next()
	}
}
