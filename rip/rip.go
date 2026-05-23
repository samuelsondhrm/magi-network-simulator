package rip

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// ──────────────────────────────────────────────────────────────────────────────
// RIPv2 Constants
// ──────────────────────────────────────────────────────────────────────────────

const (
	RIPVersion     = 2
	RIPPort        = 520
	RIPMaxHops     = 15
	RIPUnreachable = 16

	// RIP Command Types
	CmdRequest  = 1
	CmdResponse = 2

	// Address Family Identifiers
	AFIIPv4 = 2
	AFINone = 0 // used in "whole table" requests

	// Timer defaults (seconds)
	DefaultUpdateTimer   = 30
	DefaultTimeoutTimer  = 180
	DefaultGarbageTimer  = 120
)

// ──────────────────────────────────────────────────────────────────────────────
// RIPv2 Packet Structure
// ──────────────────────────────────────────────────────────────────────────────

// Packet represents a RIPv2 message on the wire.
type Packet struct {
	Command byte       // 1=Request, 2=Response
	Version byte       // must be 2
	Entries []Entry    // route entries
}

// Entry is one 20-byte RIPv2 route entry.
type Entry struct {
	AddrFamily uint16 // 2 = IPv4
	RouteTag   uint16 // for route tagging (simulator: always 0)
	IPAddress  string // network address (e.g. "192.168.1.0")
	SubnetMask string // mask string (e.g. "255.255.255.0")
	NextHop    string // next-hop IP (0.0.0.0 means "advertiser")
	Metric     uint32 // hop count (1–15, 16 = unreachable)
}

// ──────────────────────────────────────────────────────────────────────────────
// Serialization
// ──────────────────────────────────────────────────────────────────────────────

// ToBytes serializes the RIPv2 packet into wire format.
func (p *Packet) ToBytes() []byte {
	// Header = 4 bytes, each entry = 20 bytes
	buf := make([]byte, 4+len(p.Entries)*20)
	buf[0] = p.Command
	buf[1] = p.Version
	// buf[2:4] = must be zero

	for i, e := range p.Entries {
		off := 4 + i*20
		binary.BigEndian.PutUint16(buf[off:off+2], e.AddrFamily)
		binary.BigEndian.PutUint16(buf[off+2:off+4], e.RouteTag)
		ipBytes := ipToBytes(e.IPAddress)
		copy(buf[off+4:off+8], ipBytes[:])
		maskBytes := ipToBytes(e.SubnetMask)
		copy(buf[off+8:off+12], maskBytes[:])
		nextBytes := ipToBytes(e.NextHop)
		copy(buf[off+12:off+16], nextBytes[:])
		binary.BigEndian.PutUint32(buf[off+16:off+20], e.Metric)
	}
	return buf
}

// PacketFromBytes deserializes a RIPv2 packet from wire bytes.
func PacketFromBytes(data []byte) (*Packet, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("rip: packet too short (%d bytes)", len(data))
	}
	p := &Packet{
		Command: data[0],
		Version: data[1],
		Entries: make([]Entry, 0),
	}
	if p.Version != RIPVersion {
		return nil, fmt.Errorf("rip: unsupported version %d", p.Version)
	}
	if p.Command != CmdRequest && p.Command != CmdResponse {
		return nil, fmt.Errorf("rip: unknown command %d", p.Command)
	}

	// Each entry is exactly 20 bytes
	remaining := data[4:]
	for len(remaining) >= 20 {
		e := Entry{
			AddrFamily: binary.BigEndian.Uint16(remaining[0:2]),
			RouteTag:   binary.BigEndian.Uint16(remaining[2:4]),
			IPAddress:  bytesToIP(remaining[4:8]),
			SubnetMask: bytesToIP(remaining[8:12]),
			NextHop:    bytesToIP(remaining[12:16]),
			Metric:     binary.BigEndian.Uint32(remaining[16:20]),
		}
		p.Entries = append(p.Entries, e)
		remaining = remaining[20:]
	}
	return p, nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Helpers
// ──────────────────────────────────────────────────────────────────────────────

func ipToBytes(ip string) [4]byte {
	var b [4]byte
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return b
	}
	for i, p := range parts {
		var v int
		fmt.Sscanf(p, "%d", &v)
		b[i] = byte(v)
	}
	return b
}

func bytesToIP(b []byte) string {
	if len(b) < 4 {
		return "0.0.0.0"
	}
	return fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], b[3])
}
