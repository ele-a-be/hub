package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type WSEvent struct {
	Type    string `json:"type"`
	TaskID  string `json:"task_id,omitempty"`
	Payload any    `json:"payload,omitempty"`
	Time    string `json:"time"`
}

type wsClient struct {
	conn *websocket.Conn
	send chan []byte
}

type WSHub struct {
	mu      sync.Mutex
	clients map[*wsClient]struct{}
}

func newWSHub() *WSHub {
	return &WSHub{clients: map[*wsClient]struct{}{}}
}

func (h *WSHub) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/ws", auth.RequireAuth(h.handleWS))
}

func (h *WSHub) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		log.Printf("ws: accept: %v", err)
		return
	}
	conn.SetReadLimit(1 << 20)
	client := &wsClient{conn: conn, send: make(chan []byte, 64)}
	h.mu.Lock()
	h.clients[client] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, client)
		h.mu.Unlock()
		_ = conn.Close(websocket.StatusNormalClosure, "bye")
	}()
	go h.writeLoop(client)
	h.send(client, WSEvent{Type: "hello", Time: time.Now().UTC().Format(time.RFC3339)})
	ctx := context.Background()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
	}
}

func (h *WSHub) writeLoop(client *wsClient) {
	ctx := context.Background()
	for payload := range client.send {
		writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := client.conn.Write(writeCtx, websocket.MessageText, payload)
		cancel()
		if err != nil {
			return
		}
	}
}

func (h *WSHub) send(client *wsClient, event WSEvent) {
	payload, err := json.Marshal(event)
	if err != nil {
		return
	}
	select {
	case client.send <- payload:
	default:
	}
}

func (h *WSHub) broadcast(eventType, taskID string, payload any) {
	if h == nil {
		return
	}
	event := WSEvent{Type: eventType, TaskID: taskID, Payload: payload, Time: time.Now().UTC().Format(time.RFC3339)}
	raw, err := json.Marshal(event)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for client := range h.clients {
		select {
		case client.send <- raw:
		default:
		}
	}
}
