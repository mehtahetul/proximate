package models

import (
	"time"

	"github.com/google/uuid"
)

// Message is one row of the messages table. The json:"-" field is internal.
type Message struct {
	ID           int64     `json:"id" gorm:"primaryKey"`
	ConnectionID uuid.UUID `json:"-" gorm:"type:uuid;column:connection_id"`
	SenderID     uuid.UUID `json:"sender_id" gorm:"type:uuid;column:sender_id"`
	ClientID     uuid.UUID `json:"client_id" gorm:"type:uuid;column:client_id"`
	Body         string    `json:"body"`
	CreatedAt    time.Time `json:"created_at"`
}
