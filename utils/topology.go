package utils

import (
	"encoding/json"
	"fmt"
	"magi/core"
	"magi/layer2"
	"magi/layer3"
	"os"
	"strconv"
	"strings"
)

// TopologyFile is the root of the JSON document.
type TopologyFile struct {
	Hosts    []HostConfig   `json:"hosts"`
	Switches []SwitchConfig `json:"switches"`
	Routers  []RouterConfig `json:"routers"`
	Links    []LinkConfig   `json:"links"`
}

// HostConfig maps to one entry in the "hosts" array.
type HostConfig struct {
	Name           string `json:"name"`
	IPAddress      string `json:"ip_address"`      // CIDR notation, e.g. "192.168.1.10/24"
	DefaultGateway string `json:"default_gateway"` // IP of the default gateway
}

// SwitchConfig maps to one entry in the "switches" array.
type SwitchConfig struct {
	Name     string       `json:"name"`
	NumPorts int          `json:"num_ports"`
	VLANs    []VLANConfig `json:"vlans,omitempty"`
}

// VLANConfig describes a single port's VLAN assignment in a switch.
type VLANConfig struct {
	Port   int    `json:"port"`
	Mode   string `json:"mode"`              // "access" or "trunk"
	VLANID *int   `json:"vlan_id,omitempty"` // nil for trunk ports
}

// RouterConfig maps to one entry in the "routers" array.
type RouterConfig struct {
	Name         string               `json:"name"`
	Interfaces   []RouterIfaceConfig  `json:"interfaces"`
	RoutingTable []RoutingEntryConfig `json:"routing_table"`
}

// RouterIfaceConfig is a single numbered interface on a router.
type RouterIfaceConfig struct {
	Port      int    `json:"port"`
	IPAddress string `json:"ip_address"` // CIDR notation
}

// RoutingEntryConfig is one static routing table entry.
type RoutingEntryConfig struct {
	Destination string `json:"destination"` // CIDR, e.g. "0.0.0.0/0"
	NextHop     string `json:"next_hop"`
	Interface   int    `json:"interface"` // port number
}

// LinkConfig maps to one entry in the "links" array.
// Endpoints use "NodeName" (for hosts) or "NodeName:Port" (for switches/routers).
type LinkConfig struct {
	Endpoints [2]string `json:"endpoints"`
	Delay     int       `json:"delay"` // propagation delay in milliseconds
}

// parseEndpoint splits "NodeName:Port" into (nodeName, portNumber).
// If no port is specified, port 1 is assumed (hosts always use port 1).
func parseEndpoint(ep string) (string, int) {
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

// getOrCreateInterface returns the Interface registered on the given port of
// node's underlying NodeBase, creating one if it does not exist yet.
func getOrCreateInterface(node core.Node, port int) *core.Interface {
	base, ok := node.(*core.NodeBase)
	if !ok {
		// Concrete types (Host, Switch) embed *core.NodeBase — access via GetInputChan hack
		// We need to cast through the concrete type's embedded field.
		// Use a helper interface to retrieve the base.
		type baseGetter interface {
			Base() *core.NodeBase
		}
		if bg, ok2 := node.(baseGetter); ok2 {
			base = bg.Base()
		}
	}
	if base == nil {
		// Last resort: create a standalone interface (shouldn't happen)
		return core.NewInterface(node, port)
	}
	if iface, exists := base.Interfaces[port]; exists {
		return iface
	}
	iface := core.NewInterface(node, port)
	base.AddInterface(port, iface)
	return iface
}

// LoadTopology reads a JSON topology file and populates the simulator with nodes
// and links. MAC addresses are NOT read from the file — they are auto-generated
// by each node's constructor (per spec: "tidak ada properti mac_address di JSON").
func LoadTopology(filename string, sim *core.Simulator) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("topology: cannot read '%s': %w", filename, err)
	}

	// Raw struct to detect formats
	type rawTopology struct {
		Hosts    []HostConfig   `json:"hosts"`
		Switches []SwitchConfig `json:"switches"`
		Routers  []RouterConfig `json:"routers"`
		
		// Alt Format (UI export format)
		Nodes []struct {
			Name       string            `json:"name"`
			Type       string            `json:"type"`
			Meta       map[string]string `json:"meta"`
			Interfaces []struct {
				Name    string `json:"name"`
				IP      string `json:"ip"`
				Netmask string `json:"netmask"`
			} `json:"interfaces"`
			Routes []struct {
				Destination string `json:"destination"`
				Gateway     string `json:"gateway"`
				Interface   string `json:"interface"`
			} `json:"routes"`
		} `json:"nodes"`

		Links []json.RawMessage `json:"links"`
	}

	var raw rawTopology
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("topology: invalid JSON in '%s': %w", filename, err)
	}

	sim.Clear() // the file replaces the current topology; keep it when the file is unreadable

	bus := sim.Bus // may be nil if called before bus is attached

	var numHosts, numSwitches, numRouters, numLinks int

	if len(raw.Nodes) > 0 {
		// Load from Alt Format (UI export format)
		for _, n := range raw.Nodes {
			if n.Name == "" {
				return fmt.Errorf("topology: node entry missing 'name' field")
			}
			switch strings.ToLower(n.Type) {
			case "host":
				ip := n.Meta["ip_address"]
				gateway := n.Meta["default_gateway"]
				node := layer3.NewHost(n.Name, ip, gateway, bus)
				sim.AddNode(node)
				getOrCreateInterface(node, 1)
				numHosts++
				fmt.Printf("[Topology] Host '%s' loaded (IP: %s, GW: %s)\n", n.Name, ip, gateway)

			case "switch":
				swNode := layer2.NewSwitch(n.Name, bus)
				numPorts := 24
				if npStr, ok := n.Meta["num_ports"]; ok {
					fmt.Sscanf(npStr, "%d", &numPorts)
				}
				swNode.Base().Meta["num_ports"] = fmt.Sprintf("%d", numPorts)
				sim.AddNode(swNode)
				numSwitches++
				fmt.Printf("[Topology] Switch '%s' loaded (%d ports)\n", n.Name, numPorts)

			case "router":
				router := layer3.NewRouter(n.Name, bus)

				// Set IP addresses on each router interface
				for _, ri := range n.Interfaces {
					var port int
					if strings.HasPrefix(ri.Name, "port ") {
						fmt.Sscanf(ri.Name, "port %d", &port)
					} else {
						fmt.Sscanf(ri.Name, "%d", &port)
					}
					if port == 0 {
						port = 1
					}
					iface := getOrCreateInterface(router, port)
					iface.IPAddress = ri.IP
					iface.SubnetMask = ri.Netmask
				}

				// Populate routing table
				for _, rt := range n.Routes {
					pfxLen := parsePrefixLen(rt.Destination)
					var port int
					if strings.HasPrefix(rt.Interface, "port ") {
						fmt.Sscanf(rt.Interface, "port %d", &port)
					} else {
						fmt.Sscanf(rt.Interface, "%d", &port)
					}
					if port == 0 {
						port = 1
					}
					router.AddRoute(rt.Destination, pfxLen, rt.Gateway, port)
				}

				// Add directly-connected routes for each interface if not present
				for _, ri := range n.Interfaces {
					var port int
					if strings.HasPrefix(ri.Name, "port ") {
						fmt.Sscanf(ri.Name, "port %d", &port)
					} else {
						fmt.Sscanf(ri.Name, "%d", &port)
					}
					if port == 0 {
						port = 1
					}
					if ri.IP != "" && ri.Netmask != "" {
						addConnectedRoute(router, fmt.Sprintf("%s/%d", ri.IP, maskToPrefixLen(ri.Netmask)), port)
					}
				}

				sim.AddNode(router)
				numRouters++
				fmt.Printf("[Topology] Router '%s' loaded (%d interfaces, %d routes)\n",
					router.GetName(), len(n.Interfaces), len(router.RoutingTable))
			}
		}
	} else {
		// Load from original formats
		// Hosts
		for _, h := range raw.Hosts {
			if h.Name == "" {
				return fmt.Errorf("topology: host entry missing 'name' field")
			}
			node := layer3.NewHost(h.Name, h.IPAddress, h.DefaultGateway, bus)
			sim.AddNode(node)
			getOrCreateInterface(node, 1)
			numHosts++
			fmt.Printf("[Topology] Host '%s' loaded (IP: %s, GW: %s)\n",
				h.Name, h.IPAddress, h.DefaultGateway)
		}

		// Switches
		for _, sw := range raw.Switches {
			if sw.Name == "" {
				return fmt.Errorf("topology: switch entry missing 'name' field")
			}
			swNode := layer2.NewSwitch(sw.Name, bus)
			swNode.Base().Meta["num_ports"] = fmt.Sprintf("%d", sw.NumPorts)
			for _, v := range sw.VLANs {
				vlanID := 1
				if v.VLANID != nil {
					vlanID = *v.VLANID
				}
				swNode.ConfigurePort(v.Port, v.Mode, vlanID)
			}
			sim.AddNode(swNode)
			numSwitches++
			fmt.Printf("[Topology] Switch '%s' loaded (%d ports)\n", sw.Name, sw.NumPorts)
		}

		// Routers
		for _, r := range raw.Routers {
			if r.Name == "" {
				return fmt.Errorf("topology: router entry missing 'name' field")
			}
			router := layer3.NewRouter(r.Name, bus)

			for _, ri := range r.Interfaces {
				iface := getOrCreateInterface(router, ri.Port)
				ip, mask := splitCIDRUtil(ri.IPAddress)
				iface.IPAddress = ip
				if mask != "" {
					pfxLen := parsePrefixLen(ri.IPAddress)
					iface.SubnetMask = prefixLenToMaskStr(pfxLen)
				}
			}

			for _, rt := range r.RoutingTable {
				pfxLen := parsePrefixLen(rt.Destination)
				router.AddRoute(rt.Destination, pfxLen, rt.NextHop, rt.Interface)
			}

			for _, ri := range r.Interfaces {
				addConnectedRoute(router, ri.IPAddress, ri.Port)
			}

			sim.AddNode(router)
			numRouters++
			fmt.Printf("[Topology] Router '%s' loaded (%d interfaces, %d routes)\n",
				r.Name, len(r.Interfaces), len(router.RoutingTable))
		}
	}

	// Links
	for _, rawLink := range raw.Links {
		var epA, epB string
		var delay int

		// Try original format
		var lc LinkConfig
		if err := json.Unmarshal(rawLink, &lc); err == nil && len(lc.Endpoints) == 2 && lc.Endpoints[0] != "" {
			epA, epB = lc.Endpoints[0], lc.Endpoints[1]
			delay = lc.Delay
		} else {
			// Try alt format
			var al struct {
				EndpointA string `json:"endpoint_a"`
				EndpointB string `json:"endpoint_b"`
				DelayMs   int    `json:"delay_ms"`
			}
			if err := json.Unmarshal(rawLink, &al); err == nil && al.EndpointA != "" {
				epA, epB = al.EndpointA, al.EndpointB
				delay = al.DelayMs
			}
		}

		if epA == "" || epB == "" {
			continue // skip invalid link
		}

		nodeNameA, portA := parseEndpoint(epA)
		nodeNameB, portB := parseEndpoint(epB)

		nodeA, okA := sim.GetNode(nodeNameA)
		nodeB, okB := sim.GetNode(nodeNameB)
		if !okA {
			return fmt.Errorf("topology: link endpoint '%s' references unknown node '%s'", epA, nodeNameA)
		}
		if !okB {
			return fmt.Errorf("topology: link endpoint '%s' references unknown node '%s'", epB, nodeNameB)
		}

		ifaceA := getOrCreateInterface(nodeA, portA)
		ifaceB := getOrCreateInterface(nodeB, portB)
		link := core.NewLink(ifaceA, ifaceB, delay)

		sim.AddLink(epA, epB, link)
		sim.AddPendingLink(core.PendingLink{EndpointA: epA, EndpointB: epB, DelayMs: delay})
		numLinks++
		fmt.Printf("[Topology] Link %s <-> %s (delay=%dms)\n", epA, epB, delay)
	}

	fmt.Printf("[Topology] Loaded '%s': %d hosts, %d switches, %d routers, %d links\n",
		filename, numHosts, numSwitches, numRouters, numLinks)
	return nil
}

// SaveTopology serializes the current simulator state back to a JSON file.
// MAC addresses are intentionally omitted (they are regenerated on next load).
func SaveTopology(filename string, sim *core.Simulator) error {
	// Ensure the filename ends with .json
	if !strings.HasSuffix(filename, ".json") {
		filename += ".json"
	}

	tf := TopologyFile{}

	for _, node := range sim.AllNodes() {
		switch node.GetType() {
		case core.NodeTypeHost:
			meta := node.GetMeta()
			tf.Hosts = append(tf.Hosts, HostConfig{
				Name:           node.GetName(),
				IPAddress:      meta["ip_address"],
				DefaultGateway: meta["default_gateway"],
			})

		case core.NodeTypeSwitch:
			meta := node.GetMeta()
			numPorts := 0
			fmt.Sscanf(meta["num_ports"], "%d", &numPorts)
			var vlans []VLANConfig
			if sw, ok := node.(*layer2.Switch); ok {
				for port, cfg := range sw.VLANConfig {
					vlan := VLANConfig{Port: port, Mode: cfg.Mode}
					if cfg.Mode == "access" {
						vlan.VLANID = &cfg.VLANID
					}
					vlans = append(vlans, vlan)
				}
			}
			tf.Switches = append(tf.Switches, SwitchConfig{
				Name:     node.GetName(),
				NumPorts: numPorts,
				VLANs:    vlans,
			})

		case core.NodeTypeRouter:
			// Cast node to *layer3.Router to access routing table and interfaces
			router, ok := node.(*layer3.Router)
			if !ok {
				return fmt.Errorf("topology: node '%s' is marked as router but cannot cast to *layer3.Router", node.GetName())
			}

			// Build interface configs from router's interfaces
			var ifaceConfigs []RouterIfaceConfig
			base := router.Base()
			for port, iface := range base.Interfaces {
				if iface.IPAddress != "" && iface.SubnetMask != "" {
					// Convert subnet mask to prefix length
					pfxLen := maskToPrefixLen(iface.SubnetMask)
					cidr := fmt.Sprintf("%s/%d", iface.IPAddress, pfxLen)
					ifaceConfigs = append(ifaceConfigs, RouterIfaceConfig{
						Port:      port,
						IPAddress: cidr,
					})
				}
			}

			// Build routing table configs from router's routing table
			var routeConfigs []RoutingEntryConfig
			for _, entry := range router.RoutingTable {
				routeConfigs = append(routeConfigs, RoutingEntryConfig{
					Destination: entry.DestNetwork,
					NextHop:     entry.NextHopIP,
					Interface:   entry.OutInterface,
				})
			}

			tf.Routers = append(tf.Routers, RouterConfig{
				Name:         node.GetName(),
				Interfaces:   ifaceConfigs,
				RoutingTable: routeConfigs,
			})
		}
	}

	for _, pl := range sim.AllPendingLinks() {
		tf.Links = append(tf.Links, LinkConfig{
			Endpoints: [2]string{pl.EndpointA, pl.EndpointB},
			Delay:     pl.DelayMs,
		})
	}

	data, err := json.MarshalIndent(tf, "", "  ")
	if err != nil {
		return fmt.Errorf("topology: failed to marshal JSON: %w", err)
	}

	if err := os.WriteFile(filename, data, 0644); err != nil {
		return fmt.Errorf("topology: failed to write '%s': %w", filename, err)
	}

	fmt.Printf("[Topology] Saved to '%s'\n", filename)
	return nil
}

// ─── Helper functions for router setup ────────────────────────────────────────

// addConnectedRoute adds the route for the network of a router interface,
// unless the routing table already has it.
func addConnectedRoute(router *layer3.Router, cidr string, port int) {
	netAddr, pfxLen := networkFromCIDR(cidr)
	if netAddr == "" {
		return
	}
	dest := fmt.Sprintf("%s/%d", netAddr, pfxLen)
	for _, entry := range router.RoutingTable {
		if entry.DestNetwork == dest && entry.OutInterface == port {
			return
		}
	}
	router.AddRoute(dest, pfxLen, "", port)
}

// splitCIDRUtil splits "192.168.1.1/24" → ("192.168.1.1", "/24").
func splitCIDRUtil(cidr string) (string, string) {
	parts := strings.SplitN(cidr, "/", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], "/" + parts[1]
}

// parsePrefixLen extracts the prefix length from a CIDR string.
// e.g. "192.168.1.0/24" → 24, "0.0.0.0/0" → 0
func parsePrefixLen(cidr string) int {
	parts := strings.SplitN(cidr, "/", 2)
	if len(parts) != 2 {
		return 0
	}
	pfxLen, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0
	}
	return pfxLen
}

// maskToPrefixLen converts a subnet mask like "255.255.255.0" to prefix length (e.g., 24)
func maskToPrefixLen(mask string) int {
	parts := strings.Split(mask, ".")
	if len(parts) != 4 {
		return 0
	}
	var count int
	for _, p := range parts {
		val, err := strconv.Atoi(p)
		if err != nil {
			return 0
		}
		// Count bits set in this octet
		for i := 7; i >= 0; i-- {
			if (val>>i)&1 == 1 {
				count++
			} else {
				// Once we hit a 0, all remaining bits should be 0
				return count
			}
		}
	}
	return count
}

// networkFromCIDR computes the network address from a CIDR interface address.
// e.g. "192.168.1.1/24" → ("192.168.1.0", 24)
func networkFromCIDR(cidr string) (string, int) {
	parts := strings.SplitN(cidr, "/", 2)
	if len(parts) != 2 {
		return "", 0
	}
	pfxLen, err := strconv.Atoi(parts[1])
	if err != nil {
		return "", 0
	}

	// Parse IP octets
	ipParts := strings.Split(parts[0], ".")
	if len(ipParts) != 4 {
		return "", 0
	}

	var ipBytes [4]byte
	for i, p := range ipParts {
		val, err := strconv.Atoi(p)
		if err != nil || val < 0 || val > 255 {
			return "", 0
		}
		ipBytes[i] = byte(val)
	}

	// Apply mask
	mask := uint32(0)
	if pfxLen > 0 {
		mask = ^uint32(0) << (32 - pfxLen)
	}
	ipUint32 := uint32(ipBytes[0])<<24 | uint32(ipBytes[1])<<16 | uint32(ipBytes[2])<<8 | uint32(ipBytes[3])
	netUint32 := ipUint32 & mask

	netAddr := fmt.Sprintf("%d.%d.%d.%d",
		(netUint32>>24)&0xFF,
		(netUint32>>16)&0xFF,
		(netUint32>>8)&0xFF,
		netUint32&0xFF,
	)
	return netAddr, pfxLen
}

// prefixLenToMaskStr converts a prefix length (like 24) to a subnet mask string (like "255.255.255.0")
func prefixLenToMaskStr(pfxLen int) string {
	if pfxLen < 0 || pfxLen > 32 {
		return "255.255.255.0"
	}
	var mask uint32 = 0
	if pfxLen > 0 {
		mask = ^uint32(0) << (32 - pfxLen)
	}
	return fmt.Sprintf("%d.%d.%d.%d",
		(mask>>24)&0xFF,
		(mask>>16)&0xFF,
		(mask>>8)&0xFF,
		mask&0xFF,
	)
}

