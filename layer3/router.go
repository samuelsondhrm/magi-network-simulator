package layer3

import (
	"encoding/binary"
	"fmt"
	"magi/core"
	"magi/event"
	"magi/layer2" // Ditambahkan untuk akses L2 Ethernet & ARP Cache
	"magi/rip"
	"strings"
)

type RoutingEntry struct {
	DestNetwork  string // CIDR network address, e.g. "192.168.1.0/24" atau "0.0.0.0/0"
	PrefixLen    int
	NextHopIP    string
	OutInterface int // port number
}

type Router struct {
	core.Node
	RoutingTable []RoutingEntry
	arpCache     *layer2.ARPCache // Diperlukan untuk Step 5: Resolve next hop MAC
	vlanCache    map[string]int
	bus          *event.Bus
	ripEngine    *rip.Engine
}

func NewRouter(name string, bus *event.Bus) *Router {
	base := core.NewNodeBase(name, core.NodeTypeRouter)
	r := &Router{
		Node:         base,
		RoutingTable: []RoutingEntry{},
		arpCache:     layer2.NewARPCache(), // Inisialisasi thread-safe ARP cache
		vlanCache:    make(map[string]int),
		bus:          bus,
	}
	r.ripEngine = rip.NewEngine(r, bus)
	r.ripEngine.SetSendFn(r.sendRIPPacket)
	return r
}

// sendRIPPacket is the callback registered with the RIP engine.
// It encapsulates the raw RIP payload in UDP/IP/Ethernet and transmits.
func (r *Router) sendRIPPacket(port int, destIP string, ripPayload []byte) {
	base := r.Node.(*core.NodeBase)
	iface := base.Interfaces[port]
	if iface == nil {
		return
	}

	// Build UDP datagram: src port 520, dst port 520
	dg := make([]byte, 8+len(ripPayload))
	binary.BigEndian.PutUint16(dg[0:2], rip.RIPPort)
	binary.BigEndian.PutUint16(dg[2:4], rip.RIPPort)
	binary.BigEndian.PutUint16(dg[4:6], uint16(len(dg)))
	// checksum = 0 (optional in sim)
	copy(dg[8:], ripPayload)

	// Build IP packet
	ipPkt := &IPPacket{
		VersionIHL: 0x45,
		TTL:        64,
		Protocol:   17, // UDP
		SourceIP:   iface.IPAddress,
		DestIP:     destIP,
		Payload:    dg,
	}

	// Build Ethernet frame and send
	frame := &layer2.EthernetFrame{
		DstMAC:    "ff:ff:ff:ff:ff:ff",
		SrcMAC:    iface.MACAddress,
		VLANID:    0,
		EtherType: layer2.EtherTypeIPv4,
		Payload:   ipPkt.ToBytes(),
	}
	iface.Send(frame.ToBytes())
}

func (r *Router) AddRoute(destNetwork string, prefixLen int, nextHop string, outInterface int) {
	r.RoutingTable = append(r.RoutingTable, RoutingEntry{
		DestNetwork:  destNetwork,
		PrefixLen:    prefixLen,
		NextHopIP:    nextHop,
		OutInterface: outInterface,
	})
}

// RemoveRoute removes all routes matching the given destination network and prefix length.
// This is used by RIP to remove stale routes before updating.
func (r *Router) RemoveRoute(destNetwork string, prefixLen int) {
	filtered := make([]RoutingEntry, 0, len(r.RoutingTable))
	for _, entry := range r.RoutingTable {
		if entry.DestNetwork != destNetwork || entry.PrefixLen != prefixLen {
			filtered = append(filtered, entry)
		}
	}
	r.RoutingTable = filtered
}

// Base returns the underlying NodeBase for topology and CLI integration.
func (r *Router) Base() *core.NodeBase {
	return r.Node.(*core.NodeBase)
}

// isLocalIP checks if the given IP belongs to one of the router's own interfaces.
// Returns the matching interface if found.
func (r *Router) isLocalIP(ip string) (*core.Interface, bool) {
	base := r.Node.(*core.NodeBase)
	for _, iface := range base.Interfaces {
		if iface.IPAddress == ip {
			return iface, true
		}
	}
	return nil, false
}

func (r *Router) Run() {
	base := r.Node.(*core.NodeBase)
	for {
		select {
		case frame := <-base.InputChan:
			r.HandleReceive(frame.Interface, frame.Data)
		case cmd := <-base.CmdChan:
			r.HandleCommand(cmd)
		case <-base.StopChan:
			return
		}
	}
}

func (r *Router) HandleCommand(cmd core.Command) {
	switch cmd.Action {
	case "route":
		cmd.Result <- r.routeTableString()
		return
	case "rip":
		cmd.Result <- r.handleRIPCommand(cmd.Args)
		return
	case "arp":
		table := r.arpCache.GetTable()
		if len(table) == 0 {
			cmd.Result <- fmt.Sprintf("[%s] ARP Cache kosong", r.GetName())
			return
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("[%s] ARP Cache:\n", r.GetName()))
		sb.WriteString("  IP Address        MAC Address\n")
		sb.WriteString("  ---------------   -----------------\n")
		for ip, mac := range table {
			sb.WriteString(fmt.Sprintf("  %-17s  %s\n", ip, mac))
		}
		cmd.Result <- sb.String()
		return
	}
	base := r.Node.(*core.NodeBase)
	base.HandleCommand(cmd)
}

func (r *Router) handleRIPCommand(args []string) string {
	if len(args) == 0 {
		return "[Error] usage: <router> rip enable | disable | neighbors <ip1> [ip2] ... | status"
	}
	switch args[0] {
	case "enable":
		r.ripEngine.Enable()
		return fmt.Sprintf("[%s] RIPv2 enabled", r.GetName())
	case "disable":
		r.ripEngine.Disable()
		return fmt.Sprintf("[%s] RIPv2 disabled", r.GetName())
	case "neighbors":
		if len(args) < 2 {
			return "[Error] usage: <router> rip neighbors <ip1> [ip2] ..."
		}
		// Set neighbors on all interfaces for simplicity
		neighbors := make(map[int][]string)
		for _, ip := range args[1:] {
			// For simplicity, broadcast to all interfaces
			for port := range r.Base().Interfaces {
				neighbors[port] = append(neighbors[port], ip)
			}
		}
		r.ripEngine.SetNeighbors(neighbors)
		return fmt.Sprintf("[%s] RIPv2 neighbors set: %v", r.GetName(), args[1:])
	case "status":
		return fmt.Sprintf("[%s] RIPv2: %s, %d learned routes\n%s",
			r.GetName(),
			map[bool]string{true: "enabled", false: "disabled"}[r.ripEngine.IsEnabled()],
			r.ripEngine.RouteCount(),
			r.ripEngine.String())
	default:
		return "[Error] usage: <router> rip enable | disable | neighbors <ip1> [ip2] ... | status"
	}
}

// HandleReceive processes an incoming frame.
// Mengubah dari penerima IP Packet menjadi penerima Ethernet Frame (sama seperti Host)
func (r *Router) HandleReceive(iface *core.Interface, data []byte) {
	ethFrame, err := layer2.EthernetFrameFromBytes(data)
	if err != nil {
		return
	}

	// Filter MAC (terima jika broadcast atau menuju MAC interface ini)
	if ethFrame.DstMAC != "ff:ff:ff:ff:ff:ff" && ethFrame.DstMAC != iface.MACAddress {
		return
	}

	switch ethFrame.EtherType {
	case layer2.EtherTypeARP:
		r.handleARP(iface, ethFrame)
	case layer2.EtherTypeIPv4:
		pkt, err := IPPacketFromBytes(ethFrame.Payload)
		if err != nil {
			return
		}

		if r.bus != nil {
			summary := fmt.Sprintf("[%s] Menerima IP Packet dari %s ke %s (TTL=%d)", r.GetName(), pkt.SourceIP, pkt.DestIP, pkt.TTL)
			fmt.Println(summary)
			r.bus.Publish(event.SimEvent{
				Type:    "PACKET_RECEIVED",
				From:    r.GetName(),
				To:      pkt.DestIP,
				Layer:   3,
				Summary: summary,
			})
		}

		r.ForwardPacket(iface, pkt)
	}
}

// ForwardPacket memproses IP Packet sesuai kaidah OSI Layer 3
func (r *Router) ForwardPacket(inIface *core.Interface, pkt *IPPacket) {
	headerBytes := pkt.ToBytes()[:20]
	// The standard check: sum all 16-bit words including checksum → result should be 0xFFFF
	// Alternative: zero checksum in copy, recalculate, compare
	origChecksum := pkt.Checksum
	headerCopy := make([]byte, 20)
	copy(headerCopy, headerBytes)
	headerCopy[10] = 0
	headerCopy[11] = 0
	calculatedChecksum := CalculateIPv4Checksum(headerCopy)
	if origChecksum != calculatedChecksum {
		fmt.Printf("[%s] Packet dropped: invalid checksum (got 0x%04x, want 0x%04x)\n", r.GetName(), origChecksum, calculatedChecksum)
		return
	}
	
	_, isLocal := r.isLocalIP(pkt.DestIP)
	isBroadcast := pkt.DestIP == "255.255.255.255" || pkt.DestIP == "224.0.0.9" // 224.0.0.9 adalah standar RIPv2

	if isLocal || isBroadcast {
		r.handleLocalPacket(inIface, pkt)
		return
	}

	// Step 1: Validasi checksum
	// Serialize header with checksum field intact, then verify

	// Step 2: Kurangi TTL dan periksa
	if pkt.TTL <= 1 {
		r.sendICMPTimeExceeded(inIface, pkt)
		return
	}
	pkt.TTL--

	// Step 3: Recalculate checksum (zero it; ToBytes will auto-calculate)
	pkt.Checksum = 0

	// Step 4: Longest Prefix Match
	entry, err := r.findRoute(pkt.DestIP)
	if err != nil {
		r.sendICMPUnreachable(inIface, pkt)
		return
	}

	// Step 5: Resolve next hop MAC via ARP
	nextHop := entry.NextHopIP
	if nextHop == "" || nextHop == "0.0.0.0" {
		nextHop = pkt.DestIP // Jaringan directly connected
	}

	base := r.Node.(*core.NodeBase)
	// Diasumsikan base.Interfaces dapat diakses seperti di layer2/host.go
	outIface := base.Interfaces[entry.OutInterface]
	if outIface == nil {
		return
	}

	mac, found := r.arpCache.Lookup(nextHop)
	if found {
		// Step 6 & 7: Enkapsulasi ulang ke EthernetFrame dan kirim
		vlanID := r.vlanCache[nextHop] // Ambil VLAN dari memori
		r.sendEthernet(outIface, mac, layer2.EtherTypeIPv4, vlanID, pkt.ToBytes())
	} else {
		// Simpan paket di pending queue dan kirim ARP Request
		r.arpCache.Enqueue(nextHop, pkt.ToBytes())
		r.sendARPRequest(outIface, nextHop)
	}
}

// ---- Blok Helper ICMP ----

func (r *Router) sendICMPTimeExceeded(inIface *core.Interface, origPkt *IPPacket) {
	icmpMsg := NewTimeExceeded(origPkt.ToBytes())
	r.sendICMPError(inIface, origPkt.SourceIP, icmpMsg)
}

func (r *Router) sendICMPUnreachable(inIface *core.Interface, origPkt *IPPacket) {
	icmpMsg := NewUnreachable(origPkt.ToBytes())
	r.sendICMPError(inIface, origPkt.SourceIP, icmpMsg)
}

func (r *Router) sendICMPError(outIface *core.Interface, destIP string, icmpMsg *ICMPMessage) {
	replyPkt := &IPPacket{
		VersionIHL:      0x45,
		TOS:             0,
		TTL:             64,
		Protocol:        1, // ICMP
		SourceIP:        outIface.IPAddress,
		DestIP:          destIP,
		Payload:         icmpMsg.ToBytes(),
	}
	
	// Routing normal untuk membalas ICMP error
	entry, err := r.findRoute(destIP)
	if err != nil {
		return
	}
	nextHop := entry.NextHopIP
	if nextHop == "" || nextHop == "0.0.0.0" {
		nextHop = destIP
	}

	base := r.Node.(*core.NodeBase)
	routeIface := base.Interfaces[entry.OutInterface]
	if routeIface == nil {
		return
	}

	mac, found := r.arpCache.Lookup(nextHop)
	if found {
		vlanID := r.vlanCache[nextHop] // Ambil VLAN dari memori
		r.sendEthernet(routeIface, mac, layer2.EtherTypeIPv4, vlanID, replyPkt.ToBytes())
	} else {
		r.arpCache.Enqueue(nextHop, replyPkt.ToBytes())
		r.sendARPRequest(routeIface, nextHop)
	}
}

// ---- Blok Helper ARP ----

func (r *Router) handleARP(iface *core.Interface, ethFrame *layer2.EthernetFrame) {
	arpMsg, err := layer2.ARPMessageFromBytes(ethFrame.Payload)
	if err != nil {
		return
	}
	r.vlanCache[arpMsg.SenderIP] = ethFrame.VLANID
	if arpMsg.Opcode == layer2.ARPRequest {
		if arpMsg.TargetIP == iface.IPAddress {
			r.arpCache.Store(arpMsg.SenderIP, arpMsg.SenderMAC)
			reply := &layer2.ARPMessage{
				Opcode:    layer2.ARPReply,
				SenderMAC: iface.MACAddress,
				SenderIP:  iface.IPAddress,
				TargetMAC: arpMsg.SenderMAC,
				TargetIP:  arpMsg.SenderIP,
			}
			r.sendEthernet(iface, arpMsg.SenderMAC, layer2.EtherTypeARP, ethFrame.VLANID, reply.ToBytes())
		}
	} else if arpMsg.Opcode == layer2.ARPReply {
		r.arpCache.Store(arpMsg.SenderIP, arpMsg.SenderMAC)
		packets := r.arpCache.Flush(arpMsg.SenderIP)
		for _, p := range packets {
			r.sendEthernet(iface, arpMsg.SenderMAC, layer2.EtherTypeIPv4, ethFrame.VLANID, p)
		}
	}
}

func (r *Router) sendARPRequest(iface *core.Interface, targetIP string) {
	arpReq := &layer2.ARPMessage{
		Opcode:    layer2.ARPRequest,
		SenderMAC: iface.MACAddress,
		SenderIP:  iface.IPAddress,
		TargetMAC: "00:00:00:00:00:00",
		TargetIP:  targetIP,
	}
	
	if r.bus != nil {
		r.bus.Publish(event.SimEvent{
			Type:    "ARP_REQUEST", 
			From:    r.GetName(),
			To:      "BROADCAST",
			Layer:   2,
			Summary: fmt.Sprintf("[%s] Memulai ARP Request untuk %s via port %d", r.GetName(), targetIP, iface.Port),
		})
	}
	r.sendEthernet(iface, "ff:ff:ff:ff:ff:ff", layer2.EtherTypeARP, 0, arpReq.ToBytes())
}

func (r *Router) sendEthernet(iface *core.Interface, dstMAC string, etherType uint16, vlanID int, payload []byte) {
	frame := &layer2.EthernetFrame{
		DstMAC:    dstMAC,
		SrcMAC:    iface.MACAddress,
		VLANID:    vlanID,
		EtherType: etherType,
		Payload:   payload,
	}
	
	if r.bus != nil {
		r.bus.Publish(event.SimEvent{
			Type:    "PACKET_SENT", 
			From:    r.GetName(),
			To:      "SYSTEM",
			Layer:   2,
			Summary: fmt.Sprintf("[%s] Mengirim Frame via port %d ke %s", r.GetName(), iface.Port, dstMAC),
		})
	}
	iface.Send(frame.ToBytes())
}

// handleLocalPacket processes packets destined for one of the router's own IPs.
// Handles ICMP Echo Request (ping to router) and RIPv2 UDP packets on port 520.
func (r *Router) handleLocalPacket(iface *core.Interface, pkt *IPPacket) {
	switch pkt.Protocol {
	case 1: // ICMP
		r.handleLocalICMP(iface, pkt)
	case 17: // UDP
		r.handleLocalUDP(iface, pkt)
	}
}

func (r *Router) handleLocalICMP(iface *core.Interface, pkt *IPPacket) {
	icmpMsg, err := ICMPMessageFromBytes(pkt.Payload)
	if err != nil {
		return
	}

	if icmpMsg.Type == ICMPTypeEchoRequest {
		summary := fmt.Sprintf("[%s] Menerima ICMP Echo Request dari %s, membalas Echo Reply", r.GetName(), pkt.SourceIP)
		fmt.Println(summary)
		if r.bus != nil {
			r.bus.Publish(event.SimEvent{
				Type:    event.EventICMPReply,
				From:    r.GetName(),
				To:      pkt.SourceIP,
				Layer:   3,
				Summary: summary,
			})
		}

		reply := NewEchoReply(icmpMsg.ID, icmpMsg.SeqNum, icmpMsg.Payload)
		replyPkt := &IPPacket{
			VersionIHL: 0x45,
			TTL:        64,
			Protocol:   1,
			SourceIP:   pkt.DestIP,
			DestIP:     pkt.SourceIP,
			Payload:    reply.ToBytes(),
		}

		// Route the reply back
		entry, err := r.findRoute(pkt.SourceIP)
		if err != nil {
			return
		}
		nextHop := entry.NextHopIP
		if nextHop == "" || nextHop == "0.0.0.0" {
			nextHop = pkt.SourceIP
		}

		base := r.Node.(*core.NodeBase)
		outIface := base.Interfaces[entry.OutInterface]
		if outIface == nil {
			return
		}

		mac, found := r.arpCache.Lookup(nextHop)
		if found {
			vlanID := r.vlanCache[nextHop] // Ambil VLAN dari memori
			r.sendEthernet(outIface, mac, layer2.EtherTypeIPv4, vlanID, replyPkt.ToBytes())
		} else {
			r.arpCache.Enqueue(nextHop, replyPkt.ToBytes())
			r.sendARPRequest(outIface, nextHop)
		}
	}
}

func (r *Router) handleLocalUDP(iface *core.Interface, pkt *IPPacket) {
	// Parse UDP header (first 8 bytes)
	if len(pkt.Payload) < 8 {
		return
	}
	srcPort := uint16(pkt.Payload[0])<<8 | uint16(pkt.Payload[1])
	dstPort := uint16(pkt.Payload[2])<<8 | uint16(pkt.Payload[3])
	udpLen := uint16(pkt.Payload[4])<<8 | uint16(pkt.Payload[5])

	if dstPort != rip.RIPPort {
		return // Not a RIP packet
	}

	payload := pkt.Payload[8:udpLen]
	ripPkt, err := rip.PacketFromBytes(payload)
	if err != nil {
		fmt.Printf("[%s] RIP parse error from %s:%d: %v\n", r.GetName(), pkt.SourceIP, srcPort, err)
		return
	}

	// Process the RIP packet
	r.ripEngine.HandlePacket(ripPkt, pkt.SourceIP, iface.Port)
}

// findRoute performs Longest Prefix Match against the routing table.
func (r *Router) findRoute(destIP string) (*RoutingEntry, error) {
	destUint32, err := ipToUint32(destIP)
	if err != nil {
		return nil, fmt.Errorf("router: invalid destination IP '%s': %w", destIP, err)
	}

	var best *RoutingEntry
	for i := range r.RoutingTable {
		entry := &r.RoutingTable[i]

		network := entry.DestNetwork
		if idx := strings.Index(network, "/"); idx != -1 {
			network = network[:idx]
		}

		netUint32, err := ipToUint32(network)
		if err != nil {
			continue
		}

		mask := prefixLenToMask(entry.PrefixLen)

		if (destUint32 & mask) == (netUint32 & mask) {
			if best == nil || entry.PrefixLen > best.PrefixLen {
				best = entry
			}
		}
	}

	if best == nil {
		return nil, fmt.Errorf("router: no route to host %s", destIP)
	}
	return best, nil
}

// ipToUint32 converts a dotted-decimal IPv4 string to a uint32. No net package used.
func ipToUint32(ip string) (uint32, error) {
	b, err := parseIP(ip)
	if err != nil {
		return 0, fmt.Errorf("invalid IPv4 address '%s': %w", ip, err)
	}
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]), nil
}

// prefixLenToMask converts a prefix length (0–32) to a uint32 subnet mask.
func prefixLenToMask(prefixLen int) uint32 {
	if prefixLen <= 0 {
		return 0
	}
	if prefixLen >= 32 {
		return 0xFFFFFFFF
	}
	return ^uint32(0) << (32 - prefixLen)
}

func (r *Router) routeTableString() string {
	if len(r.RoutingTable) == 0 {
		return fmt.Sprintf("[%s] Routing table kosong", r.GetName())
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[%s] Routing Table:\n", r.GetName()))
	sb.WriteString("  Destination         Next Hop        Iface  PfxLen\n")
	sb.WriteString("  ------------------  --------------  -----  ------\n")
	for _, entry := range r.RoutingTable {
		sb.WriteString(fmt.Sprintf("  %-18s  %-14s  %-5d  %d\n",
			entry.DestNetwork, entry.NextHopIP, entry.OutInterface, entry.PrefixLen))
	}
	return sb.String()
}
// UpdateOrAddRoute memperbarui route jika prefix sama, atau menambah baru jika belum ada
func (r *Router) UpdateOrAddRoute(destNetwork string, prefixLen int, nextHop string, outInterface int) {
	for i, entry := range r.RoutingTable {
		if entry.DestNetwork == destNetwork && entry.PrefixLen == prefixLen {
			r.RoutingTable[i].NextHopIP = nextHop
			r.RoutingTable[i].OutInterface = outInterface
			return
		}
	}
	r.AddRoute(destNetwork, prefixLen, nextHop, outInterface)
}