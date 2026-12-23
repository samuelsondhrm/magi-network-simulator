package rip

import (
	"fmt"
	"magi/core"
	"magi/event"
	"strings"
	"sync"
	"time"
)

// RouterInterface is the minimal interface that a Router must satisfy
// to host a RIPv2 engine. This avoids an import cycle (rip <-> layer3).
type RouterInterface interface {
	GetName() string
	Base() *core.NodeBase
	AddRoute(destNetwork string, prefixLen int, nextHop string, outInterface int)
	UpdateOrAddRoute(destNetwork string, prefixLen int, nextHop string, outInterface int)
	RemoveRoute(destNetwork string, prefixLen int)
}

// UDPSendFn is called by the engine to send a UDP datagram containing a
// RIPv2 packet. The router must encapsulate it in UDP/IP/L2 and transmit.
type UDPSendFn func(port int, destIP string, ripPayload []byte)

// ──────────────────────────────────────────────────────────────────────────────
// Route — one learned RIP route
// ──────────────────────────────────────────────────────────────────────────────

type Route struct {
	DestNetwork string // CIDR, e.g. "192.168.1.0/24"
	PrefixLen   int
	NextHop     string // IP of the neighbor that advertised this route
	Metric      uint32 // hop count (1–15, 16 = unreachable)
	IfIndex     int    // outgoing interface port number
	LearnedFrom string // neighbor IP that last advertised this route
	LastUpdate  time.Time
	isGarbage   bool // marked for deletion after GarbageTimer expires
}

// ──────────────────────────────────────────────────────────────────────────────
// Engine — RIPv2 routing daemon attached to a Router
// ──────────────────────────────────────────────────────────────────────────────

type Engine struct {
	router       RouterInterface
	bus          *event.Bus
	enabled      bool
	mu           sync.RWMutex
	routes       map[string]*Route // key: "DestNetwork" (CIDR)
	neighbors    map[int][]string  // port → []neighborIP
	updateTicker *time.Ticker
	stopCh       chan struct{}
	sendFn       UDPSendFn
}

// NewEngine creates a RIPv2 engine attached to router.
func NewEngine(router RouterInterface, bus *event.Bus) *Engine {
	return &Engine{
		router:    router,
		bus:       bus,
		routes:    make(map[string]*Route),
		neighbors: make(map[int][]string),
		stopCh:    make(chan struct{}),
	}
}

// SetSendFn registers the callback used to transmit RIPv2 UDP packets.
func (e *Engine) SetSendFn(fn UDPSendFn) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sendFn = fn
}

// ── Lifecycle ───────────────────────────────────────────────────────────────

// Enable starts the periodic update timer and enables route processing.
func (e *Engine) Enable() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.enabled {
		return
	}
	e.enabled = true
	e.updateTicker = time.NewTicker(DefaultUpdateTimer * time.Second)
	go e.timerLoop(e.updateTicker.C, e.stopCh)
	e.publishEvent("RIP enabled on " + e.router.GetName())
}

// Disable stops the periodic timer and disables route processing.
func (e *Engine) Disable() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.enabled {
		return
	}
	e.enabled = false
	if e.updateTicker != nil {
		e.updateTicker.Stop()
	}
	close(e.stopCh)
	e.stopCh = make(chan struct{})
	e.publishEvent("RIP disabled on " + e.router.GetName())
}

func (e *Engine) IsEnabled() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.enabled
}

// SetNeighbors sets the list of RIP neighbors for each interface port.
func (e *Engine) SetNeighbors(neighbors map[int][]string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.neighbors = make(map[int][]string)
	for port, ips := range neighbors {
		cpy := make([]string, len(ips))
		copy(cpy, ips)
		e.neighbors[port] = cpy
	}
}

// ── Timer Loop ──────────────────────────────────────────────────────────────

// The channels are passed in because Disable and Enable replace the fields.
func (e *Engine) timerLoop(tick <-chan time.Time, stop <-chan struct{}) {
	for {
		select {
		case <-tick:
			e.sendFullUpdate()
		case <-stop:
			return
		}
	}
}

// sendFullUpdate broadcasts the entire RIP table to all neighbors.
func (e *Engine) sendFullUpdate() {
	e.mu.RLock()
	entries := e.buildResponseEntries()
	neighbors := make(map[int][]string)
	for port, ips := range e.neighbors {
		cpy := make([]string, len(ips))
		copy(cpy, ips)
		neighbors[port] = cpy
	}
	sendFn := e.sendFn
	e.mu.RUnlock()

	if len(entries) == 0 || sendFn == nil {
		return
	}

	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: entries,
	}
	data := pkt.ToBytes()

	for port, ips := range neighbors {
		for _, ip := range ips {
			go sendFn(port, ip, data)
		}
	}
}

// buildResponseEntries creates RIP entries from the learned routes.
func (e *Engine) buildResponseEntries() []Entry {
	entries := make([]Entry, 0, len(e.routes))
	for _, r := range e.routes {
		// Skip garbage routes and directly-connected routes (metric 0)
		if r.isGarbage || r.Metric == 0 {
			continue
		}
		// Determine subnet mask from prefix length
		mask := prefixLenToMaskString(r.PrefixLen)
		entries = append(entries, Entry{
			AddrFamily: AFIIPv4,
			IPAddress:  networkFromCIDR(r.DestNetwork, r.PrefixLen),
			SubnetMask: mask,
			NextHop:    r.NextHop,
			Metric:     r.Metric,
		})
	}
	// Also include directly-connected networks with metric 1
	// (they are learned via interface config, not RIP)
	base := e.router.Base()
	for _, iface := range base.Interfaces {
		if iface.IPAddress == "" || iface.SubnetMask == "" {
			continue
		}
		pfxLen := maskToPrefixLen(iface.SubnetMask)
		netAddr := networkFromCIDR(iface.IPAddress+"/"+iface.SubnetMask, pfxLen)
		key := fmt.Sprintf("%s/%d", netAddr, pfxLen)
		if _, exists := e.routes[key]; !exists {
			entries = append(entries, Entry{
				AddrFamily: AFIIPv4,
				IPAddress:  netAddr,
				SubnetMask: iface.SubnetMask,
				NextHop:    "0.0.0.0",
				Metric:     1, // directly connected = 1 hop in RIP
			})
		}
	}
	return entries
}

// ── Incoming Packet Processing ──────────────────────────────────────────────

// HandlePacket processes an incoming RIPv2 Response packet.
// Called by the router's UDP handler when a packet arrives on port 520.
func (e *Engine) HandlePacket(pkt *Packet, srcIP string, inPort int) {
	if !e.IsEnabled() {
		return
	}
	if pkt.Command != CmdResponse {
		return
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	for _, entry := range pkt.Entries {
		if entry.AddrFamily != AFIIPv4 {
			continue
		}

		pfxLen := maskToPrefixLen(entry.SubnetMask)
		destKey := fmt.Sprintf("%s/%d", entry.IPAddress, pfxLen)

		newMetric := entry.Metric + 1
		if newMetric > RIPMaxHops {
			// Advertised metric is already at max (or exceeds it) — unreachable
			continue
		}

		// Find the best route
		existing, exists := e.routes[destKey]

		if !exists {
			// New route
			e.routes[destKey] = &Route{
				DestNetwork: destKey,
				PrefixLen:   pfxLen,
				NextHop:     srcIP,
				Metric:      newMetric,
				IfIndex:     inPort,
				LearnedFrom: srcIP,
				LastUpdate:  time.Now(),
			}
			e.addRouterRoute(destKey, pfxLen, srcIP, inPort)
			e.publishEvent(fmt.Sprintf("learned route %s via %s metric %d", destKey, srcIP, newMetric))
		} else {
			// Update if metric is lower, or same next-hop (freshness update)
			if newMetric < existing.Metric || existing.LearnedFrom == srcIP {
				existing.Metric = newMetric
				existing.NextHop = srcIP
				existing.LearnedFrom = srcIP
				existing.LastUpdate = time.Now()
				existing.isGarbage = false
				e.updateRouterRoute(destKey, pfxLen, srcIP, inPort)
				e.publishEvent(fmt.Sprintf("updated route %s via %s metric %d", destKey, srcIP, newMetric))
			}
		}
	}
}

// addRouterRoute inserts a route into the router's static routing table.
func (e *Engine) addRouterRoute(dest string, pfxLen int, nextHop string, outIf int) {
	e.router.AddRoute(dest, pfxLen, nextHop, outIf)
}

func (e *Engine) updateRouterRoute(dest string, pfxLen int, nextHop string, outIf int) {
	// Remove the old route entry first to avoid duplicates, then add the updated one
	e.router.RemoveRoute(dest, pfxLen)
	e.router.AddRoute(dest, pfxLen, nextHop, outIf)
}

// ── Cleanup ─────────────────────────────────────────────────────────────────

// CleanupExpired removes routes that have timed out.
func (e *Engine) CleanupExpired() {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := time.Now()
	for key, r := range e.routes {
		if r.isGarbage {
			if now.Sub(r.LastUpdate) > DefaultGarbageTimer*time.Second {
				delete(e.routes, key)
				e.router.RemoveRoute(r.DestNetwork, r.PrefixLen)
				e.publishEvent(fmt.Sprintf("removed expired route %s", key))
			}
		} else if now.Sub(r.LastUpdate) > DefaultTimeoutTimer*time.Second {
			r.Metric = RIPUnreachable
			r.isGarbage = true
			r.LastUpdate = now
			e.publishEvent(fmt.Sprintf("route %s timed out, marking unreachable", key))
		}
	}
}

// ── Utilities ───────────────────────────────────────────────────────────────

func (e *Engine) RouteCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.routes)
}

func (e *Engine) String() string {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if len(e.routes) == 0 {
		return "RIP table empty"
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("RIPv2 routes (%d learned):\n", len(e.routes)))
	sb.WriteString("  Destination       Next Hop       Metric  Iface  Age\n")
	sb.WriteString("  ----------------  -------------  ------  -----  ----------\n")
	for _, r := range e.routes {
		age := time.Since(r.LastUpdate).Round(time.Second)
		status := ""
		if r.isGarbage {
			status = " (unreachable)"
		}
		sb.WriteString(fmt.Sprintf("  %-16s  %-13s  %-6d  %-5d  %s%s\n",
			r.DestNetwork, r.NextHop, r.Metric, r.IfIndex, age, status))
	}
	return sb.String()
}

func (e *Engine) publishEvent(summary string) {
	if e.bus != nil {
		e.bus.Publish(event.SimEvent{
			Type:    event.EventRIPUpdate,
			From:    e.router.GetName(),
			To:      "SYSTEM",
			Layer:   3,
			Summary: fmt.Sprintf("[%s] %s", e.router.GetName(), summary),
		})
	}
}

// ── Helper functions ────────────────────────────────────────────────────────

func prefixLenToMaskString(pfxLen int) string {
	m := ^uint32(0) << (32 - pfxLen)
	return fmt.Sprintf("%d.%d.%d.%d",
		(m>>24)&0xFF, (m>>16)&0xFF, (m>>8)&0xFF, m&0xFF)
}

func maskToPrefixLen(mask string) int {
	parts := strings.Split(mask, ".")
	if len(parts) != 4 {
		return 24
	}
	var v [4]int
	for i, p := range parts {
		fmt.Sscanf(p, "%d", &v[i])
	}
	u := uint32(v[0])<<24 | uint32(v[1])<<16 | uint32(v[2])<<8 | uint32(v[3])
	var pfx int
	for i := 31; i >= 0; i-- {
		if (u>>i)&1 == 1 {
			pfx++
		} else {
			break
		}
	}
	return pfx
}

func networkFromCIDR(cidr string, pfxLen int) string {
	parts := strings.Split(cidr, "/")
	if len(parts) != 2 {
		parts = []string{cidr, fmt.Sprintf("%d", pfxLen)}
	}
	var v [4]int
	fmt.Sscanf(parts[0], "%d.%d.%d.%d", &v[0], &v[1], &v[2], &v[3])
	u := uint32(v[0])<<24 | uint32(v[1])<<16 | uint32(v[2])<<8 | uint32(v[3])
	m := ^uint32(0) << (32 - pfxLen)
	net := u & m
	return fmt.Sprintf("%d.%d.%d.%d",
		(net>>24)&0xFF, (net>>16)&0xFF, (net>>8)&0xFF, net&0xFF)
}
