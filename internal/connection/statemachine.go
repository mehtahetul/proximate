// Package connection holds the rules of the connection state machine.
// It is deliberately pure: no database, no HTTP, no clock of its own.
// Everything it needs comes in as arguments, which is what makes every
// rule unit-testable without a running server.
package connection

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusNone      Status = "" // no row exists for this pair yet
	StatusPending   Status = "PENDING"
	StatusAccepted  Status = "ACCEPTED"
	StatusDeclined  Status = "DECLINED"
	StatusCancelled Status = "CANCELLED"
	StatusRemoved   Status = "REMOVED"
	StatusBlocked   Status = "BLOCKED"
)

type Action string

const (
	ActionRequest Action = "request"
	ActionAccept  Action = "accept"
	ActionDecline Action = "decline"
	ActionCancel  Action = "cancel"
	ActionRemove  Action = "remove"
	ActionBlock   Action = "block"
	ActionUnblock Action = "unblock"
)

// DeclineCooldown is how long a declined sender must wait before a new
// request actually reaches the other person again.
const DeclineCooldown = 3 * 24 * time.Hour

var (
	// ErrInvalidTransition: the action isn't allowed from the current state
	// (accepting your own request, removing someone you aren't connected to...).
	ErrInvalidTransition = errors.New("action not allowed in the current state")
	// ErrNoChange: the action is valid but the state already reflects it
	// (sending a request that is already pending). Treated as success.
	ErrNoChange = errors.New("already in the requested state")
	// ErrAlreadyConnected: sending a request to an existing connection.
	ErrAlreadyConnected = errors.New("already connected")
	// ErrHidden: the other person blocked the actor. Handlers turn this
	// into a plain 404 so a blocked user can't tell they were blocked.
	ErrHidden = errors.New("user not found")
)

// State is everything the rules need to know about one pair of users.
// The zero value (Status == StatusNone) means "no row yet".
type State struct {
	Status     Status
	ActorID    uuid.UUID  // who made the most recent transition
	DeclinedBy *uuid.UUID // who last declined a request between these two
	DeclinedAt *time.Time // when that happened
}

// Next applies `action`, performed by `actor`, to the current state and
// returns the new state. It never mutates `cur`.
func Next(cur State, actor uuid.UUID, action Action, now time.Time) (State, error) {
	// Blocking overrides every other rule.
	if cur.Status == StatusBlocked {
		if actor != cur.ActorID {
			return cur, ErrHidden // the blocked person can't do anything
		}
		if action == ActionUnblock {
			next := cur
			next.Status, next.ActorID = StatusRemoved, actor
			return next, nil
		}
		return cur, ErrInvalidTransition // blocker must unblock first
	}

	switch action {
	case ActionBlock:
		// Allowed from any non-blocked state, by either person.
		next := cur
		next.Status, next.ActorID = StatusBlocked, actor
		return next, nil

	case ActionRequest:
		return request(cur, actor, now)

	case ActionAccept:
		if cur.Status == StatusPending && cur.ActorID != actor {
			// Accepting wipes the decline history: they're connected now.
			return State{Status: StatusAccepted, ActorID: actor}, nil
		}

	case ActionDecline:
		if cur.Status == StatusPending && cur.ActorID != actor {
			return State{
				Status:     StatusDeclined,
				ActorID:    actor,
				DeclinedBy: &actor,
				DeclinedAt: &now,
			}, nil
		}

	case ActionCancel:
		// The sender withdraws. For a silently declined request the
		// sender is the one who did NOT make the last move (the decliner did).
		isOwnPending := cur.Status == StatusPending && cur.ActorID == actor
		isOwnDeclined := cur.Status == StatusDeclined && cur.ActorID != actor
		if isOwnPending || isOwnDeclined {
			next := cur // keeps DeclinedBy/DeclinedAt so the cooldown survives
			next.Status, next.ActorID = StatusCancelled, actor
			return next, nil
		}

	case ActionRemove:
		if cur.Status == StatusAccepted {
			next := cur
			next.Status, next.ActorID = StatusRemoved, actor
			return next, nil
		}
	}

	return cur, ErrInvalidTransition
}

func request(cur State, actor uuid.UUID, now time.Time) (State, error) {
	switch cur.Status {
	case StatusPending:
		if cur.ActorID == actor {
			return cur, ErrNoChange
		}
		// They already asked you, and now you're asking them:
		// that's mutual interest, so connect immediately.
		return State{Status: StatusAccepted, ActorID: actor}, nil

	case StatusAccepted:
		return cur, ErrAlreadyConnected

	case StatusDeclined:
		if cur.ActorID != actor {
			// The sender of a silently declined request still sees "pending".
			return cur, ErrNoChange
		}
		// Otherwise the decliner changed their mind: fall through to a fresh request.
	}

	// From here: no row, CANCELLED, REMOVED, or a decliner now asking.
	next := State{Status: StatusPending, ActorID: actor}

	if cur.DeclinedBy != nil && *cur.DeclinedBy != actor {
		// The other person declined this actor before.
		if now.Sub(*cur.DeclinedAt) < DeclineCooldown {
			// Still inside the cooldown: the request is recorded as declined
			// straight away. The sender sees "pending"; the other person sees
			// nothing. Decline history is kept for the next attempt.
			next.Status = StatusDeclined
			next.ActorID = *cur.DeclinedBy
		}
		next.DeclinedBy, next.DeclinedAt = cur.DeclinedBy, cur.DeclinedAt
	}
	// If the decliner is the one asking now, their old decline no longer
	// matters, so next leaves the history empty.
	return next, nil
}

// View is how the relationship looks from one person's side.
// Clients only ever see these values, never raw statuses.
type View string

const (
	ViewNone            View = "none"
	ViewPendingOutgoing View = "pending_outgoing"
	ViewPendingIncoming View = "pending_incoming"
	ViewConnected       View = "connected"
	ViewBlocked         View = "blocked" // only the blocker ever sees this
)

func ViewFor(s State, viewer uuid.UUID) View {
	switch s.Status {
	case StatusPending:
		if s.ActorID == viewer {
			return ViewPendingOutgoing
		}
		return ViewPendingIncoming
	case StatusDeclined:
		if s.ActorID == viewer {
			return ViewNone // the decliner just sees nothing
		}
		return ViewPendingOutgoing // a silent decline looks pending to the sender
	case StatusAccepted:
		return ViewConnected
	case StatusBlocked:
		if s.ActorID == viewer {
			return ViewBlocked
		}
	}
	return ViewNone
}
