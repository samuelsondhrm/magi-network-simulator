package layer2

import (
	"encoding/binary"
	"fmt"
	"strings"
)

const (
	// Tipe protokol yang dibawa oleh frame ethernet
	EtherTypeIPv4 uint16 = 0x0800
	EtherTypeARP  uint16 = 0x0806

	// VLANTPID akan memberikan tanda bahwa frame ini membawa VLAN Tag
	VLANTPID uint16 = 0x8100

	// Ukuran minimal Ethernet frame (tanpa VLAN tag)
	// DstMAC(6) + SrcMAC(6) + EtherType(2) = 14 bytes
	ethHeaderLen = 14

	// Ukuran Ethernet frame dengan VLAN tag
	// DstMAC(6) + SrcMAC(6) + TPID(2) + TCI(2) + EtherType(2) = 18 bytes
	ethVLANHeaderLen = 18

	// VLAN ID maksimum (12-bit field)
	maxVLANID = 4095
)

// Format Ethernet frame tanpa VLAN tag
// DstMAC(6B) | SrcMAC(6B) | EtherType(2B) | Payload(variable)

// Format Ethernet frame dengan VLAN tag
// DstMAC(6B) | SrcMAC(6B) | TPID(2B)=0x8100 | TCI(2B) | EtherType(2B) | Payload(variable)
type EthernetFrame struct {
	DstMAC    string // destination MAC, format "xx:xx:xx:xx:xx:xx"
	SrcMAC    string // source MAC, format "xx:xx:xx:xx:xx:xx"
	VLANID    int    // 0 = no VLAN tag; 1–4095 = 802.1Q tagged frame
	EtherType uint16 // 0x0800 = IPv4, 0x0806 = ARP, etc.
	Payload   []byte // upper-layer data (IP packet, ARP message, etc.)
}

func (f *EthernetFrame) ToBytes() []byte {
	headerSize := ethHeaderLen
	if f.VLANID > 0 {
		headerSize = ethVLANHeaderLen
	}
	buf := make([]byte, 0, headerSize+len(f.Payload))

	
	dstMAC, _ := parseMAC(f.DstMAC)
	buf = append(buf, dstMAC[:]...)

	srcMAC, _ := parseMAC(f.SrcMAC)
	buf = append(buf, srcMAC[:]...)

	if f.VLANID > 0 {
		tpid := make([]byte, 2)
		binary.BigEndian.PutUint16(tpid, VLANTPID)
		buf = append(buf, tpid...)
		tci := uint16(f.VLANID & 0x0FFF)
		buf = append(buf, byte(tci>>8), byte(tci))
	}

	buf = append(buf, byte(f.EtherType>>8), byte(f.EtherType))

	buf = append(buf, f.Payload...)

	return buf
}

func EthernetFrameFromBytes(data []byte) (*EthernetFrame, error) {
	if len(data) < ethHeaderLen {
		return nil, fmt.Errorf("ethernet: frame too short (%d bytes, minimum %d)", len(data), ethHeaderLen)
	}

	frame := &EthernetFrame{}

	var dstMAC [6]byte
	copy(dstMAC[:], data[0:6])
	frame.DstMAC = formatMAC(dstMAC)

	var srcMAC [6]byte
	copy(srcMAC[:], data[6:12])
	frame.SrcMAC = formatMAC(srcMAC)

	typeOrTPID := binary.BigEndian.Uint16(data[12:14])

	offset := 14

	if typeOrTPID == VLANTPID {
		if len(data) < ethVLANHeaderLen {
			return nil, fmt.Errorf("ethernet: VLAN-tagged frame too short (%d bytes, minimum %d)", len(data), ethVLANHeaderLen)
		}
		tci := binary.BigEndian.Uint16(data[14:16])
		frame.VLANID = int(tci & 0x0FFF)

		frame.EtherType = binary.BigEndian.Uint16(data[16:18])
		offset = 18
	} else {
		frame.VLANID = 0
		frame.EtherType = typeOrTPID
	}
	if offset < len(data) {
		frame.Payload = make([]byte, len(data)-offset)
		copy(frame.Payload, data[offset:])
	}

	return frame, nil
}

func parseMAC(mac string) ([6]byte, error) {
	var result [6]byte

	parts := strings.Split(mac, ":")
	if len(parts) != 6 {
		return result, fmt.Errorf("ethernet: invalid MAC format '%s' (expected 6 colon-separated octets)", mac)
	}

	for i, part := range parts {
		if len(part) != 2 {
			return result, fmt.Errorf("ethernet: invalid MAC octet '%s' at position %d", part, i)
		}
		b, err := hexToByte(part)
		if err != nil {
			return result, fmt.Errorf("ethernet: invalid MAC octet '%s' at position %d: %w", part, i, err)
		}
		result[i] = b
	}

	return result, nil
}

func formatMAC(b [6]byte) string {
	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x",
		b[0], b[1], b[2], b[3], b[4], b[5])
}

func hexToByte(s string) (byte, error) {
	if len(s) != 2 {
		return 0, fmt.Errorf("expected 2 hex chars, got %d", len(s))
	}

	high, err := hexDigit(s[0])
	if err != nil {
		return 0, err
	}
	low, err := hexDigit(s[1])
	if err != nil {
		return 0, err
	}

	return (high << 4) | low, nil
}

func hexDigit(c byte) (byte, error) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', nil
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, nil
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, nil
	default:
		return 0, fmt.Errorf("invalid hex character: %c", c)
	}
}
