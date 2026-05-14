package layer4

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"

	"magi/core"
)

// ──────────────────────────────────────────────────────────────────────────────
// TCP Flag Constants (RFC 793)
// ──────────────────────────────────────────────────────────────────────────────

const (
	TCPFlagFIN uint8 = 0x01
	TCPFlagSYN uint8 = 0x02
	TCPFlagRST uint8 = 0x04
	TCPFlagPSH uint8 = 0x08
	TCPFlagACK uint8 = 0x10
	TCPFlagURG uint8 = 0x20
)

const tcpMinHeaderLen = 20

// ──────────────────────────────────────────────────────────────────────────────
// TCPSegment
// ──────────────────────────────────────────────────────────────────────────────

// TCPSegment represents a single TCP segment as defined in RFC 793.
// The struct covers the full 20-byte TCP header (no options) plus a variable-length payload.
type TCPSegment struct {
	SrcPort uint16
	DstPort uint16
	SeqNum  uint32
	AckNum  uint32
	DataOffset uint8
	Flags      uint8
	Window     uint16
	Checksum   uint16
	UrgentPtr  uint16
	Payload    []byte
}

// ──────────────────────────────────────────────────────────────────────────────
// Serialization — implements core.Packet
// ──────────────────────────────────────────────────────────────────────────────

// ToBytes serializes the TCPSegment into its wire-format byte representation.
//
// Header layout (20 bytes, big-endian):
//
//	 0-1   Source Port
//	 2-3   Destination Port
//	 4-7   Sequence Number
//	 8-11  Acknowledgment Number
//	12     Data Offset (4 bits) | Reserved (4 bits)
//	13     Flags
//	14-15  Window Size
//	16-17  Checksum
//	18-19  Urgent Pointer
//	20+    Payload
//
// DataOffset is auto-set to 5 (20 bytes) if the caller left it as 0.
func (s *TCPSegment) ToBytes() []byte {
	offset := s.DataOffset
	if offset == 0 {
		offset = 5
	}
	headerLen := int(offset) * 4

	buf := make([]byte, headerLen+len(s.Payload))

	binary.BigEndian.PutUint16(buf[0:2], s.SrcPort)
	binary.BigEndian.PutUint16(buf[2:4], s.DstPort)
	binary.BigEndian.PutUint32(buf[4:8], s.SeqNum)
	binary.BigEndian.PutUint32(buf[8:12], s.AckNum)

	// Byte 12: DataOffset in upper 4 bits, reserved lower 4 bits = 0
	buf[12] = offset << 4

	// Byte 13: Flags
	buf[13] = s.Flags

	binary.BigEndian.PutUint16(buf[14:16], s.Window)
	binary.BigEndian.PutUint16(buf[16:18], s.Checksum)
	binary.BigEndian.PutUint16(buf[18:20], s.UrgentPtr)

	// Payload starts after the header
	if len(s.Payload) > 0 {
		copy(buf[headerLen:], s.Payload)
	}

	return buf
}

// Compile-time check: TCPSegment must satisfy core.Packet.
var _ core.Packet = (*TCPSegment)(nil)

// ──────────────────────────────────────────────────────────────────────────────
// Deserialization
// ──────────────────────────────────────────────────────────────────────────────

// TCPSegmentFromBytes parses a raw byte slice into a TCPSegment.
// Returns an error if the data is shorter than the minimum 20-byte TCP header,
// or if the DataOffset indicates a header longer than the available data.
func TCPSegmentFromBytes(data []byte) (*TCPSegment, error) {
	if len(data) < tcpMinHeaderLen {
		return nil, fmt.Errorf("tcp: segment too short (%d bytes, minimum %d)", len(data), tcpMinHeaderLen)
	}

	seg := &TCPSegment{
		SrcPort:    binary.BigEndian.Uint16(data[0:2]),
		DstPort:    binary.BigEndian.Uint16(data[2:4]),
		SeqNum:     binary.BigEndian.Uint32(data[4:8]),
		AckNum:     binary.BigEndian.Uint32(data[8:12]),
		DataOffset: data[12] >> 4,
		Flags:      data[13],
		Window:     binary.BigEndian.Uint16(data[14:16]),
		Checksum:   binary.BigEndian.Uint16(data[16:18]),
		UrgentPtr:  binary.BigEndian.Uint16(data[18:20]),
	}

	headerLen := int(seg.DataOffset) * 4
	if headerLen < tcpMinHeaderLen {
		return nil, fmt.Errorf("tcp: invalid data offset %d (header length %d < %d)", seg.DataOffset, headerLen, tcpMinHeaderLen)
	}
	if len(data) < headerLen {
		return nil, fmt.Errorf("tcp: data length %d is less than header length %d", len(data), headerLen)
	}

	if len(data) > headerLen {
		seg.Payload = make([]byte, len(data)-headerLen)
		copy(seg.Payload, data[headerLen:])
	}

	return seg, nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Pseudo-Header Checksum (RFC 793)
// ──────────────────────────────────────────────────────────────────────────────

// CalculateTCPChecksum computes the TCP checksum over the pseudo-header and the full TCP segment. 
// The caller should set the Checksum field in the segment to 0 before serializing (or pass segmentBytes with bytes 16-17 zeroed).
// 
// Pseudo-header (12 bytes):
//	Source IP Address       (4 bytes)
//	Destination IP Address  (4 bytes)
//	Zero                    (1 byte)
//	Protocol = 6            (1 byte)
//	TCP Segment Length      (2 bytes)
func CalculateTCPChecksum(srcIP, dstIP string, segmentBytes []byte) uint16 {
	src := parseIPForChecksum(srcIP)
	dst := parseIPForChecksum(dstIP)

	pseudoLen := len(segmentBytes)

	buf := make([]byte, 12+pseudoLen)
	copy(buf[0:4], src[:])
	copy(buf[4:8], dst[:])
	buf[8] = 0
	buf[9] = core.ProtocolTCP
	binary.BigEndian.PutUint16(buf[10:12], uint16(pseudoLen))
	copy(buf[12:], segmentBytes)

	return onesComplementChecksum(buf)
}

// ValidateTCPChecksum verifies a received TCP segment's checksum.
// Returns true if the checksum is valid
func ValidateTCPChecksum(srcIP, dstIP string, segmentBytes []byte) bool {
	src := parseIPForChecksum(srcIP)
	dst := parseIPForChecksum(dstIP)

	pseudoLen := len(segmentBytes)

	buf := make([]byte, 12+pseudoLen)
	copy(buf[0:4], src[:])
	copy(buf[4:8], dst[:])
	buf[8] = 0
	buf[9] = core.ProtocolTCP
	binary.BigEndian.PutUint16(buf[10:12], uint16(pseudoLen))
	copy(buf[12:], segmentBytes)

	return onesComplementChecksum(buf) == 0
}

// onesComplementChecksum computes the 16-bit one's complement of the one's complement sum, identical to the IPv4 header checksum algorithm.
func onesComplementChecksum(data []byte) uint16 {
	var sum uint32

	for i := 0; i < len(data)-1; i += 2 {
		sum += uint32(data[i])<<8 | uint32(data[i+1])
	}

	if len(data)%2 != 0 {
		sum += uint32(data[len(data)-1]) << 8
	}

	for (sum >> 16) > 0 {
		sum = (sum & 0xFFFF) + (sum >> 16)
	}

	return ^uint16(sum)
}

// ──────────────────────────────────────────────────────────────────────────────
// Helpers
// ──────────────────────────────────────────────────────────────────────────────

// FlagsToString returns a human-readable representation of TCP flags.
//
//	FlagsToString(TCPFlagSYN | TCPFlagACK) → "SYN ACK"
//	FlagsToString(TCPFlagFIN)              → "FIN"
func FlagsToString(flags uint8) string {
	names := []struct {
		flag uint8
		name string
	}{
		{TCPFlagFIN, "FIN"},
		{TCPFlagSYN, "SYN"},
		{TCPFlagRST, "RST"},
		{TCPFlagPSH, "PSH"},
		{TCPFlagACK, "ACK"},
		{TCPFlagURG, "URG"},
	}

	var parts []string
	for _, n := range names {
		if flags&n.flag != 0 {
			parts = append(parts, n.name)
		}
	}
	if len(parts) == 0 {
		return "<none>"
	}
	return strings.Join(parts, " ")
}

// parseIPForChecksum converts an IPv4 dotted-decimal string to a 4-byte array for pseudo-header construction.
func parseIPForChecksum(ip string) [4]byte {
	var result [4]byte
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return result
	}
	for i, part := range parts {
		val, err := strconv.Atoi(part)
		if err != nil || val < 0 || val > 255 {
			return [4]byte{}
		}
		result[i] = byte(val)
	}
	return result
}

// HasFlag returns true if the given flag bit is set in the segment.
func (s *TCPSegment) HasFlag(flag uint8) bool {
	return s.Flags&flag != 0
}
