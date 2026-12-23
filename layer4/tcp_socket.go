// Package layer4 — tcp_socket.go
package layer4

import (
	"encoding/binary"
	"fmt"
	"magi/event"
	"sync"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────────
// TCP States (RFC 793)
// ──────────────────────────────────────────────────────────────────────────────

// TCPState represents the state of a TCP connection.
type TCPState string

const (
	StateClosed      TCPState = "CLOSED"
	StateListen      TCPState = "LISTEN"
	StateSynSent     TCPState = "SYN_SENT"
	StateSynRcvd     TCPState = "SYN_RCVD"
	StateEstablished TCPState = "ESTABLISHED"
	StateFinWait1    TCPState = "FIN_WAIT_1"
	StateFinWait2    TCPState = "FIN_WAIT_2"
	StateTimeWait    TCPState = "TIME_WAIT"
	StateCloseWait   TCPState = "CLOSE_WAIT"
	StateLastAck     TCPState = "LAST_ACK"
)

// MSL is the Maximum Segment Lifetime for TIME_WAIT (shortened for simulation).
const MSL = 5 * time.Second

// UnackedSegment tracks a sent segment awaiting acknowledgment
type UnackedSegment struct {
	seqNum   uint32        // Starting sequence number
	data     []byte        // Payload data (nil for SYN/FIN-only)
	flags    uint8         // TCP flags
	sendTime time.Time     // When segment was first sent
	rtxCount int           // Number of retransmissions so far
	timer    *time.Timer   // Retransmission timer
	rto      time.Duration // Current RTO for this segment
}

// ──────────────────────────────────────────────────────────────────────────────
// TCPSocket struct
// ──────────────────────────────────────────────────────────────────────────────

// TCPSocket implements the TCP state machine for one connection endpoint.
//
// sendIPFn is injected by the Host. In host.go, wire it as:
//
//	func(destIP string, segBytes []byte) {
//	    ipPkt := &layer3.IPPacket{VersionIHL: 0x45, TTL: 64, Protocol: 6,
//	                              SourceIP: h.IPAddress, DestIP: destIP,
//	                              Payload: segBytes}
//	    h.SendIP(destIP, ipPkt.ToBytes())
//	}
type TCPSocket struct {
	state      TCPState
	localIP    string
	localPort  uint16
	remoteIP   string
	remotePort uint16
	seqNum     uint32 // next sequence number to send
	ackNum     uint32 // next byte expected from remote

	mu  sync.Mutex
	bus *event.Bus

	// Injected send function — avoids circular import with layer3.
	sendIPFn func(destIP string, segBytes []byte)

	// connectedCh is signalled by HandleIncoming when Connect() completes.
	connectedCh chan error

	// closedCh is signalled when active-close teardown completes.
	closedCh chan error

	// acceptQueue holds fully-established child sockets for Accept() to return.
	acceptQueue chan *TCPSocket

	// pendingConns tracks child sockets in SYN_RCVD.
	// Key: "remoteIP:remotePort". Only used in LISTEN state.
	pendingConns map[string]*TCPSocket

	// parent is set on child sockets; used to push self into parent.acceptQueue.
	parent *TCPSocket

	// OnChildEstablished is called when a child socket completes the 3-way
	// handshake. The host sets this on listener sockets to auto-register
	// child connections in its socket registry.
	OnChildEstablished func(remoteIP string, remotePort, localPort uint16, child *TCPSocket)

	// Receive buffer for out-of-order segment reassembly

	receiveBuffer map[uint32][]byte
	nextExpected  uint32
	readyChan     chan []byte

	// Send buffer for unacknowledged segments (retransmission support)
	unackedSegments map[uint32]*UnackedSegment // key: sequence number
	sndUna          uint32                     // oldest unacknowledged sequence number
	sndNxt          uint32                     // next sequence number to send

	// RTO calculation (RFC 6298)
	srtt   time.Duration // smoothed round-trip time
	rttvar time.Duration // round-trip time variation
	rto    time.Duration // current retransmission timeout

	// Retransmission limits
	maxRetransmissions int           // max retry attempts (default: 5)
	minRTO             time.Duration // minimum RTO (default: 200ms)
	maxRTO             time.Duration // maximum RTO (default: 60s)

	rtxAbortCh chan error // channel to signal retransmission abort
}

// NewTCPSocket creates a new TCPSocket in CLOSED state.
func NewTCPSocket(
	localIP string,
	localPort uint16,
	bus *event.Bus,
	sendIPFn func(destIP string, segBytes []byte),
) *TCPSocket {
	return &TCPSocket{
		state:         StateClosed,
		localIP:       localIP,
		localPort:     localPort,
		bus:           bus,
		sendIPFn:      sendIPFn,
		pendingConns:  make(map[string]*TCPSocket),
		receiveBuffer: make(map[uint32][]byte),
		readyChan:     make(chan []byte, 64),
		// Send buffer initialization
		unackedSegments: make(map[uint32]*UnackedSegment),
		sndUna:          0,
		sndNxt:          0,
		// RTO initialization (RFC 6298: initial RTO = 1s)
		srtt:   0,
		rttvar: 0,
		rto:    1 * time.Second,
		// Retransmission limits
		maxRetransmissions: 5,
		minRTO:             200 * time.Millisecond,
		maxRTO:             60 * time.Second,
		rtxAbortCh:         make(chan error, 1),
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Public interface
// ──────────────────────────────────────────────────────────────────────────────

// GetState returns the current TCP state. Concurrent-safe.
func (s *TCPSocket) GetState() TCPState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// IsEstablished returns true iff the connection is in ESTABLISHED state.
func (s *TCPSocket) IsEstablished() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state == StateEstablished
}

// LocalPort returns the local port of this socket.
func (s *TCPSocket) LocalPort() uint16 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.localPort
}

// RemoteIP returns the remote IP address of this socket.
func (s *TCPSocket) RemoteIP() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.remoteIP
}

// RemotePort returns the remote port of this socket.
func (s *TCPSocket) RemotePort() uint16 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.remotePort
}

// ──────────────────────────────────────────────────────────────────────────────
// Active Open — Connect (client side 3-way handshake)
// ──────────────────────────────────────────────────────────────────────────────

// Connect initiates a TCP connection to remoteIP:remotePort (active open).
//
// State transitions:
//
//	CLOSED → [send SYN] → SYN_SENT → [recv SYN-ACK] → [send ACK] → ESTABLISHED
//
// Blocks until ESTABLISHED or error/timeout. The host must call HandleIncoming()
// when segments arrive destined for this socket.
func (s *TCPSocket) Connect(remoteIP string, remotePort uint16) error {
	s.mu.Lock()
	if s.state != StateClosed {
		s.mu.Unlock()
		return fmt.Errorf("tcp connect: not CLOSED (current: %s)", s.state)
	}
	s.remoteIP = remoteIP
	s.remotePort = remotePort
	s.seqNum = generateISN()
	s.connectedCh = make(chan error, 1)
	s.setState(StateSynSent)
	s.mu.Unlock()

	// Send SYN — SYN consumes 1 sequence number (seqNum advances inside sendSegment)
	if err := s.sendSegment(TCPFlagSYN, nil); err != nil {
		s.mu.Lock()
		s.setState(StateClosed)
		s.mu.Unlock()
		return fmt.Errorf("tcp connect: send SYN: %w", err)
	}

	s.publishEvent(event.EventTCPSyn, fmt.Sprintf(
		"[%s:%d] → [%s:%d] SYN sent (seq=%d)",
		s.localIP, s.localPort, remoteIP, remotePort, s.seqNum-1))

	// Block until HandleIncoming() signals us via connectedCh
	select {
	case err := <-s.connectedCh:
		return err
	case <-time.After(30 * time.Second):
		s.mu.Lock()
		s.setState(StateClosed)
		s.mu.Unlock()
		return fmt.Errorf("tcp connect: timeout waiting for SYN-ACK from %s:%d", remoteIP, remotePort)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Passive Open — Listen + Accept (server side 3-way handshake)
// ──────────────────────────────────────────────────────────────────────────────

// Listen transitions the socket to LISTEN state (passive open setup).
//
// State transitions:
//
//	CLOSED → LISTEN
func (s *TCPSocket) Listen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateClosed {
		return fmt.Errorf("tcp listen: not CLOSED (current: %s)", s.state)
	}
	s.acceptQueue = make(chan *TCPSocket, 16)
	s.setState(StateListen)
	fmt.Printf("[tcp] [%s:%d] Listening for incoming connections\n", s.localIP, s.localPort)
	return nil
}

// Accept blocks until an incoming connection completes the 3-way handshake,
// then returns a new TCPSocket representing that established connection.
//
// State machine (on the child socket created per incoming SYN):
//
//	[recv SYN] → [send SYN-ACK] → SYN_RCVD → [recv ACK] → ESTABLISHED
//
// Must call Listen() first.
func (s *TCPSocket) Accept() (*TCPSocket, error) {
	s.mu.Lock()
	if s.state != StateListen {
		s.mu.Unlock()
		return nil, fmt.Errorf("tcp accept: not in LISTEN (current: %s)", s.state)
	}
	q := s.acceptQueue
	s.mu.Unlock()

	conn, ok := <-q
	if !ok {
		return nil, fmt.Errorf("tcp accept: listen socket closed")
	}
	return conn, nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Active Close — Close (4-way teardown, initiator side)
// ──────────────────────────────────────────────────────────────────────────────

// Close initiates connection teardown by sending a FIN.
//
// From ESTABLISHED (active close):
//
//	ESTABLISHED → [send FIN] → FIN_WAIT_1 → [recv ACK] → FIN_WAIT_2
//	           → [recv FIN, send ACK] → TIME_WAIT → (2*MSL) → CLOSED
//
// From CLOSE_WAIT (after passive close — completing our side):
//
//	CLOSE_WAIT → [send FIN] → LAST_ACK → [recv ACK] → CLOSED
//
// Blocks until CLOSED or timeout.
func (s *TCPSocket) Close() error {
	s.mu.Lock()
	switch s.state {
	case StateEstablished:
		s.setState(StateFinWait1)
		s.closedCh = make(chan error, 1)
		s.mu.Unlock()

		if err := s.sendSegment(TCPFlagFIN|TCPFlagACK, nil); err != nil {
			return fmt.Errorf("tcp close: send FIN: %w", err)
		}
		s.publishEvent(event.EventTCPFin, fmt.Sprintf(
			"[%s:%d] → [%s:%d] FIN sent — entering FIN_WAIT_1",
			s.localIP, s.localPort, s.remoteIP, s.remotePort))

	case StateCloseWait:
		s.setState(StateLastAck)
		s.closedCh = make(chan error, 1)
		s.mu.Unlock()

		if err := s.sendSegment(TCPFlagFIN|TCPFlagACK, nil); err != nil {
			return fmt.Errorf("tcp close: send FIN (CLOSE_WAIT): %w", err)
		}
		s.publishEvent(event.EventTCPFin, fmt.Sprintf(
			"[%s:%d] → [%s:%d] FIN sent — entering LAST_ACK",
			s.localIP, s.localPort, s.remoteIP, s.remotePort))

	default:
		state := s.state
		s.mu.Unlock()
		return fmt.Errorf("tcp close: cannot close from state %s", state)
	}

	select {
	case err := <-s.closedCh:
		return err
	case <-time.After(60 * time.Second):
		s.mu.Lock()
		s.setState(StateClosed)
		s.mu.Unlock()
		return fmt.Errorf("tcp close: timeout during teardown")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Incoming segment dispatcher
// ──────────────────────────────────────────────────────────────────────────────

// HandleIncoming processes a TCP segment arriving from srcIP.
// The host must call this for every TCP segment whose dst port matches localPort.
// Dispatches to a per-state handler and also forwards to pending child sockets.
func (s *TCPSocket) HandleIncoming(srcIP string, seg *TCPSegment) {
	s.mu.Lock()

	// Forward to pending child connections first (SYN_RCVD children)
	key := connKey(srcIP, seg.SrcPort)
	if child, ok := s.pendingConns[key]; ok && s.state == StateListen {
		s.mu.Unlock()
		child.mu.Lock()
		if child.state == StateSynRcvd {
			child.handleSynRcvd(seg)
		}
		child.mu.Unlock()
		return
	}

	switch s.state {
	case StateListen:
		s.handleListen(srcIP, seg)
	case StateSynSent:
		s.handleSynSent(seg)
	case StateSynRcvd:
		s.handleSynRcvd(seg)
	case StateEstablished:
		s.handleEstablished(seg)
	case StateFinWait1:
		s.handleFinWait1(seg)
	case StateFinWait2:
		s.handleFinWait2(seg)
	case StateLastAck:
		s.handleLastAck(seg)
		// StateCloseWait: user must call Close(); ignore incoming until then.
		// StateTimeWait: timer goroutine handles expiry; ignore all segments.
	}

	s.mu.Unlock()
}

// ──────────────────────────────────────────────────────────────────────────────
// Per-state handlers (all called with s.mu held unless noted)
// ──────────────────────────────────────────────────────────────────────────────

// handleListen: LISTEN — wait for incoming SYN, spawn child socket.
func (s *TCPSocket) handleListen(srcIP string, seg *TCPSegment) {
	if !seg.HasFlag(TCPFlagSYN) || seg.HasFlag(TCPFlagACK) {
		return
	}

	child := &TCPSocket{
		state:              StateSynRcvd,
		localIP:            s.localIP,
		localPort:          s.localPort,
		remoteIP:           srcIP,
		remotePort:         seg.SrcPort,
		seqNum:             generateISN(),
		ackNum:             seg.SeqNum + 1, // SYN consumes 1 seq num
		bus:                s.bus,
		sendIPFn:           s.sendIPFn,
		pendingConns:       make(map[string]*TCPSocket),
		receiveBuffer:      make(map[uint32][]byte),
		readyChan:          make(chan []byte, 64),
		parent:             s,
		// Send buffer initialization
		unackedSegments:    make(map[uint32]*UnackedSegment),
		sndUna:             0,
		sndNxt:             0,
		// RTO initialization
		srtt:               0,
		rttvar:             0,
		rto:                1 * time.Second,
		// Retransmission limits
		maxRetransmissions: 5,
		minRTO:             200 * time.Millisecond,
		maxRTO:             60 * time.Second,
		rtxAbortCh:         make(chan error, 1),
	}

	key := connKey(srcIP, seg.SrcPort)
	s.pendingConns[key] = child

	child.publishEventLocked(event.EventTCPSynAck, fmt.Sprintf(
		"[%s:%d] ← [%s:%d] SYN received (seq=%d), sending SYN-ACK",
		child.localIP, child.localPort, srcIP, seg.SrcPort, seg.SeqNum))

	// Send SYN-ACK on the child socket (child is new, no race on child.mu)
	child.sendSegmentLocked(TCPFlagSYN|TCPFlagACK, nil)
}

// handleSynSent: SYN_SENT — waiting for SYN-ACK (active open, client side).
func (s *TCPSocket) handleSynSent(seg *TCPSegment) {
	// RST → connection refused
	if seg.HasFlag(TCPFlagRST) {
		// Cancel SYN retransmission timer
		if seg, exists := s.unackedSegments[s.seqNum-1]; exists && seg.timer != nil {
			seg.timer.Stop()
		}
		delete(s.unackedSegments, s.seqNum-1)
		s.setState(StateClosed)
		if s.connectedCh != nil {
			s.connectedCh <- fmt.Errorf("tcp connect: connection refused (RST from %s:%d)", s.remoteIP, s.remotePort)
		}
		return
	}

	// Must be SYN-ACK
	if !seg.HasFlag(TCPFlagSYN) || !seg.HasFlag(TCPFlagACK) {
		return
	}
	// Verify ACK acknowledges our SYN
	if seg.AckNum != s.seqNum {
		return
	}

	// Get the SYN segment to measure RTT
	synsSeq := s.seqNum - 1
	if synSeg, exists := s.unackedSegments[synsSeq]; exists {
		// Measure RTT and update RTO
		rtt := time.Since(synSeg.sendTime)
		s.updateRTO(rtt)

		// Cancel SYN retransmission timer
		if synSeg.timer != nil {
			synSeg.timer.Stop()
		}
		delete(s.unackedSegments, synsSeq)
	}

	s.ackNum = seg.SeqNum + 1 // SYN-ACK consumes 1 seq num
	s.nextExpected = s.ackNum // first data byte expected
	s.sendSegmentLocked(TCPFlagACK, nil)
	s.setState(StateEstablished)

	s.publishEventLocked(event.EventTCPAck, fmt.Sprintf(
		"[%s:%d] ← [%s:%d] SYN-ACK received, ACK sent — ESTABLISHED (RTT: %v, RTO: %v)",
		s.localIP, s.localPort, s.remoteIP, s.remotePort, s.srtt, s.rto))

	if s.connectedCh != nil {
		s.connectedCh <- nil
	}
}

// handleSynRcvd: SYN_RCVD — server sent SYN-ACK, waiting for client's ACK.
func (s *TCPSocket) handleSynRcvd(seg *TCPSegment) {
	if !seg.HasFlag(TCPFlagACK) || seg.HasFlag(TCPFlagSYN) {
		return
	}
	if seg.AckNum != s.seqNum {
		return
	}

	s.handleAck(seg.AckNum)

	s.nextExpected = s.ackNum // first data byte expected
	s.setState(StateEstablished)

	s.publishEventLocked(event.EventTCPAck, fmt.Sprintf(
		"[%s:%d] ← [%s:%d] ACK received — connection ESTABLISHED",
		s.localIP, s.localPort, s.remoteIP, s.remotePort))

	// Remove from parent's pending map and push to acceptQueue
	if s.parent != nil {
		key := connKey(s.remoteIP, s.remotePort)
		s.parent.mu.Lock()
		delete(s.parent.pendingConns, key)
		onEstablished := s.parent.OnChildEstablished
		select {
		case s.parent.acceptQueue <- s:
		default:
			fmt.Printf("[tcp] accept queue full for [%s:%d], dropping\n", s.localIP, s.localPort)
		}
		s.parent.mu.Unlock()

		// Notify the host to register the child connection by 4-tuple
		if onEstablished != nil {
			onEstablished(s.remoteIP, s.remotePort, s.localPort, s)
		}
	}
}

// handleEstablished: ESTABLISHED — normal data transfer or passive close.
func (s *TCPSocket) handleEstablished(seg *TCPSegment) {
	// Process ACK first (even if there are other flags)
	if seg.HasFlag(TCPFlagACK) {
		s.handleAck(seg.AckNum)
	}

	// Process payload first (even if FIN is also set)
	if len(seg.Payload) > 0 {
		s.reassembleLocked(seg)
	}

	// Passive close: remote sends FIN
	if seg.HasFlag(TCPFlagFIN) {
		s.ackNum = seg.SeqNum + uint32(len(seg.Payload)) + 1
		s.sendSegmentLocked(TCPFlagACK, nil)
		s.setState(StateCloseWait)

		s.publishEventLocked(event.EventTCPFin, fmt.Sprintf(
			"[%s:%d] ← [%s:%d] FIN received — CLOSE_WAIT (call Close() to finish)",
			s.localIP, s.localPort, s.remoteIP, s.remotePort))
		return
	}
}

// handleAck processes an ACK, updating the send buffer and RTO.
// Caller must hold s.mu.
func (s *TCPSocket) handleAck(ackNum uint32) {
	// Calculate RTT for the oldest unacked segment that's being ACKed
	var rtt time.Duration
	var rttMeasured bool

	// Find and remove all segments that are fully acknowledged
	for seqNum, seg := range s.unackedSegments {
		segEnd := seg.seqNum + uint32(len(seg.data))
		if seg.flags&TCPFlagSYN != 0 {
			segEnd++
		}
		if seg.flags&TCPFlagFIN != 0 {
			segEnd++
		}

		// If this segment is fully ACKed
		if segEnd <= ackNum {
			// Measure RTT from the first segment being ACKed (oldest)
			if !rttMeasured && seg.rtxCount == 0 {
				rtt = time.Since(seg.sendTime)
				rttMeasured = true
			}

			// Cancel timer and remove from send buffer
			s.cancelRetransmissionTimer(seqNum)
			delete(s.unackedSegments, seqNum)
		}
	}

	// Update RTO if we measured a valid RTT
	if rttMeasured && rtt > 0 {
		s.updateRTO(rtt)
		s.publishEventLocked(event.EventTCPAck, fmt.Sprintf(
			"[%s:%d] RTT measured: %v, updated RTO: %v",
			s.localIP, s.localPort, rtt, s.rto))
	}

	// Update sndUna to the ACK number
	if ackNum > s.sndUna {
		s.sndUna = ackNum
	}
}

// handleFinWait1: FIN_WAIT_1 — we sent FIN, waiting for ACK (and possibly FIN).
func (s *TCPSocket) handleFinWait1(seg *TCPSegment) {
	// Process ACK for our FIN first
	if seg.HasFlag(TCPFlagACK) {
		s.handleAck(seg.AckNum)
	}

	// Simultaneous close: remote sends FIN before we get ACK for ours
	if seg.HasFlag(TCPFlagFIN) && !seg.HasFlag(TCPFlagACK) {
		s.ackNum = seg.SeqNum + uint32(len(seg.Payload)) + 1
		s.sendSegmentLocked(TCPFlagACK, nil)
		s.setState(StateTimeWait)
		s.publishEventLocked(event.EventTCPFin, fmt.Sprintf(
			"[%s:%d] Simultaneous close — TIME_WAIT", s.localIP, s.localPort))
		go s.timeWaitExpiry()
		return
	}

	// ACK for our FIN + simultaneous FIN (FIN-ACK)
	if seg.HasFlag(TCPFlagACK) && seg.HasFlag(TCPFlagFIN) {
		s.ackNum = seg.SeqNum + uint32(len(seg.Payload)) + 1
		s.sendSegmentLocked(TCPFlagACK, nil)
		s.setState(StateTimeWait)
		s.publishEventLocked(event.EventTCPFin, fmt.Sprintf(
			"[%s:%d] FIN-ACK received — TIME_WAIT", s.localIP, s.localPort))
		go s.timeWaitExpiry()
		return
	}

	// Plain ACK for our FIN → FIN_WAIT_2
	if seg.HasFlag(TCPFlagACK) {
		s.setState(StateFinWait2)
		s.publishEventLocked(event.EventTCPAck, fmt.Sprintf(
			"[%s:%d] ACK for FIN received — FIN_WAIT_2", s.localIP, s.localPort))
	}
}

// handleFinWait2: FIN_WAIT_2 — waiting for remote's FIN.
func (s *TCPSocket) handleFinWait2(seg *TCPSegment) {
	// Process any ACKs
	if seg.HasFlag(TCPFlagACK) {
		s.handleAck(seg.AckNum)
	}

	if !seg.HasFlag(TCPFlagFIN) {
		return
	}
	s.ackNum = seg.SeqNum + uint32(len(seg.Payload)) + 1
	s.sendSegmentLocked(TCPFlagACK, nil)
	s.setState(StateTimeWait)

	s.publishEventLocked(event.EventTCPFin, fmt.Sprintf(
		"[%s:%d] ← [%s:%d] FIN received — ACK sent, entering TIME_WAIT",
		s.localIP, s.localPort, s.remoteIP, s.remotePort))

	go s.timeWaitExpiry() // non-blocking timer goroutine
}

// handleLastAck: LAST_ACK — we sent FIN (from CLOSE_WAIT), waiting for final ACK.
func (s *TCPSocket) handleLastAck(seg *TCPSegment) {
	// Process the final ACK
	if seg.HasFlag(TCPFlagACK) {
		s.handleAck(seg.AckNum)
	}

	if !seg.HasFlag(TCPFlagACK) {
		return
	}
	s.setState(StateClosed)

	s.publishEventLocked(event.EventTCPAck, fmt.Sprintf(
		"[%s:%d] Final ACK received — CLOSED", s.localIP, s.localPort))

	if s.closedCh != nil {
		s.closedCh <- nil
	}
}

// timeWaitExpiry waits 2*MSL then transitions TIME_WAIT → CLOSED.
// Always spawned as a goroutine so it never blocks the caller.
func (s *TCPSocket) timeWaitExpiry() {
	time.Sleep(2 * MSL)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state != StateTimeWait {
		return // state changed before timer fired
	}
	s.setState(StateClosed)

	s.publishEventLocked(event.EventTCPAck, fmt.Sprintf(
		"[%s:%d] TIME_WAIT expired (2×MSL=%.0fs) — CLOSED",
		s.localIP, s.localPort, (2*MSL).Seconds()))

	if s.closedCh != nil {
		s.closedCh <- nil
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Receive Buffer — out-of-order reassembly
// ──────────────────────────────────────────────────────────────────────────────

// reassembleLocked stores the segment payload in the receive buffer and flushes
// any contiguous data to readyChan. Caller must hold s.mu.
func (s *TCPSocket) reassembleLocked(seg *TCPSegment) {
	s.receiveBuffer[seg.SeqNum] = seg.Payload

	for {
		data, ok := s.receiveBuffer[s.nextExpected]
		if !ok {
			break
		}
		chunk := make([]byte, len(data))
		copy(chunk, data)
		select {
		case s.readyChan <- chunk:
		default:
		}
		delete(s.receiveBuffer, s.nextExpected)
		s.nextExpected += uint32(len(data))
	}

	s.ackNum = s.nextExpected
	s.sendSegmentLocked(TCPFlagACK, nil)
}

// Send transmits data over an ESTABLISHED connection as a PSH|ACK segment.
// Safe to call from any goroutine.
func (s *TCPSocket) Send(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateEstablished {
		return fmt.Errorf("tcp send: not ESTABLISHED (current: %s)", s.state)
	}
	return s.sendSegmentLocked(TCPFlagPSH|TCPFlagACK, data)
}

// Recv returns the next in-order data chunk delivered by the remote peer.
// Blocks until data is available or the socket is closed.
func (s *TCPSocket) Recv() ([]byte, bool) {
	data, ok := <-s.readyChan
	return data, ok
}

// ──────────────────────────────────────────────────────────────────────────────
// Send helpers
// ──────────────────────────────────────────────────────────────────────────────

// sendSegment builds and sends a TCP segment. Acquires s.mu internally —
// do NOT call while holding s.mu (use sendSegmentLocked instead).
func (s *TCPSocket) sendSegment(flags uint8, payload []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sendSegmentLocked(flags, payload)
}

// sendSegmentLocked builds and sends a TCP segment. Caller must hold s.mu.
// Also tracks the segment in the send buffer for retransmission.
func (s *TCPSocket) sendSegmentLocked(flags uint8, payload []byte) error {
	if s.sendIPFn == nil {
		return fmt.Errorf("tcp: sendIPFn not set")
	}

	// Calculate segment length for sequence number advancement
	segLen := uint32(len(payload))
	if flags&TCPFlagSYN != 0 {
		segLen++
	}
	if flags&TCPFlagFIN != 0 {
		segLen++
	}

	// Don't track pure ACKs (no payload, not SYN, not FIN) in send buffer
	// They don't need retransmission
	shouldTrack := segLen > 0 || (flags&TCPFlagSYN != 0) || (flags&TCPFlagFIN != 0)

	currentSeq := s.seqNum

	if shouldTrack {
		// Store in send buffer for potential retransmission
		// Make a copy of payload to avoid external modifications
		var payloadCopy []byte
		if len(payload) > 0 {
			payloadCopy = make([]byte, len(payload))
			copy(payloadCopy, payload)
		}

		s.unackedSegments[currentSeq] = &UnackedSegment{
			seqNum:   currentSeq,
			data:     payloadCopy,
			flags:    flags,
			sendTime: time.Now(),
			rtxCount: 0,
			rto:      s.getCurrentRTO(),
		}

		// Update sndNxt to track next sequence number
		s.sndNxt = currentSeq + segLen

		// Start retransmission timer
		s.startRetransmissionTimer(currentSeq)
	}

	seg := &TCPSegment{
		SrcPort: s.localPort,
		DstPort: s.remotePort,
		SeqNum:  currentSeq,
		AckNum:  s.ackNum,
		Flags:   flags,
		Window:  65535,
		Payload: payload,
	}

	// Advance seqNum: SYN and FIN each consume 1; data consumes len(payload)
	if flags&TCPFlagSYN != 0 {
		s.seqNum++
	}
	if flags&TCPFlagFIN != 0 {
		s.seqNum++
	}
	s.seqNum += uint32(len(payload))

	segBytes := seg.ToBytes()
	checksum := CalculateTCPChecksum(s.localIP, s.remoteIP, segBytes)
	binary.BigEndian.PutUint16(segBytes[16:18], checksum)

	s.sendIPFn(s.remoteIP, segBytes)
	return nil
}

// ──────────────────────────────────────────────────────────────────────────────
// State + event helpers
// ──────────────────────────────────────────────────────────────────────────────

// setState updates s.state and prints a log line. Caller must hold s.mu.
func (s *TCPSocket) setState(newState TCPState) {
	old := s.state
	s.state = newState
	fmt.Printf("[tcp] [%s:%d] %s → %s\n", s.localIP, s.localPort, old, newState)
}

// publishEvent publishes a SimEvent to the bus. Safe without holding s.mu.
func (s *TCPSocket) publishEvent(evType, summary string) {
	if s.bus == nil {
		return
	}
	s.bus.Publish(event.SimEvent{
		Type:    evType,
		From:    fmt.Sprintf("%s:%d", s.localIP, s.localPort),
		To:      fmt.Sprintf("%s:%d", s.remoteIP, s.remotePort),
		Layer:   4,
		Summary: summary,
	})
	fmt.Println(summary)
}

// publishEventLocked publishes a SimEvent. Caller must hold s.mu.
func (s *TCPSocket) publishEventLocked(evType, summary string) {
	if s.bus == nil {
		fmt.Println(summary)
		return
	}
	s.bus.Publish(event.SimEvent{
		Type:    evType,
		From:    fmt.Sprintf("%s:%d", s.localIP, s.localPort),
		To:      fmt.Sprintf("%s:%d", s.remoteIP, s.remotePort),
		Layer:   4,
		Summary: summary,
	})
	fmt.Println(summary)
}

// ──────────────────────────────────────────────────────────────────────────────
// Utilities
// ──────────────────────────────────────────────────────────────────────────────

// connKey returns a unique string key for a remote endpoint.
func connKey(remoteIP string, remotePort uint16) string {
	return fmt.Sprintf("%s:%d", remoteIP, remotePort)
}

// updateRTO updates the retransmission timeout based on RTT measurement.
// Implements RFC 6298 algorithm.
// Caller must hold s.mu.
func (s *TCPSocket) updateRTO(rtt time.Duration) {
	if s.srtt == 0 {
		// First RTT measurement
		s.srtt = rtt
		s.rttvar = rtt / 2
	} else {
		// Subsequent measurements
		s.rttvar = (3*s.rttvar + abs(s.srtt-rtt)) / 4
		s.srtt = (7*s.srtt + rtt) / 8
	}
	
	// RTO = SRTT + max(G, K*RTTVAR) where K = 4, G = clock granularity (1ms)
	s.rto = s.srtt + max(1*time.Millisecond, 4*s.rttvar)
	
	// Clamp to min/max bounds
	if s.rto < s.minRTO {
		s.rto = s.minRTO
	}
	if s.rto > s.maxRTO {
		s.rto = s.maxRTO
	}
}

// getCurrentRTO returns the current RTO value.
// Caller must hold s.mu.
func (s *TCPSocket) getCurrentRTO() time.Duration {
	if s.rto == 0 {
		return 1 * time.Second // initial RTO
	}
	return s.rto
}

// abs returns the absolute value of a duration.
func abs(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// max returns the maximum of two durations.
func max(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

// startRetransmissionTimer starts the retransmission timer for a segment.
// This should be called after sending a segment.
// Caller must hold s.mu.
func (s *TCPSocket) startRetransmissionTimer(seqNum uint32) {
	seg, exists := s.unackedSegments[seqNum]
	if !exists {
		return
	}

	// Cancel any existing timer
	if seg.timer != nil {
		seg.timer.Stop()
	}

	// Start new timer with current RTO
	rto := s.getCurrentRTO()
	seg.rto = rto
	seg.timer = time.AfterFunc(rto, func() {
		s.handleRetransmissionTimeout(seqNum)
	})
}

// cancelRetransmissionTimer cancels the timer for a segment.
// Caller must hold s.mu.
func (s *TCPSocket) cancelRetransmissionTimer(seqNum uint32) {
	seg, exists := s.unackedSegments[seqNum]
	if !exists || seg.timer == nil {
		return
	}
	seg.timer.Stop()
	seg.timer = nil
}

// handleRetransmissionTimeout processes a retransmission timeout.
// This runs in its own goroutine (from time.AfterFunc).
func (s *TCPSocket) handleRetransmissionTimeout(seqNum uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Check if segment still exists and needs retransmission
	seg, exists := s.unackedSegments[seqNum]
	if !exists {
		return // Segment was already ACKed
	}

	// Check if state allows retransmission
	if s.state != StateEstablished && s.state != StateSynSent &&
		s.state != StateSynRcvd && s.state != StateFinWait1 {
		return // Don't retransmit in closing states
	}

	// Check max retransmissions
	seg.rtxCount++
	if seg.rtxCount > s.maxRetransmissions {
		s.abortConnection(fmt.Errorf("max retransmissions exceeded for segment seq=%d", seqNum))
		return
	}

	// Exponential backoff: double the RTO for this segment
	seg.rto *= 2
	if seg.rto > s.maxRTO {
		seg.rto = s.maxRTO
	}

	// Retransmit the segment
	s.publishEventLocked(event.EventTCPRtx, fmt.Sprintf(
		"[%s:%d] Retransmitting segment seq=%d (attempt %d/%d, RTO=%v)",
		s.localIP, s.localPort, seqNum, seg.rtxCount, s.maxRetransmissions, seg.rto))

	s.retransmitSegment(seg)

	// Restart timer with doubled RTO
	seg.timer = time.AfterFunc(seg.rto, func() {
		s.handleRetransmissionTimeout(seqNum)
	})
}

// retransmitSegment sends a segment again without modifying sequence numbers.
// Caller must hold s.mu.
func (s *TCPSocket) retransmitSegment(seg *UnackedSegment) {
	if s.sendIPFn == nil {
		return
	}

	tcpSeg := &TCPSegment{
		SrcPort: s.localPort,
		DstPort: s.remotePort,
		SeqNum:  seg.seqNum,
		AckNum:  s.ackNum,
		Flags:   seg.flags,
		Window:  65535,
		Payload: seg.data,
	}

	segBytes := tcpSeg.ToBytes()
	checksum := CalculateTCPChecksum(s.localIP, s.remoteIP, segBytes)
	binary.BigEndian.PutUint16(segBytes[16:18], checksum)

	s.sendIPFn(s.remoteIP, segBytes)
}

// abortConnection sends RST and closes the connection due to retransmission failure.
// Caller must hold s.mu.
func (s *TCPSocket) abortConnection(err error) {
	s.publishEventLocked(event.EventTCPError, fmt.Sprintf(
		"[%s:%d] Connection aborted: %v",
		s.localIP, s.localPort, err))

	// Send RST
	s.sendSegmentLocked(TCPFlagRST, nil)

	// Clear all pending retransmissions
	for seqNum, seg := range s.unackedSegments {
		if seg.timer != nil {
			seg.timer.Stop()
		}
		delete(s.unackedSegments, seqNum)
	}

	oldState := s.state
	s.setState(StateClosed)

	// Signal error to waiting goroutines
	if oldState == StateSynSent && s.connectedCh != nil {
		select {
		case s.connectedCh <- err:
		default:
		}
	}

	if (oldState == StateFinWait1 || oldState == StateLastAck) && s.closedCh != nil {
		select {
		case s.closedCh <- err:
		default:
		}
	}

	// Signal via rtxAbortCh
	select {
	case s.rtxAbortCh <- err:
	default:
	}
}

// generateISN produces a random 32-bit Initial Sequence Number using crypto/rand.
func generateISN() uint32 {
	b := make([]byte, 4)
	_, err := cryptoRead(b)
	if err != nil {
		// Fallback: use a fixed offset from nanoseconds (no time import needed here)
		return 0x12345678
	}
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}
