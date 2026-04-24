package web

import (
	"fmt"
	"magi/core"
	"magi/event"
)

// Start launches the WebSocket HTTP server on the given address (e.g., ":8080").
// It serves the static frontend from web/static/ and upgrades /ws connections
// to WebSocket to stream SimEvents from the bus to connected browsers.
func Start(sim *core.Simulator, bus *event.Bus, addr string) {
	// TODO: Mikhael - replace this entire body with the real gorilla/websocket server.
	// NOTE: Do not change the function signature mikha!
	fmt.Printf("[Web] Dashboard server stub listening on http://localhost%s (not yet implemented)\n", addr)

	// Drain the event bus so Publish() never blocks even before the real
	// server is wired up. This goroutine blocks forever.
	sub := bus.Subscribe()
	for range sub {
		// events discarded in stub
	}
}
