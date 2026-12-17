package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// serverError answers 500 with a safe message and attaches the real cause
// for RequestLogger. The client never sees the cause.
func serverError(c *gin.Context, message string, cause error) {
	c.Error(cause)
	c.JSON(http.StatusInternalServerError, gin.H{"error": message})
}
