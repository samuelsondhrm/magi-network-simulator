package utils

import (
	"encoding/json"
	"magi/core"
	"magi/event"
	"magi/layer2"
	"magi/layer3"
	"os"
	"path/filepath"
	"testing"
)

// TestSaveLoadTopology_RouterData verifies that router interfaces and 
// routing table are properly saved and loaded (BUG 3 fix)
func TestSaveLoadTopology_RouterData(t *testing.T) {
	// Create a temporary file for testing
	tmpFile := "/tmp/test_topology_router.json"
	defer os.Remove(tmpFile)

	// Create a simulator with a bus
	bus := event.NewBus()
	sim := core.New()

	// Create a router with interfaces and routes
	router := layer3.NewRouter("R1", bus)
	
	// Add interfaces with IP addresses and subnet masks
	iface1 := getOrCreateInterface(router, 1)
	iface1.IPAddress = "192.168.1.1"
	iface1.SubnetMask = "255.255.255.0"

	iface2 := getOrCreateInterface(router, 2)
	iface2.IPAddress = "10.0.0.1"
	iface2.SubnetMask = "255.0.0.0"
	
	// Add some routes
	router.AddRoute("172.16.0.0/16", 16, "192.168.1.2", 1)
	router.AddRoute("0.0.0.0/0", 0, "10.0.0.254", 2)
	
	sim.AddNode(router)

	// Save the topology
	err := SaveTopology(tmpFile, sim)
	if err != nil {
		t.Fatalf("SaveTopology failed: %v", err)
	}

	// Read the saved file and verify content
	data, err := os.ReadFile(tmpFile)
	if err != nil {
		t.Fatalf("Failed to read saved file: %v", err)
	}

	var tf TopologyFile
	err = json.Unmarshal(data, &tf)
	if err != nil {
		t.Fatalf("Failed to unmarshal saved JSON: %v", err)
	}

	// Verify router was saved with interfaces and routes
	if len(tf.Routers) != 1 {
		t.Fatalf("Expected 1 router, got %d", len(tf.Routers))
	}

	savedRouter := tf.Routers[0]
	if savedRouter.Name != "R1" {
		t.Errorf("Expected router name 'R1', got '%s'", savedRouter.Name)
	}

	// Verify interfaces were saved
	if len(savedRouter.Interfaces) != 2 {
		t.Errorf("Expected 2 interfaces, got %d", len(savedRouter.Interfaces))
	}

	// Check interface IPs (order may vary due to map iteration)
	ifaceIPs := make(map[string]int)
	for _, iface := range savedRouter.Interfaces {
		ifaceIPs[iface.IPAddress] = iface.Port
	}

	if _, ok := ifaceIPs["192.168.1.1/24"]; !ok {
		t.Errorf("Interface 192.168.1.1/24 not found in saved data")
	}
	if _, ok := ifaceIPs["10.0.0.1/8"]; !ok {
		t.Errorf("Interface 10.0.0.1/8 not found in saved data")
	}

	// Verify routing table was saved
	if len(savedRouter.RoutingTable) != 2 {
		t.Errorf("Expected 2 routes, got %d", len(savedRouter.RoutingTable))
	}

	// Check routes
	routeDests := make(map[string]RoutingEntryConfig)
	for _, route := range savedRouter.RoutingTable {
		routeDests[route.Destination] = route
	}

	if route, ok := routeDests["172.16.0.0/16"]; !ok {
		t.Errorf("Route to 172.16.0.0/16 not found")
	} else {
		if route.NextHop != "192.168.1.2" {
			t.Errorf("Expected next hop 192.168.1.2, got %s", route.NextHop)
		}
		if route.Interface != 1 {
			t.Errorf("Expected interface 1, got %d", route.Interface)
		}
	}

	if route, ok := routeDests["0.0.0.0/0"]; !ok {
		t.Errorf("Default route not found")
	} else {
		if route.NextHop != "10.0.0.254" {
			t.Errorf("Expected next hop 10.0.0.254, got %s", route.NextHop)
		}
		if route.Interface != 2 {
			t.Errorf("Expected interface 2, got %d", route.Interface)
		}
	}

	// Now test loading - create a new simulator and load the file
	sim2 := core.New()
	err = LoadTopology(tmpFile, sim2)
	if err != nil {
		t.Fatalf("LoadTopology failed: %v", err)
	}

	// Verify the loaded router has the interfaces and routes
	loadedNode, ok := sim2.GetNode("R1")
	if !ok {
		t.Fatal("Router R1 not found after loading")
	}

	loadedRouter, ok := loadedNode.(*layer3.Router)
	if !ok {
		t.Fatal("Loaded node is not a *layer3.Router")
	}

	// Check loaded interfaces
	loadedBase := loadedRouter.Base()
	if len(loadedBase.Interfaces) != 2 {
		t.Errorf("Expected 2 interfaces after load, got %d", len(loadedBase.Interfaces))
	}

	// Check loaded routing table
	if len(loadedRouter.RoutingTable) < 2 {
		t.Errorf("Expected at least 2 routes after load, got %d", len(loadedRouter.RoutingTable))
	}
}

// TestSaveLoadTopology_NoDuplicateRoutes verifies that connected routes are not
// added again on every save and load.
func TestSaveLoadTopology_NoDuplicateRoutes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "topology.json")
	router := layer3.NewRouter("R1", nil)
	iface := getOrCreateInterface(router, 1)
	iface.IPAddress = "192.168.1.1"
	iface.SubnetMask = "255.255.255.0"

	sim := core.New()
	sim.AddNode(router)
	for i := 0; i < 3; i++ {
		if err := SaveTopology(file, sim); err != nil {
			t.Fatal(err)
		}
		if err := LoadTopology(file, sim); err != nil {
			t.Fatal(err)
		}
	}
	node, _ := sim.GetNode("R1")
	if got := len(node.(*layer3.Router).RoutingTable); got != 1 {
		t.Errorf("Expected 1 route, got %d", got)
	}
}

// TestSaveLoadTopology_VLANs verifies that switch VLAN settings survive a save.
func TestSaveLoadTopology_VLANs(t *testing.T) {
	file := filepath.Join(t.TempDir(), "topology.json")
	sw := layer2.NewSwitch("SW1", nil)
	sw.ConfigurePort(1, "access", 10)
	sw.ConfigurePort(2, "trunk", 1)

	sim := core.New()
	sim.AddNode(sw)
	if err := SaveTopology(file, sim); err != nil {
		t.Fatal(err)
	}
	if err := LoadTopology(file, sim); err != nil {
		t.Fatal(err)
	}
	node, _ := sim.GetNode("SW1")
	cfg := node.(*layer2.Switch).VLANConfig
	if len(cfg) != 2 || cfg[1].Mode != "access" || cfg[1].VLANID != 10 || cfg[2].Mode != "trunk" {
		t.Errorf("VLAN settings lost: %+v", cfg)
	}
}
