package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// RequestLogger writes one log line per request and gives each request an
// ID, also sent back as X-Request-ID so a bug report can be matched to it.
//
// It logs the route pattern ("/profile/:id"), never the real URL: /nearby
// has the user's exact coordinates in its query string.
func RequestLogger(c *gin.Context) {
	start := time.Now()
	requestID := uuid.NewString()
	c.Set("request_id", requestID)
	c.Header("X-Request-ID", requestID)

	c.Next()

	route, status := c.FullPath(), c.Writer.Status()
	if route == "/health" && status == http.StatusOK {
		return // hosting platforms call this constantly
	}
	if route == "" {
		route = "unmatched"
	}

	attrs := []any{
		"request_id", requestID,
		"method", c.Request.Method,
		"route", route,
		"status", status,
		"duration_ms", time.Since(start).Milliseconds(),
	}
	if userID := c.GetString("user_id"); userID != "" {
		attrs = append(attrs, "user_id", userID)
	}
	// Only here, to spot password guessing and shared-Wi-Fi rate limiting.
	if strings.HasPrefix(route, "/auth/") {
		attrs = append(attrs, "ip", c.ClientIP())
	}
	// Handlers attach the real cause with c.Error.
	if len(c.Errors) > 0 {
		attrs = append(attrs, "error", strings.Join(c.Errors.Errors(), "; "))
	}

	if status >= http.StatusInternalServerError {
		slog.Error("request", attrs...)
	} else {
		slog.Info("request", attrs...)
	}
}

// Recovery turns a panic into a 500 so one bad request can't stop the
// server. Gin's own version prints the request URL, so we pass it no output
// and log the stack ourselves.
func Recovery() gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		c.Error(fmt.Errorf("panic: %v", recovered))
		slog.Error("panic", "request_id", c.GetString("request_id"), "stack", string(debug.Stack()))
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "something went wrong"})
	})
}
