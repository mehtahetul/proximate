package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/mehtahetul/proximate/internal/auth"
	"github.com/mehtahetul/proximate/internal/chat"
	"github.com/mehtahetul/proximate/internal/connection"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/models"
	"github.com/mehtahetul/proximate/internal/ratelimit"
	"github.com/mehtahetul/proximate/internal/repository"
)

const (
	authTimeout  = 10 * time.Second // to send the token after connecting
	writeTimeout = 10 * time.Second // for one event to reach the device
	pingInterval = 30 * time.Second // how often we check a device is alive
	saveTimeout  = 5 * time.Second  // for the database to store a message
	// Per user, across all their devices.
	sendsPerMinute = 60
	readsPerMinute = 120

	// 2000 emoji, each JSON-escaped as 12 bytes, is about 24 KB.
	maxFrameBytes = 32 * 1024

	// 4000-4999 is the range reserved for an application's own close codes.
	closeUnauthorized websocket.StatusCode = 4001 // bad token, or none sent in time
	closeTokenExpired websocket.StatusCode = 4002 // refresh the token and reconnect
	closeTooSlow      websocket.StatusCode = 4003 // reconnect and reload history
)

// One hub for the whole server, like db.DB.
var hub = chat.NewHub()

var (
	openSockets  sync.WaitGroup
	shuttingDown = make(chan struct{}) // closed once, when the server stops
)

// CloseChats tells every open socket that the server is going away and
// waits for them to finish. Call it once, after http.Server.Shutdown, when
// no new socket can arrive.
func CloseChats(ctx context.Context) error {
	close(shuttingDown)
	done := make(chan struct{})
	go func() {
		openSockets.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("chat sockets did not close in time: %w", ctx.Err())
	}
}

// incoming is every frame a client may send.
type incoming struct {
	Type     string `json:"type"`      // "auth", "send" or "read"
	Token    string `json:"token"`     // auth
	To       string `json:"to"`        // send: recipient's user ID
	ClientID string `json:"client_id"` // send: a new UUID per message
	Body     string `json:"body"`      // send
	With     string `json:"with"`      // read: the other person in the chat
	UpTo     int64  `json:"up_to"`     // read: ID of the last message seen
}

// outgoing is every frame the server may send.
type outgoing struct {
	Type      string          `json:"type"`                 // "ready", "sent", "message", "read" or "error"
	UserID    *uuid.UUID      `json:"user_id,omitempty"`    // ready: who you are; read: who did the reading
	ExpiresAt *time.Time      `json:"expires_at,omitempty"` // ready: when this socket will close
	With      *uuid.UUID      `json:"with,omitempty"`       // sent/message/read: the other person in the chat
	Message   *models.Message `json:"message,omitempty"`    // sent/message
	UpTo      int64           `json:"up_to,omitempty"`      // read: they have seen everything up to this ID
	Status    string          `json:"status,omitempty"`     // connection: your new status with them
	ClientID  string          `json:"client_id,omitempty"`  // error: which send failed
	Error     string          `json:"error,omitempty"`
}

func encode(o outgoing) []byte {
	b, _ := json.Marshal(o) // can't fail: only plain strings, IDs and times
	return b
}

// Chat — GET /ws
func Chat(c *gin.Context) {
	openSockets.Add(1)
	defer openSockets.Done()
	// Accept also rejects browser pages served from another origin.
	conn, err := websocket.Accept(c.Writer, c.Request, nil)
	if err != nil {
		return // Accept has already written the error response
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxFrameBytes)

	userID, expiresAt, ok := authenticate(c.Request.Context(), conn)
	if !ok {
		conn.Close(closeUnauthorized, "send a valid access token first")
		return
	}
	c.Set("user_id", userID.String()) // for the request log
	// Cancelling ctx stops all the goroutines belonging to this socket.
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	client := chat.NewClient(userID)
	client.Queue(encode(outgoing{Type: "ready", UserID: &userID, ExpiresAt: &expiresAt}))
	hub.Add(client)
	defer hub.Remove(client)

	go writeEvents(ctx, cancel, conn, client)
	go keepAlive(ctx, cancel, conn)
	go closeWhenNeeded(ctx, conn, client, expiresAt)

	readMessages(ctx, conn, client) // returns when the socket closes
}

// authenticate reads the first frame, which must be a valid token.
func authenticate(parent context.Context, conn *websocket.Conn) (uuid.UUID, time.Time, bool) {
	// On timeout we close with our own code. Cancelling the read's context
	// instead would drop the connection without saying why.
	timer := time.AfterFunc(authTimeout, func() {
		conn.Close(closeUnauthorized, "no access token received in time")
	})
	defer timer.Stop()

	_, data, err := conn.Read(parent)
	if err != nil {
		return uuid.Nil, time.Time{}, false
	}
	var in incoming
	if json.Unmarshal(data, &in) != nil || in.Type != "auth" {
		return uuid.Nil, time.Time{}, false
	}
	userID, expiresAt, err := auth.ParseAccessToken(in.Token)
	return userID, expiresAt, err == nil
}

// readMessages handles one frame at a time, so one device's messages are
// saved in the order it sent them.
func readMessages(ctx context.Context, conn *websocket.Conn, client *chat.Client) {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var in incoming
		if err := json.Unmarshal(data, &in); err != nil {
			client.Queue(encode(outgoing{Type: "error", Error: "invalid JSON"}))
			continue
		}
		switch in.Type {
		case "send":
			handleSend(ctx, client, in)
		case "read":
			handleRead(ctx, client, in)
		default:
			client.Queue(encode(outgoing{Type: "error", Error: "unknown message type"}))
		}
	}
}

func handleSend(ctx context.Context, client *chat.Client, in incoming) {

	fail := func(reason string) {
		client.Queue(encode(outgoing{Type: "error", ClientID: in.ClientID, Error: reason}))
	}

	// Nothing was stored, so the client can retry later with the same client_id.
	if !ratelimit.Allow(ctx, "chat_send", client.UserID.String(), sendsPerMinute, time.Minute) {
		fail("too many messages, slow down")
		return
	}

	clientID, err := uuid.Parse(in.ClientID)
	if err != nil {
		fail("client_id must be a UUID")
		return
	}
	to, err := uuid.Parse(in.To)
	if err != nil {
		fail("invalid user id")
		return
	}
	if to == client.UserID {
		fail("you can't message yourself")
		return
	}
	body, err := chat.CleanBody(in.Body)
	if err != nil {
		fail(err.Error())
		return
	}

	// WithoutCancel: if the sender disconnects now, still finish saving.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	msg, created, err := repository.SaveMessage(db.DB.WithContext(saveCtx), client.UserID, to, clientID, body)
	switch {
	case errors.Is(err, connection.ErrHidden),
		errors.Is(err, connection.ErrNotConnected),
		errors.Is(err, repository.ErrClientIDReused):
		fail(err.Error())
		return
	case err != nil:
		slog.Error("could not save message", "user_id", client.UserID, "error", err)
		fail("could not send message, please retry")
		return
	}

	// The message is stored, so it is now true to say "sent".
	client.Queue(encode(outgoing{Type: "sent", With: &to, Message: &msg}))
	if !created {
		return // a retry: everyone else was told the first time
	}
	// The recipient's devices, then the sender's other devices. "with" is
	// always the other person from the receiving device's point of view.
	hub.Deliver(to, encode(outgoing{Type: "message", With: &client.UserID, Message: &msg}), nil)
	hub.Deliver(client.UserID, encode(outgoing{Type: "message", With: &to, Message: &msg}), client)
}

// handleRead records how far this user has read and tells everyone's devices.
func handleRead(ctx context.Context, client *chat.Client, in incoming) {
	fail := func(reason string) {
		client.Queue(encode(outgoing{Type: "error", Error: reason}))
	}

	if !ratelimit.Allow(ctx, "chat_read", client.UserID.String(), readsPerMinute, time.Minute) {
		fail("too many read updates, slow down")
		return
	}
	with, err := uuid.Parse(in.With)
	if err != nil || with == client.UserID {
		fail("invalid user id")
		return
	}
	if in.UpTo <= 0 {
		fail("up_to must be a message id")
		return
	}

	saveCtx, cancel := context.WithTimeout(ctx, saveTimeout)
	defer cancel()
	marker, moved, err := repository.MarkRead(db.DB.WithContext(saveCtx), client.UserID, with, in.UpTo)
	if err != nil {
		slog.Error("could not save read marker", "user_id", client.UserID, "error", err)
		fail("could not update read marker")
		return
	}
	if !moved {
		return // stay silent, so this can't reveal a block or a removal
	}
	// The other person sees "read"; my other devices clear their unread count.
	hub.Deliver(with, encode(outgoing{Type: "read", With: &client.UserID, UserID: &client.UserID, UpTo: marker}), nil)
	hub.Deliver(client.UserID, encode(outgoing{Type: "read", With: &with, UserID: &client.UserID, UpTo: marker}), client)
}

// writeEvents sends queued events to the device, one at a time.
func writeEvents(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, client *chat.Client) {
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-client.Send:
			wctx, done := context.WithTimeout(ctx, writeTimeout)
			err := conn.Write(wctx, websocket.MessageText, event)
			done()
			if err != nil {
				return
			}
		}
	}
}

// keepAlive notices devices that vanished without closing (lost signal).
func keepAlive(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn) {
	defer cancel()
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pctx, done := context.WithTimeout(ctx, writeTimeout)
			err := conn.Ping(pctx)
			done()
			if err != nil {
				return
			}
		}
	}
}

// closeWhenNeeded ends the socket when the token expires or the device
// falls too far behind.
func closeWhenNeeded(ctx context.Context, conn *websocket.Conn, client *chat.Client, expiresAt time.Time) {
	timer := time.NewTimer(time.Until(expiresAt))
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
		conn.Close(closeTokenExpired, "access token expired")
	case <-client.Slow():
		conn.Close(closeTooSlow, "too slow, please reconnect")
	case <-shuttingDown:
		conn.Close(websocket.StatusGoingAway, "server restarting, please reconnect")
	}
}
