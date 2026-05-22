package layer7

import (
	"fmt"
	"magi/core"
	"magi/event"
	"magi/layer3"
	"strings"
	"sync"
	"time"
)

const (
	DNSPort        = 53
	dnsQueryPrefix = "QUERY:"
	dnsReplyPrefix = "REPLY:"
	dnsNXDOMAIN    = "NXDOMAIN"
	dnsTimeout     = 5 * time.Second
)

// ──────────────────────────────────────────────────────────────────────────────
// DNSServer
// ──────────────────────────────────────────────────────────────────────────────

// DNSServer is a UDP-based DNS server running on port 53.
// Query format : "QUERY:<domain>"   e.g. "QUERY:www.magi.nerv"
// Reply format : "REPLY:<ip>"       e.g. "REPLY:10.0.0.5"
//                "REPLY:NXDOMAIN"   when the domain is not found
type DNSServer struct {
	mu      sync.RWMutex
	host    core.Node
	records map[string]string // domain → IP
	bus     *event.Bus
	socket  *MagiSocket
}

// NewDNSServer creates a DNSServer attached to host with the given A-records.
func NewDNSServer(host core.Node, records map[string]string) *DNSServer {
	cp := make(map[string]string, len(records))
	for k, v := range records {
		cp[k] = v
	}
	var bus *event.Bus
	if h, ok := host.(*layer3.Host); ok {
		bus = h.GetBus()
	}
	return &DNSServer{
		host:    host,
		records: cp,
		bus:     bus,
	}
}

// AddRecord adds or replaces a DNS A record at runtime.
func (s *DNSServer) AddRecord(domain, ip string) {
	s.mu.Lock()
	s.records[domain] = ip
	s.mu.Unlock()
}

// Start binds UDP port 53 and begins serving queries in a goroutine.
// Returns an error if the socket cannot be created or bound.
func (s *DNSServer) Start() error {
	h, ok := s.host.(*layer3.Host)
	if !ok {
		return fmt.Errorf("dns server: node %q is not a Host", s.host.GetName())
	}

	sock, err := NewSocket(s.host, AF_INET, SOCK_DGRAM)
	if err != nil {
		return fmt.Errorf("dns server: create socket: %w", err)
	}
	if err := sock.Bind(h.GetIPAddress(), DNSPort); err != nil {
		return fmt.Errorf("dns server: bind :%d: %w", DNSPort, err)
	}

	s.socket = sock

	s.mu.RLock()
	nRecords := len(s.records)
	s.mu.RUnlock()

	summary := fmt.Sprintf("[%s] DNS server listening on UDP port %d (%d records)",
		s.host.GetName(), DNSPort, nRecords)
	fmt.Println(summary)
	if s.bus != nil {
		s.bus.Publish(event.SimEvent{
			Type:    event.EventDNSQuery,
			From:    s.host.GetName(),
			To:      "SYSTEM",
			Layer:   7,
			Summary: summary,
		})
	}

	go s.serve(sock)
	return nil
}

// Stop closes the server socket, causing the serve goroutine to exit.
func (s *DNSServer) Stop() {
	if s.socket != nil {
		s.socket.Close()
	}
}

// serve loops: recv query → lookup → send reply. Exits when the socket is closed.
func (s *DNSServer) serve(sock *MagiSocket) {
	for {
		data, srcIP, srcPort, err := sock.RecvFrom(512)
		if err != nil {
			return
		}

		msg := string(data)
		if !strings.HasPrefix(msg, dnsQueryPrefix) {
			continue
		}
		domain := strings.TrimPrefix(msg, dnsQueryPrefix)

		s.mu.RLock()
		ip, found := s.records[domain]
		s.mu.RUnlock()

		var reply, summary string
		if found {
			reply = dnsReplyPrefix + ip
			summary = fmt.Sprintf("[%s] DNS query %q → %s", s.host.GetName(), domain, ip)
		} else {
			reply = dnsReplyPrefix + dnsNXDOMAIN
			summary = fmt.Sprintf("[%s] DNS query %q → NXDOMAIN", s.host.GetName(), domain)
		}

		fmt.Println(summary)
		if s.bus != nil {
			s.bus.Publish(event.SimEvent{
				Type:    event.EventDNSReply,
				From:    s.host.GetName(),
				To:      srcIP,
				Layer:   7,
				Summary: summary,
			})
		}

		if err := sock.SendTo(srcIP, srcPort, []byte(reply)); err != nil {
			fmt.Printf("[dns] send reply to %s:%d failed: %v\n", srcIP, srcPort, err)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// DNSClient
// ──────────────────────────────────────────────────────────────────────────────

// DNSClient sends DNS queries to a single server and returns resolved IPs.
type DNSClient struct {
	host     core.Node
	serverIP string
	bus      *event.Bus
}

// NewDNSClient creates a DNSClient that resolves domains by querying serverIP:53.
func NewDNSClient(host core.Node, serverIP string) *DNSClient {
	var bus *event.Bus
	if h, ok := host.(*layer3.Host); ok {
		bus = h.GetBus()
	}
	return &DNSClient{
		host:     host,
		serverIP: serverIP,
		bus:      bus,
	}
}

// Resolve sends a UDP query to the DNS server and returns the IP for domain.
// Returns an error on NXDOMAIN, network failure, or timeout (5s).
func (c *DNSClient) Resolve(domain string) (string, error) {
	sock, err := NewSocket(c.host, AF_INET, SOCK_DGRAM)
	if err != nil {
		return "", fmt.Errorf("dns resolve: create socket: %w", err)
	}
	defer sock.Close()

	query := dnsQueryPrefix + domain
	if err := sock.SendTo(c.serverIP, DNSPort, []byte(query)); err != nil {
		return "", fmt.Errorf("dns resolve: send query: %w", err)
	}

	summary := fmt.Sprintf("[%s] DNS query %q → %s", c.host.GetName(), domain, c.serverIP)
	fmt.Println(summary)
	if c.bus != nil {
		c.bus.Publish(event.SimEvent{
			Type:    event.EventDNSQuery,
			From:    c.host.GetName(),
			To:      c.serverIP,
			Layer:   7,
			Summary: summary,
		})
	}

	// Recv with timeout: spawn goroutine so RecvFrom doesn't block forever.
	// When timeout fires, defer Close() unblocks RecvFrom via channel close.
	type recvResult struct {
		data []byte
		err  error
	}
	ch := make(chan recvResult, 1)
	go func() {
		data, _, _, err := sock.RecvFrom(512)
		ch <- recvResult{data, err}
	}()

	select {
	case r := <-ch:
		if r.err != nil {
			return "", fmt.Errorf("dns resolve: recv: %w", r.err)
		}
		return c.parseReply(domain, r.data)

	case <-time.After(dnsTimeout):
		return "", fmt.Errorf("dns resolve: timeout waiting for reply from %s (5s)", c.serverIP)
	}
}

// parseReply validates and parses a DNS reply datagram.
func (c *DNSClient) parseReply(domain string, data []byte) (string, error) {
	reply := string(data)
	if !strings.HasPrefix(reply, dnsReplyPrefix) {
		return "", fmt.Errorf("dns resolve: malformed reply %q", reply)
	}

	ip := strings.TrimPrefix(reply, dnsReplyPrefix)
	if ip == dnsNXDOMAIN {
		return "", fmt.Errorf("dns resolve: %q not found (NXDOMAIN)", domain)
	}

	summary := fmt.Sprintf("[%s] DNS reply %q → %s", c.host.GetName(), domain, ip)
	fmt.Println(summary)
	if c.bus != nil {
		c.bus.Publish(event.SimEvent{
			Type:    event.EventDNSReply,
			From:    c.serverIP,
			To:      c.host.GetName(),
			Layer:   7,
			Summary: summary,
		})
	}
	return ip, nil
}
