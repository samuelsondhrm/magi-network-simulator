package core

import "testing"

// TestLink_KeepsFrameOrder verifies that a link does not reorder frames.
func TestLink_KeepsFrameOrder(t *testing.T) {
	a := NewInterface(NewNodeBase("A", NodeTypeHost), 1)
	nodeB := NewNodeBase("B", NodeTypeHost)
	b := NewInterface(nodeB, 1)
	NewLink(a, b, 1)

	const n = 200
	for i := 0; i < n; i++ {
		a.Send([]byte{byte(i)})
	}
	for i := 0; i < n; i++ {
		if got := (<-nodeB.InputChan).Data[0]; got != byte(i) {
			t.Fatalf("frame %d arrived as number %d", got, i)
		}
	}
}
