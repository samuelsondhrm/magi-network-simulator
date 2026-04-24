// Package core defines the base simulation entities.
// This file is a stub for the Simulator — the central registry of all nodes.
// Samson will extend Node/NodeBase; this struct glues everything together.
package core

import "sync"

// NodeType classifies a node as Host, Switch, or Router.
type NodeType string

const (
	NodeTypeHost   NodeType = "host"
	NodeTypeSwitch NodeType = "switch"
	NodeTypeRouter NodeType = "router"
)

// PendingLink records a physical link between two endpoints before Jordan's
// Link/Interface implementation is available. The topology loader populates this;
// TODO: @Jordan convert into real Link objects. (M1)
type PendingLink struct {
	EndpointA string // e.g. "H1" or "SW1:1"
	EndpointB string // e.g. "R1:2"
	DelayMs   int    // propagation delay in milliseconds
}

// Simulator is the central object that owns all nodes in the simulation.
// It is safe to use from multiple goroutines.
type Simulator struct {
	mu           sync.RWMutex
	nodes        map[string]Node // name -> Node
	pendingLinks []PendingLink   // links loaded from JSON, pending Jordan's wiring
}

// New creates a fresh Simulator with no nodes.
func New() *Simulator {
	return &Simulator{
		nodes:        make(map[string]Node),
		pendingLinks: []PendingLink{},
	}
}

// AddNode registers a node into the simulator. Overwrites if the name exists.
func (s *Simulator) AddNode(n Node) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodes[n.GetName()] = n
}

// GetNode retrieves a node by name. Returns (node, true) or (nil, false).
func (s *Simulator) GetNode(name string) (Node, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.nodes[name]
	return n, ok
}

// AllNodes returns a snapshot slice of all registered nodes.
func (s *Simulator) AllNodes() []Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := make([]Node, 0, len(s.nodes))
	for _, n := range s.nodes {
		all = append(all, n)
	}
	return all
}

// RemoveNode removes a node by name. No-op if not found.
func (s *Simulator) RemoveNode(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.nodes, name)
}

// NodeNames returns a sorted list of all node names (for topology display).
func (s *Simulator) NodeNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.nodes))
	for name := range s.nodes {
		names = append(names, name)
	}
	return names
}

// AddPendingLink records a link from the JSON topology.
// TODO: @Jordan (M1) code calls AllPendingLinks() to instantiate real Link objects.
func (s *Simulator) AddPendingLink(pl PendingLink) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingLinks = append(s.pendingLinks, pl)
}

// AllPendingLinks returns a snapshot of all recorded pending links.
func (s *Simulator) AllPendingLinks() []PendingLink {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make([]PendingLink, len(s.pendingLinks))
	copy(cp, s.pendingLinks)
	return cp
}

// ClearPendingLinks removes all pending links (call after Jordan has wired them up).
func (s *Simulator) ClearPendingLinks() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingLinks = nil
}

// RemovePendingLink finds and removes the first link matching both endpoints
// (in either order). Returns true if a link was removed, false otherwise.
func (s *Simulator) RemovePendingLink(epA, epB string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, pl := range s.pendingLinks {
		if (pl.EndpointA == epA && pl.EndpointB == epB) ||
			(pl.EndpointA == epB && pl.EndpointB == epA) {
			s.pendingLinks = append(s.pendingLinks[:i], s.pendingLinks[i+1:]...)
			return true
		}
	}
	return false
}
