// 1. Create the Simulator (central node registry).
// 2. Create the Event Bus (fan-out pub/sub for SimEvents).
// 3. If topology.json exists in cwd, load it automatically.
// 4. Spawn one goroutine per loaded node (Concurrent Engine — bonus declared).
// 5. Spawn WebSocket dashboard server in its own goroutine (port :8080).
// 6. Hand control to the CLI loop in the main goroutine (blocking).
package main

import (
	"fmt"
	"magi/cli"
	"magi/core"
	"magi/event"
	"magi/layer3"
	"magi/layer7"
	"magi/utils"
	"magi/web"
	"os"
)

const (
	defaultTopologyFile = "topology.json"
	webListenAddr       = ":8080"
)

func main() {
	printBanner()

	sim := core.New()

	bus := event.NewBus()

	// Attach bus to simulator so topology loader can pass it to node constructors
	sim.Bus = bus

	// Auto-load topology.json if present
	if _, err := os.Stat(defaultTopologyFile); err == nil {
		fmt.Printf("[Magi] Found %s — loading topology...\n", defaultTopologyFile)
		if err := utils.LoadTopology(defaultTopologyFile, sim); err != nil {
			fmt.Printf("[Magi] Warning: failed to load %s: %v\n", defaultTopologyFile, err)
		}
	} else {
		fmt.Println("[Magi] No topology.json found. Starting with empty simulation.")
		fmt.Println("[Magi] Tip: use 'create', 'link', and 'load' commands to build a topology.")
	}

	// Spawn goroutine per node (Concurrent Engine)
	for _, node := range sim.AllNodes() {
		if h, ok := node.(*layer3.Host); ok {
			layer7.RegisterHostCommands(h)
		}
		go node.Run()
	}

	// WebSocket dashboard server
	go web.Start(sim, bus, webListenAddr)

	// CLI is blocking, must stay in main Goroutine
	cli.Start(sim)

}

func printBanner() {
	fmt.Print(`
  ███╗   ███╗ █████╗  ██████╗ ██╗    ███████╗██╗   ██╗███████╗
  ████╗ ████║██╔══██╗██╔════╝ ██║    ██╔════╝╚██╗ ██╔╝██╔════╝
  ██╔████╔██║███████║██║  ███╗██║    ███████╗ ╚████╔╝ ███████╗
  ██║╚██╔╝██║██╔══██║██║   ██║██║    ╚════██║  ╚██╔╝  ╚════██║
  ██║ ╚═╝ ██║██║  ██║╚██████╔╝██║    ███████║   ██║   ███████║
  ╚═╝     ╚═╝╚═╝  ╚═╝ ╚═════╝ ╚═╝    ╚══════╝   ╚═╝   ╚══════╝

  OSI Layer Network Simulator — IF2230 Jaringan Komputer
  by your favorite tukang Indih*me - adastraperaspera 
  Web Dashboard: http://localhost:8080
`)
}
