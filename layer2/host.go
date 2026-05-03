package layer2

import (
	"fmt"
	"magi/core"
	"magi/event"
	"strings"
)

// Host represents an end-device in the network.
type Host struct {
	core.Node
	IPAddress      string              
	SubnetMask     string              
	DefaultGateway string
	ARPCache       map[string]string   // IP -> MAC
	pendingQueue   map[string][][]byte // IP -> pending L3 bytes
	bus            *event.Bus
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
		Node:           base,
		IPAddress:      ip,
		SubnetMask:     mask,
		DefaultGateway: gateway,
		ARPCache:       make(map[string]string),
		pendingQueue:   make(map[string][][]byte),
		bus:            bus,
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

// HandleCommand intercepts CLI commands routed to this host.
func (h *Host) HandleCommand(cmd core.Command) {
	switch cmd.Action {
	case "ping":
		if len(cmd.Args) == 1 {
			targetIP := cmd.Args[0]
			h.SendIP(targetIP, []byte("DUMMY_ICMP_ECHO_REQUEST"))
			cmd.Result <- fmt.Sprintf("[%s] Ping dipicu ke %s (Cek log terminal untuk proses ARP)", h.GetName(), targetIP)
		} else {
			cmd.Result <- fmt.Sprintf("[Error] usage: <host> ping <ip>")
		}
	case "arp":
		cmd.Result <- h.arpCacheString()
	default:
		base, _ := h.Node.(*core.NodeBase)
		base.HandleCommand(cmd)
	}
}

// HandleReceive processes incoming frames.
func (h *Host) HandleReceive(iface *core.Interface, data []byte) {
	ethFrame, err := EthernetFrameFromBytes(data)
	if err != nil {
		return 
	}

	if ethFrame.DstMAC != "ff:ff:ff:ff:ff:ff" && ethFrame.DstMAC != iface.MACAddress {
		return
	}

	switch ethFrame.EtherType {
	case EtherTypeARP: // 0x0806
		arpMsg, err := ARPMessageFromBytes(ethFrame.Payload)
		if err == nil {
			if arpMsg.Opcode == 1 {
				h.handleARPRequest(iface, arpMsg)
			} else if arpMsg.Opcode == 2 {
				h.handleARPReply(arpMsg)
			}
		}
	case EtherTypeIPv4: // 0x0800
		summary := fmt.Sprintf("[%s] Menerima IP Packet dari MAC %s", h.GetName(), ethFrame.SrcMAC)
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
}

// SendIP is the entry point for sending L3 packets.
func (h *Host) SendIP(destIP string, l3Bytes []byte) {
	nextHopIP := destIP

	if !strings.HasPrefix(destIP, getSubnetPrefix(h.IPAddress, h.SubnetMask)) {
		nextHopIP = h.DefaultGateway
		if nextHopIP == "" {
			fmt.Printf("[%s] No route to host %s\n", h.GetName(), destIP)
			return
		}
	}

	mac, found := h.ARPCache[nextHopIP]
	if found {
		h.sendEthernet(mac, EtherTypeIPv4, l3Bytes)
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

func (h *Host) handleARPReply(arp *ARPMessage) {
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
		h.sendEthernet(arp.SenderMAC, EtherTypeIPv4, payload)
	}
	delete(h.pendingQueue, arp.SenderIP)
}

func (h *Host) handleARPRequest(iface *core.Interface, arp *ARPMessage) {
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
		reply := &ARPMessage{
			Opcode:    2,
			SenderMAC: iface.MACAddress,
			SenderIP:  h.IPAddress,
			TargetMAC: arp.SenderMAC,
			TargetIP:  arp.SenderIP,
		}
		h.sendEthernet(arp.SenderMAC, EtherTypeARP, reply.ToBytes())
	}
}

func (h *Host) sendARPRequest(targetIP string) {
	base, _ := h.Node.(*core.NodeBase)
	iface := base.Interfaces[1] 
	if iface == nil {
		return
	}

	arp := &ARPMessage{
		Opcode:    1,
		SenderMAC: iface.MACAddress,
		SenderIP:  h.IPAddress,
		TargetMAC: "00:00:00:00:00:00",
		TargetIP:  targetIP,
	}
	h.sendEthernet("ff:ff:ff:ff:ff:ff", EtherTypeARP, arp.ToBytes())
}

func (h *Host) sendEthernet(dstMAC string, etherType uint16, payload []byte) {
	base, _ := h.Node.(*core.NodeBase)
	iface := base.Interfaces[1] 
	if iface == nil {
		return
	}

	frame := &EthernetFrame{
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

func splitCIDR(cidr string) (string, string) {
	parts := strings.Split(cidr, "/")
	if len(parts) != 2 {
		return cidr, "/24"
	}
	return parts[0], "/" + parts[1]
}

func getSubnetPrefix(ip, mask string) string {
	parts := strings.Split(ip, ".")
	if len(parts) < 3 { return ip }
	if mask == "/24" { return parts[0] + "." + parts[1] + "." + parts[2] }
	return parts[0]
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