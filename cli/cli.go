// Package cli provides the interactive command-line interface for the Magi simulator.
// It runs in the main goroutine and is NEVER blocked by network operations —
// all node interactions go through node.SendCommand() which uses channels internally.
package cli

import (
	"bufio"
	"fmt"
	"magi/core"
	"os"
	"strings"
)

const prompt = "Magi> "

// Start launches the interactive CLI loop. This is a blocking call and should
// run in the main goroutine. It reads lines from stdin and dispatches them.
func Start(sim *core.Simulator) {
	scanner := bufio.NewScanner(os.Stdin)
	fmt.Print(prompt)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			handleLine(line, sim)
		}
		fmt.Print(prompt)
	}

	// EOF (e.g. stdin closed in automated tests) — treat as clean exit.
	fmt.Println("\n[Magi] Simulator shutting down. Goodbye.")
}

// DISPATCHER

// handleLine parses one input line and routes it to the correct handler.
// It NEVER panics — all errors are printed and control returns to the prompt.
func handleLine(line string, sim *core.Simulator) {
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return
	}

	// Lower-case the first token to allow case-insensitive global commands.
	first := strings.ToLower(parts[0])

	switch first {
	// Global commands
	case "create":
		handleCreate(parts, sim)
	case "link":
		handleLink(parts, sim)
	case "unlink":
		handleUnlink(parts, sim)
	case "topology":
		handleTopology(parts, sim)
	case "save":
		handleSave(parts, sim)
	case "load":
		handleLoad(parts, sim)
	case "exit", "quit":
		fmt.Println("[Magi] Simulator shutting down. Goodbye.")
		os.Exit(0)
	case "help":
		printHelp()

	default:
		// Could be a node-scoped command: "<NodeName> <command> [args...]"
		// The node name is always the first token; validate it exists.
		if len(parts) < 2 {
			fmt.Printf("[Error] Unknown command '%s'. Type 'help' for available commands.\n", parts[0])
			return
		}
		handleNodeCommand(parts, sim)
	}
}
