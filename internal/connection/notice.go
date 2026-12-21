package connection

import "github.com/google/uuid"

// Notice decides what one person's open devices should be told after the
// pair's state changes from cur to next. ok is false when they must hear
// nothing: either their view didn't change, or telling them would give
// something away.
//
// Comparing views, not raw statuses, is what keeps the privacy rules:
//   - A silent decline leaves the sender's view at "pending_outgoing", so
//     the sender gets no event.
//   - A request inside the cooldown leaves the other person's view at
//     "none", so it never reaches them, live or otherwise.
func Notice(cur, next State, viewer uuid.UUID) (view View, ok bool) {
	// The blocked person never hears about a block or an unblock.
	if hiddenFrom(cur, viewer) || hiddenFrom(next, viewer) {
		return ViewNone, false
	}
	before, after := ViewFor(cur, viewer), ViewFor(next, viewer)
	return after, before != after
}

// hiddenFrom reports whether the other person has blocked viewer.
func hiddenFrom(s State, viewer uuid.UUID) bool {
	return s.Status == StatusBlocked && s.ActorID != viewer
}
