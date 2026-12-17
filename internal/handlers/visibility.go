package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/repository"
	"gorm.io/gorm"
)

// SetVisibilityRequest uses a pointer so that a missing field is an error
// rather than silently meaning false.
type SetVisibilityRequest struct {
	Visible *bool `json:"visible" binding:"required"`
}

// SetVisibility — PUT /visibility
// Hidden people don't appear in /nearby and can't use it. Their
// connections, chats and profile link keep working.
func SetVisibility(c *gin.Context) {
	var req SetVisibilityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "visible must be true or false"})
		return
	}
	if err := repository.SetVisible(db.DB, c.GetString("user_id"), *req.Visible); err != nil {
		serverError(c, "could not update visibility", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"visible": *req.Visible})
}

// GetVisibility — GET /visibility
func GetVisibility(c *gin.Context) {
	visible, ok := loadVisible(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"visible": visible})
}

// loadVisible reads the caller's own setting, writing the error response
// itself if it can't.
func loadVisible(c *gin.Context) (visible, ok bool) {
	visible, err := repository.IsVisible(db.DB, c.GetString("user_id"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// A valid token whose account is gone, e.g. after re-seeding.
		c.JSON(http.StatusUnauthorized, gin.H{"error": "account not found, please log in again"})
		return false, false
	}
	if err != nil {
		serverError(c, "could not load visibility", err)
		return false, false
	}
	return visible, true
}
