package layer4

import (
	"bytes"
	"encoding/binary"
	"testing"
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
