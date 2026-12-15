package repository

import (
	"errors"

	"github.com/google/uuid"
	"github.com/mehtahetul/proximate/internal/connection"
	"github.com/mehtahetul/proximate/internal/models"
	"gorm.io/gorm"
)

// ErrClientIDReused: the same client_id was already used in another chat.
var ErrClientIDReused = errors.New("client_id was already used for another message")

// SaveMessage checks that the two people may chat and stores the message,
// as one transaction. created is false when this client_id was already
// stored (a retry), in which case the original message is returned.
func SaveMessage(db *gorm.DB, sender, recipient, clientID uuid.UUID, body string) (msg models.Message, created bool, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		// FOR UPDATE holds this pair's row until we commit. A block or
		// removal therefore happens fully before or fully after this
		// message, and IDs within one chat are committed in order.
		low, high := OrderedPair(sender, recipient)
		var rows []models.Connection
		if err := tx.Raw(`
			SELECT * FROM connections
			WHERE user_low_id = ? AND user_high_id = ?
			FOR UPDATE
		`, low, high).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			exists, err := HasProfile(tx, recipient)
			if err != nil {
				return err
			}
			if !exists {
				return connection.ErrHidden
			}
			return connection.ErrNotConnected
		}
		conn := rows[0]

		// A retry of something already saved succeeds again, unchanged.
		var existing []models.Message
		if err := tx.Raw(`SELECT * FROM messages WHERE sender_id = ? AND client_id = ?`,
			sender, clientID).Scan(&existing).Error; err != nil {
			return err
		}
		if len(existing) > 0 {
			if existing[0].ConnectionID != conn.ID {
				return ErrClientIDReused
			}
			msg = existing[0]
			return nil
		}

		if err := connection.CanMessage(conn.State(), sender); err != nil {
			return err
		}

		created = true
		return tx.Raw(`
			INSERT INTO messages (connection_id, sender_id, client_id, body)
			VALUES (?, ?, ?, ?)
			RETURNING *
		`, conn.ID, sender, clientID, body).Scan(&msg).Error
	})
	if err != nil {
		return models.Message{}, false, err
	}
	return msg, created, nil
}

// BlockAndDeleteChat saves a BLOCKED state and erases the pair's messages.
// Both happen or neither does.
func BlockAndDeleteChat(db *gorm.DB, id uuid.UUID, readVersion int, s connection.State) (updated bool, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		// Update first: it waits for any message being saved right now, so
		// the delete below sees that message too.
		updated, err = UpdateConnection(tx, id, readVersion, s)
		if err != nil || !updated {
			return err
		}
		return tx.Exec(`DELETE FROM messages WHERE connection_id = ?`, id).Error
	})
	return updated && err == nil, err
}
