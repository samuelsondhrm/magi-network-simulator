// Package layer7 implements application-layer protocols for the Magi simulator.
//
// magi_socket.go — Samson
//
// MagiSocket provides a BSD-socket-style API that wraps layer4 TCPSocket and
// UDPDatagram. All L7 protocol implementations (DHCP, DNS, HTTP) consume this
// API instead of directly interacting with layer4 primitives.
package layer7

import (
	"encoding/binary"
	"fmt"
	"magi/core"
	"magi/event"
	"magi/layer3"
	"magi/layer4"
	"sync"
)

// ──────────────────────────────────────────────────────────────────────────────
// Socket constants (POSIX-like)
// ──────────────────────────────────────────────────────────────────────────────

const (
	AF_INET     = 2 // IPv4
	SOCK_STREAM = 1 // TCP
	SOCK_DGRAM  = 2 // UDP
)

// ──────────────────────────────────────────────────────────────────────────────
// MagiSocket
// ──────────────────────────────────────────────────────────────────────────────

// MagiSocket is a unified socket abstraction over TCP and UDP transports.
// It mirrors the BSD socket API so that callers can use a familiar workflow:
//
//	TCP server: NewSocket → Bind → Listen → Accept → Send/Recv → Close
//	TCP client: NewSocket → Connect → Send/Recv → Close
//	UDP:        NewSocket → Bind → SendTo/RecvFrom → Close
type MagiSocket struct {
	mu         sync.Mutex
	host       *layer3.Host
	family     int
	sockType   int
	localIP    string
	localPort  int
	remoteIP   string
	remotePort int
	bound      bool
	closed     bool

	// TCP-specific (SOCK_STREAM)
	tcpSocket  *layer4.TCPSocket
	connKey    string // 4-tuple key after Connect/Accept, empty for listener
	isListener bool

	// UDP-specific (SOCK_DGRAM)
	udpRecvChan chan core.IncomingUDP
	bus         *event.Bus
}

// ──────────────────────────────────────────────────────────────────────────────
// Constructor
// ──────────────────────────────────────────────────────────────────────────────

// NewSocket creates a new MagiSocket attached to the given host.
//
//	family must be AF_INET (2).
//	sockType must be SOCK_STREAM (1) for TCP or SOCK_DGRAM (2) for UDP.
func NewSocket(host core.Node, family, sockType int) (*MagiSocket, error) {
	if family != AF_INET {
		return nil, fmt.Errorf("magi_socket: unsupported family %d (only AF_INET=%d)", family, AF_INET)
	}
	if sockType != SOCK_STREAM && sockType != SOCK_DGRAM {
		return nil, fmt.Errorf("magi_socket: unsupported sockType %d (SOCK_STREAM=%d, SOCK_DGRAM=%d)", sockType, SOCK_STREAM, SOCK_DGRAM)
	}

	if host == nil {
		return nil, fmt.Errorf("magi_socket: host cannot be nil")
	}

	h, ok := host.(*layer3.Host)
	if !ok {
		return nil, fmt.Errorf("magi_socket: node %q is not a Host", host.GetName())
	}

	return &MagiSocket{
		host:     h,
		family:   family,
		sockType: sockType,
		localIP:  h.GetIPAddress(),
		bus:      h.GetBus(),
	}, nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Bind
// ──────────────────────────────────────────────────────────────────────────────

// Bind assigns a local IP address and port to the socket.
// For SOCK_DGRAM, this also registers the UDP receive handler.
func (s *MagiSocket) Bind(ip string, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.bound {
		return fmt.Errorf("magi_socket: already bound to %s:%d", s.localIP, s.localPort)
	}
	if s.closed {
		return fmt.Errorf("magi_socket: socket is closed")
	}

	s.localIP = ip
	s.localPort = port
	s.bound = true

	// For UDP, register the receive handler immediately upon bind
	if s.sockType == SOCK_DGRAM {
		s.udpRecvChan = make(chan core.IncomingUDP, 64)
		s.host.RegisterUDPHandler(uint16(port), s.udpRecvChan)
	}

	return nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Listen + Accept (TCP server)
// ──────────────────────────────────────────────────────────────────────────────

// Listen puts the socket into listening mode for incoming TCP connections.
// Must call Bind() first. The backlog parameter is currently ignored
// (fixed internal queue size of 16).
func (s *MagiSocket) Listen(backlog int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sockType != SOCK_STREAM {
		return fmt.Errorf("magi_socket: Listen() only valid for SOCK_STREAM")
	}
	if !s.bound {
		return fmt.Errorf("magi_socket: must Bind() before Listen()")
	}
	if s.closed {
		return fmt.Errorf("magi_socket: socket is closed")
	}

	sock := layer4.NewTCPSocket(s.localIP, uint16(s.localPort), s.bus, s.host.GetTCPSendFn())

	// Set callback so child connections auto-register in host's dual-map
	sock.OnChildEstablished = func(remoteIP string, remotePort, localPort uint16, child *layer4.TCPSocket) {
		childKey := fmt.Sprintf("%s:%d:%d", remoteIP, remotePort, localPort)
		s.host.RegisterTCPConnection(childKey, child)
	}

	if err := sock.Listen(); err != nil {
		return fmt.Errorf("magi_socket: listen: %w", err)
	}

	s.tcpSocket = sock
	s.isListener = true
	s.host.RegisterTCPListener(uint16(s.localPort), sock)

	return nil
}

// Accept blocks until an incoming TCP connection completes the 3-way handshake.
// Returns a new MagiSocket for the established connection and the remote address.
func (s *MagiSocket) Accept() (*MagiSocket, string, error) {
	s.mu.Lock()
	if s.sockType != SOCK_STREAM {
		s.mu.Unlock()
		return nil, "", fmt.Errorf("magi_socket: Accept() only valid for SOCK_STREAM")
	}
	if !s.isListener || s.tcpSocket == nil {
		s.mu.Unlock()
		return nil, "", fmt.Errorf("magi_socket: must Listen() before Accept()")
	}
	if s.closed {
		s.mu.Unlock()
		return nil, "", fmt.Errorf("magi_socket: socket is closed")
	}
	listenerSock := s.tcpSocket
	s.mu.Unlock()

	// Block until a child socket is fully established (3-way handshake done)
	child, err := listenerSock.Accept()
	if err != nil {
		return nil, "", fmt.Errorf("magi_socket: accept: %w", err)
	}

	remoteIP := child.RemoteIP()
	remotePort := child.RemotePort()
	connKey := fmt.Sprintf("%s:%d:%d", remoteIP, remotePort, child.LocalPort())
	remoteAddr := fmt.Sprintf("%s:%d", remoteIP, remotePort)

	conn := &MagiSocket{
		host:       s.host,
		family:     s.family,
		sockType:   SOCK_STREAM,
		localIP:    s.localIP,
		localPort:  s.localPort,
		remoteIP:   remoteIP,
		remotePort: int(remotePort),
		bound:      true,
		tcpSocket:  child,
		connKey:    connKey,
		bus:        s.bus,
	}

	return conn, remoteAddr, nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Connect (TCP client + connected UDP)
// ──────────────────────────────────────────────────────────────────────────────

// Connect establishes a connection to the remote endpoint.
//
// For SOCK_STREAM: performs the full TCP 3-way handshake. Allocates an
// ephemeral port if Bind() was not called. Blocks until ESTABLISHED or error.
//
// For SOCK_DGRAM: stores the remote address for subsequent Send() calls
// (connected UDP mode). Does NOT send any packets.
func (s *MagiSocket) Connect(ip string, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return fmt.Errorf("magi_socket: socket is closed")
	}

	s.remoteIP = ip
	s.remotePort = port

	if s.sockType == SOCK_DGRAM {
		// Connected UDP: just store the remote endpoint
		if !s.bound {
			// Auto-bind to an ephemeral port
			ephPort, ok := s.host.AllocateEphemeralPort()
			if !ok {
				return fmt.Errorf("magi_socket: no ephemeral port available")
			}
			s.localPort = int(ephPort)
			s.bound = true
			s.udpRecvChan = make(chan core.IncomingUDP, 64)
			s.host.RegisterUDPHandler(uint16(s.localPort), s.udpRecvChan)
		}
		return nil
	}

	// TCP connect
	if !s.bound {
		ephPort, ok := s.host.AllocateEphemeralPort()
		if !ok {
			return fmt.Errorf("magi_socket: no ephemeral port available")
		}
		s.localPort = int(ephPort)
		s.bound = true
	}

	sock := layer4.NewTCPSocket(s.localIP, uint16(s.localPort), s.bus, s.host.GetTCPSendFn())
	connKey := fmt.Sprintf("%s:%d:%d", ip, port, s.localPort)

	// Register in host's connection map BEFORE Connect so incoming SYN-ACK can be dispatched
	s.host.RegisterTCPConnection(connKey, sock)

	// Connect blocks until ESTABLISHED or timeout — release mu so HandleIncoming can proceed
	s.mu.Unlock()
	err := sock.Connect(ip, uint16(port))
	s.mu.Lock()

	if err != nil {
		s.host.UnregisterTCPConnection(connKey)
		return fmt.Errorf("magi_socket: connect: %w", err)
	}

	s.tcpSocket = sock
	s.connKey = connKey
	return nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Send / Recv (stream-oriented for TCP, connected-mode for UDP)
// ──────────────────────────────────────────────────────────────────────────────

// Send transmits data over the socket.
//
// For SOCK_STREAM: sends as a TCP PSH|ACK segment. Requires ESTABLISHED state.
// For SOCK_DGRAM: sends a UDP datagram to the connected remote endpoint.
//
//	Must call Connect() first for SOCK_DGRAM, or use SendTo() instead.
func (s *MagiSocket) Send(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return fmt.Errorf("magi_socket: socket is closed")
	}

	if s.sockType == SOCK_STREAM {
		if s.tcpSocket == nil {
			return fmt.Errorf("magi_socket: not connected")
		}
		return s.tcpSocket.Send(data)
	}

	// UDP connected mode
	if s.remoteIP == "" || s.remotePort == 0 {
		return fmt.Errorf("magi_socket: UDP socket not connected — use SendTo() or Connect() first")
	}
	s.sendUDPLocked(s.remoteIP, uint16(s.remotePort), data)
	return nil
}

// Recv reads the next chunk of data from the socket.
//
// For SOCK_STREAM: blocks until data is available from the TCP receive buffer.
// For SOCK_DGRAM: blocks until a UDP datagram arrives. Source info is discarded
//
//	(use RecvFrom() to get source address).
//
// bufSize limits the returned data length. If 0, no limit is applied.
func (s *MagiSocket) Recv(bufSize int) ([]byte, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, fmt.Errorf("magi_socket: socket is closed")
	}

	if s.sockType == SOCK_STREAM {
		tcpSock := s.tcpSocket
		s.mu.Unlock()
		if tcpSock == nil {
			return nil, fmt.Errorf("magi_socket: not connected")
		}
		data, ok := tcpSock.Recv()
		if !ok {
			return nil, fmt.Errorf("magi_socket: connection closed")
		}
		if bufSize > 0 && len(data) > bufSize {
			data = data[:bufSize]
		}
		return data, nil
	}

	// UDP
	ch := s.udpRecvChan
	s.mu.Unlock()
	if ch == nil {
		return nil, fmt.Errorf("magi_socket: UDP socket not bound")
	}
	msg, ok := <-ch
	if !ok {
		return nil, fmt.Errorf("magi_socket: socket closed")
	}
	data := msg.Data
	if bufSize > 0 && len(data) > bufSize {
		data = data[:bufSize]
	}
	return data, nil
}

// ──────────────────────────────────────────────────────────────────────────────
// SendTo / RecvFrom (connectionless UDP)
// ──────────────────────────────────────────────────────────────────────────────

// SendTo sends a UDP datagram to the specified destination without requiring
// Connect(). If the socket is not yet bound, it auto-binds to an ephemeral port.
// Only valid for SOCK_DGRAM.
func (s *MagiSocket) SendTo(ip string, port int, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return fmt.Errorf("magi_socket: socket is closed")
	}
	if s.sockType != SOCK_DGRAM {
		return fmt.Errorf("magi_socket: SendTo() only valid for SOCK_DGRAM")
	}

	// Auto-bind if needed
	if !s.bound {
		ephPort, ok := s.host.AllocateEphemeralPort()
		if !ok {
			return fmt.Errorf("magi_socket: no ephemeral port available")
		}
		s.localPort = int(ephPort)
		s.bound = true
		s.udpRecvChan = make(chan core.IncomingUDP, 64)
		s.host.RegisterUDPHandler(uint16(s.localPort), s.udpRecvChan)
	}

	s.sendUDPLocked(ip, uint16(port), data)
	return nil
}

// RecvFrom blocks until a UDP datagram arrives and returns the data along with
// the source address. Only valid for SOCK_DGRAM.
func (s *MagiSocket) RecvFrom(bufSize int) (data []byte, srcIP string, srcPort int, err error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, "", 0, fmt.Errorf("magi_socket: socket is closed")
	}
	if s.sockType != SOCK_DGRAM {
		s.mu.Unlock()
		return nil, "", 0, fmt.Errorf("magi_socket: RecvFrom() only valid for SOCK_DGRAM")
	}
	ch := s.udpRecvChan
	s.mu.Unlock()

	if ch == nil {
		return nil, "", 0, fmt.Errorf("magi_socket: UDP socket not bound")
	}

	msg, ok := <-ch
	if !ok {
		return nil, "", 0, fmt.Errorf("magi_socket: socket closed")
	}
	d := msg.Data
	if bufSize > 0 && len(d) > bufSize {
		d = d[:bufSize]
	}
	return d, msg.SrcIP, int(msg.SrcPort), nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Close
// ──────────────────────────────────────────────────────────────────────────────

// Close shuts down the socket and releases all resources.
//
// For SOCK_STREAM listeners: unregisters the listener from the host.
// For SOCK_STREAM connections: initiates TCP 4-way teardown.
// For SOCK_DGRAM: unregisters the UDP handler from the host.
func (s *MagiSocket) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true

	if s.sockType == SOCK_STREAM {
		tcpSock := s.tcpSocket
		isListener := s.isListener
		connKey := s.connKey
		localPort := s.localPort
		s.mu.Unlock()

		if isListener {
			s.host.UnregisterTCPListener(uint16(localPort))
		} else if connKey != "" {
			s.host.UnregisterTCPConnection(connKey)
		}
		if tcpSock != nil && !isListener {
			return tcpSock.Close()
		}
		return nil
	}

	// UDP
	localPort := s.localPort
	ch := s.udpRecvChan
	s.mu.Unlock()

	if localPort > 0 {
		s.host.UnregisterUDPHandler(uint16(localPort))
	}
	if ch != nil {
		close(ch)
	}
	return nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Internal helpers
// ──────────────────────────────────────────────────────────────────────────────

// sendUDPLocked builds a UDP datagram with checksum and sends it via the host's
// IP layer. Caller must hold s.mu.
func (s *MagiSocket) sendUDPLocked(destIP string, dstPort uint16, payload []byte) {
	datagram := &layer4.UDPDatagram{
		SrcPort: uint16(s.localPort),
		DstPort: dstPort,
		Payload: payload,
	}
	dgBytes := datagram.ToBytes()

	// Calculate and embed checksum
	checksum := layer4.CalculateUDPChecksum(s.localIP, destIP, datagram)
	binary.BigEndian.PutUint16(dgBytes[6:8], checksum)

	ipPkt := &layer3.IPPacket{
		VersionIHL: 0x45,
		TTL:        64,
		Protocol:   core.ProtocolUDP,
		SourceIP:   s.localIP,
		DestIP:     destIP,
		Payload:    dgBytes,
	}

	s.host.SendIP(destIP, ipPkt.ToBytes())
}
