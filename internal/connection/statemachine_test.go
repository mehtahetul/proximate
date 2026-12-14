package connection

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Table-driven tests: each case is one row of the state machine's rules.
func TestNext(t *testing.T) {
	alice, bob := uuid.New(), uuid.New()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	oneDayAgo := now.Add(-24 * time.Hour)
	fourDaysAgo := now.Add(-4 * 24 * time.Hour)

	tests := []struct {
		name       string
		cur        State
		actor      uuid.UUID
		action     Action
		wantStatus Status
		wantActor  uuid.UUID
		wantErr    error
	}{
		// --- requests ---
		{"first request", State{}, alice, ActionRequest, StatusPending, alice, nil},
		{"repeat own request is a no-op", State{Status: StatusPending, ActorID: alice}, alice, ActionRequest, StatusPending, alice, ErrNoChange},
		{"mutual request auto-accepts", State{Status: StatusPending, ActorID: alice}, bob, ActionRequest, StatusAccepted, bob, nil},
		{"request when connected", State{Status: StatusAccepted, ActorID: bob}, alice, ActionRequest, StatusAccepted, bob, ErrAlreadyConnected},
		{"request after cancel", State{Status: StatusCancelled, ActorID: alice}, alice, ActionRequest, StatusPending, alice, nil},
		{"request after remove", State{Status: StatusRemoved, ActorID: bob}, alice, ActionRequest, StatusPending, alice, nil},

		// --- accept / decline / cancel ---
		{"receiver accepts", State{Status: StatusPending, ActorID: alice}, bob, ActionAccept, StatusAccepted, bob, nil},
		{"sender can't accept own request", State{Status: StatusPending, ActorID: alice}, alice, ActionAccept, StatusPending, alice, ErrInvalidTransition},
		{"receiver declines", State{Status: StatusPending, ActorID: alice}, bob, ActionDecline, StatusDeclined, bob, nil},
		{"sender can't decline own request", State{Status: StatusPending, ActorID: alice}, alice, ActionDecline, StatusPending, alice, ErrInvalidTransition},
		{"sender cancels", State{Status: StatusPending, ActorID: alice}, alice, ActionCancel, StatusCancelled, alice, nil},
		{"receiver can't cancel", State{Status: StatusPending, ActorID: alice}, bob, ActionCancel, StatusPending, alice, ErrInvalidTransition},
		{"accept with no request", State{}, bob, ActionAccept, StatusNone, uuid.Nil, ErrInvalidTransition},

		// --- silent decline + cooldown ---
		{"declined sender re-requests: no-op, still looks pending",
			State{Status: StatusDeclined, ActorID: bob, DeclinedBy: &bob, DeclinedAt: &oneDayAgo},
			alice, ActionRequest, StatusDeclined, bob, ErrNoChange},
		{"declined sender can cancel",
			State{Status: StatusDeclined, ActorID: bob, DeclinedBy: &bob, DeclinedAt: &oneDayAgo},
			alice, ActionCancel, StatusCancelled, alice, nil},
		{"cancel then re-request inside cooldown is silently declined",
			State{Status: StatusCancelled, ActorID: alice, DeclinedBy: &bob, DeclinedAt: &oneDayAgo},
			alice, ActionRequest, StatusDeclined, bob, nil},
		{"re-request after cooldown reaches the receiver",
			State{Status: StatusCancelled, ActorID: alice, DeclinedBy: &bob, DeclinedAt: &fourDaysAgo},
			alice, ActionRequest, StatusPending, alice, nil},
		{"decliner can request right away",
			State{Status: StatusDeclined, ActorID: bob, DeclinedBy: &bob, DeclinedAt: &oneDayAgo},
			bob, ActionRequest, StatusPending, bob, nil},

		// --- remove ---
		{"either side removes a connection", State{Status: StatusAccepted, ActorID: bob}, alice, ActionRemove, StatusRemoved, alice, nil},
		{"can't remove a pending request", State{Status: StatusPending, ActorID: alice}, alice, ActionRemove, StatusPending, alice, ErrInvalidTransition},

		// --- block ---
		{"block a stranger", State{}, alice, ActionBlock, StatusBlocked, alice, nil},
		{"block a connection", State{Status: StatusAccepted, ActorID: bob}, alice, ActionBlock, StatusBlocked, alice, nil},
		{"blocked user can't request", State{Status: StatusBlocked, ActorID: alice}, bob, ActionRequest, StatusBlocked, alice, ErrHidden},
		{"blocked user can't block back", State{Status: StatusBlocked, ActorID: alice}, bob, ActionBlock, StatusBlocked, alice, ErrHidden},
		{"blocker must unblock before requesting", State{Status: StatusBlocked, ActorID: alice}, alice, ActionRequest, StatusBlocked, alice, ErrInvalidTransition},
		{"blocker unblocks", State{Status: StatusBlocked, ActorID: alice}, alice, ActionUnblock, StatusRemoved, alice, nil},
		{"unblock when not blocked", State{Status: StatusAccepted, ActorID: bob}, alice, ActionUnblock, StatusAccepted, bob, ErrInvalidTransition},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Next(tc.cur, tc.actor, tc.action, now)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if got.Status != tc.wantStatus || got.ActorID != tc.wantActor {
				t.Fatalf("got (%s, actor %v), want (%s, actor %v)", got.Status, got.ActorID, tc.wantStatus, tc.wantActor)
			}
		})
	}
}

func TestAcceptClearsDeclineHistory(t *testing.T) {
	alice, bob := uuid.New(), uuid.New()
	now := time.Now()
	past := now.Add(-time.Hour)
	// Bob declined Alice, then Bob asked Alice himself; Alice accepts.
	cur := State{Status: StatusPending, ActorID: bob}
	got, _ := Next(cur, alice, ActionAccept, now)
	if got.DeclinedBy != nil {
		t.Fatal("accept should clear decline history")
	}
	// And a decliner's own fresh request drops the old history too.
	cur = State{Status: StatusDeclined, ActorID: bob, DeclinedBy: &bob, DeclinedAt: &past}
	got, _ = Next(cur, bob, ActionRequest, now)
	if got.DeclinedBy != nil {
		t.Fatal("decliner's own request should clear decline history")
	}
}

func TestViewFor(t *testing.T) {
	alice, bob := uuid.New(), uuid.New()
	cases := []struct {
		s      State
		viewer uuid.UUID
		want   View
	}{
		{State{}, alice, ViewNone},
		{State{Status: StatusPending, ActorID: alice}, alice, ViewPendingOutgoing},
		{State{Status: StatusPending, ActorID: alice}, bob, ViewPendingIncoming},
		{State{Status: StatusDeclined, ActorID: bob}, alice, ViewPendingOutgoing}, // silent decline
		{State{Status: StatusDeclined, ActorID: bob}, bob, ViewNone},
		{State{Status: StatusAccepted, ActorID: bob}, alice, ViewConnected},
		{State{Status: StatusBlocked, ActorID: alice}, alice, ViewBlocked},
		{State{Status: StatusBlocked, ActorID: alice}, bob, ViewNone},
	}
	for _, tc := range cases {
		if got := ViewFor(tc.s, tc.viewer); got != tc.want {
			t.Errorf("ViewFor(%s by actor, viewer) = %s, want %s", tc.s.Status, got, tc.want)
		}
	}
}
