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

// ChatListItem is one entry in GET /chats.
type ChatListItem struct {
	UserID          uuid.UUID `json:"user_id" gorm:"column:user_id"`
	Name            string    `json:"name"`
	Headline        string    `json:"headline"`
	ProfilePhotoURL string    `json:"profile_photo_url,omitempty" gorm:"column:profile_photo_url"`
	Connected       bool      `json:"connected"`    // false: readable, but no new messages
	UnreadCount     int       `json:"unread_count"` // stops at 100; show "99+"
	LastMessage     Message   `json:"last_message" gorm:"embedded;embeddedPrefix:last_"`
}
