package layer7

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"magi/core"
	"magi/layer3"
)

type HTTPServer struct {
	host    core.Node
	webRoot string
	socket  *MagiSocket
	running atomic.Bool
}

func NewHTTPServer(host core.Node, webRoot string) *HTTPServer {
	return &HTTPServer{
		host:    host,
		webRoot: webRoot,
	}
}

// Start melakukan binding ke port 80 (HTTP standar), lalu masuk ke accept loop
func (s *HTTPServer) Start() error {
	h, ok := s.host.(*layer3.Host)
	if !ok {
		return fmt.Errorf("http_server: node %q is not a Host", s.host.GetName())
	}
	// Perintah ini juga dapat dikirim lewat web API, jadi file di luar folder kerja tidak boleh dilayani
	if !filepath.IsLocal(s.webRoot) {
		return fmt.Errorf("http_server: %q is outside the working directory", s.webRoot)
	}

	// 1. Buat TCP socket menggunakan API MagiSocket
	sock, err := NewSocket(s.host, AF_INET, SOCK_STREAM)
	if err != nil {
		return fmt.Errorf("http_server: failed to create socket: %w", err)
	}

	// 2. Bind ke IP host pada port 80
	if err := sock.Bind(h.GetIPAddress(), 80); err != nil {
		return fmt.Errorf("http_server: failed to bind port 80: %w", err)
	}

	// 3. Listen untuk incoming connections
	if err := sock.Listen(16); err != nil {
		return fmt.Errorf("http_server: failed to listen: %w", err)
	}

	s.socket = sock
	s.running.Store(true)

	fmt.Printf("[%s] HTTP Server started on port 80, web root: %s\n", s.host.GetName(), s.webRoot)

	// 4. Jalankan goroutine untuk menerima koneksi (Accept loop)
	go s.acceptLoop()

	return nil
}

func (s *HTTPServer) Stop() {
	s.running.Store(false)
	if s.socket != nil {
		s.socket.Close()
	}
}

func (s *HTTPServer) acceptLoop() {
	for s.running.Load() {
		conn, remoteAddr, err := s.socket.Accept()
		if err != nil {
			if !s.running.Load() {
				return // Berhenti secara wajar jika server di-stop
			}
			continue
		}
		// Dispatch koneksi baru ke goroutine agar tidak memblokir accept loop
		go s.handleRequest(conn, remoteAddr)
	}
}

// handleRequest memproses HTTP request dasar: parsing "GET / HTTP/1.1\r\n..."
func (s *HTTPServer) handleRequest(conn *MagiSocket, remoteAddr string) {
	defer conn.Close()

	// Baca data request yang masuk
	data, err := conn.Recv(4096)
	if err != nil || len(data) == 0 {
		return
	}

	reqStr := string(data)
	lines := strings.Split(reqStr, "\r\n")
	if len(lines) == 0 {
		return
	}

	// Parsing baris pertama: "GET /index.html HTTP/1.1"
	parts := strings.Fields(lines[0])
	if len(parts) < 2 {
		return
	}

	method := parts[0]
	path := parts[1]

	// Hanya melayani method GET
	if method != "GET" {
		errorResp := "HTTP/1.1 405 Method Not Allowed\r\n\r\n<h1>405 Method Not Allowed</h1>"
		conn.Send([]byte(errorResp))
		return
	}

	// Normalisasi path ke index.html
	if path == "/" {
		path = "/index.html"
	}

	fmt.Printf("[%s] Incoming HTTP GET %s from %s\n", s.host.GetName(), path, remoteAddr)

	// Baca file statis dari webRoot. Jika webRoot adalah file, file itu menjadi halaman utama.
	relPath := strings.TrimLeft(path, "/")
	fullPath := filepath.Join(s.webRoot, relPath)
	if info, err := os.Stat(s.webRoot); err == nil && !info.IsDir() && path == "/index.html" {
		fullPath = s.webRoot
	}
	if !filepath.IsLocal(relPath) {
		fullPath = "" // path keluar dari webRoot, perlakukan sebagai tidak ditemukan
	}
	content, err := os.ReadFile(fullPath)
	
	// Jika file tidak ditemukan, fallback ke HTML default
	if err != nil {
		if path == "/index.html" {
			content = []byte("<html><body><h1>Welcome to Magi System (Default Page)</h1></body></html>")
		} else {
			notFoundResp := "HTTP/1.1 404 Not Found\r\n\r\n<h1>404 Not Found</h1>"
			conn.Send([]byte(notFoundResp))
			return
		}
	}

	// Construct HTTP response header + body
	response := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(content), string(content))
	conn.Send([]byte(response))
}


type HTTPClient struct {
	host core.Node
}

func NewHTTPClient(host core.Node) *HTTPClient {
	return &HTTPClient{
		host: host,
	}
}

// HTTPGet meresolve target (IP atau Domain) kemudian mengambil konten via TCP
func (c *HTTPClient) HTTPGet(url string) (string, error) {
	hostName, path, _ := strings.Cut(strings.TrimPrefix(url, "http://"), "/")
	targetIP := hostName

	// Jika URL bukan IPv4 (asumsi naive berdasarkan dot notation)
	if !isIPv4(targetIP) {
		dnsServerIP := c.host.GetMeta()["dns_server"]
		if dnsServerIP == "" {
			return "", fmt.Errorf("http_client: no DNS server configured on host to resolve %s", hostName)
		}

		dnsClient := NewDNSClient(c.host, dnsServerIP)
		resolvedIP, err := dnsClient.Resolve(hostName)
		if err != nil {
			return "", fmt.Errorf("http_client: DNS resolve failed: %w", err)
		}
		targetIP = resolvedIP
	}

	// 1. Buat socket TCP untuk koneksi keluar
	sock, err := NewSocket(c.host, AF_INET, SOCK_STREAM)
	if err != nil {
		return "", fmt.Errorf("http_client: create socket failed: %w", err)
	}
	defer sock.Close()

	// 2. Lakukan 3-way handshake TCP
	if err := sock.Connect(targetIP, 80); err != nil {
		return "", fmt.Errorf("http_client: TCP connection to %s failed: %w", targetIP, err)
	}

	// Mencegah paket HTTP GET menyalip paket ACK dari 3-way handshake di jaringan
	time.Sleep(200 * time.Millisecond)

	// 3. Kirim HTTP GET request
	req := fmt.Sprintf("GET /%s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", path, hostName)
	if err := sock.Send([]byte(req)); err != nil {
		return "", fmt.Errorf("http_client: send request failed: %w", err)
	}

	// 4. Terima HTTP response dari server
	respData, err := sock.Recv(8192)
	if err != nil {
		return "", fmt.Errorf("http_client: recv response failed: %w", err)
	}

	return string(respData), nil
}

func isIPv4(s string) bool {
	_, err := parseIPv4(s)
	return s != "" && err == nil
}