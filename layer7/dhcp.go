package layer7

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"magi/core"
	"magi/layer3"
	"math/bits"
	"sync"
	"time"
	"strings"
)

// DHCP Message Types
const (
	DHCPDiscover uint8 = 1
	DHCPOffer    uint8 = 2
	DHCPRequest  uint8 = 3
	DHCPAck      uint8 = 4
)

// DHCPMessage represents the custom DHCP message structure for the simulator.
type DHCPMessage struct {
	MessageType uint8
	XID         uint32 // transaction ID
	ClientMAC   string // format "xx:xx:xx:xx:xx:xx"
	OfferedIP   string // format "a.b.c.d"
	SubnetMask  string // format "a.b.c.d"
	Gateway     string // format "a.b.c.d"
	DNS         string // format "a.b.c.d"
	LeaseTime   int
}

// ToBytes serialises the DHCP message into a 31-byte binary format.
// [0:1] MessageType
// [1:5] XID
// [5:11] ClientMAC
// [11:15] OfferedIP
// [15:19] SubnetMask
// [19:23] Gateway
// [23:27] DNS
// [27:31] LeaseTime
func (m *DHCPMessage) ToBytes() []byte {
	buf := make([]byte, 31)

	buf[0] = m.MessageType
	binary.BigEndian.PutUint32(buf[1:5], m.XID)

	mac, _ := parseMAC(m.ClientMAC)
	copy(buf[5:11], mac[:])

	ipOff, _ := parseIPv4(m.OfferedIP)
	copy(buf[11:15], ipOff[:])

	ipSub, _ := parseIPv4(m.SubnetMask)
	copy(buf[15:19], ipSub[:])

	ipGw, _ := parseIPv4(m.Gateway)
	copy(buf[19:23], ipGw[:])

	ipDns, _ := parseIPv4(m.DNS)
	copy(buf[23:27], ipDns[:])

	binary.BigEndian.PutUint32(buf[27:31], uint32(m.LeaseTime))

	return buf
}

// DHCPMessageFromBytes deserialises a 31-byte wire format into a DHCPMessage.
func DHCPMessageFromBytes(data []byte) (*DHCPMessage, error) {
	if len(data) < 31 {
		return nil, fmt.Errorf("dhcp: payload too short (%d bytes, need 31)", len(data))
	}

	m := &DHCPMessage{}
	m.MessageType = data[0]
	m.XID = binary.BigEndian.Uint32(data[1:5])

	var mac [6]byte
	copy(mac[:], data[5:11])
	m.ClientMAC = formatMAC(mac)

	m.OfferedIP = formatIPv4(data[11:15])
	m.SubnetMask = formatIPv4(data[15:19])
	m.Gateway = formatIPv4(data[19:23])
	m.DNS = formatIPv4(data[23:27])

	m.LeaseTime = int(binary.BigEndian.Uint32(data[27:31]))

	return m, nil
}

// DHCPServer implements a simple DHCP server over MagiSocket UDP.
type DHCPServer struct {
	host    core.Node
	pool    []string
	leases  map[string]string // MAC -> allocated IP
	socket  *MagiSocket
	running bool
	mu      sync.Mutex
}

// NewDHCPServer creates a new DHCP Server instance.
func NewDHCPServer(host core.Node, ipPool []string) *DHCPServer {
	return &DHCPServer{
		host:   host,
		pool:   ipPool,
		leases: make(map[string]string),
	}
}

// Start binds UDP port 67 and spawns a goroutine to handle incoming messages.
func (s *DHCPServer) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		return
	}

	var err error
	s.socket, err = NewSocket(s.host, AF_INET, SOCK_DGRAM)
	if err != nil {
		fmt.Printf("dhcp_server: failed to create socket: %v\n", err)
		return
	}

	err = s.socket.Bind("0.0.0.0", 67)
	if err != nil {
		fmt.Printf("dhcp_server: failed to bind port 67: %v\n", err)
		return
	}

	s.running = true
	go s.serve()
}

// Stop shuts down the DHCP server, closing the underlying socket.
func (s *DHCPServer) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running {
		return
	}
	s.running = false
	if s.socket != nil {
		s.socket.Close()
	}
}

func (s *DHCPServer) serve() {
	for {
		data, srcIP, srcPort, err := s.socket.RecvFrom(0)
		if err != nil {
			// Socket closed — exit gracefully
			return
		}

		msg, err := DHCPMessageFromBytes(data)
		if err != nil {
			fmt.Printf("dhcp_server: failed to parse message: %v\n", err)
			continue
		}

		switch msg.MessageType {
		case DHCPDiscover:
			s.handleDiscover(msg, srcIP, srcPort)
		case DHCPRequest:
			s.handleRequest(msg, srcIP, srcPort)
		}
	}
}

func (s *DHCPServer) handleDiscover(msg *DHCPMessage, srcIP string, srcPort int) {
	s.mu.Lock()
	offeredIP := ""
	if existingIP, ok := s.leases[msg.ClientMAC]; ok {
		offeredIP = existingIP
	} else {
		for _, ip := range s.pool {
			inUse := false
			for _, usedIP := range s.leases {
				if ip == usedIP {
					inUse = true
					break
				}
			}
			if !inUse {
				offeredIP = ip
				break
			}
		}
	}
	s.mu.Unlock()

	if offeredIP == "" {
		fmt.Printf("dhcp_server: no IPs available in pool\n")
		return
	}

	serverIP := s.host.GetMeta()["ip_address"]
	if idx := strings.Index(serverIP, "/"); idx != -1 {
		serverIP = serverIP[:idx]
	}
	if serverIP == "" {
		serverIP = "0.0.0.0"
	}
	gateway := s.host.GetMeta()["default_gateway"]
	if gateway == "" {
		gateway = serverIP
	}

	offer := &DHCPMessage{
		MessageType: DHCPOffer,
		XID:         msg.XID,
		ClientMAC:   msg.ClientMAC,
		OfferedIP:   offeredIP,
		SubnetMask:  "255.255.255.0",
		Gateway:     gateway,
		DNS:         serverIP,
		LeaseTime:   86400,
	}

	replyIP := srcIP
	if replyIP == "0.0.0.0" {
		replyIP = "255.255.255.255"
	}

	s.socket.SendTo(replyIP, srcPort, offer.ToBytes())
}

func (s *DHCPServer) handleRequest(msg *DHCPMessage, srcIP string, srcPort int) {
	s.mu.Lock()
	s.leases[msg.ClientMAC] = msg.OfferedIP
	s.mu.Unlock()

	ack := &DHCPMessage{
		MessageType: DHCPAck,
		XID:         msg.XID,
		ClientMAC:   msg.ClientMAC,
		OfferedIP:   msg.OfferedIP,
		SubnetMask:  msg.SubnetMask,
		Gateway:     msg.Gateway,
		DNS:         msg.DNS,
		LeaseTime:   msg.LeaseTime,
	}

	replyIP := srcIP
	if replyIP == "0.0.0.0" {
		replyIP = "255.255.255.255"
	}
	s.socket.SendTo(replyIP, srcPort, ack.ToBytes())
}

// DHCPClient implements a simple DHCP client to retrieve an IP address via DORA flow.
type DHCPClient struct {
	host core.Node
}

// NewDHCPClient creates a new DHCP Client.
func NewDHCPClient(host core.Node) *DHCPClient {
	return &DHCPClient{host: host}
}

// Discover executes the DORA process to get an IP address, returning the allocated IP.
func (c *DHCPClient) Discover() (string, error) {
	socket, err := NewSocket(c.host, AF_INET, SOCK_DGRAM)
	if err != nil {
		return "", fmt.Errorf("dhcp_client: failed to create socket: %w", err)
	}
	defer socket.Close()

	// Client uses port 68
	err = socket.Bind("0.0.0.0", 68)
	if err != nil {
		return "", fmt.Errorf("dhcp_client: failed to bind: %w", err)
	}

	host := c.host.(*layer3.Host) // NewSocket only accepts hosts
	iface := host.Base().Interfaces[1]
	if iface == nil {
		return "", fmt.Errorf("dhcp_client: %s has no network interface", host.GetName())
	}

	var xidBytes [4]byte
	rand.Read(xidBytes[:])
	xid := binary.BigEndian.Uint32(xidBytes[:])

	discover := &DHCPMessage{
		MessageType: DHCPDiscover,
		XID:         xid,
		ClientMAC:   iface.MACAddress,
	}

	err = socket.SendTo("255.255.255.255", 67, discover.ToBytes())
	if err != nil {
		return "", fmt.Errorf("dhcp_client: failed to send discover: %w", err)
	}

	offerChan := make(chan *DHCPMessage, 1)
	go func() {
		for {
			data, _, _, err := socket.RecvFrom(0)
			if err != nil {
				return
			}
			msg, err := DHCPMessageFromBytes(data)
			if err == nil && msg.MessageType == DHCPOffer && msg.XID == xid {
				offerChan <- msg
				return
			}
		}
	}()

	var offer *DHCPMessage
	select {
	case offer = <-offerChan:
	case <-time.After(2 * time.Second):
		return "", fmt.Errorf("dhcp_client: timeout waiting for offer")
	}

	request := &DHCPMessage{
		MessageType: DHCPRequest,
		XID:         offer.XID,
		ClientMAC:   offer.ClientMAC,
		OfferedIP:   offer.OfferedIP,
		SubnetMask:  offer.SubnetMask,
		Gateway:     offer.Gateway,
		DNS:         offer.DNS,
		LeaseTime:   offer.LeaseTime,
	}

	err = socket.SendTo("255.255.255.255", 67, request.ToBytes())
	if err != nil {
		return "", fmt.Errorf("dhcp_client: failed to send request: %w", err)
	}

	ackChan := make(chan *DHCPMessage, 1)
	go func() {
		for {
			data, _, _, err := socket.RecvFrom(0)
			if err != nil {
				return
			}
			msg, err := DHCPMessageFromBytes(data)
			if err == nil && msg.MessageType == DHCPAck && msg.XID == xid {
				ackChan <- msg
				return
			}
		}
	}()

	select {
	case ack := <-ackChan:
		mask, _ := parseIPv4(ack.SubnetMask)
		host.SetIPConfig(ack.OfferedIP, bits.OnesCount32(binary.BigEndian.Uint32(mask[:])), ack.Gateway)
		host.GetMeta()["dns_server"] = ack.DNS
		return ack.OfferedIP, nil
	case <-time.After(2 * time.Second):
		return "", fmt.Errorf("dhcp_client: timeout waiting for ack")
	}
}

// Helper parsing functions

func parseMAC(mac string) ([6]byte, error) {
	var result [6]byte
	if mac == "" {
		return result, nil
	}
	var m1, m2, m3, m4, m5, m6 int
	n, err := fmt.Sscanf(mac, "%x:%x:%x:%x:%x:%x", &m1, &m2, &m3, &m4, &m5, &m6)
	if err != nil || n != 6 {
		return result, fmt.Errorf("invalid MAC address '%s'", mac)
	}
	result[0] = byte(m1)
	result[1] = byte(m2)
	result[2] = byte(m3)
	result[3] = byte(m4)
	result[4] = byte(m5)
	result[5] = byte(m6)
	return result, nil
}

func formatMAC(b [6]byte) string {
	empty := true
	for _, v := range b {
		if v != 0 {
			empty = false
			break
		}
	}
	if empty {
		return ""
	}
	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", b[0], b[1], b[2], b[3], b[4], b[5])
}

func parseIPv4(ip string) ([4]byte, error) {
	var result [4]byte
	if ip == "" {
		return result, nil
	}
	var a, b, c, d int
	n, err := fmt.Sscanf(ip, "%d.%d.%d.%d", &a, &b, &c, &d)
	if err != nil || n != 4 {
		return result, fmt.Errorf("invalid IPv4 address '%s'", ip)
	}
	result[0], result[1], result[2], result[3] = byte(a), byte(b), byte(c), byte(d)
	return result, nil
}

func formatIPv4(b []byte) string {
	if len(b) < 4 {
		return ""
	}
	empty := true
	for _, v := range b {
		if v != 0 {
			empty = false
			break
		}
	}
	if empty {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], b[3])
}
