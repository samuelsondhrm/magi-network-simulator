package layer7

import (
	"strings"
	"testing"
	"time"

	"magi/core"
	"magi/event"
	"magi/layer3"
)

// newTestHost creates a Host with a unique IP and an interface on port 1.
func newTestHost(t *testing.T, name, ipCIDR string) *layer3.Host {
	t.Helper()
	bus := event.NewBus()
	h := layer3.NewHost(name, ipCIDR, "", bus)
	// Hosts need an interface on port 1 to send/receive frames
	iface := core.NewInterface(h, 1)
	h.Base().AddInterface(1, iface)
	RegisterHostCommands(h)
	go h.Run()
	t.Cleanup(func() {
		h.Base().StopChan <- struct{}{}
	})
	return h
}

// sendHostCommand sends a command to the host with a timeout.
func sendHostCommand(t *testing.T, h *layer3.Host, cmdStr string) string {
	t.Helper()
	type result struct {
		val string
	}
	ch := make(chan result, 1)
	go func() {
		ch <- result{val: h.SendCommand(cmdStr)}
	}()
	select {
	case r := <-ch:
		return r.val
	case <-time.After(5 * time.Second):
		t.Fatalf("timeout waiting for command %q on %s", cmdStr, h.GetName())
		return ""
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Command registration (only synchronous commands to avoid timeouts)
// ──────────────────────────────────────────────────────────────────────────────

func TestWire_CommandRegistered(t *testing.T) {
	h := newTestHost(t, "H1", "192.168.1.10/24")
	// Ensure all synchronous M4 actions are registered.
	actions := []string{
		"http_server start", "http_server stop",
		"dns_server start www.magi.nerv=10.0.0.5", "dns_server stop",
		"dhcp_server start 192.168.1.100", "dhcp_server stop",
	}
	for _, action := range actions {
		resp := sendHostCommand(t, h, action)
		if strings.Contains(resp, "not yet implemented") {
			t.Errorf("command %q not registered on host", action)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// HTTP Server start / stop
// ──────────────────────────────────────────────────────────────────────────────

func TestWire_HTTP_ServerStartStop(t *testing.T) {
	h := newTestHost(t, "H1", "192.168.1.10/24")

	resp := sendHostCommand(t, h, "http_server start")
	if !strings.Contains(resp, "HTTP server started") {
		t.Fatalf("unexpected start response: %s", resp)
	}

	// Double-start should report already running
	resp2 := sendHostCommand(t, h, "http_server start")
	if !strings.Contains(resp2, "already running") {
		t.Fatalf("expected 'already running', got: %s", resp2)
	}

	resp3 := sendHostCommand(t, h, "http_server stop")
	if !strings.Contains(resp3, "HTTP server stopped") {
		t.Fatalf("unexpected stop response: %s", resp3)
	}

	// Double-stop should report not running
	resp4 := sendHostCommand(t, h, "http_server stop")
	if !strings.Contains(resp4, "not running") {
		t.Fatalf("expected 'not running', got: %s", resp4)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// DNS Server start / stop + resolve error path
// ──────────────────────────────────────────────────────────────────────────────

func TestWire_DNS_ServerStartStop(t *testing.T) {
	h := newTestHost(t, "H1", "192.168.1.10/24")

	resp := sendHostCommand(t, h, "dns_server start www.magi.nerv=10.0.0.5")
	if !strings.Contains(resp, "DNS server started") {
		t.Fatalf("unexpected start response: %s", resp)
	}

	resp2 := sendHostCommand(t, h, "dns_server start")
	if !strings.Contains(resp2, "already running") {
		t.Fatalf("expected 'already running', got: %s", resp2)
	}

	resp3 := sendHostCommand(t, h, "dns_server stop")
	if !strings.Contains(resp3, "DNS server stopped") {
		t.Fatalf("unexpected stop response: %s", resp3)
	}
}

func TestWire_DNS_Resolve_NoServerConfigured(t *testing.T) {
	h := newTestHost(t, "H1", "192.168.1.10/24")
	// No dns_server in metadata — should error quickly
	resp := sendHostCommand(t, h, "dns_resolve www.magi.nerv")
	if !strings.Contains(resp, "no DNS server configured") {
		t.Fatalf("expected 'no DNS server configured', got: %s", resp)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// DHCP Server start / stop + discover error path
// ──────────────────────────────────────────────────────────────────────────────

func TestWire_DHCP_ServerStartStop(t *testing.T) {
	h := newTestHost(t, "H1", "192.168.1.10/24")

	resp := sendHostCommand(t, h, "dhcp_server start 192.168.1.100 192.168.1.101")
	if !strings.Contains(resp, "DHCP server started") {
		t.Fatalf("unexpected start response: %s", resp)
	}

	resp2 := sendHostCommand(t, h, "dhcp_server start 192.168.1.102")
	if !strings.Contains(resp2, "already running") {
		t.Fatalf("expected 'already running', got: %s", resp2)
	}

	resp3 := sendHostCommand(t, h, "dhcp_server stop")
	if !strings.Contains(resp3, "DHCP server stopped") {
		t.Fatalf("unexpected stop response: %s", resp3)
	}
}

func TestWire_DHCP_Discover_Timeout(t *testing.T) {
	h := newTestHost(t, "H1", "192.168.1.10/24")
	// No DHCP server on the network — should timeout (2s in DHCPClient)
	resp := sendHostCommand(t, h, "dhcp_discover")
	if !strings.Contains(resp, "timeout") {
		t.Fatalf("expected timeout error, got: %s", resp)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// End-to-end: DNS resolution across two linked hosts on the same subnet
// ──────────────────────────────────────────────────────────────────────────────

func TestWire_DNS_EndToEnd(t *testing.T) {
	bus := event.NewBus()

	// Two hosts on the same subnet
	h1 := layer3.NewHost("DNS_Server", "192.168.1.10/24", "", bus)
	h2 := layer3.NewHost("DNS_Client", "192.168.1.11/24", "", bus)

	// Create interfaces and wire them together
	iface1 := core.NewInterface(h1, 1)
	iface2 := core.NewInterface(h2, 1)
	h1.Base().AddInterface(1, iface1)
	h2.Base().AddInterface(1, iface2)
	core.NewLink(iface1, iface2, 0)

	RegisterHostCommands(h1)
	RegisterHostCommands(h2)

	go h1.Run()
	go h2.Run()
	defer func() {
		h1.Base().StopChan <- struct{}{}
		h2.Base().StopChan <- struct{}{}
	}()

	// Client needs to know where the DNS server is
	h2.GetMeta()["dns_server"] = "192.168.1.10"

	// Start DNS server on h1 with one record
	resp := sendHostCommand(t, h1, "dns_server start www.magi.nerv=10.0.0.5")
	if !strings.Contains(resp, "DNS server started") {
		t.Fatalf("failed to start DNS server: %s", resp)
	}

	// Resolve from h2
	resp2 := sendHostCommand(t, h2, "dns_resolve www.magi.nerv")
	if !strings.Contains(resp2, "www.magi.nerv → 10.0.0.5") {
		t.Fatalf("unexpected resolve response: %s", resp2)
	}

	// NXDOMAIN
	resp3 := sendHostCommand(t, h2, "dns_resolve unknown.domain")
	if !strings.Contains(resp3, "NXDOMAIN") && !strings.Contains(resp3, "not found") {
		t.Fatalf("expected NXDOMAIN error, got: %s", resp3)
	}
}

// Note: Full DHCP end-to-end (DORA broadcast) requires the simulator to route
// 255.255.255.255 broadcast frames at layer3, which is not yet supported.
// The timeout path (TestWire_DHCP_Discover_Timeout) verifies the client
// wiring. Server start/stop is covered by TestWire_DHCP_ServerStartStop.

// TestWire_HTTP_URLAndFile verifies that http_get accepts a full URL with a path
// and that http_server serves the file it was started with.
func TestWire_HTTP_URLAndFile(t *testing.T) {
	bus := event.NewBus()
	server := layer3.NewHost("Web", "192.168.1.10/24", "", bus)
	client := layer3.NewHost("Browser", "192.168.1.11/24", "", bus)
	ifaceS := core.NewInterface(server, 1)
	ifaceC := core.NewInterface(client, 1)
	server.Base().AddInterface(1, ifaceS)
	client.Base().AddInterface(1, ifaceC)
	core.NewLink(ifaceS, ifaceC, 0)
	for _, h := range []*layer3.Host{server, client} {
		RegisterHostCommands(h)
		go h.Run()
		defer close(h.Base().StopChan)
	}

	sendHostCommand(t, server, "http_server start wire.go")
	for url, want := range map[string]string{
		"192.168.1.10":                     "package layer7",
		"http://192.168.1.10/":             "package layer7",
		"http://192.168.1.10/missing.html": "404 Not Found",
		"http://192.168.1.10/../../go.mod": "404 Not Found",
	} {
		if resp := sendHostCommand(t, client, "http_get "+url); !strings.Contains(resp, want) {
			t.Errorf("http_get %s: want %q, got: %.120s", url, want, resp)
		}
	}
	sendHostCommand(t, server, "http_server stop")
	if resp := sendHostCommand(t, server, "http_server start ../go.mod"); !strings.Contains(resp, "outside the working directory") {
		t.Errorf("file outside the working directory was accepted: %s", resp)
	}
}
