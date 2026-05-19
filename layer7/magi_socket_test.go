package layer7

import (
	"magi/core"
	"magi/event"
	"magi/layer4"
	"sync"
	"testing"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────────
// Test helpers
// ──────────────────────────────────────────────────────────────────────────────

// testHost is a minimal *layer3.Host stub for unit testing MagiSocket.
// Since we can't import layer3 in a layer7 test without creating a real Host,
// we test via integration-style tests that use real layer3.Host instances.

// For pure unit tests, we test the error paths that don't require a live host.

// ──────────────────────────────────────────────────────────────────────────────
// NewSocket Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestNewSocket_InvalidFamily(t *testing.T) {
	_, err := NewSocket(nil, 99, SOCK_STREAM)
	if err == nil {
		t.Fatal("expected error for invalid family, got nil")
	}
}

func TestNewSocket_InvalidSockType(t *testing.T) {
	_, err := NewSocket(nil, AF_INET, 99)
	if err == nil {
		t.Fatal("expected error for invalid sockType, got nil")
	}
}

func TestNewSocket_NilNode(t *testing.T) {
	_, err := NewSocket(nil, AF_INET, SOCK_STREAM)
	if err == nil {
		t.Fatal("expected error for nil node, got nil")
	}
}

func TestNewSocket_WrongNodeType(t *testing.T) {
	base := core.NewNodeBase("SW1", core.NodeTypeSwitch)
	_, err := NewSocket(base, AF_INET, SOCK_STREAM)
	if err == nil {
		t.Fatal("expected error for non-Host node, got nil")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Constants Tests
// ──────────────────────────────────────────────────────────────────────────────

func TestConstants(t *testing.T) {
	if AF_INET != 2 {
		t.Errorf("AF_INET: want 2, got %d", AF_INET)
	}
	if SOCK_STREAM != 1 {
		t.Errorf("SOCK_STREAM: want 1, got %d", SOCK_STREAM)
	}
	if SOCK_DGRAM != 2 {
		t.Errorf("SOCK_DGRAM: want 2, got %d", SOCK_DGRAM)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// TCP MagiSocket Lifecycle Tests (using layer4 directly)
// ──────────────────────────────────────────────────────────────────────────────

// TestMagiSocket_TCPLifecycle_Errors tests error conditions without needing a
// full Host setup.
func TestMagiSocket_TCPLifecycle_Errors(t *testing.T) {
	t.Run("Listen_without_Bind", func(t *testing.T) {
		// We need a real Host for this. Skip if we can't construct one.
		// Instead, test the state machine logic by directly creating a MagiSocket.
		s := &MagiSocket{sockType: SOCK_STREAM}
		err := s.Listen(5)
		if err == nil {
			t.Fatal("expected error for Listen() without Bind()")
		}
	})

	t.Run("Accept_without_Listen", func(t *testing.T) {
		s := &MagiSocket{sockType: SOCK_STREAM, bound: true}
		_, _, err := s.Accept()
		if err == nil {
			t.Fatal("expected error for Accept() without Listen()")
		}
	})

	t.Run("Listen_on_UDP", func(t *testing.T) {
		s := &MagiSocket{sockType: SOCK_DGRAM, bound: true}
		err := s.Listen(5)
		if err == nil {
			t.Fatal("expected error for Listen() on UDP socket")
		}
	})

	t.Run("Accept_on_UDP", func(t *testing.T) {
		s := &MagiSocket{sockType: SOCK_DGRAM}
		_, _, err := s.Accept()
		if err == nil {
			t.Fatal("expected error for Accept() on UDP socket")
		}
	})

	t.Run("Send_before_connect", func(t *testing.T) {
		s := &MagiSocket{sockType: SOCK_STREAM}
		err := s.Send([]byte("data"))
		if err == nil {
			t.Fatal("expected error for Send() before Connect()")
		}
	})

	t.Run("SendTo_on_TCP", func(t *testing.T) {
		s := &MagiSocket{sockType: SOCK_STREAM}
		err := s.SendTo("1.2.3.4", 80, []byte("data"))
		if err == nil {
			t.Fatal("expected error for SendTo() on TCP socket")
		}
	})

	t.Run("RecvFrom_on_TCP", func(t *testing.T) {
		s := &MagiSocket{sockType: SOCK_STREAM}
		_, _, _, err := s.RecvFrom(1024)
		if err == nil {
			t.Fatal("expected error for RecvFrom() on TCP socket")
		}
	})

	t.Run("Double_Bind", func(t *testing.T) {
		s := &MagiSocket{sockType: SOCK_STREAM, bound: true, localIP: "1.2.3.4", localPort: 80}
		err := s.Bind("1.2.3.4", 80)
		if err == nil {
			t.Fatal("expected error for double Bind()")
		}
	})

	t.Run("Operations_on_closed", func(t *testing.T) {
		s := &MagiSocket{sockType: SOCK_STREAM, closed: true}
		if err := s.Bind("0.0.0.0", 80); err == nil {
			t.Error("Bind on closed socket should error")
		}
		if err := s.Listen(5); err == nil {
			t.Error("Listen on closed socket should error")
		}
		if err := s.Connect("1.2.3.4", 80); err == nil {
			t.Error("Connect on closed socket should error")
		}
		if err := s.Send([]byte("x")); err == nil {
			t.Error("Send on closed socket should error")
		}
		if _, err := s.Recv(1024); err == nil {
			t.Error("Recv on closed socket should error")
		}
	})
}

// TestMagiSocket_Close_Idempotent ensures closing twice doesn't panic.
func TestMagiSocket_Close_Idempotent(t *testing.T) {
	s := &MagiSocket{sockType: SOCK_STREAM}
	if err := s.Close(); err != nil {
		t.Fatalf("first Close() error: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("second Close() error: %v", err)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// UDP MagiSocket with simulated host
// ──────────────────────────────────────────────────────────────────────────────

// TestMagiSocket_UDP_RecvFrom tests that RecvFrom returns correct source info.
func TestMagiSocket_UDP_RecvFrom(t *testing.T) {
	ch := make(chan core.IncomingUDP, 4)
	s := &MagiSocket{
		sockType:    SOCK_DGRAM,
		bound:       true,
		localPort:   5000,
		udpRecvChan: ch,
	}

	// Simulate incoming datagram
	go func() {
		ch <- core.IncomingUDP{
			SrcIP:   "192.168.1.10",
			SrcPort: 12345,
			Data:    []byte("hello from DNS"),
		}
	}()

	data, srcIP, srcPort, err := s.RecvFrom(1024)
	if err != nil {
		t.Fatalf("RecvFrom error: %v", err)
	}
	if srcIP != "192.168.1.10" {
		t.Errorf("srcIP: want 192.168.1.10, got %s", srcIP)
	}
	if srcPort != 12345 {
		t.Errorf("srcPort: want 12345, got %d", srcPort)
	}
	if string(data) != "hello from DNS" {
		t.Errorf("data: want %q, got %q", "hello from DNS", string(data))
	}
}

// TestMagiSocket_UDP_RecvFrom_BufSize tests truncation by bufSize.
func TestMagiSocket_UDP_RecvFrom_BufSize(t *testing.T) {
	ch := make(chan core.IncomingUDP, 4)
	s := &MagiSocket{
		sockType:    SOCK_DGRAM,
		bound:       true,
		localPort:   5000,
		udpRecvChan: ch,
	}

	go func() {
		ch <- core.IncomingUDP{
			SrcIP:   "10.0.0.1",
			SrcPort: 53,
			Data:    []byte("long message that exceeds buffer"),
		}
	}()

	data, _, _, err := s.RecvFrom(4) // truncate to 4 bytes
	if err != nil {
		t.Fatalf("RecvFrom error: %v", err)
	}
	if len(data) != 4 {
		t.Errorf("expected 4 bytes, got %d", len(data))
	}
	if string(data) != "long" {
		t.Errorf("data: want %q, got %q", "long", string(data))
	}
}

// TestMagiSocket_UDP_Recv tests Recv (without source info) for UDP.
func TestMagiSocket_UDP_Recv(t *testing.T) {
	ch := make(chan core.IncomingUDP, 4)
	s := &MagiSocket{
		sockType:    SOCK_DGRAM,
		bound:       true,
		localPort:   5000,
		udpRecvChan: ch,
	}

	go func() {
		ch <- core.IncomingUDP{
			SrcIP:   "10.0.0.1",
			SrcPort: 53,
			Data:    []byte("udp data"),
		}
	}()

	data, err := s.Recv(0)
	if err != nil {
		t.Fatalf("Recv error: %v", err)
	}
	if string(data) != "udp data" {
		t.Errorf("data: want %q, got %q", "udp data", string(data))
	}
}

// TestMagiSocket_UDP_Close closes UDP socket and verifies channel is closed.
func TestMagiSocket_UDP_Close(t *testing.T) {
	ch := make(chan core.IncomingUDP, 4)
	s := &MagiSocket{
		sockType:    SOCK_DGRAM,
		bound:       true,
		localPort:   0, // skip UnregisterUDPHandler
		udpRecvChan: ch,
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}

	// Channel should be closed
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("expected channel to be closed")
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("channel not closed after Close()")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// TCP MagiSocket with simulated TCPSocket
// ──────────────────────────────────────────────────────────────────────────────

// TestMagiSocket_TCP_SendRecv tests Send/Recv through a real TCPSocket pair.
func TestMagiSocket_TCP_SendRecv(t *testing.T) {
	// Create two TCPSockets wired together via sendIPFn.
	// sendIPFn dispatches asynchronously to avoid deadlock (HandleIncoming
	// calls sendSegmentLocked which calls sendIPFn while holding mu).
	bus := event.NewBus()

	var mu sync.RWMutex
	var clientSock, serverChild *layer4.TCPSocket
	var serverSock *layer4.TCPSocket

	serverSendFn := func(destIP string, segBytes []byte) {
		seg, _ := layer4.TCPSegmentFromBytes(segBytes)
		go func() {
			mu.RLock()
			c := clientSock
			mu.RUnlock()
			if c != nil {
				c.HandleIncoming("10.0.0.5", seg)
			}
		}()
	}
	clientSendFn := func(destIP string, segBytes []byte) {
		seg, _ := layer4.TCPSegmentFromBytes(segBytes)
		go func() {
			mu.RLock()
			sc := serverChild
			mu.RUnlock()
			if sc != nil {
				sc.HandleIncoming("192.168.1.10", seg)
			} else {
				// During handshake, dispatch to server listener
				serverSock.HandleIncoming("192.168.1.10", seg)
			}
		}()
	}

	// Server listener
	serverSock = layer4.NewTCPSocket("10.0.0.5", 80, bus, serverSendFn)
	if err := serverSock.Listen(); err != nil {
		t.Fatalf("Listen error: %v", err)
	}

	// Client
	mu.Lock()
	clientSock = layer4.NewTCPSocket("192.168.1.10", 49152, bus, clientSendFn)
	mu.Unlock()

	// Connect in background
	connDone := make(chan error, 1)
	go func() {
		connDone <- clientSock.Connect("10.0.0.5", 80)
	}()

	// Accept
	child, err := serverSock.Accept()
	if err != nil {
		t.Fatalf("Accept error: %v", err)
	}
	mu.Lock()
	serverChild = child
	mu.Unlock()

	// Wait for connect
	select {
	case err := <-connDone:
		if err != nil {
			t.Fatalf("Connect error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Connect timeout")
	}

	// Wrap in MagiSockets
	clientMagi := &MagiSocket{
		sockType:  SOCK_STREAM,
		tcpSocket: clientSock,
		bound:     true,
	}
	serverMagi := &MagiSocket{
		sockType:  SOCK_STREAM,
		tcpSocket: serverChild,
		bound:     true,
	}

	// Send data from client
	testData := []byte("GET / HTTP/1.1\r\nHost: magi.nerv\r\n\r\n")
	if err := clientMagi.Send(testData); err != nil {
		t.Fatalf("Send error: %v", err)
	}

	// Recv on server
	recvDone := make(chan []byte, 1)
	go func() {
		d, _ := serverMagi.Recv(0)
		recvDone <- d
	}()

	select {
	case data := <-recvDone:
		if string(data) != string(testData) {
			t.Errorf("data mismatch: want %q, got %q", testData, data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Recv timeout")
	}

	// Send response back
	responseData := []byte("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nhello")
	if err := serverMagi.Send(responseData); err != nil {
		t.Fatalf("Send response error: %v", err)
	}

	go func() {
		d, _ := clientMagi.Recv(0)
		recvDone <- d
	}()

	select {
	case data := <-recvDone:
		if string(data) != string(responseData) {
			t.Errorf("response mismatch: want %q, got %q", responseData, data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Recv response timeout")
	}
}
