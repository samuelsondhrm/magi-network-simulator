package layer3

import (
	"encoding/binary"
	"fmt"
)

// ICMP Types
const (
	ICMPTypeEchoReply    uint8 = 0
	ICMPTypeUnreachable  uint8 = 3
	ICMPTypeEchoRequest  uint8 = 8
	ICMPTypeTimeExceeded uint8 = 11
)

// ICMP Codes
const (
	ICMPCodeEchoReply      uint8 = 0
	ICMPCodeNetUnreachable uint8 = 0
	ICMPCodeEchoRequest    uint8 = 0
	ICMPCodeTTLExceeded    uint8 = 0
)

type ICMPMessage struct {
	Type     uint8
	Code     uint8
	Checksum uint16
	ID     uint16
	SeqNum uint16
	Payload []byte
}

// ICMPMessage to Bytes
func (m *ICMPMessage) ToBytes() []byte {
	buf := make([]byte, 8+len(m.Payload))

	buf[0] = m.Type
	buf[1] = m.Code

	binary.BigEndian.PutUint16(buf[2:4], 0)

	if m.Type == ICMPTypeEchoRequest || m.Type == ICMPTypeEchoReply {
		binary.BigEndian.PutUint16(buf[4:6], m.ID)
		binary.BigEndian.PutUint16(buf[6:8], m.SeqNum)
	} else {
		binary.BigEndian.PutUint32(buf[4:8], 0)
	}

	copy(buf[8:], m.Payload)

	checksum := m.Checksum
	if checksum == 0 {
		checksum = CalculateIPv4Checksum(buf)
	}
	binary.BigEndian.PutUint16(buf[2:4], checksum)

	return buf
}

// Bytes to ICMPMessage
func ICMPMessageFromBytes(data []byte) (*ICMPMessage, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("icmp: message too short (%d bytes, minimum 8)", len(data))
	}

	msg := &ICMPMessage{
		Type:     data[0],
		Code:     data[1],
		Checksum: binary.BigEndian.Uint16(data[2:4]),
	}

	if msg.Type == ICMPTypeEchoRequest || msg.Type == ICMPTypeEchoReply {
		msg.ID = binary.BigEndian.Uint16(data[4:6])
		msg.SeqNum = binary.BigEndian.Uint16(data[6:8])
	}

	if len(data) > 8 {
		msg.Payload = make([]byte, len(data)-8)
		copy(msg.Payload, data[8:])
	}

	return msg, nil
}

func extractErrorPayload(origIPPacketBytes []byte) []byte {
	if len(origIPPacketBytes) == 0 {
		return nil
	}

	ihl := origIPPacketBytes[0] & 0x0F
	headerLen := int(ihl) * 4

	targetLen := headerLen + 8
	if len(origIPPacketBytes) < targetLen {
		targetLen = len(origIPPacketBytes)
	}

	payload := make([]byte, targetLen)
	copy(payload, origIPPacketBytes[:targetLen])

	return payload
}

// ICMP Time Exceeded message
func NewTimeExceeded(origIPPacketBytes []byte) *ICMPMessage {
	return &ICMPMessage{
		Type:    ICMPTypeTimeExceeded,
		Code:    ICMPCodeTTLExceeded,
		Payload: extractErrorPayload(origIPPacketBytes),
	}
}

// ICMP Destination Net Unreachable message
func NewUnreachable(origIPPacketBytes []byte) *ICMPMessage {
	return &ICMPMessage{
		Type:    ICMPTypeUnreachable,
		Code:    ICMPCodeNetUnreachable,
		Payload: extractErrorPayload(origIPPacketBytes),
	}
}

// ICMP Echo Request message
func NewEchoRequest(id, seq uint16, payload []byte) *ICMPMessage {
	payloadCopy := make([]byte, len(payload))
	copy(payloadCopy, payload)

	return &ICMPMessage{
		Type:    ICMPTypeEchoRequest,
		Code:    ICMPCodeEchoRequest,
		ID:      id,
		SeqNum:  seq,
		Payload: payloadCopy,
	}
}

// ICMP Echo Reply message
func NewEchoReply(id, seq uint16, payload []byte) *ICMPMessage {
	payloadCopy := make([]byte, len(payload))
	copy(payloadCopy, payload)

	return &ICMPMessage{
		Type:    ICMPTypeEchoReply,
		Code:    ICMPCodeEchoReply,
		ID:      id,
		SeqNum:  seq,
		Payload: payloadCopy,
	}
}
