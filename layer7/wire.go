package layer7

import (
	"fmt"
	"magi/core"
	"magi/layer3"
	"strings"
)

// RegisterHostCommands wires all M4 application-layer CLI commands into the
// given Host via the extension mechanism. This avoids an import cycle
// (layer7 already imports layer3, but layer3 must not import layer7).
func RegisterHostCommands(host *layer3.Host) {
	svcs := &hostServices{}

	// ── HTTP Server ──────────────────────────────────────────────────────────
	host.RegisterCommandHandler("http_server", func(cmd core.Command) {
		if len(cmd.Args) == 0 {
			cmd.Result <- "[Error] usage: <host> http_server start [file] | <host> http_server stop"
			return
		}
		switch cmd.Args[0] {
		case "start":
			if svcs.httpServer != nil {
				cmd.Result <- fmt.Sprintf("[%s] HTTP server already running", host.GetName())
				return
			}
			webRoot := "."
			if len(cmd.Args) > 1 {
				webRoot = cmd.Args[1]
			}
			svcs.httpServer = NewHTTPServer(host, webRoot)
			if err := svcs.httpServer.Start(); err != nil {
				svcs.httpServer = nil
				cmd.Result <- fmt.Sprintf("[Error] http_server start failed: %v", err)
				return
			}
			cmd.Result <- fmt.Sprintf("[%s] HTTP server started on port 80", host.GetName())

		case "stop":
			if svcs.httpServer == nil {
				cmd.Result <- fmt.Sprintf("[%s] HTTP server not running", host.GetName())
				return
			}
			svcs.httpServer.Stop()
			svcs.httpServer = nil
			cmd.Result <- fmt.Sprintf("[%s] HTTP server stopped", host.GetName())

		default:
			cmd.Result <- "[Error] usage: <host> http_server start [file] | <host> http_server stop"
		}
	})

	// ── HTTP Client ──────────────────────────────────────────────────────────
	host.RegisterCommandHandler("http_get", func(cmd core.Command) {
		if len(cmd.Args) != 1 {
			cmd.Result <- "[Error] usage: <host> http_get <url>"
			return
		}
		go func() {
			client := NewHTTPClient(host)
			resp, err := client.HTTPGet(cmd.Args[0])
			if err != nil {
				cmd.Result <- fmt.Sprintf("[Error] http_get failed: %v", err)
				return
			}
			cmd.Result <- fmt.Sprintf("[%s] HTTP GET %s:\n%s", host.GetName(), cmd.Args[0], resp)
		}()
	})

	// ── DNS Server ─────────────────────────────────────────────────────────
	host.RegisterCommandHandler("dns_server", func(cmd core.Command) {
		if len(cmd.Args) == 0 {
			cmd.Result <- "[Error] usage: <host> dns_server start [domain=ip ...] | <host> dns_server stop"
			return
		}
		switch cmd.Args[0] {
		case "start":
			if svcs.dnsServer != nil {
				cmd.Result <- fmt.Sprintf("[%s] DNS server already running", host.GetName())
				return
			}
			records := make(map[string]string)
			for _, arg := range cmd.Args[1:] {
				parts := strings.SplitN(arg, "=", 2)
				if len(parts) == 2 {
					records[parts[0]] = parts[1]
				}
			}
			svcs.dnsServer = NewDNSServer(host, records)
			if err := svcs.dnsServer.Start(); err != nil {
				svcs.dnsServer = nil
				cmd.Result <- fmt.Sprintf("[Error] dns_server start failed: %v", err)
				return
			}
			cmd.Result <- fmt.Sprintf("[%s] DNS server started on port 53 (%d records)", host.GetName(), len(records))

		case "stop":
			if svcs.dnsServer == nil {
				cmd.Result <- fmt.Sprintf("[%s] DNS server not running", host.GetName())
				return
			}
			svcs.dnsServer.Stop()
			svcs.dnsServer = nil
			cmd.Result <- fmt.Sprintf("[%s] DNS server stopped", host.GetName())

		default:
			cmd.Result <- "[Error] usage: <host> dns_server start [domain=ip ...] | <host> dns_server stop"
		}
	})

	// ── DNS Client ─────────────────────────────────────────────────────────
	host.RegisterCommandHandler("dns_resolve", func(cmd core.Command) {
		if len(cmd.Args) != 1 {
			cmd.Result <- "[Error] usage: <host> dns_resolve <domain>"
			return
		}
		go func() {
			dnsServerIP := host.GetMeta()["dns_server"]
			if dnsServerIP == "" {
				cmd.Result <- "[Error] no DNS server configured (set dns_server in host metadata)"
				return
			}
			client := NewDNSClient(host, dnsServerIP)
			ip, err := client.Resolve(cmd.Args[0])
			if err != nil {
				cmd.Result <- fmt.Sprintf("[Error] dns_resolve failed: %v", err)
				return
			}
			cmd.Result <- fmt.Sprintf("[%s] %s → %s", host.GetName(), cmd.Args[0], ip)
		}()
	})

	// ── DHCP Server ────────────────────────────────────────────────────────
	host.RegisterCommandHandler("dhcp_server", func(cmd core.Command) {
		if len(cmd.Args) == 0 {
			cmd.Result <- "[Error] usage: <host> dhcp_server start <ip1> [ip2] [...] | <host> dhcp_server stop"
			return
		}
		switch cmd.Args[0] {
		case "start":
			if svcs.dhcpServer != nil {
				cmd.Result <- fmt.Sprintf("[%s] DHCP server already running", host.GetName())
				return
			}
			pool := cmd.Args[1:]
			if len(pool) == 0 {
				cmd.Result <- "[Error] usage: <host> dhcp_server start <ip1> [ip2] [...]"
				return
			}
			svcs.dhcpServer = NewDHCPServer(host, pool)
			svcs.dhcpServer.Start()
			cmd.Result <- fmt.Sprintf("[%s] DHCP server started with pool: %v", host.GetName(), pool)

		case "stop":
			if svcs.dhcpServer == nil {
				cmd.Result <- fmt.Sprintf("[%s] DHCP server not running", host.GetName())
				return
			}
			svcs.dhcpServer.Stop()
			svcs.dhcpServer = nil
			cmd.Result <- fmt.Sprintf("[%s] DHCP server stopped", host.GetName())

		default:
			cmd.Result <- "[Error] usage: <host> dhcp_server start <ip1> [ip2] [...] | <host> dhcp_server stop"
		}
	})

	// ── DHCP Client ────────────────────────────────────────────────────────
	host.RegisterCommandHandler("dhcp_discover", func(cmd core.Command) {
		if len(cmd.Args) != 0 {
			cmd.Result <- "[Error] usage: <host> dhcp_discover (no extra arguments)"
			return
		}
		go func() {
			client := NewDHCPClient(host)
			ip, err := client.Discover()
			if err != nil {
				cmd.Result <- fmt.Sprintf("[Error] dhcp_discover failed: %v", err)
				return
			}
			cmd.Result <- fmt.Sprintf("[%s] DHCP allocated IP: %s", host.GetName(), ip)
		}()
	})
}

// hostServices tracks running M4 servers for a single Host.
type hostServices struct {
	httpServer *HTTPServer
	dnsServer  *DNSServer
	dhcpServer *DHCPServer
}
