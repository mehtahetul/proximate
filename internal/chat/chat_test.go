package chat

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestCleanBody(t *testing.T) {
	tests := []struct {
		name, in, want string
		err            error
	}{
		{"trims", "  hi\n", "hi", nil},
		{"only spaces", " \n\t ", "", ErrEmptyMessage},
		{"exactly 2000 Hindi letters", strings.Repeat("क", 2000), strings.Repeat("क", 2000), nil},
		{"2001 letters", strings.Repeat("a", 2001), "", ErrMessageTooLong},
		{"NUL character", "a\x00b", "", ErrInvalidText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CleanBody(tt.in)
			if got != tt.want || !errors.Is(err, tt.err) {
				t.Errorf("got (%d bytes, %v), want (%d bytes, %v)", len(got), err, len(tt.want), tt.err)
			}
		})
	}
}

func TestHubDeliversToEveryDeviceExceptSender(t *testing.T) {
	h, me := NewHub(), uuid.New()
	phone, laptop, stranger := NewClient(me), NewClient(me), NewClient(uuid.New())
	h.Add(phone)
	h.Add(laptop)
	h.Add(stranger)

	h.Deliver(me, []byte("x"), phone)
	if len(phone.Send) != 0 || len(laptop.Send) != 1 || len(stranger.Send) != 0 {
		t.Fatalf("phone=%d laptop=%d stranger=%d", len(phone.Send), len(laptop.Send), len(stranger.Send))
	}

	h.Remove(phone)
	h.Remove(laptop)
	if _, ok := h.clients[me]; ok {
		t.Error("user with no sockets should be gone from the hub")
	}
}

func TestSlowClientDoesNotBlockOthers(t *testing.T) {
	h, me := NewHub(), uuid.New()
	slow, healthy := NewClient(me), NewClient(me)
	h.Add(slow)
	h.Add(healthy)

	for i := 0; i < sendBuffer+5; i++ { // nobody reads slow.Send
		h.Deliver(me, []byte("x"), nil)
		<-healthy.Send
	}
	select {
	case <-slow.Slow():
	default:
		t.Error("slow client was not marked slow")
	}
	select {
	case <-healthy.Slow():
		t.Error("healthy client was marked slow")
	default:
	}
}

// Run with -race: proves the hub is safe under concurrent use.
func TestHubConcurrentUse(t *testing.T) {
	h, me := NewHub(), uuid.New()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := NewClient(me)
			h.Add(c)
			h.Deliver(me, []byte("x"), nil)
			h.Remove(c)
		}()
	}
	wg.Wait()
	if len(h.clients) != 0 {
		t.Errorf("%d users left in hub", len(h.clients))
	}
}
