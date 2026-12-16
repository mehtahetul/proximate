package connection

import (
	"errors"

	"github.com/google/uuid"
)

// ErrNotConnected: these two people exist but may not chat right now.
var ErrNotConnected = errors.New("you can only message your connections")

// CanMessage decides whether sender may send a message in this state.
func CanMessage(s State, sender uuid.UUID) error {
	switch {
	case s.Status == StatusAccepted:
		return nil
	case s.Status == StatusBlocked && s.ActorID != sender:
		return ErrHidden // same answer as a user who doesn't exist
	default:
		return ErrNotConnected
	}
}

// CanReadHistory decides whether viewer may open this chat's history. It
// stays readable after a removal; only a block hides it.
func CanReadHistory(s State, viewer uuid.UUID) error {
	if s.Status == StatusBlocked && s.ActorID != viewer {
		return ErrHidden
	}
	return nil
}
