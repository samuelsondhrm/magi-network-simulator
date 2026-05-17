package layer4

import (
	"bytes"
	"testing"
)

// ──────────────────────────────────────────────────────────────────────────────
// UDPDatagram Round-trip Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestUDPDatagramRoundTrip_NoPayload(t *testing.T) {
	original := &UDPDatagram{
		SrcPort:  12345,
		DstPort:  53,
		Checksum: 0,
		Payload:  nil,
	}

	data := original.ToBytes()
	parsed, err := UDPDatagramFromBytes(data)
	if err != nil {
		t.Fatalf("round-trip error: %v", err)
	}

	if parsed.SrcPort != original.SrcPort {
		t.Errorf("SrcPort: want %d, got %d", original.SrcPort, parsed.SrcPort)
	}
	if parsed.DstPort != original.DstPort {
		t.Errorf("DstPort: want %d, got %d", original.DstPort, parsed.DstPort)
	}
	if parsed.Length != 8 {
		t.Errorf("Length: want 8, got %d", parsed.Length)
	}
	if len(parsed.Payload) != 0 {
		t.Errorf("expected empty payload, got %d bytes", len(parsed.Payload))
	}
}

func TestUDPDatagramRoundTrip_WithPayload(t *testing.T) {
	payload := []byte("Hello, UDP!")
	original := &UDPDatagram{
		SrcPort:  8080,
		DstPort:  67,
		Checksum: 0,
		Payload:  payload,
	}

	data := original.ToBytes()
	parsed, err := UDPDatagramFromBytes(data)
	if err != nil {
		t.Fatalf("round-trip error: %v", err)
	}

	if parsed.Length != uint16(8+len(payload)) {
		t.Errorf("Length: want %d, got %d", 8+len(payload), parsed.Length)
	}
	if !bytes.Equal(parsed.Payload, payload) {
		t.Errorf("payload mismatch: want %q, got %q", payload, parsed.Payload)
	}
}

func TestUDPDatagramFromBytes_TooShort(t *testing.T) {
	_, err := UDPDatagramFromBytes([]byte{0x00, 0x35, 0x00})
	if err == nil {
		t.Fatal("expected error for short data, got nil")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// UDP Checksum Tests (Pseudo-Header)
// ──────────────────────────────────────────────────────────────────────────────

func TestUDPChecksum_KnownGood(t *testing.T) {
	d := &UDPDatagram{
		SrcPort:  12345,
		DstPort:  53,
		Payload:  []byte("DNS query"),
	}
	// ToBytes sets Length automatically
	_ = d.ToBytes()

	srcIP := "192.168.1.10"
	dstIP := "8.8.8.8"

	checksum := CalculateUDPChecksum(srcIP, dstIP, d)
	if checksum == 0 {
		t.Fatal("checksum should not be zero for a non-trivial datagram")
	}

	// Verify by recalculating with checksum in place (should yield 0xFFFF → ~0 = 0)
	d.Checksum = checksum
	data := d.ToBytes()
	// We need to verify using the same algorithm but with checksum included.
	// CalculateUDPChecksum zeros the checksum field before computing, so we
	// need a manual validation: rebuild pseudo-header with the checksum field intact.
	if !validateUDPChecksumManual(srcIP, dstIP, data) {
		t.Errorf("checksum validation failed for known-good datagram (checksum=0x%04x)", checksum)
	}
}

func TestUDPChecksum_BitFlipDetection(t *testing.T) {
	d := &UDPDatagram{
		SrcPort:  5000,
		DstPort:  6000,
		Payload:  []byte("test payload for udp"),
	}
	_ = d.ToBytes()

	srcIP := "10.0.0.1"
	dstIP := "10.0.0.2"

	checksum := CalculateUDPChecksum(srcIP, dstIP, d)
	if checksum == 0 {
		t.Fatal("checksum should not be zero")
	}

	// Validate correct checksum
	d.Checksum = checksum
	data := d.ToBytes()
	if !validateUDPChecksumManual(srcIP, dstIP, data) {
		t.Fatal("checksum should be valid before corruption")
	}

	// Corrupt one byte
	data[10] ^= 0x01
	if validateUDPChecksumManual(srcIP, dstIP, data) {
		t.Error("corrupted datagram should fail checksum validation")
	}
}

func TestUDPChecksum_OddLengthPayload(t *testing.T) {
	d := &UDPDatagram{
		SrcPort:  7000,
		DstPort:  8000,
		Payload:  []byte("ABC"), // 3 bytes — odd length
	}
	_ = d.ToBytes()

	srcIP := "172.16.0.1"
	dstIP := "172.16.0.2"

	checksum := CalculateUDPChecksum(srcIP, dstIP, d)
	d.Checksum = checksum
	data := d.ToBytes()
	if !validateUDPChecksumManual(srcIP, dstIP, data) {
		t.Error("odd-length payload checksum validation failed")
	}
}

// validateUDPChecksumManual computes the one's complement sum over the
// pseudo-header + UDP header + payload, with the checksum field left as-is.
// For a valid checksum, the final 16-bit sum should be 0xFFFF → one's complement = 0x0000.
func validateUDPChecksumManual(srcIP, dstIP string, udpBytes []byte) bool {
	src, _ := ipToBytes(srcIP)
	dst, _ := ipToBytes(dstIP)

	var sum uint32

	// Pseudo-header
	sum += uint32(src[0])<<8 | uint32(src[1])
	sum += uint32(src[2])<<8 | uint32(src[3])
	sum += uint32(dst[0])<<8 | uint32(dst[1])
	sum += uint32(dst[2])<<8 | uint32(dst[3])
	sum += 17 // protocol
	sum += uint32(len(udpBytes))

	// UDP bytes (header + payload, checksum field included)
	for i := 0; i < len(udpBytes)-1; i += 2 {
		sum += uint32(udpBytes[i])<<8 | uint32(udpBytes[i+1])
	}
	if len(udpBytes)%2 != 0 {
		sum += uint32(udpBytes[len(udpBytes)-1]) << 8
	}

	for sum > 0xFFFF {
		sum = (sum & 0xFFFF) + (sum >> 16)
	}

	return ^uint16(sum) == 0
}

// Note: ipToBytes from udp.go is available in the same package (layer4).
