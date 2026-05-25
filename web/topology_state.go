package web

import (
	"encoding/json"
	"os"
	"sync"
)

// NodePosition stores x,y coordinates for a node
type NodePosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// TopologyState persists node positions and provides topology snapshots
type TopologyState struct {
	mu        sync.RWMutex
	positions map[string]NodePosition // node name -> position
	filename  string
}

// NewTopologyState creates a state manager with the given JSON file.
func NewTopologyState(filename string) *TopologyState {
	ts := &TopologyState{
		positions: make(map[string]NodePosition),
		filename:  filename,
	}
	ts.load()
	return ts
}

// load reads positions from disk.
func (ts *TopologyState) load() {
	data, err := os.ReadFile(ts.filename)
	if err != nil {
		return // file doesn't exist yet
	}
	json.Unmarshal(data, &ts.positions)
}

// save writes positions to disk.
func (ts *TopologyState) save() {
	ts.mu.RLock()
	data, _ := json.MarshalIndent(ts.positions, "", "  ")
	ts.mu.RUnlock()
	os.WriteFile(ts.filename, data, 0644)
}

// GetPosition returns the stored position for a node.
func (ts *TopologyState) GetPosition(name string) (NodePosition, bool) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	pos, ok := ts.positions[name]
	return pos, ok
}

// SetPosition updates a node's position and persists.
func (ts *TopologyState) SetPosition(name string, x, y float64) {
	ts.mu.Lock()
	ts.positions[name] = NodePosition{X: x, Y: y}
	ts.mu.Unlock()
	ts.save()
}

// RemovePosition deletes a node's position.
func (ts *TopologyState) RemovePosition(name string) {
	ts.mu.Lock()
	delete(ts.positions, name)
	ts.mu.Unlock()
	ts.save()
}
