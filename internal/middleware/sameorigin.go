package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

var crossOrigin = http.NewCrossOriginProtection()

// SameOrigin rejects POSTs that a browser sends on behalf of another
// website. Without it, a malicious page could quietly log a visitor in to
// the attacker's account. Requests not made by a browser (curl) pass.
func SameOrigin(c *gin.Context) {
	if err := crossOrigin.Check(c.Request); err != nil {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "cross-site request refused"})
	}
}
