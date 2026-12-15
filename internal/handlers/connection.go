package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/mehtahetul/proximate/internal/cache"
	"github.com/mehtahetul/proximate/internal/connection"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/repository"
)

// One thin handler per route. All the real work is in applyAction,
// and all the rules are in the connection package.
func SendRequest(c *gin.Context)      { applyAction(c, connection.ActionRequest) }
func AcceptRequest(c *gin.Context)    { applyAction(c, connection.ActionAccept) }
func DeclineRequest(c *gin.Context)   { applyAction(c, connection.ActionDecline) }
func CancelRequest(c *gin.Context)    { applyAction(c, connection.ActionCancel) }
func RemoveConnection(c *gin.Context) { applyAction(c, connection.ActionRemove) }
func BlockUser(c *gin.Context)        { applyAction(c, connection.ActionBlock) }
func UnblockUser(c *gin.Context)      { applyAction(c, connection.ActionUnblock) }

// parsePair reads "me" from the JWT and "other" from the URL, rejecting
// malformed IDs and acting on yourself. Writes the error response itself.
func parsePair(c *gin.Context) (me, other uuid.UUID, ok bool) {
	me, err := uuid.Parse(c.MustGet("user_id").(string))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "invalid user id in token"})
		return me, other, false
	}
	other, err = uuid.Parse(c.Param("userId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return me, other, false
	}
	if me == other {
		c.JSON(http.StatusBadRequest, gin.H{"error": "you can't do that to yourself"})
		return me, other, false
	}
	return me, other, true
}

func applyAction(c *gin.Context, action connection.Action) {
	me, other, ok := parsePair(c)
	if !ok {
		return
	}

	// The other person must exist and have a profile. Same 404 whether
	// they don't exist or blocked us, so a block can't be detected.
	if exists, err := repository.HasProfile(db.DB, other); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not look up user"})
		return
	} else if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	// Requests and accepts create a visible relationship, so the actor
	// needs a profile too — otherwise the other side sees a blank person.
	if action == connection.ActionRequest || action == connection.ActionAccept {
		if has, err := repository.HasProfile(db.DB, me); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not look up your profile"})
			return
		} else if !has {
			c.JSON(http.StatusForbidden, gin.H{"error": "create your profile first"})
			return
		}
	}

	row, err := repository.GetConnection(db.DB, me, other)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load connection"})
		return
	}
	var cur connection.State // zero value = no row yet
	if row != nil {
		cur = row.State()
	}

	next, err := connection.Next(cur, me, action, time.Now())
	switch {
	case errors.Is(err, connection.ErrHidden):
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	case errors.Is(err, connection.ErrNoChange):
		// Already in the requested state: answer as if it just succeeded.
		c.JSON(http.StatusOK, gin.H{"user_id": other, "status": connection.ViewFor(cur, me)})
		return
	case errors.Is(err, connection.ErrAlreadyConnected):
		c.JSON(http.StatusConflict, gin.H{"error": "already connected"})
		return
	case errors.Is(err, connection.ErrInvalidTransition):
		c.JSON(http.StatusConflict, gin.H{
			"error":  "can't " + string(action) + " right now",
			"status": connection.ViewFor(cur, me),
		})
		return
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not apply action"})
		return
	}

	// Save. Both paths detect a concurrent change instead of overwriting it.
	var saved bool
	if row == nil {
		saved, err = repository.CreateConnection(db.DB, me, other, next)
	} else if action == connection.ActionBlock {
		// Blocking also erases the chat, in the same transaction.
		saved, err = repository.BlockAndDeleteChat(db.DB, row.ID, row.Version, next)
	} else {
		saved, err = repository.UpdateConnection(db.DB, row.ID, row.Version, next)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save connection"})
		return
	}
	if !saved {
		c.JSON(http.StatusConflict, gin.H{"error": "this connection was changed at the same moment, please retry"})
		return
	}

	// Both people's cached /nearby results may now be wrong (a block hides
	// someone, a connection reveals a LinkedIn URL), so drop them.
	ctx := c.Request.Context()
	cache.InvalidateNearby(ctx, db.RedisClient, me.String())
	cache.InvalidateNearby(ctx, db.RedisClient, other.String())

	c.JSON(http.StatusOK, gin.H{"user_id": other, "status": connection.ViewFor(next, me)})
}

// GetConnectionStatus — GET /connections/:userId
// How my relationship with this person looks from my side.
func GetConnectionStatus(c *gin.Context) {
	me, other, ok := parsePair(c)
	if !ok {
		return
	}
	row, err := repository.GetConnection(db.DB, me, other)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load connection"})
		return
	}
	if row == nil {
		c.JSON(http.StatusOK, gin.H{"user_id": other, "status": connection.ViewNone})
		return
	}
	s := row.State()
	if s.Status == connection.StatusBlocked && s.ActorID != me {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"user_id": other, "status": connection.ViewFor(s, me)})
}

// ListConnections — GET /connections?status=connected|incoming|outgoing|blocked
func ListConnections(c *gin.Context) {
	me, err := uuid.Parse(c.MustGet("user_id").(string))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "invalid user id in token"})
		return
	}
	filter := c.DefaultQuery("status", "connected")
	if !repository.IsValidListFilter(filter) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be connected, incoming, outgoing or blocked"})
		return
	}
	items, err := repository.ListConnections(db.DB, me, filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not list connections"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"users": items, "count": len(items)})
}
