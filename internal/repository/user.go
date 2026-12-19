package repository

import (
	"math"

	"github.com/mehtahetul/proximate/internal/models"
	"gorm.io/gorm"
)

// roundToGrid keeps 3 decimals of a coordinate: a grid of about 110 m.
func roundToGrid(degrees float64) float64 {
	return math.Round(degrees*1000) / 1000
}

// UpdateLocation stores roughly where a user is, as a PostGIS point. The
// exact position is never saved, so no query, bug or leak can reveal it.
// Note the argument order: ST_MakePoint takes (longitude, latitude) —
// x before y — the reverse of how people usually say coordinates.
func UpdateLocation(db *gorm.DB, userID string, lat, lng float64) error {
	return db.Exec(`
		UPDATE users
		SET location = ST_SetSRID(ST_MakePoint(?, ?), 4326)::geography,
			location_updated_at = NOW(),
		    updated_at = NOW()
		WHERE id = ?
	`, roundToGrid(lng), roundToGrid(lat), userID).Error
}

// FindNearby returns users within radiusMetres of the given point.
// Returns distance in metres instead of exact coordinates — privacy by design.
// Users who blocked the searcher, or whom the searcher blocked, are left out,
// and is_connected tells the handler whether to reveal the LinkedIn URL.
func FindNearby(db *gorm.DB, lat, lng float64, radiusMetres float64, excludeUserID string) ([]models.NearbyUser, error) {
	var users []models.NearbyUser

	err := db.Raw(`
		SELECT
			u.id,
			p.name,
			p.headline,
			p.company_name,
			p.bio,
			p.skills,
			p.linkedin_url,
			p.profile_photo_url,
			ST_Distance(
				u.location,
				ST_SetSRID(ST_MakePoint(@lng, @lat), 4326)::geography
			) AS distance_metres,
			-- No row for the pair means NULLs. Replace them with Go's zero
			-- values, which the connection package reads as "no row yet".
			COALESCE(c.status, '') AS conn_status,
			COALESCE(c.actor_id, '00000000-0000-0000-0000-000000000000') AS conn_actor_id
		FROM users u
		INNER JOIN profiles p ON p.user_id = u.id
		-- The pair row between the searcher and this user, if any. LEAST/
		-- GREATEST put the two IDs in the same order the table stores them.
		LEFT JOIN connections c
			ON c.user_low_id  = LEAST(u.id, CAST(@me AS uuid))
		   AND c.user_high_id = GREATEST(u.id, CAST(@me AS uuid))
		WHERE u.is_visible = true
		  AND u.id != CAST(@me AS uuid)
		   -- Skips people with no location, and any too old to trust. The
		  -- worker erases old ones later; this keeps the cutoff exact.
		  AND u.location_updated_at > NOW() - make_interval(hours => @max_age_hours)
		  -- A block hides both people from each other, whoever blocked.
		  AND (c.status IS NULL OR c.status <> 'BLOCKED')
		  -- ST_DWithin on the stored, GIST-indexed column: the index can
		  -- discard every region that can't overlap the search circle.
		  AND ST_DWithin(
				u.location,
				ST_SetSRID(ST_MakePoint(@lng, @lat), 4326)::geography,
				@radius
			)
		-- u.id breaks ties between users at the exact same distance, giving
		-- the stable (distance, id) order that cursor pagination relies on.
		ORDER BY distance_metres ASC, u.id ASC
	`, map[string]interface{}{
		"lat":           lat,
		"lng":           lng,
		"me":            excludeUserID,
		"radius":        radiusMetres,
		"max_age_hours": LocationMaxAgeHours,
	}).Scan(&users).Error

	return users, err
}

// IsVisible reports whether this user appears in other people's /nearby.
func IsVisible(db *gorm.DB, userID string) (bool, error) {
	var user models.User
	err := db.Select("is_visible").Where("id = ?", userID).Take(&user).Error
	return user.IsVisible, err
}

func SetVisible(db *gorm.DB, userID string, visible bool) error {
	return db.Exec(`UPDATE users SET is_visible = ?, updated_at = NOW() WHERE id = ?`, visible, userID).Error
}
