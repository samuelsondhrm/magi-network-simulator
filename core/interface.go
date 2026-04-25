package core

import (
	"crypto/rand"
	"fmt"
)

// Interface represents a physical network interface (NIC) on a Node.
type Interface struct {
	node       Node
	Port       int
	MACAddress string
	IPAddress  string
	SubnetMask string
	link       *Link
	InputChan  chan IncomingFrame
}

// NewInterface creates a new Interface and attaches it to the given Node on the specified port.
func NewInterface(node Node, port int) *Interface {
	iface := &Interface{
		node:       node,
		Port:       port,
		MACAddress: generateMAC(),
		InputChan:  node.GetInputChan(),
	}
	return iface
}

// Send transmits data out of this interface over the attached link.
func (i *Interface) Send(data []byte) {
	if i.link != nil {
		i.link.Transmit(i, data)
	}
}

// AttachLink connects this interface to a link.
func (i *Interface) AttachLink(l *Link) {
	i.link = l
}

// generateMAC creates a random, locally administered unicast MAC address.
func generateMAC() string {
	buf := make([]byte, 6)
	_, err := rand.Read(buf)
	if err != nil {
		return "00:00:00:00:00:00"
	}
	// Set locally administered, clear multicast bit
	buf[0] = (buf[0] | 2) & 0xfe
	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", buf[0], buf[1], buf[2], buf[3], buf[4], buf[5])
}
