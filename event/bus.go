// Package event provides a simple publish-subscribe bus for simulation events.
// Miguel owns the implementation; this file is the M0 stub that defines the
// SimEvent format and the Bus interface so other packages can compile.
package event

import "sync"

// SimEvent represents a single observable event in the simulation.
// Every layer publish events so the CLI and WebSocket frontend can display them.
type SimEvent struct {
	Type    string // e.g. "ARP_REQUEST", "PACKET_SENT", "TCP_SYN", "ICMP_ECHO"
	From    string // source node name
	To      string // destination node name
	Layer   int    // OSI layer number: 2, 3, 4, or 7
	Summary string // human-readable log line printed to CLI and sent over WebSocket
}

// Bus is a simple fan-out event bus. Publish sends to all current subscribers.
// Miguel will extend this with proper buffering and backpressure handling.
type Bus struct {
	mu          sync.RWMutex
	subscribers []chan SimEvent
}

// NewBus creates a new event bus ready for use.
func NewBus() *Bus {
	return &Bus{}
}

// Subscribe returns a channel that receives all future events published to this bus.
// The caller is responsible for draining the channel to avoid blocking Publish.
func (b *Bus) Subscribe() <-chan SimEvent {
	ch := make(chan SimEvent, 256) // buffered so fast publishers don't stall
	b.mu.Lock()
	b.subscribers = append(b.subscribers, ch)
	b.mu.Unlock()
	return ch
}

// Publish sends an event to all current subscribers.
// If a subscriber's buffer is full the event is dropped for that subscriber
// (non-blocking send) to avoid stalling the simulation goroutine.
func (b *Bus) Publish(e SimEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subscribers {
		select {
		case ch <- e:
		default:
			// subscriber too slow — drop rather than block simulation
		}
	}
}
