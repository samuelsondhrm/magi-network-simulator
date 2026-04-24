package utils

import (
	"encoding/json"
	"fmt"
	"magi/core"
	"os"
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

// LoadTopology reads a JSON topology file and populates the simulator with nodes
// and links. MAC addresses are NOT read from the file — they are auto-generated
// by each node's constructor (per spec: "tidak ada properti mac_address di JSON").
func LoadTopology(filename string, sim *core.Simulator) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("topology: cannot read '%s': %w", filename, err)
	}

	var tf TopologyFile
	if err := json.Unmarshal(data, &tf); err != nil {
		return fmt.Errorf("topology: invalid JSON in '%s': %w", filename, err)
	}

	// Hosts
	for _, h := range tf.Hosts {
		if h.Name == "" {
			return fmt.Errorf("topology: host entry missing 'name' field")
		}
		// Create a NodeBase for now; Samson's HostNode will replace this.
		// The IP/gateway fields will be attached once HostNode is implemented.
		node := core.NewNodeBase(h.Name, core.NodeTypeHost)
		// Store IP & gateway as metadata the CLI can display.
		// Samson: retrieve these via a proper HostNode accessor.
		node.Meta = map[string]string{
			"ip_address":      h.IPAddress,
			"default_gateway": h.DefaultGateway,
		}
		sim.AddNode(node)
		fmt.Printf("[Topology] Host '%s' loaded (IP: %s, GW: %s)\n",
			h.Name, h.IPAddress, h.DefaultGateway)
	}

	// Switches
	for _, sw := range tf.Switches {
		if sw.Name == "" {
			return fmt.Errorf("topology: switch entry missing 'name' field")
		}
		node := core.NewNodeBase(sw.Name, core.NodeTypeSwitch)
		node.Meta = map[string]string{
			"num_ports": fmt.Sprintf("%d", sw.NumPorts),
		}
		sim.AddNode(node)
		fmt.Printf("[Topology] Switch '%s' loaded (%d ports)\n", sw.Name, sw.NumPorts)
	}

	// Routers
	for _, r := range tf.Routers {
		if r.Name == "" {
			return fmt.Errorf("topology: router entry missing 'name' field")
		}
		node := core.NewNodeBase(r.Name, core.NodeTypeRouter)
		sim.AddNode(node)
		fmt.Printf("[Topology] Router '%s' loaded (%d interfaces, %d routes)\n",
			r.Name, len(r.Interfaces), len(r.RoutingTable))
	}

	// Links
	// Links are stored as metadata on the simulator for now.
	// TODO: continue in M1, link/interface implementation @jordan
	for _, lk := range tf.Links {
		a, b := lk.Endpoints[0], lk.Endpoints[1]
		nodeNameA := strings.Split(a, ":")[0]
		nodeNameB := strings.Split(b, ":")[0]

		_, okA := sim.GetNode(nodeNameA)
		_, okB := sim.GetNode(nodeNameB)
		if !okA {
			return fmt.Errorf("topology: link endpoint '%s' references unknown node '%s'", a, nodeNameA)
		}
		if !okB {
			return fmt.Errorf("topology: link endpoint '%s' references unknown node '%s'", b, nodeNameB)
		}
		sim.AddPendingLink(core.PendingLink{EndpointA: a, EndpointB: b, DelayMs: lk.Delay})
		fmt.Printf("[Topology] Link %s <-> %s (delay=%dms)\n", a, b, lk.Delay)
	}

	fmt.Printf("[Topology] Loaded '%s': %d hosts, %d switches, %d routers, %d links\n",
		filename, len(tf.Hosts), len(tf.Switches), len(tf.Routers), len(tf.Links))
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
			tf.Switches = append(tf.Switches, SwitchConfig{
				Name:     node.GetName(),
				NumPorts: numPorts,
			})

		case core.NodeTypeRouter:
			tf.Routers = append(tf.Routers, RouterConfig{
				Name: node.GetName(),
				// TODO:
				// Interfaces and routing table: Mikhael/Miguel will populate these
				// once RouterNode has those fields accessible.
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
