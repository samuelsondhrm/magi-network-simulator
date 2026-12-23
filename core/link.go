package core

import (
	"sync"
	"time"
)

// Link represents a bidirectional connection between two network interfaces.
type Link struct {
	InterfaceA *Interface
	InterfaceB *Interface
	DelayMs    int

	mu   sync.Mutex
	last map[*Interface]chan struct{} // per receiver: closed once the newest frame is delivered
}

// NewLink creates a new Link connecting two interfaces with the specified delay.
func NewLink(a, b *Interface, delayMs int) *Link {
	l := &Link{
		InterfaceA: a,
		InterfaceB: b,
		DelayMs:    delayMs,
		last:       make(map[*Interface]chan struct{}),
	}
	a.AttachLink(l)
	b.AttachLink(l)
	return l
}

// Transmit sends data from the sender interface to the other end of the link.
// Frames in one direction arrive in the order they were sent, like on a real cable.
// This function must be non-blocking.
func (l *Link) Transmit(sender *Interface, data []byte) {
	var receiver *Interface
	if sender == l.InterfaceA {
		receiver = l.InterfaceB
	} else if sender == l.InterfaceB {
		receiver = l.InterfaceA
	}

	if receiver == nil {
		return
	}

	l.mu.Lock()
	previous := l.last[receiver]
	delivered := make(chan struct{})
	l.last[receiver] = delivered
	l.mu.Unlock()

	// SPAWN GOROUTINE — non-blocking execution per milestone constraint
	go func() {
		defer close(delivered)
		if l.DelayMs > 0 {
			time.Sleep(time.Duration(l.DelayMs) * time.Millisecond)
		}
		
		if previous != nil {
			<-previous
		}
		if receiver.InputChan != nil {
			receiver.InputChan <- IncomingFrame{
				Interface: receiver,
				Data:      data,
			}
		}
	}()
}

// Disconnect severs the connection between the two interfaces.
func (l *Link) Disconnect() {
	if l.InterfaceA != nil {
		l.InterfaceA.link = nil
	}
	if l.InterfaceB != nil {
		l.InterfaceB.link = nil
	}
}
