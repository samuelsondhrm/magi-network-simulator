// Package event provides a simple publish-subscribe bus for simulation events.
// Miguel owns this file. It defines SimEvent format, event type constants,
// and the Bus infrastructure used by all layers for logging and WebSocket streaming.
package event

import "sync"

// ──────────────────────────────────────────────────────────────────────────────
// Event Type Constants
// Gunakan konstanta ini di semua layer — jangan hardcode string secara langsung.
// ──────────────────────────────────────────────────────────────────────────────

const (
	// Layer 2 — Data Link
	EventARPRequest = "ARP_REQUEST"
	EventARPReply   = "ARP_REPLY"
	EventPacketSent = "PACKET_SENT"

	// Layer 3 — Network
	EventICMPEcho        = "ICMP_ECHO"
	EventICMPReply       = "ICMP_REPLY"
	EventICMPUnreachable = "ICMP_UNREACHABLE"

	// Layer 4 — Transport
	EventTCPSyn    = "TCP_SYN"
	EventTCPSynAck = "TCP_SYN_ACK"
	EventTCPAck    = "TCP_ACK"
	EventTCPFin    = "TCP_FIN"
	EventTCPRtx    = "TCP_RETRANSMIT"
	EventTCPError  = "TCP_ERROR"

	// Routing
	EventRIPUpdate = "RIP_UPDATE"

	// Layer 7 — Application
	EventDHCPDiscover = "DHCP_DISCOVER"
	EventDNSQuery     = "DNS_QUERY"
	EventHTTPGet      = "HTTP_GET"
	EventDHCPOffer    = "DHCP_OFFER"
	EventDHCPAck      = "DHCP_ACK"
	EventDNSReply     = "DNS_REPLY"
	EventHTTPResponse = "HTTP_RESPONSE"
)

// ──────────────────────────────────────────────────────────────────────────────
// SimEvent — satu kejadian yang dapat diamati di dalam simulasi
// ──────────────────────────────────────────────────────────────────────────────

// SimEvent merepresentasikan satu event yang terjadi di simulator.
// Setiap layer mem-publish event ini agar CLI dan WebSocket frontend bisa
// menampilkannya. Format Summary harus konsisten: "[NamaNode] deskripsi aksi"
// contoh: "[H1] Memulai ARP Request untuk 192.168.1.1..."
type SimEvent struct {
	Type    string `json:"type"`    // gunakan konstanta di atas, e.g. EventARPRequest
	From    string `json:"from"`    // nama node sumber, e.g. "H1"
	To      string `json:"to"`      // nama node tujuan, e.g. "SW1" atau "BROADCAST"
	Layer   int    `json:"layer"`   // OSI layer: 2, 3, 4, atau 7
	Summary string `json:"summary"` // teks human-readable untuk log CLI dan WebSocket browser
}

// ──────────────────────────────────────────────────────────────────────────────
// Bus — fan-out event bus yang concurrent-safe
// ──────────────────────────────────────────────────────────────────────────────

// Bus mendistribusikan setiap SimEvent yang di-publish ke semua subscriber.
// Aman digunakan dari banyak goroutine sekaligus.
type Bus struct {
	mu          sync.RWMutex
	subscribers []chan SimEvent
}

// NewBus membuat Bus baru yang siap digunakan.
func NewBus() *Bus {
	return &Bus{}
}

// Subscribe mendaftarkan subscriber baru dan mengembalikan channel untuk dibaca.
// Caller harus drain channel ini di goroutine terpisah agar tidak memblokir Publish.
// Buffer 256 dipilih agar publisher jarang ter-drop saat simulator sedang sibuk.
func (b *Bus) Subscribe() <-chan SimEvent {
	ch := make(chan SimEvent, 256)
	b.mu.Lock()
	b.subscribers = append(b.subscribers, ch)
	b.mu.Unlock()
	return ch
}

// Publish mengirim event ke semua subscriber yang terdaftar.
// Non-blocking: jika buffer subscriber penuh, event di-drop untuk subscriber
// tersebut agar goroutine simulator tidak pernah tertahan.
func (b *Bus) Publish(e SimEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subscribers {
		select {
		case ch <- e:
		default:
			// subscriber terlalu lambat — drop daripada block simulator
		}
	}
}
