package core

import "strings"

// ──────────────────────────────────────────────────────────────────────────────
// Forward declaration — Interface placeholder
// ──────────────────────────────────────────────────────────────────────────────
//
// TODO(@Jordan): DELETE this block once you implement the real Interface struct
// in your interface.go file. This exists solely so that NodeBase.Interfaces and
// IncomingFrame.Interface compile before Jordan's M0 delivery.
//
// When removing, also update any imports if the Interface type moves to a
// different package.

// Interface is a minimal forward-declaration placeholder for a physical
// network interface (NIC). Jordan will replace this with the real implementation
// that includes Link references, MAC auto-generation, and InputChan wiring.
type Interface struct {
	PortNumber int
	MACAddress string
	IPAddress  string // only meaningful on hosts & router interfaces
	SubnetMask string
	InputChan  chan []byte // Link delivers raw bytes here; Node.Run() drains it
}

// ──────────────────────────────────────────────────────────────────────────────
// IncomingFrame — a frame arriving on a specific interface
// ──────────────────────────────────────────────────────────────────────────────

// IncomingFrame represents raw bytes received on a particular network interface.
// Links push these into Node.InputChan; the Node's Run() loop dispatches them
// to HandleReceive().
type IncomingFrame struct {
	Interface *Interface // the physical interface that received the frame
	Data      []byte     // raw bytes (typically an Ethernet frame)
}

// ──────────────────────────────────────────────────────────────────────────────
// Command — a CLI command dispatched to a node
// ──────────────────────────────────────────────────────────────────────────────

// Command represents a structured CLI command sent to a node's goroutine.
// The CLI goroutine creates a Command, sends it on Node.CmdChan, then blocks
// on Result until the node's Run() loop writes a response.
type Command struct {
	Action string      // verb: "ping", "arp", "route", "mac", etc.
	Args   []string    // arguments after the verb
	Result chan string  // the node writes its response here; CLI reads it
}

// ──────────────────────────────────────────────────────────────────────────────
// Node interface
// ──────────────────────────────────────────────────────────────────────────────

// Node is the interface that all simulation entities (Host, Switch, Router)
// must implement. The Simulator stores nodes through this interface.
type Node interface {
	// GetName returns the unique name of this node (e.g., "H1", "SW1", "R1").
	GetName() string

	// GetType returns the node type (host / switch / router).
	GetType() NodeType

	// GetMeta returns the metadata map attached to the node.
	// Used by the topology loader to store IP, gateway, VLAN info until
	// concrete types expose typed accessors.
	GetMeta() map[string]string

	// Run is the goroutine entry-point for this node. It should contain a
	// select loop that processes incoming frames and commands indefinitely.
	// Called via `go node.Run()` in main.go.
	Run()

	// SendCommand dispatches a CLI command string to this node and returns
	// the output. This call must NOT block the CLI goroutine long-term;
	// implementations should use an internal channel with a timeout.
	SendCommand(cmd string) string
}

// ──────────────────────────────────────────────────────────────────────────────
// NodeBase — embeddable base struct
// ──────────────────────────────────────────────────────────────────────────────

// NodeBase is a concrete, embeddable base struct that satisfies the Node
// interface with reasonable defaults. Concrete types (HostNode, SwitchNode,
// RouterNode) embed this and override Run(), HandleReceive(), HandleCommand().
type NodeBase struct {
	Name       string
	Type       NodeType
	Meta       map[string]string    // arbitrary key-value metadata (IP, gateway, etc.)
	Interfaces map[int]*Interface   // port number → network interface
	InputChan  chan IncomingFrame    // frames arriving from links
	CmdChan    chan Command          // CLI commands dispatched to this node
	StopChan   chan struct{}         // closed when the node should exit Run()
}

// NewNodeBase creates a NodeBase ready to be embedded. All channels are
// created with reasonable buffer sizes so senders rarely block.
func NewNodeBase(name string, t NodeType) *NodeBase {
	return &NodeBase{
		Name:       name,
		Type:       t,
		Meta:       make(map[string]string),
		Interfaces: make(map[int]*Interface),
		InputChan:  make(chan IncomingFrame, 64),
		CmdChan:    make(chan Command, 16),
		StopChan:   make(chan struct{}),
	}
}

// AddInterface registers a network interface on the given port number.
func (n *NodeBase) AddInterface(port int, iface *Interface) {
	n.Interfaces[port] = iface
}

// ──────────────────────────────────────────────────────────────────────────────
// Node interface — default implementations
// ──────────────────────────────────────────────────────────────────────────────

func (n *NodeBase) GetName() string            { return n.Name }
func (n *NodeBase) GetType() NodeType          { return n.Type }
func (n *NodeBase) GetMeta() map[string]string { return n.Meta }

// Run is the default select loop. Concrete node types should override this
// with their own Run() that includes layer-specific frame processing.
// This default implementation handles commands and incoming frames with
// no-op/stub behavior.
func (n *NodeBase) Run() {
	for {
		select {
		case frame := <-n.InputChan:
			n.HandleReceive(frame)
		case cmd := <-n.CmdChan:
			n.HandleCommand(cmd)
		case <-n.StopChan:
			return
		}
	}
}

// HandleReceive processes an incoming frame from a link. The default
// implementation is a no-op — concrete types (HostNode, SwitchNode,
// RouterNode) override this to implement layer-specific logic.
func (n *NodeBase) HandleReceive(frame IncomingFrame) {
	// Default: discard. Override in concrete node types.
}

// HandleCommand processes a CLI command. The default implementation
// responds with "not yet implemented". Concrete types override this
// to handle node-specific commands (ping, arp, route, mac, etc.).
func (n *NodeBase) HandleCommand(cmd Command) {
	cmd.Result <- "[" + n.Name + "] command '" + cmd.Action + "' not yet implemented"
}

// SendCommand dispatches a CLI command string to this node's goroutine
// and blocks until the node responds. This is the bridge between the
// synchronous CLI world and the async node goroutine.
func (n *NodeBase) SendCommand(cmdStr string) string {
	parts := strings.Fields(cmdStr)
	if len(parts) == 0 {
		return "[" + n.Name + "] empty command"
	}

	cmd := Command{
		Action: parts[0],
		Args:   parts[1:],
		Result: make(chan string, 1),
	}
	n.CmdChan <- cmd
	return <-cmd.Result
}
