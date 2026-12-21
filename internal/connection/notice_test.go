package connection

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// Each case is one move, run through Next, and what each person's devices
// are told about it. "" means they are told nothing.
func TestNotice(t *testing.T) {
	alice, bob := uuid.New(), uuid.New()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	oneDayAgo := now.Add(-24 * time.Hour)

	pending := State{Status: StatusPending, ActorID: alice}
	declinedByBob := State{Status: StatusDeclined, ActorID: bob, DeclinedBy: &bob, DeclinedAt: &oneDayAgo}
	cancelledInCooldown := State{Status: StatusCancelled, ActorID: alice, DeclinedBy: &bob, DeclinedAt: &oneDayAgo}
	connected := State{Status: StatusAccepted, ActorID: bob}
	blockedByAlice := State{Status: StatusBlocked, ActorID: alice}

	tests := []struct {
		name      string
		cur       State
		actor     uuid.UUID
		action    Action
		wantAlice View
		wantBob   View
	}{
		{"request reaches both", State{}, alice, ActionRequest, ViewPendingOutgoing, ViewPendingIncoming},
		{"accept reaches both", pending, bob, ActionAccept, ViewConnected, ViewConnected},
		{"mutual request reaches both", pending, bob, ActionRequest, ViewConnected, ViewConnected},
		{"decline is silent to the sender", pending, bob, ActionDecline, "", ViewNone},
		{"cancel reaches both", pending, alice, ActionCancel, ViewNone, ViewNone},
		{"cancelling a silently declined request stays silent", declinedByBob, alice, ActionCancel, ViewNone, ""},
		{"request inside cooldown never reaches the decliner", cancelledInCooldown, alice, ActionRequest, ViewPendingOutgoing, ""},
		{"remove reaches both", connected, alice, ActionRemove, ViewNone, ViewNone},
		{"block is told to the blocker only", connected, alice, ActionBlock, ViewBlocked, ""},
		{"block of a stranger is told to the blocker only", State{}, alice, ActionBlock, ViewBlocked, ""},
		{"block during their request is told to the blocker only", State{Status: StatusPending, ActorID: bob}, alice, ActionBlock, ViewBlocked, ""},
		{"unblock is told to the blocker only", blockedByAlice, alice, ActionUnblock, ViewNone, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			next, err := Next(tc.cur, tc.actor, tc.action, now)
			if err != nil {
				t.Fatalf("Next returned %v", err)
			}
			for _, side := range []struct {
				who  string
				id   uuid.UUID
				want View
			}{{"alice", alice, tc.wantAlice}, {"bob", bob, tc.wantBob}} {
				view, ok := Notice(tc.cur, next, side.id)
				got := View("")
				if ok {
					got = view
				}
				if got != side.want {
					t.Errorf("%s is told %q, want %q", side.who, got, side.want)
				}
			}
		})
	}
}
