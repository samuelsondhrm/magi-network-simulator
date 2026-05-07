package layer3

import (
	"fmt"
	"magi/core"
	"magi/event"
	"strings"
)

type RoutingEntry struct {
	DestNetwork  string // CIDR network address, e.g. "192.168.1.0/24" or "0.0.0.0/0"
	PrefixLen    int
	NextHopIP    string
	OutInterface int // port number
}

type Router struct {
	core.Node
	RoutingTable []RoutingEntry
	bus          *event.Bus
}

func NewRouter(name string, bus *event.Bus) *Router {
	base := core.NewNodeBase(name, core.NodeTypeRouter)
	return &Router{
		Node:         base,
		RoutingTable: []RoutingEntry{},
		bus:          bus,
	}
}

func (r *Router) AddRoute(destNetwork string, prefixLen int, nextHop string, outInterface int) {
	r.RoutingTable = append(r.RoutingTable, RoutingEntry{
		DestNetwork:  destNetwork,
		PrefixLen:    prefixLen,
		NextHopIP:    nextHop,
		OutInterface: outInterface,
	})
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
	if cmd.Action == "route" {
		cmd.Result <- r.routeTableString()
		return
	}
	base := r.Node.(*core.NodeBase)
	base.HandleCommand(cmd)
}

// HandleReceive processes an incoming IP packet.
// TODO (Mikhael): implement ForwardPacket() and call it from here.
func (r *Router) HandleReceive(iface *core.Interface, data []byte) {
	pkt, err := IPPacketFromBytes(data)
	if err != nil {
		return
	}

	if r.bus != nil {
		summary := fmt.Sprintf("[%s] Menerima IP Packet dari %s ke %s (TTL=%d)", r.GetName(), pkt.SourceIP, pkt.DestIP, pkt.TTL)
		fmt.Println(summary)
		r.bus.Publish(event.SimEvent{
			Type:    event.EventPacketSent,
			From:    r.GetName(),
			To:      pkt.DestIP,
			Layer:   3,
			Summary: summary,
		})
	}

	// Mikhael: call ForwardPacket(iface, pkt) here once implemented.
}

// findRoute performs Longest Prefix Match against the routing table.
// Returns the entry with the longest matching prefix, or error if no route found.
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
// e.g. 24 → 0xFFFFFF00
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
