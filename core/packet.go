package core

// Protocol numbers for the IP header Protocol field (RFC 790).
const (
	ProtocolICMP uint8 = 1
	ProtocolTCP  uint8 = 6
	ProtocolUDP  uint8 = 17
)

// Packet is the base interface for all protocol data units (PDUs) across
// every OSI layer in the Magi simulator. Every concrete frame/packet/segment
// type MUST implement this interface.
//
// Examples of concrete types that implement Packet:
//   - layer2.EthernetFrame
//   - layer3.IPPacket
//   - layer4.TCPSegment
//   - layer4.UDPDatagram
//
// Deserialization (FromBytes) is intentionally NOT part of this interface
// because each layer requires a different concrete return type.
// Each layer defines its own standalone function instead:
//
//	layer2.EthernetFrameFromBytes(data []byte) (*EthernetFrame, error)
//	layer3.IPPacketFromBytes(data []byte)      (*IPPacket, error)
//	layer4.TCPSegmentFromBytes(data []byte)    (*TCPSegment, error)
type Packet interface {
	// ToBytes serializes the PDU into a byte slice suitable for
	// transmission over a Link or encapsulation as a higher-layer payload.
	ToBytes() []byte
}

// IncomingUDP represents a received UDP datagram that has been dispatched
// to a handler. Defined in core to avoid circular imports between layer3
// (host dispatch) and layer7 (MagiSocket consumption).
type IncomingUDP struct {
	SrcIP   string
	SrcPort uint16
	Data    []byte
}
