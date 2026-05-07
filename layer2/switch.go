package layer2

import (
	"fmt"
	"magi/core"
	"magi/event"
	"strings"
	"sync"
	"time"
)

type VLANConfig struct {
	Mode   string // "access" atau "trunk"
	VLANID int    // hanya relevan untuk mode "access"
}

type MACEntry struct {
	MAC       string
	Port      int
	VLANID    int
	Timestamp time.Time
}

type Switch struct {
	core.Node
	MACTable   map[string]*MACEntry // key: "VLANID:MAC"
	VLANConfig map[int]*VLANConfig  // key: port number
	mu         sync.RWMutex
	bus        *event.Bus
}

func NewSwitch(name string, bus *event.Bus) *Switch {
	base := core.NewNodeBase(name, core.NodeTypeSwitch)
	return &Switch{
		Node:       base,
		MACTable:   make(map[string]*MACEntry),
		VLANConfig: make(map[int]*VLANConfig),
		bus:        bus,
	}
}

func (sw *Switch) ConfigurePort(port int, mode string, vlanID int) {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	sw.VLANConfig[port] = &VLANConfig{Mode: mode, VLANID: vlanID}
}

// Base returns the underlying NodeBase, allowing topology utilities to access
// the interface registry and metadata directly.
func (sw *Switch) Base() *core.NodeBase {
	return sw.Node.(*core.NodeBase)
}


func (sw *Switch) Run() {
	base := sw.Node.(*core.NodeBase)
	for {
		select {
		case frame := <-base.InputChan:
			sw.HandleReceive(frame.Interface, frame.Data)
		case cmd := <-base.CmdChan:
			sw.HandleCommand(cmd)
		case <-base.StopChan:
			return
		}
	}
}

func (sw *Switch) HandleCommand(cmd core.Command) {
	if cmd.Action == "mac" {
		cmd.Result <- sw.macTableString()
		return
	}
	base := sw.Node.(*core.NodeBase)
	base.HandleCommand(cmd)
}

func (sw *Switch) HandleReceive(iface *core.Interface, data []byte) {
	frame, err := EthernetFrameFromBytes(data)
	if err != nil {
		return
	}

	inPort := iface.Port
	vlanID := sw.resolveVLAN(inPort, frame)
	if vlanID == 0 {
		return
	}

	// Tag the frame if it came in untagged on an access port
	if frame.VLANID == 0 {
		frame.VLANID = vlanID
	}

	sw.learnMAC(frame.SrcMAC, inPort, vlanID)

	if frame.DstMAC == "ff:ff:ff:ff:ff:ff" {
		sw.flood(inPort, vlanID, frame)
		return
	}

	key := fmt.Sprintf("%d:%s", vlanID, strings.ToLower(frame.DstMAC))
	sw.mu.RLock()
	entry, found := sw.MACTable[key]
	sw.mu.RUnlock()

	if found {
		sw.forwardTo(entry.Port, vlanID, frame)
	} else {
		sw.flood(inPort, vlanID, frame)
	}
}

// resolveVLAN returns the effective VLAN for a frame arriving on inPort.
// No config → VLAN 1 (native). Access → configured VLAN. Trunk → tag in frame (or VLAN 1).
func (sw *Switch) resolveVLAN(inPort int, frame *EthernetFrame) int {
	sw.mu.RLock()
	cfg, ok := sw.VLANConfig[inPort]
	sw.mu.RUnlock()

	if !ok {
		// No explicit config: treat as access port VLAN 1
		if frame.VLANID != 0 {
			return frame.VLANID
		}
		return 1
	}

	switch cfg.Mode {
	case "access":
		// Access ports only accept untagged traffic; assign the configured VLAN
		return cfg.VLANID
	case "trunk":
		// Trunk ports carry tagged traffic; use the tag already in the frame
		if frame.VLANID != 0 {
			return frame.VLANID
		}
		// Untagged on a trunk → native VLAN 1
		return 1
	}
	return 1
}

func (sw *Switch) learnMAC(mac string, port, vlanID int) {
	key := fmt.Sprintf("%d:%s", vlanID, strings.ToLower(mac))
	sw.mu.Lock()
	sw.MACTable[key] = &MACEntry{
		MAC:       strings.ToLower(mac),
		Port:      port,
		VLANID:    vlanID,
		Timestamp: time.Now(),
	}
	sw.mu.Unlock()
}

func (sw *Switch) forwardTo(outPort, vlanID int, frame *EthernetFrame) {
	base := sw.Node.(*core.NodeBase)
	iface, ok := base.Interfaces[outPort]
	if !ok {
		return
	}

	outFrame := sw.prepareOutFrame(outPort, vlanID, frame)
	if sw.bus != nil {
		summary := fmt.Sprintf("[%s] Meneruskan frame ke Port %d (VLAN %d, dst=%s)", sw.GetName(), outPort, vlanID, frame.DstMAC)
		fmt.Println(summary)
		sw.bus.Publish(event.SimEvent{
			Type:    event.EventPacketSent,
			From:    sw.GetName(),
			To:      fmt.Sprintf("Port%d", outPort),
			Layer:   2,
			Summary: summary,
		})
	}
	iface.Send(outFrame.ToBytes())
}

func (sw *Switch) flood(inPort, vlanID int, frame *EthernetFrame) {
	base := sw.Node.(*core.NodeBase)

	var ports []int
	for port := range base.Interfaces {
		if port == inPort {
			continue
		}
		if sw.portInVLAN(port, vlanID) {
			ports = append(ports, port)
		}
	}

	if sw.bus != nil {
		summary := fmt.Sprintf("[%s] Flooding frame dari Port %d ke Port(s) %v (VLAN %d)", sw.GetName(), inPort, ports, vlanID)
		fmt.Println(summary)
		sw.bus.Publish(event.SimEvent{
			Type:    event.EventPacketSent,
			From:    sw.GetName(),
			To:      "BROADCAST",
			Layer:   2,
			Summary: summary,
		})
	}

	for _, port := range ports {
		iface := base.Interfaces[port]
		outFrame := sw.prepareOutFrame(port, vlanID, frame)
		iface.Send(outFrame.ToBytes())
	}
}

// portInVLAN returns true if outPort should carry traffic for vlanID.
func (sw *Switch) portInVLAN(port, vlanID int) bool {
	sw.mu.RLock()
	cfg, ok := sw.VLANConfig[port]
	sw.mu.RUnlock()

	if !ok {
		return vlanID == 1
	}
	switch cfg.Mode {
	case "access":
		return cfg.VLANID == vlanID
	case "trunk":
		return true
	}
	return false
}

// prepareOutFrame strips or keeps the VLAN tag depending on the egress port type.
func (sw *Switch) prepareOutFrame(outPort, vlanID int, frame *EthernetFrame) *EthernetFrame {
	sw.mu.RLock()
	cfg, ok := sw.VLANConfig[outPort]
	sw.mu.RUnlock()

	out := &EthernetFrame{
		DstMAC:    frame.DstMAC,
		SrcMAC:    frame.SrcMAC,
		EtherType: frame.EtherType,
		Payload:   frame.Payload,
	}

	if ok && cfg.Mode == "trunk" {
		out.VLANID = vlanID
	} else {
		out.VLANID = 0 // strip tag for access ports
	}
	return out
}

func (sw *Switch) macTableString() string {
	sw.mu.RLock()
	defer sw.mu.RUnlock()

	if len(sw.MACTable) == 0 {
		return fmt.Sprintf("[%s] MAC Table kosong", sw.GetName())
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[%s] MAC Address Table:\n", sw.GetName()))
	sb.WriteString("  VLAN  MAC               Port\n")
	sb.WriteString("  ----  ----------------  ----\n")
	for _, entry := range sw.MACTable {
		sb.WriteString(fmt.Sprintf("  %-4d  %-16s  %d\n", entry.VLANID, entry.MAC, entry.Port))
	}
	return sb.String()
}
