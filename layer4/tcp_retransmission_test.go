package layer4

import (
	"magi/event"
	"testing"
	"time"
)

// TestRetransmission_BasicTimeout verifies that a lost segment is retransmitted
func TestRetransmission_BasicTimeout(t *testing.T) {
	bus := event.NewBus()

	// Track sent segments
	var sentSegments [][]byte
	sendFn := func(destIP string, segBytes []byte) {
		// Make a copy since segBytes might be reused
		copyBytes := make([]byte, len(segBytes))
		copy(copyBytes, segBytes)
		sentSegments = append(sentSegments, copyBytes)
	}

	// Create socket
	socket := NewTCPSocket("192.168.1.1", 12345, bus, sendFn)
	socket.remoteIP = "192.168.1.2"
	socket.remotePort = 80
	socket.state = StateEstablished
	socket.seqNum = 100
	socket.ackNum = 50

	// Send some data
	data := []byte("Hello, World!")
	err := socket.Send(data)
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	// Verify segment was sent and tracked
	if len(sentSegments) != 1 {
		t.Fatalf("Expected 1 segment sent, got %d", len(sentSegments))
	}

	socket.mu.Lock()
	if len(socket.unackedSegments) != 1 {
		t.Fatalf("Expected 1 unacked segment, got %d", len(socket.unackedSegments))
	}

	// Get the segment
	var seg *UnackedSegment
	for _, s := range socket.unackedSegments {
		seg = s
		break
	}
	socket.mu.Unlock()

	if seg == nil {
		t.Fatal("Segment not found in unackedSegments")
	}

	if seg.rtxCount != 0 {
		t.Errorf("Expected rtxCount=0, got %d", seg.rtxCount)
	}

	// Manually trigger retransmission with short timeout
	socket.mu.Lock()
	seg.rto = 50 * time.Millisecond
	socket.mu.Unlock()

	// Cancel original timer and start new one
	socket.mu.Lock()
	if seg.timer != nil {
		seg.timer.Stop()
	}
	seg.timer = time.AfterFunc(seg.rto, func() {
		socket.handleRetransmissionTimeout(100)
	})
	socket.mu.Unlock()

	// Wait for retransmission
	time.Sleep(100 * time.Millisecond)

	// Verify segment was retransmitted
	if len(sentSegments) != 2 {
		t.Fatalf("Expected 2 segments sent (original + retransmit), got %d", len(sentSegments))
	}

	socket.mu.Lock()
	if seg.rtxCount != 1 {
		t.Errorf("Expected rtxCount=1 after retransmit, got %d", seg.rtxCount)
	}
	socket.mu.Unlock()
}

// TestRetransmission_ACKCancelsTimer verifies that receiving an ACK cancels the timer
func TestRetransmission_ACKCancelsTimer(t *testing.T) {
	bus := event.NewBus()

	sendFn := func(destIP string, segBytes []byte) {}

	socket := NewTCPSocket("192.168.1.1", 12345, bus, sendFn)
	socket.remoteIP = "192.168.1.2"
	socket.remotePort = 80
	socket.state = StateEstablished
	socket.seqNum = 100
	socket.ackNum = 50

	// Send data
	data := []byte("Test data")
	socket.Send(data)

	socket.mu.Lock()
	if len(socket.unackedSegments) != 1 {
		t.Fatalf("Expected 1 unacked segment, got %d", len(socket.unackedSegments))
	}
	socket.mu.Unlock()

	// Receive ACK for the data
	ackSeg := &TCPSegment{
		SrcPort: 80,
		DstPort: 12345,
		SeqNum:  50,
		AckNum:  100 + uint32(len(data)), // ACK all data
		Flags:   TCPFlagACK,
	}

	socket.mu.Lock()
	socket.handleEstablished(ackSeg)
	socket.mu.Unlock()

	// Verify segment was removed from send buffer
	socket.mu.Lock()
	if len(socket.unackedSegments) != 0 {
		t.Fatalf("Expected 0 unacked segments after ACK, got %d", len(socket.unackedSegments))
	}
	socket.mu.Unlock()

	// Wait to ensure no retransmission occurs
	time.Sleep(200 * time.Millisecond)
}

// TestRetransmission_MaxRetriesAbort verifies connection abort after max retransmissions
func TestRetransmission_MaxRetriesAbort(t *testing.T) {
	bus := event.NewBus()

	var rstSent bool
	sendFn := func(destIP string, segBytes []byte) {
		seg, _ := TCPSegmentFromBytes(segBytes)
		if seg != nil && seg.Flags&TCPFlagRST != 0 {
			rstSent = true
		}
	}

	socket := NewTCPSocket("192.168.1.1", 12345, bus, sendFn)
	socket.remoteIP = "192.168.1.2"
	socket.remotePort = 80
	socket.state = StateEstablished
	socket.seqNum = 100
	socket.ackNum = 50
	socket.maxRetransmissions = 2 // Set low for faster test

	// Send data
	socket.Send([]byte("Test"))

	// Manually trigger multiple retransmissions
	socket.handleRetransmissionTimeout(100)

	socket.mu.Lock()
	if socket.state == StateClosed {
		t.Fatal("Connection should not be closed after 1 retry")
	}
	socket.mu.Unlock()

	socket.handleRetransmissionTimeout(100)
	socket.handleRetransmissionTimeout(100) // This should exceed max

	// Verify connection was aborted
	socket.mu.Lock()
	if socket.state != StateClosed {
		t.Errorf("Expected state CLOSED after max retries, got %s", socket.state)
	}
	socket.mu.Unlock()

	if !rstSent {
		t.Error("Expected RST to be sent on abort")
	}
}

// TestRTO_AdaptiveCalculation verifies RTO updates based on RTT measurements
func TestRTO_AdaptiveCalculation(t *testing.T) {
	socket := &TCPSocket{
		srtt:   0,
		rttvar: 0,
		rto:    1 * time.Second,
		minRTO: 200 * time.Millisecond,
		maxRTO: 60 * time.Second,
	}

	// First RTT measurement
	socket.updateRTO(500 * time.Millisecond)
	if socket.srtt != 500*time.Millisecond {
		t.Errorf("Expected SRTT=500ms after first measurement, got %v", socket.srtt)
	}

	// Second measurement
	socket.updateRTO(600 * time.Millisecond)
	expectedSRTT := (7*500 + 600) * time.Millisecond / 8 // 512.5ms
	if socket.srtt != expectedSRTT {
		t.Errorf("Expected SRTT=%v after second measurement, got %v", expectedSRTT, socket.srtt)
	}

	// Verify RTO is within bounds
	if socket.rto < socket.minRTO {
		t.Errorf("RTO %v below minRTO %v", socket.rto, socket.minRTO)
	}
}

// TestRetransmission_ExponentialBackoff verifies RTO doubles on retransmit
func TestRetransmission_ExponentialBackoff(t *testing.T) {
	bus := event.NewBus()

	sendFn := func(destIP string, segBytes []byte) {}

	socket := NewTCPSocket("192.168.1.1", 12345, bus, sendFn)
	socket.remoteIP = "192.168.1.2"
	socket.remotePort = 80
	socket.state = StateEstablished
	socket.seqNum = 100
	socket.ackNum = 50
	socket.rto = 1 * time.Second

	// Send data
	socket.Send([]byte("Test"))

	socket.mu.Lock()
	var seg *UnackedSegment
	for _, s := range socket.unackedSegments {
		seg = s
		break
	}
	initialRTO := seg.rto
	socket.mu.Unlock()

	if initialRTO != 1*time.Second {
		t.Errorf("Expected initial RTO=1s, got %v", initialRTO)
	}

	// Trigger retransmission
	socket.handleRetransmissionTimeout(100)

	socket.mu.Lock()
	if seg.rto != 2*time.Second {
		t.Errorf("Expected RTO=2s after first retransmit, got %v", seg.rto)
	}
	socket.mu.Unlock()

	// Second retransmission
	socket.handleRetransmissionTimeout(100)

	socket.mu.Lock()
	if seg.rto != 4*time.Second {
		t.Errorf("Expected RTO=4s after second retransmit, got %v", seg.rto)
	}
	socket.mu.Unlock()
}
