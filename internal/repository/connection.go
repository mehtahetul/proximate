package repository

import (
	"bytes"
	"errors"

	"github.com/google/uuid"
	"github.com/mehtahetul/proximate/internal/connection"
	"github.com/mehtahetul/proximate/internal/models"
	"gorm.io/gorm"
)

// OrderedPair returns the two IDs smallest-first. Every query on the
// connections table goes through this, so (A,B) and (B,A) always mean
// the same row. bytes.Compare on the raw 16 bytes matches Postgres's
// own UUID ordering, which the CHECK (user_low_id < user_high_id) uses.
func OrderedPair(a, b uuid.UUID) (low, high uuid.UUID) {
	if bytes.Compare(a[:], b[:]) < 0 {
		return a, b
	}
	return b, a
}

// GetConnection returns the row for this pair, or nil if none exists yet.
func GetConnection(db *gorm.DB, a, b uuid.UUID) (*models.Connection, error) {
	low, high := OrderedPair(a, b)
	var conn models.Connection
	err := db.Where("user_low_id = ? AND user_high_id = ?", low, high).First(&conn).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &conn, nil
}

// CreateConnection inserts the first row for a pair. If another request
// created the same pair a moment earlier, the UNIQUE constraint makes this
// a no-op and created == false, so the caller can report a conflict
// instead of failing or creating a duplicate.
func CreateConnection(db *gorm.DB, a, b uuid.UUID, s connection.State) (created bool, err error) {
	low, high := OrderedPair(a, b)
	res := db.Exec(`
		INSERT INTO connections (user_low_id, user_high_id, status, actor_id, declined_by, declined_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_low_id, user_high_id) DO NOTHING
	`, low, high, string(s.Status), s.ActorID, s.DeclinedBy, s.DeclinedAt)
	return res.RowsAffected == 1, res.Error
}

// UpdateConnection writes the new state ONLY if the row still has the
// version we read (optimistic locking). If someone else changed it in
// between, zero rows match and updated == false.
func UpdateConnection(db *gorm.DB, id uuid.UUID, readVersion int, s connection.State) (updated bool, err error) {
	res := db.Exec(`
		UPDATE connections
		SET status = ?, actor_id = ?, declined_by = ?, declined_at = ?,
		    version = version + 1, updated_at = NOW()
		WHERE id = ? AND version = ?
	`, string(s.Status), s.ActorID, s.DeclinedBy, s.DeclinedAt, id, readVersion)
	return res.RowsAffected == 1, res.Error
}

// listFilters maps a ?status= value to the SQL condition that picks rows
// for that list, from the point of view of @me.
var listFilters = map[string]string{
	"connected": `c.status = 'ACCEPTED'`,
	"incoming":  `c.status = 'PENDING' AND c.actor_id <> @me`,
	// A silently declined request still shows in the sender's outgoing list.
	"outgoing": `((c.status = 'PENDING' AND c.actor_id = @me) OR (c.status = 'DECLINED' AND c.actor_id <> @me))`,
	"blocked":  `c.status = 'BLOCKED' AND c.actor_id = @me`,
}

func IsValidListFilter(f string) bool {
	_, ok := listFilters[f]
	return ok
}

// ListConnections returns the other person's profile summary for every
// row matching the filter, newest first. Capped at 100: a fresher-scale
// app doesn't need pagination here yet (see Day 9 notes).
func ListConnections(db *gorm.DB, me uuid.UUID, filter string) ([]models.ConnectionListItem, error) {
	cond, ok := listFilters[filter]
	if !ok {
		return nil, errors.New("unknown filter")
	}
	items := []models.ConnectionListItem{}
	// cond comes from the fixed map above, never from user input, so
	// building the string here is not an injection risk.
	err := db.Raw(`
		SELECT p.user_id, p.name, p.headline, p.company_name, p.profile_photo_url,
		       c.updated_at AS since
		FROM connections c
		JOIN profiles p
		  ON p.user_id = CASE WHEN c.user_low_id = @me THEN c.user_high_id ELSE c.user_low_id END
		WHERE (c.user_low_id = @me OR c.user_high_id = @me)
		  AND `+cond+`
		ORDER BY c.updated_at DESC
		LIMIT 100
	`, map[string]interface{}{"me": me}).Scan(&items).Error
	return items, err
}

// HasProfile reports whether a user exists AND has a profile — the same
// "discoverable" rule /nearby uses via its INNER JOIN.
func HasProfile(db *gorm.DB, userID uuid.UUID) (bool, error) {
	var count int64
	err := db.Model(&models.Profile{}).Where("user_id = ?", userID).Count(&count).Error
	return count > 0, err
}
