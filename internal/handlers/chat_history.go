package handlers

import (
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/mehtahetul/proximate/internal/connection"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/models"
	"github.com/mehtahetul/proximate/internal/repository"
)

const historyPageSize = 30

// HistoryResponse is one page of a chat, newest message first.
type HistoryResponse struct {
	Messages      []models.Message `json:"messages"`
	NextCursor    int64            `json:"next_cursor,omitempty"` // pass as ?cursor= for older messages
	HasMore       bool             `json:"has_more"`
	Connected     bool             `json:"connected"`        // false: hide the message box
	TheirReadUpTo int64            `json:"their_read_up_to"` // my messages up to this ID are "read"
}

// GetChatHistory — GET /chats/:userId/messages?cursor=123
func GetChatHistory(c *gin.Context) {
	me, other, ok := parsePair(c)
	if !ok {
		return
	}
	before := int64(math.MaxInt64) // no cursor: start from the newest
	if s := c.Query("cursor"); s != "" {
		parsed, err := strconv.ParseInt(s, 10, 64)
		if err != nil || parsed <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cursor"})
			return
		}
		before = parsed
	}

	row, err := repository.GetConnection(db.DB, me, other)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load chat"})
		return
	}
	if row == nil {
		// Never interacted: an empty chat if they exist, 404 if they don't.
		exists, err := repository.HasProfile(db.DB, other)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load chat"})
			return
		}
		if !exists {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		c.JSON(http.StatusOK, HistoryResponse{Messages: []models.Message{}})
		return
	}
	if err := connection.CanReadHistory(row.State(), me); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}

	// Ask for one extra row: if it comes back, there is another page.
	messages, err := repository.ListMessages(db.DB, row.ID, before, historyPageSize+1)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load chat"})
		return
	}
	resp := HistoryResponse{
		Messages:      messages,
		Connected:     row.Status == connection.StatusAccepted,
		TheirReadUpTo: row.ReadUpTo(other),
	}
	if len(messages) > historyPageSize {
		resp.Messages = messages[:historyPageSize]
		resp.HasMore = true
		resp.NextCursor = resp.Messages[historyPageSize-1].ID
	}
	c.JSON(http.StatusOK, resp)
}

// ListChats — GET /chats
func ListChats(c *gin.Context) {
	me, err := uuid.Parse(c.MustGet("user_id").(string))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "invalid user id in token"})
		return
	}
	chats, err := repository.ListChats(db.DB, me)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not list chats"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"chats": chats, "count": len(chats)})
}
