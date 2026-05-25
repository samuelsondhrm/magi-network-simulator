package rip

import (
	"magi/core"
	"magi/event"
	"strings"
	"testing"
	"time"
)

// mockRouter satisfies RouterInterface for testing.
type mockRouter struct {
	name    string
	routes  []string
	base    *core.NodeBase
}

func newMockRouter(name string) *mockRouter {
	return &mockRouter{
		name:   name,
		routes: []string{},
		base:   core.NewNodeBase(name, core.NodeTypeRouter),
	}
}

func (m *mockRouter) GetName() string { return m.name }
func (m *mockRouter) Base() *core.NodeBase { return m.base }
func (m *mockRouter) AddRoute(destNetwork string, prefixLen int, nextHop string, outInterface int) {
	m.routes = append(m.routes, destNetwork)
}
func (m *mockRouter) RemoveRoute(destNetwork string, prefixLen int) {
	// Filter out the route being removed
	filtered := make([]string, 0, len(m.routes))
	for _, r := range m.routes {
		if r != destNetwork {
			filtered = append(filtered, r)
		}
	}
	m.routes = filtered
}

// CountRoute returns how many times a route appears in the routing table
func (m *mockRouter) CountRoute(destNetwork string) int {
	count := 0
	for _, r := range m.routes {
		if r == destNetwork {
			count++
		}
	}
	return count
}

func (m *mockRouter) UpdateOrAddRoute(destNetwork string, prefixLen int, nextHop string, outInterface int) {
	// Untuk keperluan testing (mock), kita cukup mensimulasikan penambahan
	found := false
	for _, r := range m.routes {
		if r == destNetwork {
			found = true
			break
		}
	}
	if !found {
		m.routes = append(m.routes, destNetwork)
	}
}

func (m *mockRouter) RemoveRoute(destNetwork string, prefixLen int) {
	// Simulasi penghapusan untuk mock
	var newRoutes []string
	for _, r := range m.routes {
		if r != destNetwork {
			newRoutes = append(newRoutes, r)
		}
	}
	m.routes = newRoutes
}
// ──────────────────────────────────────────────────────────────────────────────
// Engine tests
// ──────────────────────────────────────────────────────────────────────────────

func TestEngine_EnableDisable(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)

	if e.IsEnabled() {
		t.Fatal("engine should start disabled")
	}

	e.Enable()
	if !e.IsEnabled() {
		t.Fatal("engine should be enabled after Enable()")
	}

	e.Disable()
	if e.IsEnabled() {
		t.Fatal("engine should be disabled after Disable()")
	}
}

func TestEngine_DoubleEnable(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)

	e.Enable()
	e.Enable() // should not panic or start second ticker
	if !e.IsEnabled() {
		t.Fatal("engine should still be enabled")
	}
	e.Disable()
}

func TestEngine_HandlePacket_LearnRoute(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{
				AddrFamily: AFIIPv4,
				IPAddress:  "10.0.0.0",
				SubnetMask: "255.0.0.0",
				NextHop:    "0.0.0.0",
				Metric:     2,
			},
		},
	}

	e.HandlePacket(pkt, "192.168.1.2", 1)

	if e.RouteCount() != 1 {
		t.Fatalf("expected 1 route, got %d", e.RouteCount())
	}

	// Check route details
	e.mu.RLock()
	route, ok := e.routes["10.0.0.0/8"]
	e.mu.RUnlock()
	if !ok {
		t.Fatal("route 10.0.0.0/8 not found")
	}
	if route.Metric != 3 { // advertised 2 + 1 hop
		t.Errorf("metric: want 3, got %d", route.Metric)
	}
	if route.NextHop != "192.168.1.2" {
		t.Errorf("nextHop: want 192.168.1.2, got %s", route.NextHop)
	}
	if route.IfIndex != 1 {
		t.Errorf("ifIndex: want 1, got %d", route.IfIndex)
	}
}

func TestEngine_HandlePacket_UpdateLowerMetric(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	// First advertisement: metric 5
	pkt1 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 5},
		},
	}
	e.HandlePacket(pkt1, "192.168.1.2", 1)

	// Second advertisement: metric 2 (better)
	pkt2 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 2},
		},
	}
	e.HandlePacket(pkt2, "192.168.1.3", 1)

	e.mu.RLock()
	route := e.routes["10.0.0.0/8"]
	e.mu.RUnlock()

	if route.Metric != 3 { // 2 + 1
		t.Errorf("metric: want 3, got %d", route.Metric)
	}
	if route.NextHop != "192.168.1.3" {
		t.Errorf("nextHop: want 192.168.1.3, got %s", route.NextHop)
	}
}

func TestEngine_HandlePacket_SameNeighborUpdate(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	// First advertisement: metric 2
	pkt1 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 2},
		},
	}
	e.HandlePacket(pkt1, "192.168.1.2", 1)

	// Same neighbor, higher metric (worse) — should still update (freshness)
	pkt2 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 4},
		},
	}
	e.HandlePacket(pkt2, "192.168.1.2", 1)

	e.mu.RLock()
	route := e.routes["10.0.0.0/8"]
	e.mu.RUnlock()

	if route.Metric != 5 { // 4 + 1
		t.Errorf("metric: want 5, got %d", route.Metric)
	}
}

func TestEngine_HandlePacket_WorseMetricIgnore(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	// First advertisement: metric 2
	pkt1 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 2},
		},
	}
	e.HandlePacket(pkt1, "192.168.1.2", 1)

	// Different neighbor, worse metric — should ignore
	pkt2 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 10},
		},
	}
	e.HandlePacket(pkt2, "192.168.1.3", 1)

	e.mu.RLock()
	route := e.routes["10.0.0.0/8"]
	e.mu.RUnlock()

	if route.Metric != 3 { // should stay at 3 from first advertisement
		t.Errorf("metric: want 3, got %d", route.Metric)
	}
	if route.NextHop != "192.168.1.2" {
		t.Errorf("nextHop: want 192.168.1.2, got %s", route.NextHop)
	}
}

func TestEngine_HandlePacket_MaxHops(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	// Advertise metric 15 (max valid)
	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 15},
		},
	}
	e.HandlePacket(pkt, "192.168.1.2", 1)

	e.mu.RLock()
	route, ok := e.routes["10.0.0.0/8"]
	e.mu.RUnlock()

	if ok {
		t.Fatal("should not learn route with metric 15 + 1 = 16 (unreachable)")
	}
	_ = route
}

func TestEngine_HandlePacket_Disabled(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	// Do NOT enable

	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 2},
		},
	}
	e.HandlePacket(pkt, "192.168.1.2", 1)

	if e.RouteCount() != 0 {
		t.Fatal("should not learn routes when disabled")
	}
}

func TestEngine_HandlePacket_IgnoreNonIPv4(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: 99, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 2},
		},
	}
	e.HandlePacket(pkt, "192.168.1.2", 1)

	if e.RouteCount() != 0 {
		t.Fatal("should ignore non-IPv4 entries")
	}
}

func TestEngine_CleanupExpired(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	// Inject a route that is past both timeout (180s) and garbage (120s) timers
	e.mu.Lock()
	e.routes["10.0.0.0/8"] = &Route{
		DestNetwork: "10.0.0.0/8",
		PrefixLen:   8,
		NextHop:     "192.168.1.2",
		Metric:      3,
		LastUpdate:  time.Now().Add(-310 * time.Second),
		isGarbage:   true,
	}
	e.mu.Unlock()

	e.CleanupExpired()

	e.mu.RLock()
	_, ok := e.routes["10.0.0.0/8"]
	e.mu.RUnlock()

	if ok {
		t.Fatal("expired route should have been removed")
	}
}

func TestEngine_CleanupExpired_MarkUnreachable(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	// Inject a route that is within timeout but past timeout threshold
	e.mu.Lock()
	e.routes["10.0.0.0/8"] = &Route{
		DestNetwork: "10.0.0.0/8",
		PrefixLen:   8,
		NextHop:     "192.168.1.2",
		Metric:      3,
		LastUpdate:  time.Now().Add(-190 * time.Second),
	}
	e.mu.Unlock()

	e.CleanupExpired()

	e.mu.RLock()
	route := e.routes["10.0.0.0/8"]
	e.mu.RUnlock()

	if route == nil {
		t.Fatal("route should still exist (within garbage timer)")
	}
	if !route.isGarbage {
		t.Fatal("route should be marked as garbage")
	}
	if route.Metric != RIPUnreachable {
		t.Errorf("metric: want %d (unreachable), got %d", RIPUnreachable, route.Metric)
	}
}

func TestEngine_SetNeighbors(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)

	neighbors := map[int][]string{
		1: {"192.168.1.2", "192.168.1.3"},
		2: {"10.0.0.2"},
	}
	e.SetNeighbors(neighbors)

	e.mu.RLock()
	if len(e.neighbors[1]) != 2 {
		t.Errorf("port 1 neighbors: want 2, got %d", len(e.neighbors[1]))
	}
	if len(e.neighbors[2]) != 1 {
		t.Errorf("port 2 neighbors: want 1, got %d", len(e.neighbors[2]))
	}
	e.mu.RUnlock()
}

func TestEngine_String(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)

	// Empty table
	s := e.String()
	if s != "RIP table empty" {
		t.Errorf("empty string: want 'RIP table empty', got %q", s)
	}

	// Add a route
	e.mu.Lock()
	e.routes["10.0.0.0/8"] = &Route{
		DestNetwork: "10.0.0.0/8",
		PrefixLen:   8,
		NextHop:     "192.168.1.2",
		Metric:      3,
		LastUpdate:  time.Now(),
	}
	e.mu.Unlock()

	s = e.String()
	if !strings.Contains(s, "10.0.0.0/8") {
		t.Errorf("string should contain route: %s", s)
	}
	if !strings.Contains(s, "192.168.1.2") {
		t.Errorf("string should contain next hop: %s", s)
	}
}

func TestEngine_SendFullUpdate(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)

	// Set up an interface
	r.base.AddInterface(1, core.NewInterface(r.base, 1))
	iface := r.base.Interfaces[1]
	iface.IPAddress = "192.168.1.1"
	iface.SubnetMask = "255.255.255.0"

	// Add a learned route
	e.mu.Lock()
	e.routes["10.0.0.0/8"] = &Route{
		DestNetwork: "10.0.0.0/8",
		PrefixLen:   8,
		NextHop:     "192.168.1.2",
		Metric:      3,
		LastUpdate:  time.Now(),
	}
	e.mu.Unlock()

	// Set a neighbor and capture what gets sent
	var sent []byte
	e.SetSendFn(func(port int, destIP string, data []byte) {
		if port == 1 && destIP == "192.168.1.2" {
			sent = data
		}
	})

	// Set neighbors
	e.SetNeighbors(map[int][]string{1: {"192.168.1.2"}})

	// Trigger update
	e.sendFullUpdate()

	// Give the goroutine time to execute
	time.Sleep(50 * time.Millisecond)

	if sent == nil {
		t.Fatal("no update was sent")
	}

	pkt, err := PacketFromBytes(sent)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if pkt.Command != CmdResponse {
		t.Errorf("command: want Response, got %d", pkt.Command)
	}
	if len(pkt.Entries) == 0 {
		t.Fatal("update should contain entries")
	}
}

// TestEngine_UpdateRoute_NoDuplicates verifies that route updates don't create
// duplicate entries in the router's routing table (BUG 5 fix)
func TestEngine_UpdateRoute_NoDuplicates(t *testing.T) {
	bus := event.NewBus()
	r := newMockRouter("R1")
	e := NewEngine(r, bus)
	e.Enable()
	defer e.Disable()

	// First advertisement: metric 5
	pkt1 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 5},
		},
	}
	e.HandlePacket(pkt1, "192.168.1.2", 1)

	// Verify route was added once
	if r.CountRoute("10.0.0.0/8") != 1 {
		t.Fatalf("expected 1 route entry, got %d", r.CountRoute("10.0.0.0/8"))
	}

	// Second advertisement: metric 2 (better) - should UPDATE, not add duplicate
	pkt2 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 2},
		},
	}
	e.HandlePacket(pkt2, "192.168.1.3", 1)

	// Verify route is still only present once (no duplicates)
	if r.CountRoute("10.0.0.0/8") != 1 {
		t.Fatalf("expected 1 route entry after update, got %d (BUG: duplicate routes created)", r.CountRoute("10.0.0.0/8"))
	}

	// Third advertisement: same neighbor, higher metric - should update
	pkt3 := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{AddrFamily: AFIIPv4, IPAddress: "10.0.0.0", SubnetMask: "255.0.0.0", Metric: 4},
		},
	}
	e.HandlePacket(pkt3, "192.168.1.3", 1)

	// Verify still no duplicates
	if r.CountRoute("10.0.0.0/8") != 1 {
		t.Fatalf("expected 1 route entry after second update, got %d (BUG: duplicate routes created)", r.CountRoute("10.0.0.0/8"))
	}
}
