package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/mehtahetul/proximate/internal/connection"
)

// Connection is one row of the connections table: the relationship
// between one PAIR of users. UserLowID is always the smaller UUID.
type Connection struct {
	ID         uuid.UUID         `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserLowID  uuid.UUID         `gorm:"type:uuid;column:user_low_id"`
	UserHighID uuid.UUID         `gorm:"type:uuid;column:user_high_id"`
	Status     connection.Status `gorm:"column:status"`
	ActorID    uuid.UUID         `gorm:"type:uuid;column:actor_id"`
	DeclinedBy *uuid.UUID        `gorm:"type:uuid;column:declined_by"`
	DeclinedAt *time.Time        `gorm:"column:declined_at"`
	Version    int               `gorm:"column:version"`
	LowReadID  int64             `gorm:"column:low_read_id"`  // how far UserLowID has read
	HighReadID int64             `gorm:"column:high_read_id"` // how far UserHighID has read
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// State extracts the part of the row the state machine works with.
func (c *Connection) State() connection.State {
	return connection.State{
		Status:     c.Status,
		ActorID:    c.ActorID,
		DeclinedBy: c.DeclinedBy,
		DeclinedAt: c.DeclinedAt,
	}
}

// ReadUpTo returns the last message ID this person has read in the chat.
func (c *Connection) ReadUpTo(userID uuid.UUID) int64 {
	if userID == c.UserLowID {
		return c.LowReadID
	}
	return c.HighReadID
}

// ConnectionListItem is one entry in GET /connections.
type ConnectionListItem struct {
	UserID          uuid.UUID `json:"user_id"`
	Name            string    `json:"name"`
	Headline        string    `json:"headline"`
	CompanyName     string    `json:"company_name"`
	ProfilePhotoURL string    `json:"profile_photo_url,omitempty"`
	Since           time.Time `json:"since"`
}
