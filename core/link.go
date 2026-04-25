package core

import (
	"time"
)

// Link represents a bidirectional connection between two network interfaces.
type Link struct {
	InterfaceA *Interface
	InterfaceB *Interface
	DelayMs    int
}

// NewLink creates a new Link connecting two interfaces with the specified delay.
func NewLink(a, b *Interface, delayMs int) *Link {
	l := &Link{
		InterfaceA: a,
		InterfaceB: b,
		DelayMs:    delayMs,
	}
	a.AttachLink(l)
	b.AttachLink(l)
	return l
}

// Transmit sends data from the sender interface to the other end of the link.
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

	// SPAWN GOROUTINE — non-blocking execution per milestone constraint
	go func() {
		if l.DelayMs > 0 {
			time.Sleep(time.Duration(l.DelayMs) * time.Millisecond)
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
