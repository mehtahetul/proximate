// A terminal chat client for local testing with the seeded users.
//
//	go run ./scripts/chat hetul123 bob123     (you are hetul123)
//
// Type a message and press enter, or one of:
// /connect  /remove  /block  /unblock  /retry (re-send the last message)
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

const server = "localhost:8080"

func login(name string) (token, id string) {
	body, _ := json.Marshal(map[string]string{"email": name + "@test.com", "password": "password123"})
	resp, err := http.Post("http://"+server+"/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
		User        struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil {
		log.Fatalf("could not log in as %s: %s", name, resp.Status)
	}
	return out.AccessToken, out.User.ID
}

func call(token, method, path string) {
	req, _ := http.NewRequest(method, "http://"+server+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Println("!", err)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	fmt.Println("!", resp.StatusCode, string(body))
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: go run ./scripts/chat <me> <other>")
	}
	ctx := context.Background()
	token, _ := login(os.Args[1])
	_, other := login(os.Args[2]) // only to look up their user ID

	conn, _, err := websocket.Dial(ctx, "ws://"+server+"/ws", nil)
	if err != nil {
		log.Fatal(err)
	}
	send := func(frame map[string]string) {
		b, _ := json.Marshal(frame)
		if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
			log.Fatal(err)
		}
	}
	send(map[string]string{"type": "auth", "token": token})

	go func() { // print everything the server sends
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				log.Fatal("closed: ", err)
			}
			fmt.Println("<", string(data))
		}
	}()

	var last map[string]string
	path := "/connections/" + other
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		switch text := lines.Text(); text {
		case "/connect":
			call(token, "POST", path) // run in both terminals: mutual requests auto-accept
		case "/remove":
			call(token, "DELETE", path)
		case "/block":
			call(token, "POST", path+"/block")
		case "/unblock":
			call(token, "DELETE", path+"/block")
		case "/retry":
			if last != nil {
				send(last)
			}
		default:
			last = map[string]string{"type": "send", "to": other, "client_id": uuid.NewString(), "body": text}
			send(last)
		}
	}
	conn.Close(websocket.StatusNormalClosure, "bye")
}
