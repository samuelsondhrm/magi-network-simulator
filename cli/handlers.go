package cli

import (
	"fmt"
	"magi/core"
	"magi/layer2"
	"magi/layer3"
	"magi/layer7"
	"magi/utils"
	"strconv"
	"strings"
)

// GLOBAL COMMAND HANDLERS

// handleCreate: create <host|router|switch> <name>
func handleCreate(parts []string, sim *core.Simulator) {
	if len(parts) != 3 {
		fmt.Println("[Error] Usage: create <host|router|switch> <name>")
		return
	}
	typStr := strings.ToLower(parts[1])
	name := parts[2]

	if _, exists := sim.GetNode(name); exists {
		fmt.Printf("[Error] Node '%s' already exists.\n", name)
		return
	}

	var node core.Node
	switch typStr {
	case string(core.NodeTypeHost):
		node = layer3.NewHost(name, "0.0.0.0/24", "", sim.Bus)
	case string(core.NodeTypeSwitch):
		node = layer2.NewSwitch(name, sim.Bus)
	case string(core.NodeTypeRouter):
		node = layer3.NewRouter(name, sim.Bus)
	default:
		fmt.Printf("[Error] Unknown device type '%s'. Must be host, router, or switch.\n", parts[1])
		return
	}

	sim.AddNode(node)
	// Wire M4 application-layer commands for hosts
	if h, ok := node.(*layer3.Host); ok {
		layer7.RegisterHostCommands(h)
	}
	// Launch the node's concurrent goroutine immediately.
	go node.Run()
	fmt.Printf("[OK] Created %s '%s'\n", typStr, name)
}

// handleLink: link <device1> <device2>
// Format: "NodeName" or "NodeName:Port"
func handleLink(parts []string, sim *core.Simulator) {
	if len(parts) != 3 {
		fmt.Println("[Error] Usage: link <device1> <device2>")
		return
	}
	epA, epB := parts[1], parts[2]
	nodeNameA, portA := parseEndpointCLI(epA)
	nodeNameB, portB := parseEndpointCLI(epB)

	nodeA, okA := sim.GetNode(nodeNameA)
	if !okA {
		fmt.Printf("[Error] Node '%s' not found.\n", nodeNameA)
		return
	}
	nodeB, okB := sim.GetNode(nodeNameB)
	if !okB {
		fmt.Printf("[Error] Node '%s' not found.\n", nodeNameB)
		return
	}

	// Check for existing link
	if sim.GetLink(epA, epB) != nil {
		fmt.Printf("[Error] A link already exists between '%s' and '%s'.\n", epA, epB)
		return
	}

	// Create interfaces if they don't exist, then wire them
	ifaceA := getOrCreateIfaceCLI(nodeA, portA)
	ifaceB := getOrCreateIfaceCLI(nodeB, portB)
	link := core.NewLink(ifaceA, ifaceB, 0)
	sim.AddLink(epA, epB, link)
	sim.AddPendingLink(core.PendingLink{EndpointA: epA, EndpointB: epB, DelayMs: 0})
	fmt.Printf("[OK] Linked %s <-> %s\n", epA, epB)
}

// parseEndpointCLI splits "NodeName:Port" → (nodeName, port). Default port = 1.
func parseEndpointCLI(ep string) (string, int) {
	parts := strings.SplitN(ep, ":", 2)
	if len(parts) == 1 {
		return parts[0], 1
	}
	port, err := strconv.Atoi(parts[1])
	if err != nil {
		return parts[0], 1
	}
	return parts[0], port
}

// getOrCreateIfaceCLI gets or creates an Interface on port for the given node.
func getOrCreateIfaceCLI(node core.Node, port int) *core.Interface {
	type baseGetter interface {
		Base() *core.NodeBase
	}
	var base *core.NodeBase
	if nb, ok := node.(*core.NodeBase); ok {
		base = nb
	} else if bg, ok := node.(baseGetter); ok {
		base = bg.Base()
	}
	if base == nil {
		return core.NewInterface(node, port)
	}
	if iface, exists := base.Interfaces[port]; exists {
		return iface
	}
	iface := core.NewInterface(node, port)
	base.AddInterface(port, iface)
	return iface
}

// handleUnlink: unlink <device1> <device2>
func handleUnlink(parts []string, sim *core.Simulator) {
	if len(parts) != 3 {
		fmt.Println("[Error] Usage: unlink <device1> <device2>")
		return
	}
	epA, epB := parts[1], parts[2]

	// Disconnect the real Link (if wired)
	realRemoved := sim.RemoveLink(epA, epB)
	// Remove from the display list
	pendingRemoved := sim.RemovePendingLink(epA, epB)

	if realRemoved || pendingRemoved {
		fmt.Printf("[OK] Unlinked %s <-> %s\n", epA, epB)
	} else {
		fmt.Printf("[Error] No link found between '%s' and '%s'.\n", epA, epB)
	}
}

// handleTopology: topology
func handleTopology(parts []string, sim *core.Simulator) {
	nodes := sim.AllNodes()
	links := sim.AllPendingLinks()

	if len(nodes) == 0 {
		fmt.Println("[Topology] (empty — no nodes in simulation)")
		return
	}

	fmt.Println("╔══════════════════════════════════════╗")
	fmt.Println("║          Active Topology              ║")
	fmt.Println("╠══════════════════════════════════════╣")

	hosts := filterNodes(nodes, core.NodeTypeHost)
	switches := filterNodes(nodes, core.NodeTypeSwitch)
	routers := filterNodes(nodes, core.NodeTypeRouter)

	if len(hosts) > 0 {
		fmt.Println("║ Hosts:")
		for _, n := range hosts {
			meta := n.GetMeta()
			ip := meta["ip_address"]
			if ip == "" {
				ip = "(no IP)"
			}
			fmt.Printf("║   %-10s  IP: %s\n", n.GetName(), ip)
		}
	}
	if len(switches) > 0 {
		fmt.Println("║ Switches:")
		for _, n := range switches {
			fmt.Printf("║   %-10s\n", n.GetName())
		}
	}
	if len(routers) > 0 {
		fmt.Println("║ Routers:")
		for _, n := range routers {
			fmt.Printf("║   %-10s\n", n.GetName())
		}
	}

	if len(links) > 0 {
		fmt.Println("║ Links:")
		for _, l := range links {
			delay := ""
			if l.DelayMs > 0 {
				delay = fmt.Sprintf(" (delay=%dms)", l.DelayMs)
			}
			fmt.Printf("║   %s <-> %s%s\n", l.EndpointA, l.EndpointB, delay)
		}
	} else {
		fmt.Println("║ Links: (none)")
	}

	fmt.Println("╚══════════════════════════════════════╝")
}

// handleSave: save [filename]
func handleSave(parts []string, sim *core.Simulator) {
	filename := "topology.json"
	if len(parts) >= 2 {
		filename = parts[1]
	}
	if err := utils.SaveTopology(filename, sim); err != nil {
		fmt.Printf("[Error] %v\n", err)
	}
}

// handleLoad: load [filename]
func handleLoad(parts []string, sim *core.Simulator) {
	filename := "topology.json"
	if len(parts) >= 2 {
		filename = parts[1]
	}
	if err := utils.LoadTopology(filename, sim); err != nil {
		fmt.Printf("[Error] %v\n", err)
		return
	}
	// Wire M4 commands for loaded hosts, then spawn goroutines.
	for _, n := range sim.AllNodes() {
		if h, ok := n.(*layer3.Host); ok {
			layer7.RegisterHostCommands(h)
		}
	}
	for _, n := range sim.AllNodes() {
		go n.Run() // safe to call multiple times — NodeBase.Run uses StopChan
	}
}

// ─── Node-scoped command handler ─────────────────────────────────────────────

// handleNodeCommand dispatches commands of the form "<NodeName> <verb> [args...]"
func handleNodeCommand(parts []string, sim *core.Simulator) {
	nodeName := parts[0]
	verb := strings.ToLower(parts[1])
	args := parts[2:]

	node, ok := sim.GetNode(nodeName)
	if !ok {
		fmt.Printf("[Error] Node '%s' not found. Use 'topology' to list all nodes.\n", nodeName)
		return
	}

	// Validate that the command is appropriate for this node type.
	if err := validateNodeCommand(node, verb, args); err != nil {
		fmt.Printf("[Error] %v\n", err)
		return
	}

	// Build the full command string for SendCommand.
	fullCmd := verb
	if len(args) > 0 {
		fullCmd = verb + " " + strings.Join(args, " ")
	}

	result := node.SendCommand(fullCmd)
	if result != "" {
		fmt.Println(result)
	}
}

// validateNodeCommand enforces which commands are legal for each node type.
func validateNodeCommand(node core.Node, verb string, args []string) error {
	t := node.GetType()
	name := node.GetName()

	hostOnly := map[string]bool{
		"ping": true, "traceroute": true, "tcp_connect": true,
		"http_get": true, "http_server": true, "dhcp_discover": true, "dhcp_server": true,
		"dns_server": true, "dns_resolve": true,
		"udp_send": true, "udp_listen": true,
	}
	routerOnly := map[string]bool{"route": true, "rip": true}
	switchOnly := map[string]bool{"mac": true}
	hostRouter := map[string]bool{"arp": true}

	switch {
	case hostOnly[verb]:
		if t != core.NodeTypeHost {
			return fmt.Errorf("command '%s' is only valid for hosts (got %s '%s')", verb, t, name)
		}
		return validateHostCommand(verb, args)

	case routerOnly[verb]:
		if t != core.NodeTypeRouter {
			return fmt.Errorf("command '%s' is only valid for routers (got %s '%s')", verb, t, name)
		}

	case switchOnly[verb]:
		if t != core.NodeTypeSwitch {
			return fmt.Errorf("command '%s' is only valid for switches (got %s '%s')", verb, t, name)
		}

	case hostRouter[verb]:
		if t != core.NodeTypeHost && t != core.NodeTypeRouter {
			return fmt.Errorf("command '%s' is only valid for hosts or routers (got switch '%s')", verb, name)
		}

	default:
		return fmt.Errorf("unknown command '%s'. Type 'help' for available commands", verb)
	}

	return nil
}

// validateHostCommand checks argument counts for host-specific commands.
func validateHostCommand(verb string, args []string) error {
	switch verb {
	case "ping":
		if len(args) != 1 {
			return fmt.Errorf("usage: <host> ping <ip>")
		}
	case "traceroute":
		if len(args) != 1 {
			return fmt.Errorf("usage: <host> traceroute <ip>")
		}
	case "tcp_connect":
		if len(args) != 2 {
			return fmt.Errorf("usage: <host> tcp_connect <ip> <port>")
		}
	case "http_get":
		if len(args) != 1 {
			return fmt.Errorf("usage: <host> http_get <url>")
		}
	case "http_server":
		if len(args) == 0 || (args[0] != "start" && args[0] != "stop") {
			return fmt.Errorf("usage: <host> http_server start [file] | <host> http_server stop")
		}
	case "dhcp_server":
		if len(args) == 0 || (args[0] != "start" && args[0] != "stop") {
			return fmt.Errorf("usage: <host> dhcp_server start <ip1> [ip2 ...] | <host> dhcp_server stop")
		}
	case "dhcp_discover":
		if len(args) != 0 {
			return fmt.Errorf("usage: <host> dhcp_discover (no extra arguments)")
		}
	case "dns_server":
		if len(args) == 0 || (args[0] != "start" && args[0] != "stop") {
			return fmt.Errorf("usage: <host> dns_server start [domain=ip ...] | <host> dns_server stop")
		}
	case "dns_resolve":
		if len(args) != 1 {
			return fmt.Errorf("usage: <host> dns_resolve <domain>")
		}
	case "udp_send":
		if len(args) < 3 {
			return fmt.Errorf("usage: <host> udp_send <ip> <port> <msg...>")
		}
	case "udp_listen":
		if len(args) != 1 {
			return fmt.Errorf("usage: <host> udp_listen <port>")
		}
	}
	return nil
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

func filterNodes(nodes []core.Node, t core.NodeType) []core.Node {
	var out []core.Node
	for _, n := range nodes {
		if n.GetType() == t {
			out = append(out, n)
		}
	}
	return out
}

func printHelp() {
	fmt.Print(`
Magi System — Available Commands
═════════════════════════════════════════════════════════════════

  Network Testing (on hosts):
    <host> ping <ip>                 Send ICMP Echo Request
    <host> traceroute <ip>           Trace route hop-by-hop
    <host> tcp_connect <ip> <port>   Perform TCP 3-Way Handshake
    <host> http_get <url>            Fetch a web page (L7)
    <host> http_server start [file]  Start a simple HTTP server
    <host> http_server stop          Stop the HTTP server
    <host> dns_server start [rec]  Start a DNS server (records: domain=ip)
    <host> dns_server stop           Stop the DNS server
    <host> dns_resolve <domain>      Resolve a domain via DNS
    <host> dhcp_server start <ip...> Start a DHCP server with an IP pool
    <host> dhcp_server stop          Stop the DHCP server
    <host> dhcp_discover             Request IP allocation from DHCP server
    <host> udp_send <ip> <port> <msg> Send a UDP datagram
    <host> udp_listen <port>         Listen for incoming UDP datagrams

  Inspection:
    <router> route                   Show router's routing table
    <router> rip enable              Enable RIPv2 dynamic routing
    <router> rip disable             Disable RIPv2
    <router> rip neighbors <ip> ...  Set RIPv2 neighbors
    <router> rip status              Show RIPv2 status and learned routes
    <switch> mac                     Show switch's MAC address table
    <host|router> arp                Show ARP cache

  Topology Management:
    create <host|router|switch> <name>   Create a new node
    link <device1> <device2>             Connect two devices (e.g. H1 SW1:1)
    unlink <device1> <device2>           Disconnect two devices
    topology                             Print current topology summary
    save [filename]                      Save topology to JSON (default: topology.json)
    load [filename]                      Load topology from JSON (default: topology.json)

  Other:
    help    Show this help message
    exit    Quit the simulator
    quit    Quit the simulator
`)
}
