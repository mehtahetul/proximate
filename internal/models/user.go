package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/mehtahetul/proximate/internal/connection"
)

// this struct is basically saying "Hey GORM, whenever you interact with the users table,
// map it to this Go object"
type User struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	Email     string    `json:"email" gorm:"uniqueIndex;not null"`
	Password  string    `json:"-" gorm:"not null"`
	IsVisible bool      `json:"is_visible" gorm:"default:true"`
	// Google's ID for this person; nil until they sign in with Google.
	GoogleSub *string `json:"-" gorm:"column:google_sub"`
	// Location is deliberately not a field here: it's a PostGIS GEOGRAPHY
	// column that is only ever written and read through raw SQL in
	// repository/user.go, and must never be serialised to clients.
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NearbyUser is one row of a /nearby search, as cached. The handler turns it
// into what clients see: no exact distance and no raw connection status.
type NearbyUser struct {
	ID              uuid.UUID      `json:"id"`
	Name            string         `json:"name"`
	Headline        string         `json:"headline"`
	CompanyName     string         `json:"company_name"`
	Bio             string         `json:"bio"`
	Skills          pq.StringArray `json:"skills" gorm:"type:text[]"`
	LinkedInURL     string         `json:"linkedin_url,omitempty" gorm:"column:linkedin_url"`
	ProfilePhotoURL string         `json:"profile_photo_url,omitempty"`
	DistanceMetres  float64        `json:"distance_metres"`
	// The pair's row in connections, if any: its status and who acted last.
	ConnStatus  connection.Status `json:"conn_status" gorm:"column:conn_status"`
	ConnActorID uuid.UUID         `json:"conn_actor_id" gorm:"column:conn_actor_id"`
}

type RefreshToken struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index"`
	Token     string    `gorm:"uniqueIndex;not null"`
	ExpiresAt time.Time `gorm:"not null"`
	CreatedAt time.Time
}

type Profile struct {
	ID              uuid.UUID      `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID          uuid.UUID      `json:"user_id" gorm:"type:uuid;uniqueIndex;not null"`
	Name            string         `json:"name" gorm:"not null"`
	Headline        string         `json:"headline" gorm:"not null"`
	CompanyName     string         `json:"company_name" gorm:"not null"`
	Bio             string         `json:"bio"`
	Skills          pq.StringArray `json:"skills" gorm:"type:text[]"`
	LinkedInURL     string         `json:"linkedin_url,omitempty" gorm:"column:linkedin_url"`
	ProfilePhotoURL string         `json:"profile_photo_url,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}
