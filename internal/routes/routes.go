package routes

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/mehtahetul/proximate/internal/handlers"
	"github.com/mehtahetul/proximate/internal/middleware"
)

// RegisterRoutes sets up the API. google is nil when Google sign-in is off.
func RegisterRoutes(r *gin.Engine, google *handlers.Google) {
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// Public routes
	auth := r.Group("/auth", middleware.SameOrigin)
	// These count per IP, and a whole campus can share one, so they are
	// loose. Login has a second, strict limit per account in its handler.
	{
		auth.POST("/register", middleware.RateLimit("register", 30, time.Minute), handlers.Register)
		auth.POST("/login", middleware.RateLimit("login", 100, time.Minute), handlers.Login)
		auth.POST("/refresh", middleware.RateLimit("session", 300, time.Minute), handlers.Refresh)
		auth.POST("/logout", middleware.RateLimit("session", 300, time.Minute), handlers.Logout)
	}

	// The page asks this to decide whether to show the Google button.
	r.GET("/auth/providers", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"google": google != nil})
	})
	if google != nil {
		auth.GET("/google", middleware.RateLimit("google", 100, time.Minute), google.Start)
		auth.GET("/google/callback", middleware.RateLimit("google", 100, time.Minute), google.Callback)
	}

	// No RequireAuth: browsers can't set headers on a WebSocket, so the
	// handler itself demands an access token as the first message.
	r.GET("/ws", handlers.Chat)

	// Protected routes
	protected := r.Group("/")
	protected.Use(middleware.RequireAuth)
	{
		protected.PUT("/location",
			middleware.RateLimit("location", 30, time.Minute),
			handlers.UpdateLocation,
		)
		protected.GET("/nearby",
			middleware.RateLimit("nearby", 30, time.Minute),
			handlers.GetNearby,
		)
		protected.GET("/visibility", handlers.GetVisibility)
		protected.PUT("/visibility", handlers.SetVisibility)
		protected.POST("/profile", handlers.CreateProfile)
		protected.PUT("/profile", handlers.UpdateProfile)
		protected.GET("/profile/me", handlers.GetMyProfile)
		protected.GET("/profile/:id", handlers.GetProfileByID)
		protected.GET("/chats", handlers.ListChats)
		protected.GET("/chats/:userId/messages", handlers.GetChatHistory)
		conns := protected.Group("/connections")
		{
			conns.GET("", handlers.ListConnections)
			conns.GET("/:userId", handlers.GetConnectionStatus)
			// Sending requests is the spammable action, so it alone is rate limited.
			conns.POST("/:userId",
				middleware.RateLimit("connect", 20, time.Minute),
				handlers.SendRequest,
			)
			conns.POST("/:userId/accept", handlers.AcceptRequest)
			conns.POST("/:userId/decline", handlers.DeclineRequest)
			conns.POST("/:userId/cancel", handlers.CancelRequest)
			conns.DELETE("/:userId", handlers.RemoveConnection)
			conns.POST("/:userId/block", handlers.BlockUser)
			conns.DELETE("/:userId/block", handlers.UnblockUser)
		}
	}
}
