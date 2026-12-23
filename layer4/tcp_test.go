package layer4

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────────
// ToBytes Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestTCPSegmentToBytes_BasicHeader(t *testing.T) {
	seg := &TCPSegment{
		SrcPort:    12345,
		DstPort:    80,
		SeqNum:     1000,
		AckNum:     0,
		DataOffset: 5,
		Flags:      TCPFlagSYN,
		Window:     65535,
		Checksum:   0,
		UrgentPtr:  0,
		Payload:    nil,
	}

	data := seg.ToBytes()

	if len(data) != 20 {
		t.Fatalf("expected 20 bytes, got %d", len(data))
	}

	// Verify individual fields in the serialized output
	if got := binary.BigEndian.Uint16(data[0:2]); got != 12345 {
		t.Errorf("SrcPort: want 12345, got %d", got)
	}
	if got := binary.BigEndian.Uint16(data[2:4]); got != 80 {
		t.Errorf("DstPort: want 80, got %d", got)
	}
	if got := binary.BigEndian.Uint32(data[4:8]); got != 1000 {
		t.Errorf("SeqNum: want 1000, got %d", got)
	}
	if got := binary.BigEndian.Uint32(data[8:12]); got != 0 {
		t.Errorf("AckNum: want 0, got %d", got)
	}
	if got := data[12] >> 4; got != 5 {
		t.Errorf("DataOffset: want 5, got %d", got)
	}
	if got := data[12] & 0x0F; got != 0 {
		t.Errorf("Reserved bits: want 0, got %d", got)
	}
	if got := data[13]; got != TCPFlagSYN {
		t.Errorf("Flags: want 0x%02x, got 0x%02x", TCPFlagSYN, got)
	}
	if got := binary.BigEndian.Uint16(data[14:16]); got != 65535 {
		t.Errorf("Window: want 65535, got %d", got)
	}
	if got := binary.BigEndian.Uint16(data[16:18]); got != 0 {
		t.Errorf("Checksum: want 0, got %d", got)
	}
	if got := binary.BigEndian.Uint16(data[18:20]); got != 0 {
		t.Errorf("UrgentPtr: want 0, got %d", got)
	}
}

func TestTCPSegmentToBytes_WithPayload(t *testing.T) {
	payload := []byte("Hello, Magi!")
	seg := &TCPSegment{
		SrcPort:    8080,
		DstPort:    443,
		SeqNum:     42,
		AckNum:     100,
		DataOffset: 5,
		Flags:      TCPFlagPSH | TCPFlagACK,
		Window:     4096,
		Payload:    payload,
	}

	data := seg.ToBytes()

	if len(data) != 20+len(payload) {
		t.Fatalf("expected %d bytes, got %d", 20+len(payload), len(data))
	}

	if !bytes.Equal(data[20:], payload) {
		t.Errorf("payload mismatch: want %q, got %q", payload, data[20:])
	}
}

func TestTCPSegmentToBytes_DefaultDataOffset(t *testing.T) {
	seg := &TCPSegment{
		SrcPort: 1000,
		DstPort: 2000,
		Flags:   TCPFlagACK,
		// DataOffset intentionally left as 0
	}

	data := seg.ToBytes()

	if len(data) != 20 {
		t.Fatalf("expected 20 bytes, got %d", len(data))
	}
	if got := data[12] >> 4; got != 5 {
		t.Errorf("auto DataOffset: want 5, got %d", got)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// FromBytes Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestTCPSegmentFromBytes_BasicHeader(t *testing.T) {
	original := &TCPSegment{
		SrcPort:    54321,
		DstPort:    22,
		SeqNum:     999999,
		AckNum:     888888,
		DataOffset: 5,
		Flags:      TCPFlagSYN | TCPFlagACK,
		Window:     32768,
		Checksum:   0xABCD,
		UrgentPtr:  0,
	}

	data := original.ToBytes()
	parsed, err := TCPSegmentFromBytes(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if parsed.SrcPort != original.SrcPort {
		t.Errorf("SrcPort: want %d, got %d", original.SrcPort, parsed.SrcPort)
	}
	if parsed.DstPort != original.DstPort {
		t.Errorf("DstPort: want %d, got %d", original.DstPort, parsed.DstPort)
	}
	if parsed.SeqNum != original.SeqNum {
		t.Errorf("SeqNum: want %d, got %d", original.SeqNum, parsed.SeqNum)
	}
	if parsed.AckNum != original.AckNum {
		t.Errorf("AckNum: want %d, got %d", original.AckNum, parsed.AckNum)
	}
	if parsed.DataOffset != 5 {
		t.Errorf("DataOffset: want 5, got %d", parsed.DataOffset)
	}
	if parsed.Flags != original.Flags {
		t.Errorf("Flags: want 0x%02x, got 0x%02x", original.Flags, parsed.Flags)
	}
	if parsed.Window != original.Window {
		t.Errorf("Window: want %d, got %d", original.Window, parsed.Window)
	}
	if parsed.Checksum != original.Checksum {
		t.Errorf("Checksum: want 0x%04x, got 0x%04x", original.Checksum, parsed.Checksum)
	}
}

func TestTCPSegmentFromBytes_TooShort(t *testing.T) {
	_, err := TCPSegmentFromBytes([]byte{0x00, 0x50})
	if err == nil {
		t.Fatal("expected error for short data, got nil")
	}
}

func TestTCPSegmentFromBytes_InvalidDataOffset(t *testing.T) {
	// Construct a 20-byte buffer with DataOffset=3 (12 bytes, less than minimum)
	data := make([]byte, 20)
	data[12] = 3 << 4 // DataOffset = 3
	_, err := TCPSegmentFromBytes(data)
	if err == nil {
		t.Fatal("expected error for DataOffset < 5, got nil")
	}
}

func TestTCPSegmentFromBytes_DataOffsetGreaterThan5(t *testing.T) {
	// Simulate a segment with DataOffset=6 (24 bytes header, 4 bytes of "options")
	headerLen := 24
	payload := []byte("TCP data")
	data := make([]byte, headerLen+len(payload))

	// Set SrcPort=80, DstPort=8080
	binary.BigEndian.PutUint16(data[0:2], 80)
	binary.BigEndian.PutUint16(data[2:4], 8080)
	binary.BigEndian.PutUint32(data[4:8], 500)  // SeqNum
	binary.BigEndian.PutUint32(data[8:12], 600) // AckNum
	data[12] = 6 << 4                           // DataOffset=6
	data[13] = TCPFlagACK                       // Flags
	binary.BigEndian.PutUint16(data[14:16], 1024)
	// bytes 20-23 are option bytes (zeroed)
	copy(data[headerLen:], payload)

	seg, err := TCPSegmentFromBytes(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if seg.DataOffset != 6 {
		t.Errorf("DataOffset: want 6, got %d", seg.DataOffset)
	}
	if seg.SrcPort != 80 {
		t.Errorf("SrcPort: want 80, got %d", seg.SrcPort)
	}
	if !bytes.Equal(seg.Payload, payload) {
		t.Errorf("payload: want %q, got %q", payload, seg.Payload)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Round-trip Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestTCPRoundTrip_NoPayload(t *testing.T) {
	original := &TCPSegment{
		SrcPort:    1234,
		DstPort:    5678,
		SeqNum:     0xDEADBEEF,
		AckNum:     0xCAFEBABE,
		DataOffset: 5,
		Flags:      TCPFlagFIN | TCPFlagACK,
		Window:     16384,
		Checksum:   0x1234,
		UrgentPtr:  42,
	}

	data := original.ToBytes()
	parsed, err := TCPSegmentFromBytes(data)
	if err != nil {
		t.Fatalf("round-trip error: %v", err)
	}

	assertSegmentsEqual(t, original, parsed)
}

func TestTCPRoundTrip_WithPayload(t *testing.T) {
	payload := []byte("GET / HTTP/1.1\r\nHost: magi.nerv\r\n\r\n")
	original := &TCPSegment{
		SrcPort:    49152,
		DstPort:    80,
		SeqNum:     1,
		AckNum:     1,
		DataOffset: 5,
		Flags:      TCPFlagPSH | TCPFlagACK,
		Window:     65535,
		Payload:    payload,
	}

	data := original.ToBytes()
	parsed, err := TCPSegmentFromBytes(data)
	if err != nil {
		t.Fatalf("round-trip error: %v", err)
	}

	assertSegmentsEqual(t, original, parsed)
	if !bytes.Equal(parsed.Payload, payload) {
		t.Errorf("payload mismatch after round-trip")
	}
}

func TestTCPRoundTrip_ZeroPayload(t *testing.T) {
	original := &TCPSegment{
		SrcPort:    100,
		DstPort:    200,
		SeqNum:     0,
		AckNum:     0,
		DataOffset: 5,
		Flags:      TCPFlagSYN,
		Window:     1024,
	}

	data := original.ToBytes()
	parsed, err := TCPSegmentFromBytes(data)
	if err != nil {
		t.Fatalf("round-trip error: %v", err)
	}

	if len(parsed.Payload) != 0 {
		t.Errorf("expected nil/empty payload, got %d bytes", len(parsed.Payload))
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Checksum Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestTCPChecksum_KnownGood(t *testing.T) {
	seg := &TCPSegment{
		SrcPort:    12345,
		DstPort:    80,
		SeqNum:     0,
		AckNum:     0,
		DataOffset: 5,
		Flags:      TCPFlagSYN,
		Window:     65535,
		Checksum:   0, // must be 0 before computing
	}

	srcIP := "192.168.1.10"
	dstIP := "10.0.0.5"

	segBytes := seg.ToBytes()
	checksum := CalculateTCPChecksum(srcIP, dstIP, segBytes)

	if checksum == 0 {
		t.Fatal("checksum should not be zero for a non-trivial segment")
	}

	// Now verify: set the checksum in the segment and validate
	binary.BigEndian.PutUint16(segBytes[16:18], checksum)

	if !ValidateTCPChecksum(srcIP, dstIP, segBytes) {
		t.Errorf("checksum validation failed for known-good segment (checksum=0x%04x)", checksum)
	}
}

func TestTCPChecksum_WithPayload(t *testing.T) {
	payload := []byte("Hello from Magi TCP!")
	seg := &TCPSegment{
		SrcPort:    8080,
		DstPort:    443,
		SeqNum:     100,
		AckNum:     200,
		DataOffset: 5,
		Flags:      TCPFlagPSH | TCPFlagACK,
		Window:     4096,
		Checksum:   0,
		Payload:    payload,
	}

	srcIP := "172.16.0.1"
	dstIP := "172.16.0.2"

	segBytes := seg.ToBytes()
	checksum := CalculateTCPChecksum(srcIP, dstIP, segBytes)
	binary.BigEndian.PutUint16(segBytes[16:18], checksum)

	if !ValidateTCPChecksum(srcIP, dstIP, segBytes) {
		t.Error("checksum validation failed for segment with payload")
	}
}

func TestTCPChecksum_BitFlipDetection(t *testing.T) {
	seg := &TCPSegment{
		SrcPort:    1000,
		DstPort:    2000,
		SeqNum:     500,
		AckNum:     600,
		DataOffset: 5,
		Flags:      TCPFlagACK,
		Window:     8192,
		Checksum:   0,
		Payload:    []byte("test data for checksum"),
	}

	srcIP := "10.0.0.1"
	dstIP := "10.0.0.2"

	segBytes := seg.ToBytes()
	checksum := CalculateTCPChecksum(srcIP, dstIP, segBytes)
	binary.BigEndian.PutUint16(segBytes[16:18], checksum)

	// Sanity: valid before corruption
	if !ValidateTCPChecksum(srcIP, dstIP, segBytes) {
		t.Fatal("checksum should be valid before corruption")
	}

	// Flip one bit in the payload area
	corruptedBytes := make([]byte, len(segBytes))
	copy(corruptedBytes, segBytes)
	corruptedBytes[22] ^= 0x01 // flip bit in payload

	if ValidateTCPChecksum(srcIP, dstIP, corruptedBytes) {
		t.Error("corrupted segment should fail checksum validation")
	}
}

func TestTCPChecksum_OddLengthPayload(t *testing.T) {
	seg := &TCPSegment{
		SrcPort:    5000,
		DstPort:    6000,
		SeqNum:     1,
		DataOffset: 5,
		Flags:      TCPFlagPSH | TCPFlagACK,
		Window:     1024,
		Checksum:   0,
		Payload:    []byte("ABC"), // 3 bytes — odd length total
	}

	srcIP := "192.168.0.1"
	dstIP := "192.168.0.2"

	segBytes := seg.ToBytes()
	checksum := CalculateTCPChecksum(srcIP, dstIP, segBytes)
	binary.BigEndian.PutUint16(segBytes[16:18], checksum)

	if !ValidateTCPChecksum(srcIP, dstIP, segBytes) {
		t.Error("odd-length payload checksum validation failed")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// FlagsToString Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestFlagsToString(t *testing.T) {
	tests := []struct {
		flags uint8
		want  string
	}{
		{TCPFlagSYN, "SYN"},
		{TCPFlagACK, "ACK"},
		{TCPFlagFIN, "FIN"},
		{TCPFlagRST, "RST"},
		{TCPFlagPSH, "PSH"},
		{TCPFlagURG, "URG"},
		{TCPFlagSYN | TCPFlagACK, "SYN ACK"},
		{TCPFlagFIN | TCPFlagACK, "FIN ACK"},
		{TCPFlagPSH | TCPFlagACK, "PSH ACK"},
		{0x3F, "FIN SYN RST PSH ACK URG"}, // all flags set
		{0, "<none>"},
	}

	for _, tc := range tests {
		got := FlagsToString(tc.flags)
		if got != tc.want {
			t.Errorf("FlagsToString(0x%02x): want %q, got %q", tc.flags, tc.want, got)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// parseIPForChecksum Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestParseIPForChecksum_Valid(t *testing.T) {
	result := parseIPForChecksum("192.168.1.10")
	want := [4]byte{192, 168, 1, 10}
	if result != want {
		t.Errorf("want %v, got %v", want, result)
	}
}

func TestParseIPForChecksum_Invalid(t *testing.T) {
	zero := [4]byte{}
	tests := []string{
		"",
		"192.168",
		"not.an.ip.address",
		"256.0.0.1",
		"1.2.3.4.5",
	}
	for _, ip := range tests {
		got := parseIPForChecksum(ip)
		if got != zero {
			t.Errorf("parseIPForChecksum(%q): want %v, got %v", ip, zero, got)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Large Payload Edge Case
// ──────────────────────────────────────────────────────────────────────────────

func TestTCPRoundTrip_LargePayload(t *testing.T) {
	// 1460 bytes (typical MSS payload size)
	payload := make([]byte, 1460)
	for i := range payload {
		payload[i] = byte(i % 256)
	}

	original := &TCPSegment{
		SrcPort:    40000,
		DstPort:    80,
		SeqNum:     0xAAAAAAAA,
		AckNum:     0xBBBBBBBB,
		DataOffset: 5,
		Flags:      TCPFlagPSH | TCPFlagACK,
		Window:     65535,
		Payload:    payload,
	}

	data := original.ToBytes()
	parsed, err := TCPSegmentFromBytes(data)
	if err != nil {
		t.Fatalf("round-trip error: %v", err)
	}

	assertSegmentsEqual(t, original, parsed)
	if !bytes.Equal(parsed.Payload, payload) {
		t.Errorf("large payload mismatch after round-trip")
	}

	// Also verify checksum works with large payload
	segBytes := make([]byte, len(data))
	copy(segBytes, data)
	binary.BigEndian.PutUint16(segBytes[16:18], 0) // zero checksum field

	srcIP := "10.0.0.1"
	dstIP := "10.0.0.2"
	checksum := CalculateTCPChecksum(srcIP, dstIP, segBytes)
	binary.BigEndian.PutUint16(segBytes[16:18], checksum)

	if !ValidateTCPChecksum(srcIP, dstIP, segBytes) {
		t.Error("checksum validation failed for large payload segment")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Helper
// ──────────────────────────────────────────────────────────────────────────────

func assertSegmentsEqual(t *testing.T, want, got *TCPSegment) {
	t.Helper()
	if want.SrcPort != got.SrcPort {
		t.Errorf("SrcPort: want %d, got %d", want.SrcPort, got.SrcPort)
	}
	if want.DstPort != got.DstPort {
		t.Errorf("DstPort: want %d, got %d", want.DstPort, got.DstPort)
	}
	if want.SeqNum != got.SeqNum {
		t.Errorf("SeqNum: want %d, got %d", want.SeqNum, got.SeqNum)
	}
	if want.AckNum != got.AckNum {
		t.Errorf("AckNum: want %d, got %d", want.AckNum, got.AckNum)
	}
	if want.Flags != got.Flags {
		t.Errorf("Flags: want 0x%02x, got 0x%02x", want.Flags, got.Flags)
	}
	if want.Window != got.Window {
		t.Errorf("Window: want %d, got %d", want.Window, got.Window)
	}
	if want.Checksum != got.Checksum {
		t.Errorf("Checksum: want 0x%04x, got 0x%04x", want.Checksum, got.Checksum)
	}
	if want.UrgentPtr != got.UrgentPtr {
		t.Errorf("UrgentPtr: want %d, got %d", want.UrgentPtr, got.UrgentPtr)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// State Machine Tests
// ──────────────────────────────────────────────────────────────────────────────

// TestTCPStateMachine_ThreeWayHandshake simulates a complete active open + passive open.
func TestTCPStateMachine_ThreeWayHandshake(t *testing.T) {
	client := NewTCPSocket("192.168.1.10", 49152, nil, func(destIP string, segBytes []byte) {})
	server := NewTCPSocket("10.0.0.5", 80, nil, func(destIP string, segBytes []byte) {})

	if client.GetState() != StateClosed || server.GetState() != StateClosed {
		t.Fatal("initial state must be CLOSED")
	}

	// Server LISTEN
	if err := server.Listen(); err != nil {
		t.Fatalf("server listen: %v", err)
	}
	if server.GetState() != StateListen {
		t.Fatalf("server state after Listen: want LISTEN, got %s", server.GetState())
	}

	// Step 1: Client sends SYN (simulated by calling Connect's first half manually to avoid blocking)
	client.mu.Lock()
	client.remoteIP = "10.0.0.5"
	client.remotePort = 80
	client.seqNum = 1000
	client.connectedCh = make(chan error, 1)
	client.setState(StateSynSent)
	client.mu.Unlock()

	// Build and deliver SYN to server
	synSeg := &TCPSegment{SrcPort: 49152, DstPort: 80, SeqNum: 1000, Flags: TCPFlagSYN}
	server.HandleIncoming("192.168.1.10", synSeg)

	// Server should have spawned a child in SYN_RCVD
	server.mu.Lock()
	if len(server.pendingConns) != 1 {
		t.Fatalf("server should have 1 pending conn, got %d", len(server.pendingConns))
	}
	var child *TCPSocket
	for _, c := range server.pendingConns {
		child = c
		break
	}
	server.mu.Unlock()

	if child == nil {
		t.Fatal("child socket is nil")
	}
	if child.GetState() != StateSynRcvd {
		t.Fatalf("child state: want SYN_RCVD, got %s", child.GetState())
	}

	// Step 2: Server child sends SYN-ACK — simulate delivery to client
	// The child's seqNum was generateISN(); we read it.
	child.mu.Lock()
	serverISN := child.seqNum - 1 // seqNum already incremented by SYN
	child.mu.Unlock()

	client.mu.Lock()
	clientSeqAfterSyn := client.seqNum // should be 1001
	client.mu.Unlock()

	synAckSeg := &TCPSegment{SrcPort: 80, DstPort: 49152, SeqNum: serverISN, AckNum: clientSeqAfterSyn, Flags: TCPFlagSYN | TCPFlagACK}
	client.HandleIncoming("10.0.0.5", synAckSeg)

	if client.GetState() != StateEstablished {
		t.Fatalf("client state after SYN-ACK: want ESTABLISHED, got %s", client.GetState())
	}

	// Step 3: Client sends ACK — simulate delivery to server child
	ackSeg := &TCPSegment{SrcPort: 49152, DstPort: 80, SeqNum: clientSeqAfterSyn, AckNum: serverISN + 1, Flags: TCPFlagACK}
	child.HandleIncoming("192.168.1.10", ackSeg)

	if child.GetState() != StateEstablished {
		t.Fatalf("child state after ACK: want ESTABLISHED, got %s", child.GetState())
	}
	child.mu.Lock()
	unacked := len(child.unackedSegments)
	child.mu.Unlock()
	if unacked != 0 {
		t.Fatalf("SYN-ACK would be retransmitted after the handshake: %d unacked segments", unacked)
	}

	// Child should have been moved to acceptQueue
	select {
	case accepted := <-server.acceptQueue:
		if accepted != child {
			t.Fatal("accepted socket is not the child")
		}
	default:
		t.Fatal("expected child in acceptQueue")
	}
}

// TestTCPStateMachine_SendBeforeEstablished ensures data cannot be sent in SYN_SENT.
func TestTCPStateMachine_SendBeforeEstablished(t *testing.T) {
	client := NewTCPSocket("192.168.1.10", 49152, nil, func(destIP string, segBytes []byte) {})
	client.mu.Lock()
	client.remoteIP = "10.0.0.5"
	client.remotePort = 80
	client.setState(StateSynSent)
	client.mu.Unlock()

	if err := client.Send([]byte("data")); err == nil {
		t.Fatal("expected error sending data in SYN_SENT, got nil")
	}
}

// TestTCPStateMachine_ActiveClose simulates a 4-way teardown from ESTABLISHED.
func TestTCPStateMachine_ActiveClose(t *testing.T) {
	client := NewTCPSocket("192.168.1.10", 49152, nil, func(destIP string, segBytes []byte) {})
	client.mu.Lock()
	client.remoteIP = "10.0.0.5"
	client.remotePort = 80
	client.seqNum = 5000
	client.ackNum = 8000
	client.setState(StateEstablished)
	client.mu.Unlock()

	// Initiate active close in a goroutine (it blocks waiting for teardown)
	closed := make(chan error, 1)
	go func() {
		closed <- client.Close()
	}()

	// After Close(), client should be in FIN_WAIT_1
	// Give it a moment to send FIN and transition
	time.Sleep(50 * time.Millisecond)
	if client.GetState() != StateFinWait1 {
		t.Fatalf("client state after Close: want FIN_WAIT_1, got %s", client.GetState())
	}

	// Remote sends ACK for our FIN
	ackSeg := &TCPSegment{SrcPort: 80, DstPort: 49152, SeqNum: 8000, AckNum: 5001, Flags: TCPFlagACK}
	client.HandleIncoming("10.0.0.5", ackSeg)

	if client.GetState() != StateFinWait2 {
		t.Fatalf("client state after ACK-of-FIN: want FIN_WAIT_2, got %s", client.GetState())
	}

	// Remote sends FIN
	finSeg := &TCPSegment{SrcPort: 80, DstPort: 49152, SeqNum: 8000, AckNum: 5001, Flags: TCPFlagFIN}
	client.HandleIncoming("10.0.0.5", finSeg)

	if client.GetState() != StateTimeWait {
		t.Fatalf("client state after remote FIN: want TIME_WAIT, got %s", client.GetState())
	}

	// Wait for 2*MSL timer to expire (use short MSL for test)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close returned error: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("timeout waiting for active close to complete")
	}

	if client.GetState() != StateClosed {
		t.Fatalf("client final state: want CLOSED, got %s", client.GetState())
	}
}

// TestTCPStateMachine_PassiveClose simulates server-side passive close.
func TestTCPStateMachine_PassiveClose(t *testing.T) {
	server := NewTCPSocket("10.0.0.5", 80, nil, func(destIP string, segBytes []byte) {})
	server.mu.Lock()
	server.remoteIP = "192.168.1.10"
	server.remotePort = 49152
	server.seqNum = 2000
	server.ackNum = 3000
	server.setState(StateEstablished)
	server.mu.Unlock()

	// Remote sends FIN
	finSeg := &TCPSegment{SrcPort: 49152, DstPort: 80, SeqNum: 3000, AckNum: 2000, Flags: TCPFlagFIN}
	server.HandleIncoming("192.168.1.10", finSeg)

	if server.GetState() != StateCloseWait {
		t.Fatalf("server state after remote FIN: want CLOSE_WAIT, got %s", server.GetState())
	}

	// Server calls Close() to complete teardown
	closed := make(chan error, 1)
	go func() {
		closed <- server.Close()
	}()

	time.Sleep(50 * time.Millisecond)
	if server.GetState() != StateLastAck {
		t.Fatalf("server state after Close: want LAST_ACK, got %s", server.GetState())
	}

	// Remote sends final ACK
	ackSeg := &TCPSegment{SrcPort: 49152, DstPort: 80, SeqNum: 3001, AckNum: 2001, Flags: TCPFlagACK}
	server.HandleIncoming("192.168.1.10", ackSeg)

	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for passive close to complete")
	}

	if server.GetState() != StateClosed {
		t.Fatalf("server final state: want CLOSED, got %s", server.GetState())
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Receive Buffer / Reassembly Tests
// ──────────────────────────────────────────────────────────────────────────────

// TestTCPReceiveBuffer_InOrderReassembly tests basic in-order data delivery.
func TestTCPReceiveBuffer_InOrderReassembly(t *testing.T) {
	s := NewTCPSocket("10.0.0.5", 80, nil, func(destIP string, segBytes []byte) {})
	s.mu.Lock()
	s.nextExpected = 1000
	s.ackNum = 1000
	s.setState(StateEstablished)
	s.mu.Unlock()

	seg := &TCPSegment{SeqNum: 1000, Payload: []byte("hello")}
	s.HandleIncoming("192.168.1.10", seg)

	data, ok := s.Recv()
	if !ok {
		t.Fatal("expected data from Recv")
	}
	if string(data) != "hello" {
		t.Fatalf("payload mismatch: want %q, got %q", "hello", string(data))
	}
}

// TestTCPReceiveBuffer_OutOfOrderReassembly tests that out-of-order segments
// are buffered and delivered in order once the missing segment arrives.
func TestTCPReceiveBuffer_OutOfOrderReassembly(t *testing.T) {
	s := NewTCPSocket("10.0.0.5", 80, nil, func(destIP string, segBytes []byte) {})
	s.mu.Lock()
	s.nextExpected = 500
	s.ackNum = 500
	s.setState(StateEstablished)
	s.mu.Unlock()

	// Deliver second segment first (out-of-order) — starts right after first segment ends
	seg2 := &TCPSegment{SeqNum: 506, Payload: []byte("world")}
	s.HandleIncoming("192.168.1.10", seg2)

	// Recv should block because we don't have the first segment yet
	select {
	case <-s.readyChan:
		t.Fatal("should not have data before first segment arrives")
	case <-time.After(100 * time.Millisecond):
		// expected
	}

	// Now deliver the first segment
	seg1 := &TCPSegment{SeqNum: 500, Payload: []byte("hello ")}
	s.HandleIncoming("192.168.1.10", seg1)

	// Both should now be available in order (500 + 6 = 506, contiguous)
	data1, ok := s.Recv()
	if !ok {
		t.Fatal("expected first data chunk")
	}
	if string(data1) != "hello " {
		t.Fatalf("first chunk mismatch: want %q, got %q", "hello ", string(data1))
	}

	data2, ok := s.Recv()
	if !ok {
		t.Fatal("expected second data chunk")
	}
	if string(data2) != "world" {
		t.Fatalf("second chunk mismatch: want %q, got %q", "world", string(data2))
	}
}

// TestTCPReceiveBuffer_AckAfterReassembly verifies that an ACK is sent
// after reassembling contiguous data.
func TestTCPReceiveBuffer_AckAfterReassembly(t *testing.T) {
	var ackSeg *TCPSegment
	s := NewTCPSocket("10.0.0.5", 80, nil, func(destIP string, segBytes []byte) {
		seg, _ := TCPSegmentFromBytes(segBytes)
		ackSeg = seg
	})
	s.mu.Lock()
	s.nextExpected = 200
	s.ackNum = 200
	s.setState(StateEstablished)
	s.mu.Unlock()

	seg := &TCPSegment{SeqNum: 200, Payload: []byte("data")}
	s.HandleIncoming("192.168.1.10", seg)

	if ackSeg == nil {
		t.Fatal("expected ACK segment to be sent")
	}
	if !ackSeg.HasFlag(TCPFlagACK) {
		t.Fatalf("expected ACK flag, got %s", FlagsToString(ackSeg.Flags))
	}
	wantAckNum := uint32(204) // 200 + len("data")
	if ackSeg.AckNum != wantAckNum {
		t.Fatalf("ACK number: want %d, got %d", wantAckNum, ackSeg.AckNum)
	}
}
