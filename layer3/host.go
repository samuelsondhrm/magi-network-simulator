package layer3

import (
	"encoding/binary"
	"fmt"
	"magi/core"
	"magi/event"
	"magi/layer2"
	"magi/layer4"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────────
// Ping / Traceroute state tracking
// ──────────────────────────────────────────────────────────────────────────────

// pendingPing tracks an outstanding ICMP Echo Request so we can match the reply
// and compute RTT.
type pendingPing struct {
	sentAt time.Time
	result chan string
	id     uint16
	seq    uint16
}

// tracerouteState tracks an in-progress traceroute operation.
type tracerouteState struct {
	targetIP string
	maxHops  int
	curTTL   int
	id       uint16
	result   chan string
	sentAt   time.Time
	hops     []string // accumulated hop output lines
}

// ──────────────────────────────────────────────────────────────────────────────
// Host — L2/L3 end-device
// ──────────────────────────────────────────────────────────────────────────────

// Host represents an end-device in the network.
type Host struct {
	core.Node
	IPAddress      string
	SubnetMask     string
	DefaultGateway string
	ARPCache       map[string]string   // IP -> MAC
	pendingQueue   map[string][][]byte // IP -> pending L3 bytes
	bus            *event.Bus

	// Ping / traceroute state
	mu              sync.Mutex
	pingCounter     uint16
	pendingPings    map[uint16]*pendingPing       // key: ICMP ID
	tracerouteRuns  map[uint16]*tracerouteState    // key: ICMP ID

	// TCP / L4 state — dual-map registry
	tcpListeners      map[uint16]*layer4.TCPSocket   // key: local port (for LISTEN sockets)
	tcpConnections    map[string]*layer4.TCPSocket   // key: "remoteIP:remotePort:localPort"
	tcpSocketMu       sync.Mutex
	nextEphemeralPort uint16
	httpListener      *layer4.TCPSocket
	httpStopCh        chan struct{}

	// UDP / L4 state
	udpHandlers  map[uint16]chan core.IncomingUDP
	udpHandlerMu sync.Mutex
}

// NewHost creates a new Host node.
func NewHost(name, ipCIDR, gateway string, bus *event.Bus) *Host {
	ip, mask := splitCIDR(ipCIDR)
	base := core.NewNodeBase(name, core.NodeTypeHost)
	base.Meta = map[string]string{
		"ip_address":      ipCIDR,
		"default_gateway": gateway,
	}

	return &Host{
		Node:              base,
		IPAddress:         ip,
		SubnetMask:        mask,
		DefaultGateway:    gateway,
		ARPCache:          make(map[string]string),
		pendingQueue:      make(map[string][][]byte),
		bus:               bus,
		pingCounter:       1,
		pendingPings:      make(map[uint16]*pendingPing),
		tracerouteRuns:    make(map[uint16]*tracerouteState),
		tcpListeners:      make(map[uint16]*layer4.TCPSocket),
		tcpConnections:    make(map[string]*layer4.TCPSocket),
		nextEphemeralPort: 49152,
		udpHandlers:       make(map[uint16]chan core.IncomingUDP),
	}
}

// Base returns the underlying NodeBase, allowing topology utilities to access
// the interface registry and metadata directly.
func (h *Host) Base() *core.NodeBase {
	return h.Node.(*core.NodeBase)
}

// Run bridges the underlying channels to the Host's logic.
func (h *Host) Run() {
	base, ok := h.Node.(*core.NodeBase)
	if !ok {
		fmt.Printf("[%s] Error: Underlying node is not a NodeBase\n", h.GetName())
		return
	}

	for {
		select {
		case frame := <-base.InputChan:
			h.HandleReceive(frame.Interface, frame.Data)
		case cmd := <-base.CmdChan:
			h.HandleCommand(cmd)
		case <-base.StopChan:
			return
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Command handling
// ──────────────────────────────────────────────────────────────────────────────

// HandleCommand intercepts CLI commands routed to this host.
func (h *Host) HandleCommand(cmd core.Command) {
	switch cmd.Action {
	case "ping":
		if len(cmd.Args) == 1 {
			h.doPing(cmd.Args[0], cmd.Result)
			return // don't write to cmd.Result here — async reply
		}
		cmd.Result <- fmt.Sprintf("[Error] usage: <host> ping <ip>")

	case "traceroute":
		if len(cmd.Args) == 1 {
			h.doTraceroute(cmd.Args[0], cmd.Result)
			return // async
		}
		cmd.Result <- fmt.Sprintf("[Error] usage: <host> traceroute <ip>")

	case "arp":
		cmd.Result <- h.arpCacheString()

	case "tcp_connect":
		if len(cmd.Args) == 2 {
			h.doTCPConnect(cmd.Args[0], cmd.Args[1], cmd.Result)
			return
		}
		cmd.Result <- "[Error] usage: <host> tcp_connect <ip> <port>"

	case "http_server":
		if len(cmd.Args) >= 1 {
			switch cmd.Args[0] {
			case "start":
				file := ""
				if len(cmd.Args) >= 2 {
					file = cmd.Args[1]
				}
				cmd.Result <- h.startHTTPServer(file)
				return
			case "stop":
				cmd.Result <- h.stopHTTPServer()
				return
			}
		}
		cmd.Result <- "[Error] usage: <host> http_server start [file] | <host> http_server stop"

	case "udp_send":
		if len(cmd.Args) >= 3 {
			h.doUDPSend(cmd.Args[0], cmd.Args[1], strings.Join(cmd.Args[2:], " "), cmd.Result)
			return
		}
		cmd.Result <- "[Error] usage: <host> udp_send <ip> <port> <message>"

	case "udp_listen":
		if len(cmd.Args) == 1 {
			cmd.Result <- h.doUDPListen(cmd.Args[0])
			return
		}
		cmd.Result <- "[Error] usage: <host> udp_listen <port>"

	default:
		base, _ := h.Node.(*core.NodeBase)
		base.HandleCommand(cmd)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Ping implementation
// ──────────────────────────────────────────────────────────────────────────────

func (h *Host) doPing(targetIP string, result chan string) {
	h.mu.Lock()
	id := h.pingCounter
	h.pingCounter++
	var seq uint16 = 1

	pp := &pendingPing{
		sentAt: time.Now(),
		result: result,
		id:     id,
		seq:    seq,
	}
	h.pendingPings[id] = pp
	h.mu.Unlock()

	// Build real ICMP Echo Request
	icmpReq := NewEchoRequest(id, seq, []byte("magiping!"))
	ipPkt := &IPPacket{
		VersionIHL: 0x45,
		TTL:        64,
		Protocol:   1, // ICMP
		SourceIP:   h.IPAddress,
		DestIP:     targetIP,
		Payload:    icmpReq.ToBytes(),
	}

	summary := fmt.Sprintf("[%s] Mengirim ICMP Echo Request ke %s (id=%d, seq=%d)", h.GetName(), targetIP, id, seq)
	fmt.Println(summary)
	if h.bus != nil {
		h.bus.Publish(event.SimEvent{
			Type:    event.EventICMPEcho,
			From:    h.GetName(),
			To:      targetIP,
			Layer:   3,
			Summary: summary,
		})
	}

	h.SendIP(targetIP, ipPkt.ToBytes())

	// Timeout goroutine — if no reply in 5 seconds, report timeout
	go func() {
		time.Sleep(5 * time.Second)
		h.mu.Lock()
		if pp, exists := h.pendingPings[id]; exists {
			delete(h.pendingPings, id)
			h.mu.Unlock()
			pp.result <- fmt.Sprintf("[%s] Ping ke %s timeout (5s)", h.GetName(), targetIP)
		} else {
			h.mu.Unlock()
		}
	}()
}

// ──────────────────────────────────────────────────────────────────────────────
// Traceroute implementation
// ──────────────────────────────────────────────────────────────────────────────

func (h *Host) doTraceroute(targetIP string, result chan string) {
	h.mu.Lock()
	id := h.pingCounter
	h.pingCounter++
	h.mu.Unlock()

	// Spawn a goroutine that sends probes with increasing TTL
	go func() {
		const maxHops = 30
		const probeTimeout = 3 * time.Second
		var output strings.Builder
		output.WriteString(fmt.Sprintf("[%s] Traceroute ke %s (max %d hops)\n", h.GetName(), targetIP, maxHops))

		for ttl := 1; ttl <= maxHops; ttl++ {
			h.mu.Lock()
			seq := uint16(ttl)

			tr := &tracerouteState{
				targetIP: targetIP,
				maxHops:  maxHops,
				curTTL:   ttl,
				id:       id,
				result:   make(chan string, 1),
				sentAt:   time.Now(),
			}
			h.tracerouteRuns[id] = tr
			h.mu.Unlock()

			// Send ICMP Echo with current TTL
			icmpReq := NewEchoRequest(id, seq, []byte("tracert!"))
			ipPkt := &IPPacket{
				VersionIHL: 0x45,
				TTL:        uint8(ttl),
				Protocol:   1,
				SourceIP:   h.IPAddress,
				DestIP:     targetIP,
				Payload:    icmpReq.ToBytes(),
			}
			h.SendIP(targetIP, ipPkt.ToBytes())

			// Wait for reply or timeout
			select {
			case hopResult := <-tr.result:
				output.WriteString(fmt.Sprintf("  %2d  %s\n", ttl, hopResult))
				// Check if we reached the destination
				if strings.Contains(hopResult, targetIP) && strings.Contains(hopResult, "Reply") {
					output.WriteString(fmt.Sprintf("[%s] Traceroute selesai.\n", h.GetName()))
					goto done
				}
			case <-time.After(probeTimeout):
				output.WriteString(fmt.Sprintf("  %2d  * * * (timeout)\n", ttl))
			}

			// Small delay between probes
			time.Sleep(100 * time.Millisecond)
		}

	done:
		h.mu.Lock()
		delete(h.tracerouteRuns, id)
		h.mu.Unlock()

		result <- output.String()
	}()
}

// ──────────────────────────────────────────────────────────────────────────────
// Frame receive processing
// ──────────────────────────────────────────────────────────────────────────────

// HandleReceive processes incoming frames.
func (h *Host) HandleReceive(iface *core.Interface, data []byte) {
	ethFrame, err := layer2.EthernetFrameFromBytes(data)
	if err != nil {
		return
	}

	if ethFrame.DstMAC != "ff:ff:ff:ff:ff:ff" && ethFrame.DstMAC != iface.MACAddress {
		return
	}

	switch ethFrame.EtherType {
	case layer2.EtherTypeARP: // 0x0806
		arpMsg, err := layer2.ARPMessageFromBytes(ethFrame.Payload)
		if err == nil {
			if arpMsg.Opcode == 1 {
				h.handleARPRequest(iface, arpMsg)
			} else if arpMsg.Opcode == 2 {
				h.handleARPReply(arpMsg)
			}
		}
	case layer2.EtherTypeIPv4: // 0x0800
		h.handleIPv4(ethFrame.Payload)
	}
}

// handleIPv4 processes an incoming IPv4 packet (extracted from Ethernet payload).
func (h *Host) handleIPv4(payload []byte) {
	ipPkt, err := IPPacketFromBytes(payload)
	if err != nil {
		return
	}

	if ipPkt.Protocol == 1 { // ICMP
		h.handleICMP(ipPkt)
		return
	}

	if ipPkt.Protocol == 6 { // TCP
		h.handleTCP(ipPkt)
		return
	}

	if ipPkt.Protocol == 17 { // UDP
		h.handleUDP(ipPkt)
		return
	}

	// Unknown protocol — log and ignore
	summary := fmt.Sprintf("[%s] Menerima IP Packet dari %s (protocol=%d, tidak dikenal)", h.GetName(), ipPkt.SourceIP, ipPkt.Protocol)
	fmt.Println(summary)
	if h.bus != nil {
		h.bus.Publish(event.SimEvent{
			Type:    "PACKET_RECEIVED",
			From:    h.GetName(),
			To:      "SYSTEM",
			Layer:   3,
			Summary: summary,
		})
	}
}

// handleICMP processes ICMP messages received by this host.
func (h *Host) handleICMP(ipPkt *IPPacket) {
	icmpMsg, err := ICMPMessageFromBytes(ipPkt.Payload)
	if err != nil {
		return
	}

	switch icmpMsg.Type {
	case ICMPTypeEchoReply:
		h.handleEchoReply(ipPkt, icmpMsg)

	case ICMPTypeEchoRequest:
		h.handleEchoRequest(ipPkt, icmpMsg)

	case ICMPTypeUnreachable:
		h.handleICMPError(ipPkt, icmpMsg, "Destination Unreachable")

	case ICMPTypeTimeExceeded:
		h.handleICMPError(ipPkt, icmpMsg, "Time Exceeded")
	}
}

func (h *Host) handleEchoReply(ipPkt *IPPacket, icmpMsg *ICMPMessage) {
	rtt := "?ms"

	// Try to match with a pending ping
	h.mu.Lock()
	if pp, exists := h.pendingPings[icmpMsg.ID]; exists {
		delete(h.pendingPings, icmpMsg.ID)
		h.mu.Unlock()

		elapsed := time.Since(pp.sentAt)
		rtt = fmt.Sprintf("%.1fms", float64(elapsed.Microseconds())/1000.0)

		summary := fmt.Sprintf("[%s] Reply dari %s: icmp_seq=%d time=%s", h.GetName(), ipPkt.SourceIP, icmpMsg.SeqNum, rtt)
		fmt.Println(summary)
		if h.bus != nil {
			h.bus.Publish(event.SimEvent{
				Type:    event.EventICMPReply,
				From:    ipPkt.SourceIP,
				To:      h.GetName(),
				Layer:   3,
				Summary: summary,
			})
		}
		pp.result <- summary
		return
	}

	// Try to match with a traceroute — Echo Reply means we reached the destination
	if tr, exists := h.tracerouteRuns[icmpMsg.ID]; exists {
		h.mu.Unlock()
		elapsed := time.Since(tr.sentAt)
		rtt = fmt.Sprintf("%.1fms", float64(elapsed.Microseconds())/1000.0)
		hopResult := fmt.Sprintf("%s  time=%s  (Echo Reply — destination reached)", ipPkt.SourceIP, rtt)
		tr.result <- hopResult
		return
	}
	h.mu.Unlock()

	// Unmatched reply — just log
	summary := fmt.Sprintf("[%s] Echo Reply dari %s (unmatched id=%d)", h.GetName(), ipPkt.SourceIP, icmpMsg.ID)
	fmt.Println(summary)
}

func (h *Host) handleEchoRequest(ipPkt *IPPacket, icmpMsg *ICMPMessage) {
	summary := fmt.Sprintf("[%s] Menerima ICMP Echo Request dari %s, membalas Echo Reply", h.GetName(), ipPkt.SourceIP)
	fmt.Println(summary)
	if h.bus != nil {
		h.bus.Publish(event.SimEvent{
			Type:    event.EventICMPReply,
			From:    h.GetName(),
			To:      ipPkt.SourceIP,
			Layer:   3,
			Summary: summary,
		})
	}

	// Build Echo Reply
	reply := NewEchoReply(icmpMsg.ID, icmpMsg.SeqNum, icmpMsg.Payload)
	replyPkt := &IPPacket{
		VersionIHL: 0x45,
		TTL:        64,
		Protocol:   1,
		SourceIP:   h.IPAddress,
		DestIP:     ipPkt.SourceIP,
		Payload:    reply.ToBytes(),
	}
	h.SendIP(ipPkt.SourceIP, replyPkt.ToBytes())
}

func (h *Host) handleICMPError(ipPkt *IPPacket, icmpMsg *ICMPMessage, errType string) {
	// Extract the original ICMP ID from the error payload (original IP header + 8 bytes)
	// The error payload contains the original IP packet that caused the error.
	var origID uint16
	if len(icmpMsg.Payload) >= 28 {
		// Original IP header (20 bytes) + first 8 bytes of original ICMP
		// ICMP ID is at offset 24-25 (after 20-byte IP header, offset 4-5 in ICMP)
		origID = uint16(icmpMsg.Payload[24])<<8 | uint16(icmpMsg.Payload[25])
	}

	h.mu.Lock()
	// Check pending pings
	if pp, exists := h.pendingPings[origID]; exists {
		delete(h.pendingPings, origID)
		h.mu.Unlock()

		summary := fmt.Sprintf("[%s] ICMP %s dari %s", h.GetName(), errType, ipPkt.SourceIP)
		fmt.Println(summary)
		if h.bus != nil {
			h.bus.Publish(event.SimEvent{
				Type:    event.EventICMPUnreachable,
				From:    ipPkt.SourceIP,
				To:      h.GetName(),
				Layer:   3,
				Summary: summary,
			})
		}
		pp.result <- summary
		return
	}

	// Check traceroute — Time Exceeded means we found an intermediate hop
	if tr, exists := h.tracerouteRuns[origID]; exists {
		h.mu.Unlock()
		elapsed := time.Since(tr.sentAt)
		rtt := fmt.Sprintf("%.1fms", float64(elapsed.Microseconds())/1000.0)
		hopResult := fmt.Sprintf("%s  time=%s  (%s)", ipPkt.SourceIP, rtt, errType)
		tr.result <- hopResult
		return
	}
	h.mu.Unlock()

	// Unmatched — just log
	summary := fmt.Sprintf("[%s] ICMP %s dari %s (unmatched)", h.GetName(), errType, ipPkt.SourceIP)
	fmt.Println(summary)
}

// ──────────────────────────────────────────────────────────────────────────────
// TCP / UDP handling
// ──────────────────────────────────────────────────────────────────────────────

func (h *Host) handleTCP(ipPkt *IPPacket) {
	seg, err := layer4.TCPSegmentFromBytes(ipPkt.Payload)
	if err != nil {
		return
	}

	// Validate TCP checksum (pseudo-header + segment)
	if !layer4.ValidateTCPChecksum(ipPkt.SourceIP, h.IPAddress, ipPkt.Payload) {
		fmt.Printf("[%s] TCP segment dari %s:%d di-drop: checksum tidak valid\n", h.GetName(), ipPkt.SourceIP, seg.SrcPort)
		return
	}

	// Dual-map lookup: try specific established connection first, then listener
	connKey := fmt.Sprintf("%s:%d:%d", ipPkt.SourceIP, seg.SrcPort, seg.DstPort)

	h.tcpSocketMu.Lock()
	sock, ok := h.tcpConnections[connKey]
	if !ok {
		sock, ok = h.tcpListeners[seg.DstPort]
	}
	h.tcpSocketMu.Unlock()

	if !ok {
		// No socket for this port — ignore (real TCP would send RST)
		return
	}

	sock.HandleIncoming(ipPkt.SourceIP, seg)
}

func (h *Host) handleUDP(ipPkt *IPPacket) {
	dg, err := layer4.UDPDatagramFromBytes(ipPkt.Payload)
	if err != nil {
		fmt.Printf("[%s] UDP parse error dari %s: %v\n", h.GetName(), ipPkt.SourceIP, err)
		return
	}

	// Validate UDP checksum
	if !layer4.ValidateUDPChecksum(ipPkt.SourceIP, h.IPAddress, ipPkt.Payload) {
		fmt.Printf("[%s] UDP datagram dari %s:%d di-drop: checksum tidak valid\n", h.GetName(), ipPkt.SourceIP, dg.SrcPort)
		return
	}

	summary := fmt.Sprintf("[%s] Menerima UDP datagram dari %s:%d → port %d (%d bytes)",
		h.GetName(), ipPkt.SourceIP, dg.SrcPort, dg.DstPort, len(dg.Payload))
	fmt.Println(summary)
	if h.bus != nil {
		h.bus.Publish(event.SimEvent{
			Type:    event.EventPacketSent,
			From:    ipPkt.SourceIP,
			To:      h.GetName(),
			Layer:   4,
			Summary: summary,
		})
	}

	// Dispatch to registered handler
	h.udpHandlerMu.Lock()
	ch, ok := h.udpHandlers[dg.DstPort]
	h.udpHandlerMu.Unlock()

	if ok {
		select {
		case ch <- core.IncomingUDP{SrcIP: ipPkt.SourceIP, SrcPort: dg.SrcPort, Data: dg.Payload}:
		default:
			fmt.Printf("[%s] UDP handler buffer penuh untuk port %d, datagram di-drop\n", h.GetName(), dg.DstPort)
		}
	} else {
		fmt.Printf("[%s] Tidak ada handler UDP di port %d\n", h.GetName(), dg.DstPort)
	}
}

func (h *Host) getTCPSendFn() func(destIP string, segBytes []byte) {
	return func(destIP string, segBytes []byte) {
		ipPkt := &IPPacket{
			VersionIHL: 0x45,
			TTL:        64,
			Protocol:   6, // TCP
			SourceIP:   h.IPAddress,
			DestIP:     destIP,
			Payload:    segBytes,
		}
		h.SendIP(destIP, ipPkt.ToBytes())
	}
}

func (h *Host) allocateEphemeralPort() (uint16, bool) {
	h.tcpSocketMu.Lock()
	defer h.tcpSocketMu.Unlock()

	start := h.nextEphemeralPort
	for {
		if !h.isPortInUseLocked(start) {
			h.nextEphemeralPort = start + 1
			if h.nextEphemeralPort > 65535 {
				h.nextEphemeralPort = 49152
			}
			return start, true
		}
		start++
		if start > 65535 {
			start = 49152
		}
		if start == h.nextEphemeralPort {
			return 0, false
		}
	}
}

// isPortInUseLocked checks if a port is used by any listener or connection.
// Caller must hold h.tcpSocketMu.
func (h *Host) isPortInUseLocked(port uint16) bool {
	if _, ok := h.tcpListeners[port]; ok {
		return true
	}
	suffix := fmt.Sprintf(":%d", port)
	for key := range h.tcpConnections {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

func (h *Host) doTCPConnect(remoteIP, remotePortStr string, result chan string) {
	go func() {
		port, err := strconv.Atoi(remotePortStr)
		if err != nil || port < 1 || port > 65535 {
			result <- "[Error] port tidak valid (harus 1-65535)"
			return
		}

		localPort, ok := h.allocateEphemeralPort()
		if !ok {
			result <- "[Error] tidak ada port ephemeral yang tersedia"
			return
		}

		sock := layer4.NewTCPSocket(h.IPAddress, localPort, h.bus, h.getTCPSendFn())

		// Register as connection so incoming data routes correctly
		connKey := fmt.Sprintf("%s:%d:%d", remoteIP, port, localPort)
		h.tcpSocketMu.Lock()
		h.tcpConnections[connKey] = sock
		h.tcpSocketMu.Unlock()

		err = sock.Connect(remoteIP, uint16(port))
		if err != nil {
			h.tcpSocketMu.Lock()
			delete(h.tcpConnections, connKey)
			h.tcpSocketMu.Unlock()
			result <- fmt.Sprintf("[Error] tcp_connect ke %s:%d gagal: %v", remoteIP, port, err)
			return
		}

		result <- fmt.Sprintf("[%s] tcp_connect ke %s:%d berhasil — state: %s", h.GetName(), remoteIP, port, sock.GetState())
	}()
}

func (h *Host) startHTTPServer(file string) string {
	h.tcpSocketMu.Lock()
	defer h.tcpSocketMu.Unlock()

	if h.httpListener != nil && h.httpListener.GetState() != layer4.StateClosed {
		return fmt.Sprintf("[%s] HTTP server sudah berjalan di port 80", h.GetName())
	}

	if _, used := h.tcpListeners[80]; used {
		return fmt.Sprintf("[%s] Port 80 sudah digunakan", h.GetName())
	}

	sock := layer4.NewTCPSocket(h.IPAddress, 80, h.bus, h.getTCPSendFn())
	if err := sock.Listen(); err != nil {
		return fmt.Sprintf("[Error] %v", err)
	}

	// Auto-register child connections when 3-way handshake completes
	sock.OnChildEstablished = func(remoteIP string, remotePort, localPort uint16, child *layer4.TCPSocket) {
		childKey := fmt.Sprintf("%s:%d:%d", remoteIP, remotePort, localPort)
		h.tcpSocketMu.Lock()
		h.tcpConnections[childKey] = child
		h.tcpSocketMu.Unlock()
		fmt.Printf("[%s] TCP child connection registered: %s\n", h.GetName(), childKey)
	}

	h.tcpListeners[80] = sock
	h.httpListener = sock

	// TODO(M4): spawn accept goroutine for real HTTP request handling
	return fmt.Sprintf("[%s] HTTP server started on port 80", h.GetName())
}

func (h *Host) stopHTTPServer() string {
	h.tcpSocketMu.Lock()
	defer h.tcpSocketMu.Unlock()

	if h.httpListener == nil {
		return fmt.Sprintf("[%s] HTTP server tidak sedang berjalan", h.GetName())
	}

	delete(h.tcpListeners, 80)
	h.httpListener = nil
	return fmt.Sprintf("[%s] HTTP server stopped", h.GetName())
}

// ──────────────────────────────────────────────────────────────────────────────
// L3 send + ARP integration (unchanged from M1)
// ──────────────────────────────────────────────────────────────────────────────

// SendIP is the entry point for sending L3 packets.
func (h *Host) SendIP(destIP string, l3Bytes []byte) {
	nextHopIP := destIP

	if !sameSubnet(h.IPAddress, destIP, h.SubnetMask) {
		nextHopIP = h.DefaultGateway
		if nextHopIP == "" {
			fmt.Printf("[%s] No route to host %s\n", h.GetName(), destIP)
			return
		}
	}

	mac, found := h.ARPCache[nextHopIP]
	if found {
		h.sendEthernet(mac, layer2.EtherTypeIPv4, l3Bytes)
	} else {
		h.pendingQueue[nextHopIP] = append(h.pendingQueue[nextHopIP], l3Bytes)

		if h.bus != nil {
			summary := fmt.Sprintf("[%s] Memulai ARP Request untuk %s...", h.GetName(), nextHopIP)
			fmt.Println(summary)
			h.bus.Publish(event.SimEvent{
				Type:    event.EventARPRequest,
				From:    h.GetName(),
				To:      "BROADCAST",
				Layer:   2,
				Summary: summary,
			})
		}
		h.sendARPRequest(nextHopIP)
	}
}

func (h *Host) handleARPReply(arp *layer2.ARPMessage) {
	h.ARPCache[arp.SenderIP] = arp.SenderMAC

	summary := fmt.Sprintf("[%s] ARP Reply diterima. MAC untuk %s adalah %s", h.GetName(), arp.SenderIP, arp.SenderMAC)
	fmt.Println(summary)
	if h.bus != nil {
		h.bus.Publish(event.SimEvent{
			Type:    event.EventARPReply,
			From:    h.GetName(),
			To:      "SYSTEM",
			Layer:   2,
			Summary: summary,
		})
	}

	// Flush pending queue — packets that were waiting for this ARP resolution
	packets, exists := h.pendingQueue[arp.SenderIP]
	if !exists {
		return
	}
	flushSummary := fmt.Sprintf("[%s] Mengirim %d paket tertunda ke %s (MAC: %s)",
		h.GetName(), len(packets), arp.SenderIP, arp.SenderMAC)
	fmt.Println(flushSummary)
	for _, payload := range packets {
		h.sendEthernet(arp.SenderMAC, layer2.EtherTypeIPv4, payload)
	}
	delete(h.pendingQueue, arp.SenderIP)
}

func (h *Host) handleARPRequest(iface *core.Interface, arp *layer2.ARPMessage) {
	h.ARPCache[arp.SenderIP] = arp.SenderMAC // Cache opportunistically
	if arp.TargetIP == h.IPAddress {
		summary := fmt.Sprintf("[%s] Menerima ARP Request dari %s, membalas dengan ARP Reply (MAC: %s)",
			h.GetName(), arp.SenderIP, iface.MACAddress)
		fmt.Println(summary)
		if h.bus != nil {
			h.bus.Publish(event.SimEvent{
				Type:    event.EventARPReply,
				From:    h.GetName(),
				To:      arp.SenderIP,
				Layer:   2,
				Summary: summary,
			})
		}
		reply := &layer2.ARPMessage{
			Opcode:    2,
			SenderMAC: iface.MACAddress,
			SenderIP:  h.IPAddress,
			TargetMAC: arp.SenderMAC,
			TargetIP:  arp.SenderIP,
		}
		h.sendEthernet(arp.SenderMAC, layer2.EtherTypeARP, reply.ToBytes())
	}
}

func (h *Host) sendARPRequest(targetIP string) {
	base, _ := h.Node.(*core.NodeBase)
	iface := base.Interfaces[1]
	if iface == nil {
		return
	}

	arp := &layer2.ARPMessage{
		Opcode:    1,
		SenderMAC: iface.MACAddress,
		SenderIP:  h.IPAddress,
		TargetMAC: "00:00:00:00:00:00",
		TargetIP:  targetIP,
	}
	h.sendEthernet("ff:ff:ff:ff:ff:ff", layer2.EtherTypeARP, arp.ToBytes())
}

func (h *Host) sendEthernet(dstMAC string, etherType uint16, payload []byte) {
	base, _ := h.Node.(*core.NodeBase)
	iface := base.Interfaces[1]
	if iface == nil {
		return
	}

	frame := &layer2.EthernetFrame{
		DstMAC:    dstMAC,
		SrcMAC:    iface.MACAddress,
		VLANID:    0,
		EtherType: etherType,
		Payload:   payload,
	}

	if h.bus != nil {
		summary := fmt.Sprintf("[%s] Mengirim Frame ke %s", h.GetName(), dstMAC)
		fmt.Println(summary)
		h.bus.Publish(event.SimEvent{
			Type:    event.EventPacketSent,
			From:    h.GetName(),
			To:      "SYSTEM",
			Layer:   2,
			Summary: summary,
		})
	}
	iface.Send(frame.ToBytes())
}

// ──────────────────────────────────────────────────────────────────────────────
// Helpers
// ──────────────────────────────────────────────────────────────────────────────

func splitCIDR(cidr string) (string, string) {
	parts := strings.Split(cidr, "/")
	if len(parts) != 2 {
		return cidr, "/24"
	}
	return parts[0], "/" + parts[1]
}

// sameSubnet checks if two IPs are in the same subnet given a mask string like "/24" or "/8".
func sameSubnet(ipA, ipB, mask string) bool {
	// Parse prefix length from mask string
	pfxStr := strings.TrimPrefix(mask, "/")
	pfxLen := 24 // default
	if pfxStr != "" {
		fmt.Sscanf(pfxStr, "%d", &pfxLen)
	}

	aBytes := parseIPToUint32(ipA)
	bBytes := parseIPToUint32(ipB)

	var netMask uint32
	if pfxLen > 0 {
		netMask = ^uint32(0) << (32 - pfxLen)
	}

	return (aBytes & netMask) == (bBytes & netMask)
}

// parseIPToUint32 converts "a.b.c.d" to uint32. Returns 0 on error.
func parseIPToUint32(ip string) uint32 {
	var a, b, c, d int
	n, _ := fmt.Sscanf(ip, "%d.%d.%d.%d", &a, &b, &c, &d)
	if n != 4 {
		return 0
	}
	return uint32(a)<<24 | uint32(b)<<16 | uint32(c)<<8 | uint32(d)
}

// arpCacheString formats the host's ARP cache for CLI display.
func (h *Host) arpCacheString() string {
	if len(h.ARPCache) == 0 {
		return fmt.Sprintf("[%s] ARP Cache kosong", h.GetName())
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[%s] ARP Cache:\n", h.GetName()))
	sb.WriteString("  IP Address        MAC Address\n")
	sb.WriteString("  ---------------   -----------------\n")
	for ip, mac := range h.ARPCache {
		sb.WriteString(fmt.Sprintf("  %-17s  %s\n", ip, mac))
	}
	return sb.String()
}

// ──────────────────────────────────────────────────────────────────────────────
// UDP send / listen commands
// ──────────────────────────────────────────────────────────────────────────────

// SendUDP builds a UDP datagram with checksum and sends it as an IP packet.
func (h *Host) SendUDP(destIP string, srcPort, dstPort uint16, payload []byte) {
	datagram := &layer4.UDPDatagram{
		SrcPort: srcPort,
		DstPort: dstPort,
		Payload: payload,
	}
	// ToBytes sets the Length field
	dgBytes := datagram.ToBytes()

	// Calculate and embed checksum
	checksum := layer4.CalculateUDPChecksum(h.IPAddress, destIP, datagram)
	binary.BigEndian.PutUint16(dgBytes[6:8], checksum)

	ipPkt := &IPPacket{
		VersionIHL: 0x45,
		TTL:        64,
		Protocol:   17, // UDP
		SourceIP:   h.IPAddress,
		DestIP:     destIP,
		Payload:    dgBytes,
	}

	summary := fmt.Sprintf("[%s] Mengirim UDP datagram ke %s:%d (%d bytes)", h.GetName(), destIP, dstPort, len(payload))
	fmt.Println(summary)
	if h.bus != nil {
		h.bus.Publish(event.SimEvent{
			Type:    event.EventPacketSent,
			From:    h.GetName(),
			To:      destIP,
			Layer:   4,
			Summary: summary,
		})
	}

	h.SendIP(destIP, ipPkt.ToBytes())
}

func (h *Host) doUDPSend(destIP, portStr, message string, result chan string) {
	go func() {
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			result <- "[Error] port tidak valid (harus 1-65535)"
			return
		}

		// Use a fixed ephemeral source port for CLI-initiated sends
		var srcPort uint16 = 12345
		h.SendUDP(destIP, srcPort, uint16(port), []byte(message))
		result <- fmt.Sprintf("[%s] UDP datagram terkirim ke %s:%d — \"%s\"", h.GetName(), destIP, port, message)
	}()
}

func (h *Host) doUDPListen(portStr string) string {
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "[Error] port tidak valid (harus 1-65535)"
	}

	p := uint16(port)

	h.udpHandlerMu.Lock()
	if _, exists := h.udpHandlers[p]; exists {
		h.udpHandlerMu.Unlock()
		return fmt.Sprintf("[%s] Sudah mendengarkan UDP di port %d", h.GetName(), port)
	}

	ch := make(chan core.IncomingUDP, 64)
	h.udpHandlers[p] = ch
	h.udpHandlerMu.Unlock()

	// Spawn a goroutine that reads incoming datagrams and logs them
	go func() {
		for msg := range ch {
			summary := fmt.Sprintf("[%s] UDP port %d ← dari %s:%d: %q",
				h.GetName(), port, msg.SrcIP, msg.SrcPort, string(msg.Data))
			fmt.Println(summary)
			if h.bus != nil {
				h.bus.Publish(event.SimEvent{
					Type:    event.EventPacketSent,
					From:    msg.SrcIP,
					To:      h.GetName(),
					Layer:   4,
					Summary: summary,
				})
			}
		}
	}()

	return fmt.Sprintf("[%s] Mendengarkan UDP di port %d", h.GetName(), port)
}

// ──────────────────────────────────────────────────────────────────────────────
// Exported helpers for MagiSocket (layer7) integration
// ──────────────────────────────────────────────────────────────────────────────

// GetIPAddress returns the host's IP address.
func (h *Host) GetIPAddress() string { return h.IPAddress }

// GetBus returns the host's event bus.
func (h *Host) GetBus() *event.Bus { return h.bus }

// GetTCPSendFn returns the send function used to inject TCP segments into the IP layer.
func (h *Host) GetTCPSendFn() func(destIP string, segBytes []byte) {
	return h.getTCPSendFn()
}

// AllocateEphemeralPort returns an available ephemeral port number.
func (h *Host) AllocateEphemeralPort() (uint16, bool) {
	return h.allocateEphemeralPort()
}

// RegisterTCPListener registers a listener socket on the given port.
func (h *Host) RegisterTCPListener(port uint16, sock *layer4.TCPSocket) {
	h.tcpSocketMu.Lock()
	defer h.tcpSocketMu.Unlock()
	h.tcpListeners[port] = sock
}

// UnregisterTCPListener removes a listener socket from the given port.
func (h *Host) UnregisterTCPListener(port uint16) {
	h.tcpSocketMu.Lock()
	defer h.tcpSocketMu.Unlock()
	delete(h.tcpListeners, port)
}

// RegisterTCPConnection registers an established TCP connection by 4-tuple key.
// Key format: "remoteIP:remotePort:localPort".
func (h *Host) RegisterTCPConnection(key string, sock *layer4.TCPSocket) {
	h.tcpSocketMu.Lock()
	defer h.tcpSocketMu.Unlock()
	h.tcpConnections[key] = sock
}

// UnregisterTCPConnection removes an established TCP connection.
func (h *Host) UnregisterTCPConnection(key string) {
	h.tcpSocketMu.Lock()
	defer h.tcpSocketMu.Unlock()
	delete(h.tcpConnections, key)
}

// RegisterUDPHandler registers a channel to receive UDP datagrams on the given port.
func (h *Host) RegisterUDPHandler(port uint16, ch chan core.IncomingUDP) {
	h.udpHandlerMu.Lock()
	defer h.udpHandlerMu.Unlock()
	h.udpHandlers[port] = ch
}

// UnregisterUDPHandler removes the UDP handler for the given port.
func (h *Host) UnregisterUDPHandler(port uint16) {
	h.udpHandlerMu.Lock()
	defer h.udpHandlerMu.Unlock()
	delete(h.udpHandlers, port)
}