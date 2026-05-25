package web

import (
	"encoding/json"
	"fmt"
	"magi/core"
	"magi/event"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"
)

// Upgrader untuk mengubah koneksi HTTP menjadi WebSocket
var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true // Mengizinkan koneksi dari browser (CORS) untuk testing
	},
}

// Client mewakili satu browser yang terhubung ke dashboard
type Client struct {
	conn *websocket.Conn
	send chan []byte
}

// Server mengelola daftar client dan mendengarkan event dari simulator
type Server struct {
	bus     *event.Bus
	clients map[*Client]bool
	mu      sync.Mutex
}

func Start(sim *core.Simulator, bus *event.Bus, addr string) {
	s := &Server{
		bus:     bus,
		clients: make(map[*Client]bool),
	}

	// 1. Endpoint untuk koneksi WebSocket dari dashboard Wise
	http.HandleFunc("/ws", s.handleWS)

	// 2. HTTP REST API untuk manajemen topologi dan perintah CLI
	ts := NewTopologyState("web/static/topology_positions.json")
	api := NewAPIServer(sim, bus, ts)
	api.RegisterRoutes()

	// 3. Melayani file statis (HTML/JS/CSS) dari folder web/static
	http.Handle("/", http.FileServer(http.Dir("web/static")))

	// 4. Jalankan loop pengiriman data (broadcast) di background
	go s.broadcastLoop()

	fmt.Printf("[Web] Dashboard server listening on http://localhost%s\n", addr)
	if err := http.ListenAndServe(addr, nil); err != nil {
		fmt.Printf("[Web] Server error: %v\n", err)
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		fmt.Printf("[Web] Upgrade error: %v\n", err)
		return
	}

	client := &Client{
		conn: conn,
		send: make(chan []byte, 256),
	}

	s.mu.Lock()
	s.clients[client] = true
	s.mu.Unlock()

	// Goroutine untuk menulis pesan ke koneksi ini
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.clients, client)
			s.mu.Unlock()
			conn.Close()
		}()

		for msg := range client.send {
			if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				break
			}
		}
	}()
}

func (s *Server) broadcastLoop() {
	// Berlangganan ke Event Bus di bus.go
	sub := s.bus.Subscribe()

	for e := range sub {
		data, err := json.Marshal(e)
		if err != nil {
			continue
		}

		s.mu.Lock()
		for client := range s.clients {
			select {
			case client.send <- data:
			default:
				// Jika buffer penuh, abaikan agar tidak menghambat simulator
			}
		}
		s.mu.Unlock()
	}
}