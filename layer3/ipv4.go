package layer3

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

// IPPacket represents an IPv4 packet header and payload.
// Note: We include ID and FlagsFragOffset to match standard 20-byte IPv4 headers,
// even though they might not be heavily used in this specific assignment.
type IPPacket struct {
	VersionIHL      uint8
	TOS             uint8
	TotalLen        uint16
	ID              uint16
	FlagsFragOffset uint16
	TTL             uint8
	Protocol        uint8 // 1: ICMP, 6: TCP, 17: UDP
	Checksum        uint16
	SourceIP        string
	DestIP          string
	Payload         []byte
}

// ToBytes serializes the IPPacket into a raw byte slice.
// Calculates the checksum if it is 0.
func (p *IPPacket) ToBytes() []byte {
	buf := make([]byte, 20+len(p.Payload))

	buf[0] = p.VersionIHL
	buf[1] = p.TOS
	// Auto-calculate TotalLen if it's 0
	if p.TotalLen == 0 {
		p.TotalLen = uint16(20 + len(p.Payload))
	}

	binary.BigEndian.PutUint16(buf[2:4], p.TotalLen)
	binary.BigEndian.PutUint16(buf[4:6], p.ID)
	binary.BigEndian.PutUint16(buf[6:8], p.FlagsFragOffset)
	buf[8] = p.TTL
	buf[9] = p.Protocol
	
	// Temporarily write checksum as 0 to calculate it
	binary.BigEndian.PutUint16(buf[10:12], 0)

	srcIP, _ := parseIP(p.SourceIP)
	copy(buf[12:16], srcIP)

	dstIP, _ := parseIP(p.DestIP)
	copy(buf[16:20], dstIP)

	// Calculate checksum if it's currently set to 0 and we want to auto-calculate it,
	// or we can just calculate it every time.
	// Actually, the spec says "Hitung dan validasi Header Checksum IPv4".
	checksum := p.Checksum
	if checksum == 0 {
		checksum = CalculateIPv4Checksum(buf[:20])
	}
	binary.BigEndian.PutUint16(buf[10:12], checksum)

	// Append payload
	copy(buf[20:], p.Payload)

	return buf
}

// IPPacketFromBytes deserializes a raw byte slice into an IPPacket.
func IPPacketFromBytes(data []byte) (*IPPacket, error) {
	if len(data) < 20 {
		return nil, fmt.Errorf("ipv4: packet too short (%d bytes, minimum 20)", len(data))
	}

	ihl := data[0] & 0x0F
	headerLen := int(ihl) * 4
	if len(data) < headerLen {
		return nil, fmt.Errorf("ipv4: packet length (%d) is less than IHL header length (%d)", len(data), headerLen)
	}

	packet := &IPPacket{
		VersionIHL:      data[0],
		TOS:             data[1],
		TotalLen:        binary.BigEndian.Uint16(data[2:4]),
		ID:              binary.BigEndian.Uint16(data[4:6]),
		FlagsFragOffset: binary.BigEndian.Uint16(data[6:8]),
		TTL:             data[8],
		Protocol:        data[9],
		Checksum:        binary.BigEndian.Uint16(data[10:12]),
		SourceIP:        formatIP(data[12:16]),
		DestIP:          formatIP(data[16:20]),
	}

	// Payload is everything after the header
	if len(data) > headerLen {
		packet.Payload = make([]byte, len(data)-headerLen)
		copy(packet.Payload, data[headerLen:])
	}

	return packet, nil
}

// CalculateIPv4Checksum calculates the 16-bit one's complement of the one's complement sum
// of the IPv4 header.
func CalculateIPv4Checksum(header []byte) uint16 {
	var sum uint32

	// Sum 16-bit words
	for i := 0; i < len(header)-1; i += 2 {
		// Skip the checksum field itself (bytes 10 and 11) if it's in the data, 
		// but usually the caller sets those bytes to 0 before calling.
		word := uint32(header[i])<<8 | uint32(header[i+1])
		sum += word
	}

	// If header length is odd (shouldn't happen for valid IPv4 header, but just in case)
	if len(header)%2 != 0 {
		sum += uint32(header[len(header)-1]) << 8
	}

	// Add carry
	for (sum >> 16) > 0 {
		sum = (sum & 0xFFFF) + (sum >> 16)
	}

	// One's complement
	return ^uint16(sum)
}

// parseIP converts an IPv4 address string (e.g. "192.168.1.1") to a 4-byte slice.
func parseIP(ip string) ([]byte, error) {
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return nil, fmt.Errorf("ipv4: invalid IP format '%s'", ip)
	}

	var result = make([]byte, 4)
	for i, part := range parts {
		// handle CIDR notation if accidentally passed, e.g. "192.168.1.1/24"
		if strings.Contains(part, "/") {
			part = strings.Split(part, "/")[0]
		}
		
		val, err := strconv.Atoi(part)
		if err != nil || val < 0 || val > 255 {
			return nil, fmt.Errorf("ipv4: invalid IP octet '%s'", part)
		}
		result[i] = byte(val)
	}

	return result, nil
}

// formatIP converts a 4-byte slice to an IPv4 address string.
func formatIP(b []byte) string {
	if len(b) < 4 {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], b[3])
}
