package chat

import (
	"sync"

	"github.com/google/uuid"
)

// sendBuffer is how many undelivered events one device may fall behind by.
const sendBuffer = 64

// Client is one open socket. A user with a phone and a laptop has two.
type Client struct {
	UserID uuid.UUID
	Send   chan []byte // events waiting to be written to this socket

	slowOnce sync.Once
	slow     chan struct{} // closed when the device can't keep up
}

func NewClient(userID uuid.UUID) *Client {
	return &Client{
		UserID: userID,
		Send:   make(chan []byte, sendBuffer),
		slow:   make(chan struct{}),
	}
}

// Slow is closed once this client has fallen too far behind.
func (c *Client) Slow() <-chan struct{} { return c.slow }

// Queue hands an event to this client without ever waiting. If its buffer
// is full, the client is marked slow so its handler can disconnect it.
func (c *Client) Queue(event []byte) {
	select {
	case c.Send <- event:
	default:
		c.slowOnce.Do(func() { close(c.slow) })
	}
}

// Hub knows which sockets each user has open on this server.
type Hub struct {
	mu      sync.RWMutex
	clients map[uuid.UUID]map[*Client]struct{}
}

func NewHub() *Hub {
	return &Hub{clients: make(map[uuid.UUID]map[*Client]struct{})}
}

func (h *Hub) Add(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[c.UserID] == nil {
		h.clients[c.UserID] = make(map[*Client]struct{})
	}
	h.clients[c.UserID][c] = struct{}{}
}

func (h *Hub) Remove(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients[c.UserID], c)
	if len(h.clients[c.UserID]) == 0 {
		delete(h.clients, c.UserID) // or the map would grow forever
	}
}

// Deliver queues an event on every socket the user has open, except the
// one passed as `except` (nil means no exception). Holding the lock here is
// safe because Queue never waits.
func (h *Hub) Deliver(userID uuid.UUID, event []byte, except *Client) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients[userID] {
		if c != except {
			c.Queue(event)
		}
	}
}
