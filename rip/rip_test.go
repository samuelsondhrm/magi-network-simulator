package rip

import (
	"testing"
)

func TestPacketRoundTrip(t *testing.T) {
	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{
				AddrFamily: AFIIPv4,
				RouteTag:   0,
				IPAddress:  "192.168.1.0",
				SubnetMask: "255.255.255.0",
				NextHop:    "0.0.0.0",
				Metric:     1,
			},
			{
				AddrFamily: AFIIPv4,
				RouteTag:   0,
				IPAddress:  "10.0.0.0",
				SubnetMask: "255.0.0.0",
				NextHop:    "192.168.1.1",
				Metric:     2,
			},
		},
	}

	b := pkt.ToBytes()
	parsed, err := PacketFromBytes(b)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}

	if parsed.Command != CmdResponse {
		t.Errorf("Command: want %d, got %d", CmdResponse, parsed.Command)
	}
	if parsed.Version != RIPVersion {
		t.Errorf("Version: want %d, got %d", RIPVersion, parsed.Version)
	}
	if len(parsed.Entries) != 2 {
		t.Fatalf("entries: want 2, got %d", len(parsed.Entries))
	}

	for i, want := range pkt.Entries {
		got := parsed.Entries[i]
		if got.IPAddress != want.IPAddress {
			t.Errorf("entry %d IP: want %s, got %s", i, want.IPAddress, got.IPAddress)
		}
		if got.SubnetMask != want.SubnetMask {
			t.Errorf("entry %d Mask: want %s, got %s", i, want.SubnetMask, got.SubnetMask)
		}
		if got.NextHop != want.NextHop {
			t.Errorf("entry %d NextHop: want %s, got %s", i, want.NextHop, got.NextHop)
		}
		if got.Metric != want.Metric {
			t.Errorf("entry %d Metric: want %d, got %d", i, want.Metric, got.Metric)
		}
	}
}

func TestPacketFromBytes_TooShort(t *testing.T) {
	_, err := PacketFromBytes([]byte{1, 2})
	if err == nil {
		t.Fatal("expected error for short packet")
	}
}

func TestPacketFromBytes_InvalidVersion(t *testing.T) {
	_, err := PacketFromBytes([]byte{CmdResponse, 99, 0, 0})
	if err == nil {
		t.Fatal("expected error for invalid version")
	}
}

func TestPacketFromBytes_InvalidCommand(t *testing.T) {
	_, err := PacketFromBytes([]byte{99, RIPVersion, 0, 0})
	if err == nil {
		t.Fatal("expected error for invalid command")
	}
}

func TestRequestPacket(t *testing.T) {
	pkt := &Packet{
		Command: CmdRequest,
		Version: RIPVersion,
		Entries: []Entry{
			{
				AddrFamily: AFINone,
				Metric:     RIPUnreachable,
			},
		},
	}
	b := pkt.ToBytes()
	parsed, err := PacketFromBytes(b)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if parsed.Command != CmdRequest {
		t.Errorf("Command: want %d, got %d", CmdRequest, parsed.Command)
	}
}

func TestHelpers(t *testing.T) {
	cases := []struct {
		pfxLen int
		want   string
	}{
		{24, "255.255.255.0"},
		{16, "255.255.0.0"},
		{8, "255.0.0.0"},
		{0, "0.0.0.0"},
		{32, "255.255.255.255"},
	}
	for _, tc := range cases {
		got := prefixLenToMaskString(tc.pfxLen)
		if got != tc.want {
			t.Errorf("prefixLenToMaskString(%d): want %s, got %s", tc.pfxLen, tc.want, got)
		}
	}

	maskCases := []struct {
		mask string
		want int
	}{
		{"255.255.255.0", 24},
		{"255.255.0.0", 16},
		{"255.0.0.0", 8},
		{"0.0.0.0", 0},
		{"255.255.255.255", 32},
	}
	for _, tc := range maskCases {
		got := maskToPrefixLen(tc.mask)
		if got != tc.want {
			t.Errorf("maskToPrefixLen(%s): want %d, got %d", tc.mask, tc.want, got)
		}
	}
}

func TestPacketToBytesLength(t *testing.T) {
	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{IPAddress: "1.2.3.0", SubnetMask: "255.255.255.0", Metric: 1},
		},
	}
	b := pkt.ToBytes()
	wantLen := 4 + 20
	if len(b) != wantLen {
		t.Errorf("packet length: want %d, got %d", wantLen, len(b))
	}
}

func TestPacketFromBytes_TrailingData(t *testing.T) {
	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{
			{IPAddress: "1.2.3.0", SubnetMask: "255.255.255.0", Metric: 1},
		},
	}
	b := pkt.ToBytes()
	// Append trailing garbage
	b = append(b, []byte{0xDE, 0xAD}...)
	parsed, err := PacketFromBytes(b)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if len(parsed.Entries) != 1 {
		t.Errorf("entries: want 1, got %d", len(parsed.Entries))
	}
}

func TestEmptyPacket(t *testing.T) {
	pkt := &Packet{
		Command: CmdResponse,
		Version: RIPVersion,
		Entries: []Entry{},
	}
	b := pkt.ToBytes()
	if len(b) != 4 {
		t.Errorf("empty packet length: want 4, got %d", len(b))
	}
	parsed, err := PacketFromBytes(b)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if len(parsed.Entries) != 0 {
		t.Errorf("entries: want 0, got %d", len(parsed.Entries))
	}
}

func TestBytesRoundTrip(t *testing.T) {
	// Test that bytesToIP and ipToBytes are inverses
	ips := []string{"192.168.1.1", "10.0.0.1", "255.255.255.255", "0.0.0.0"}
	for _, ip := range ips {
		b := ipToBytes(ip)
		got := bytesToIP(b[:])
		if got != ip {
			t.Errorf("round-trip %s: got %s", ip, got)
		}
	}
}

func TestNetworkFromCIDR(t *testing.T) {
	cases := []struct {
		cidr   string
		pfxLen int
		want   string
	}{
		{"192.168.1.5/24", 24, "192.168.1.0"},
		{"10.0.0.1/8", 8, "10.0.0.0"},
		{"172.16.5.5/16", 16, "172.16.0.0"},
	}
	for _, tc := range cases {
		got := networkFromCIDR(tc.cidr, tc.pfxLen)
		if got != tc.want {
			t.Errorf("networkFromCIDR(%s, %d): want %s, got %s", tc.cidr, tc.pfxLen, tc.want, got)
		}
	}
}
