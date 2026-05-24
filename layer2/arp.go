package layer2

import (
	"encoding/binary"
	"fmt"
	"sync"
)

// ARP Opcode constants
const (
	ARPRequest uint16 = 1 
	ARPReply   uint16 = 2 
)

// Opcode 1 = Request  : TargetMAC diisi "00:00:00:00:00:00" (belum diketahui)
// Opcode 2 = Reply    : semua field terisi
type ARPMessage struct {
	Opcode    uint16 // 1 = Request, 2 = Reply
	SenderMAC string // format "xx:xx:xx:xx:xx:xx"
	SenderIP  string // format "a.b.c.d"
	TargetMAC string // "00:00:00:00:00:00" untuk Request, MAC valid untuk Reply
	TargetIP  string // format "a.b.c.d"
}

// ToBytes serialises ARPMessage menjadi 22 byte wire format.
//	[0:2]   Opcode (big-endian)
//	[2:8]   SenderMAC (6 bytes)
//	[8:12]  SenderIP  (4 bytes)
//	[12:18] TargetMAC (6 bytes)
//	[18:22] TargetIP  (4 bytes)
func (m *ARPMessage) ToBytes() []byte {
	buf := make([]byte, 22)

	binary.BigEndian.PutUint16(buf[0:2], m.Opcode)

	senderMAC, _ := parseMAC(m.SenderMAC)
	copy(buf[2:8], senderMAC[:])

	senderIP, _ := parseIPv4(m.SenderIP)
	copy(buf[8:12], senderIP[:])

	targetMAC, _ := parseMAC(m.TargetMAC)
	copy(buf[12:18], targetMAC[:])

	targetIP, _ := parseIPv4(m.TargetIP)
	copy(buf[18:22], targetIP[:])

	return buf
}

// ARPMessageFromBytes deserialises 22 byte wire format menjadi ARPMessage.
func ARPMessageFromBytes(data []byte) (*ARPMessage, error) {
	const arpLen = 22
	if len(data) < arpLen {
		return nil, fmt.Errorf("arp: payload too short (%d bytes, need %d)", len(data), arpLen)
	}

	m := &ARPMessage{}
	m.Opcode = binary.BigEndian.Uint16(data[0:2])
	if m.Opcode != ARPRequest && m.Opcode != ARPReply {
		return nil, fmt.Errorf("arp: unknown opcode %d", m.Opcode)
	}

	var senderMAC [6]byte
	copy(senderMAC[:], data[2:8])
	m.SenderMAC = formatMAC(senderMAC)

	m.SenderIP = formatIPv4(data[8:12])

	var targetMAC [6]byte
	copy(targetMAC[:], data[12:18])
	m.TargetMAC = formatMAC(targetMAC)

	m.TargetIP = formatIPv4(data[18:22])

	return m, nil
}

// ARPCache — IP → MAC table + pending packet queue
type ARPCache struct {
	table map[string]string   // IP → MAC
	queue map[string][][]byte // IP → slice of pending L3 byte slices
	mu    sync.RWMutex
}

// NewARPCache membuat ARPCache baru yang siap digunakan.
func NewARPCache() *ARPCache {
	return &ARPCache{
		table: make(map[string]string),
		queue: make(map[string][][]byte),
	}
}

// Lookup mencari MAC address untuk IP yang diberikan.
// Mengembalikan (mac, true) jika ditemukan, ("", false) jika tidak.
func (c *ARPCache) Lookup(ip string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	mac, ok := c.table[ip]
	return mac, ok
}

// Store menyimpan mapping IP→MAC ke dalam cache.
// Menimpa entry lama jika sudah ada (ARP cache update).
func (c *ARPCache) Store(ip, mac string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.table[ip] = mac
}

// Enqueue mengantrekan paket L3 (sebagai raw bytes) yang menunggu
// ARP resolution untuk IP tujuan yang belum diketahui MAC-nya.
func (c *ARPCache) Enqueue(ip string, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queue[ip] = append(c.queue[ip], data)
}

// Flush mengambil dan menghapus semua paket yang menunggu untuk IP tertentu.
// Dipanggil setelah ARP Reply diterima agar paket-paket itu bisa dikirim.
// Mengembalikan slice kosong (bukan nil) jika tidak ada paket pending.
func (c *ARPCache) Flush(ip string) [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	packets, ok := c.queue[ip]
	if !ok {
		return [][]byte{}
	}
	delete(c.queue, ip)
	return packets
}

// parseIPv4 mengonversi string "a.b.c.d" menjadi [4]byte.
// Mengembalikan zero array jika format tidak valid (graceful degradation).
func parseIPv4(ip string) ([4]byte, error) {
	var result [4]byte
	var a, b, c, d int
	n, err := fmt.Sscanf(ip, "%d.%d.%d.%d", &a, &b, &c, &d)
	if err != nil || n != 4 {
		return result, fmt.Errorf("arp: invalid IPv4 address '%s'", ip)
	}
	if a < 0 || a > 255 || b < 0 || b > 255 || c < 0 || c > 255 || d < 0 || d > 255 {
		return result, fmt.Errorf("arp: IPv4 octet out of range in '%s'", ip)
	}
	result[0], result[1], result[2], result[3] = byte(a), byte(b), byte(c), byte(d)
	return result, nil
}

// formatIPv4 mengonversi 4 byte menjadi string "a.b.c.d".
func formatIPv4(b []byte) string {
	if len(b) < 4 {
		return "0.0.0.0"
	}
	return fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], b[3])
}

func (c *ARPCache) GetTable() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	
	tableCopy := make(map[string]string)
	for ip, mac := range c.table {
		tableCopy[ip] = mac
	}
	return tableCopy
}