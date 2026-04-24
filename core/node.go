package core

// Node is the interface that all simulation entities (Host, Switch, Router) implement.
type Node interface {
	// GetName returns the unique name of this node (e.g., "H1", "SW1", "R1").
	GetName() string

	// GetType returns the node type (host / switch / router).
	GetType() NodeType

	// GetMeta returns the metadata map attached to the node.
	// Used by the topology loader to store IP, gateway, VLAN info until
	// Samson's concrete types expose typed accessors.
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

// NodeBase is a concrete, embeddable base struct that satisfies the Node interface
// with reasonable defaults. Samson will embed this into HostNode, SwitchNode, etc.
// and override the methods that require real behaviour.
type NodeBase struct {
	Name      string
	Type      NodeType
	Meta      map[string]string // arbitrary key-value metadata (IP, gateway, etc.)
	CmdChan   chan string       // CLI sends commands here
	ReplyChan chan string       // CLI reads results from here
	StopChan  chan struct{}     // closed when the node should exit Run()
}

// NewNodeBase creates a NodeBase ready to be embedded.
func NewNodeBase(name string, t NodeType) *NodeBase {
	return &NodeBase{
		Name:      name,
		Type:      t,
		Meta:      make(map[string]string),
		CmdChan:   make(chan string, 16),
		ReplyChan: make(chan string, 16),
		StopChan:  make(chan struct{}),
	}
}

func (n *NodeBase) GetName() string            { return n.Name }
func (n *NodeBase) GetType() NodeType          { return n.Type }
func (n *NodeBase) GetMeta() map[string]string { return n.Meta }

// Run is the default no-op select loop.
// TODO: @Samson override this in each concrete type.
func (n *NodeBase) Run() {
	for {
		select {
		case cmd := <-n.CmdChan:
			// Default: echo back an "unimplemented" message.
			// Concrete node types override this by embedding NodeBase and
			// implementing their own Run() that calls n.CmdChan.
			n.ReplyChan <- "[" + n.Name + "] command '" + cmd + "' not yet implemented"
		case <-n.StopChan:
			return
		}
	}
}

// SendCommand sends a command to the node and waits for a reply.
// Blocks briefly on the ReplyChan — node's Run() goroutine must respond.
func (n *NodeBase) SendCommand(cmd string) string {
	n.CmdChan <- cmd
	return <-n.ReplyChan
}
