package connection

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestCanMessage(t *testing.T) {
	me, other := uuid.New(), uuid.New()
	tests := []struct {
		name  string
		state State
		want  error
	}{
		{"connected", State{Status: StatusAccepted, ActorID: other}, nil},
		{"no relationship", State{}, ErrNotConnected},
		{"pending", State{Status: StatusPending, ActorID: me}, ErrNotConnected},
		// Must match "pending", or a silent decline would stop being silent.
		{"silently declined", State{Status: StatusDeclined, ActorID: other}, ErrNotConnected},
		{"removed", State{Status: StatusRemoved, ActorID: other}, ErrNotConnected},
		{"I blocked them", State{Status: StatusBlocked, ActorID: me}, ErrNotConnected},
		{"they blocked me", State{Status: StatusBlocked, ActorID: other}, ErrHidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CanMessage(tt.state, me); !errors.Is(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
