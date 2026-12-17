package repository

import "gorm.io/gorm"

// LocationMaxAgeHours is how long a location counts as current. After that
// FindNearby ignores it and EraseOldLocations removes it.
const LocationMaxAgeHours = 24

// DeleteExpiredRefreshTokens removes tokens that can no longer be used.
func DeleteExpiredRefreshTokens(db *gorm.DB) (deleted int64, err error) {
	res := db.Exec(`DELETE FROM refresh_tokens WHERE expires_at < NOW()`)
	return res.RowsAffected, res.Error
}

// EraseOldLocations forgets where people were. It is one UPDATE, so if
// someone sends a new location at the same moment, Postgres checks the age
// again before changing their row and the new location is kept.
func EraseOldLocations(db *gorm.DB) (erased int64, err error) {
	res := db.Exec(`
		UPDATE users
		SET location = NULL, location_updated_at = NULL
		WHERE location_updated_at <= NOW() - make_interval(hours => ?)
	`, LocationMaxAgeHours)
	return res.RowsAffected, res.Error
}
