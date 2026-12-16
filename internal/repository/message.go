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

// ListMessages returns up to limit messages older than `before`, newest first.
func ListMessages(db *gorm.DB, connectionID uuid.UUID, before int64, limit int) ([]models.Message, error) {
	messages := []models.Message{}
	err := db.Raw(`
		SELECT * FROM messages
		WHERE connection_id = ? AND id < ?
		ORDER BY id DESC
		LIMIT ?
	`, connectionID, before, limit).Scan(&messages).Error
	return messages, err
}

// MarkRead moves reader's marker forward to upTo and returns where it ended
// up. moved is false if there was nothing to do: the two aren't connected,
// or the marker was already there or further on.
func MarkRead(db *gorm.DB, reader, other uuid.UUID, upTo int64) (marker int64, moved bool, err error) {
	low, high := OrderedPair(reader, other)
	column := "low_read_id"
	if reader == high {
		column = "high_read_id"
	}
	// One statement, so two devices marking at once can't move it backwards.
	// LEAST stops a client from marking messages that don't exist yet.
	// column is one of the two constants above, never user input.
	latest := `COALESCE((SELECT MAX(id) FROM messages WHERE connection_id = connections.id), 0)`
	var rows []int64
	err = db.Raw(`
		UPDATE connections
		SET `+column+` = LEAST(@upTo, `+latest+`)
		WHERE user_low_id = @low AND user_high_id = @high
		  AND status = 'ACCEPTED'
		  AND `+column+` < LEAST(@upTo, `+latest+`)
		RETURNING `+column,
		map[string]interface{}{"upTo": upTo, "low": low, "high": high}).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return 0, false, err
	}
	return rows[0], true, nil
}

// ListChats returns everyone `me` has messages with, most recent chat first.
func ListChats(db *gorm.DB, me uuid.UUID) ([]models.ChatListItem, error) {
	items := []models.ChatListItem{}
	// LATERAL runs the subquery once per connection, so each one is a quick
	// lookup in the (connection_id, id DESC) index. Connections with no
	// messages drop out of the first JOIN.
	err := db.Raw(`
		SELECT p.user_id, p.name, p.headline, p.profile_photo_url,
		       c.status = 'ACCEPTED' AS connected,
		       unread.count          AS unread_count,
		       last.id         AS last_id,
		       last.sender_id  AS last_sender_id,
		       last.client_id  AS last_client_id,
		       last.body       AS last_body,
		       last.created_at AS last_created_at
		FROM connections c
		JOIN LATERAL (
			SELECT * FROM messages m
			WHERE m.connection_id = c.id
			ORDER BY m.id DESC
			LIMIT 1
		) last ON true
		JOIN LATERAL (
			SELECT COUNT(*) AS count FROM (
				SELECT 1 FROM messages m
				WHERE m.connection_id = c.id
				  AND m.sender_id <> @me
				  AND m.id > CASE WHEN c.user_low_id = @me THEN c.low_read_id ELSE c.high_read_id END
				  -- Markers freeze after a removal, so a count could never clear.
				  AND c.status = 'ACCEPTED'
				LIMIT 100
			) capped
		) unread ON true
		JOIN profiles p
		  ON p.user_id = CASE WHEN c.user_low_id = @me THEN c.user_high_id ELSE c.user_low_id END
		WHERE (c.user_low_id = @me OR c.user_high_id = @me)
		  AND c.status <> 'BLOCKED'
		ORDER BY last.id DESC
		LIMIT 100
	`, map[string]interface{}{"me": me}).Scan(&items).Error
	return items, err
}
