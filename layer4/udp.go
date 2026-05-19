package layer4

import (
	"errors"
	"strconv"
	"strings"
)

// UDPDatagram merepresentasikan struktur paket UDP pada Layer 4
type UDPDatagram struct {
	SrcPort  uint16
	DstPort  uint16
	Length   uint16
	Checksum uint16
	Payload  []byte
}

// ToBytes mengubah objek UDPDatagram menjadi array byte (header + payload) untuk ditransmisikan
func (d *UDPDatagram) ToBytes() []byte {
	// Kalkulasi panjang total: 8 bytes header + panjang payload
	d.Length = uint16(8 + len(d.Payload))

	buf := make([]byte, d.Length)
	
	// Menyusun Header (Big-Endian)
	buf[0] = byte(d.SrcPort >> 8)
	buf[1] = byte(d.SrcPort)
	buf[2] = byte(d.DstPort >> 8)
	buf[3] = byte(d.DstPort)
	buf[4] = byte(d.Length >> 8)
	buf[5] = byte(d.Length)
	buf[6] = byte(d.Checksum >> 8)
	buf[7] = byte(d.Checksum)
	
	// Menyalin Payload
	copy(buf[8:], d.Payload)
	
	return buf
}

// UDPDatagramFromBytes membongkar array byte mentah kembali menjadi objek UDPDatagram
func UDPDatagramFromBytes(data []byte) (*UDPDatagram, error) {
	if len(data) < 8 {
		return nil, errors.New("data terlalu pendek untuk header UDP")
	}

	d := &UDPDatagram{}
	// Ekstraksi Header (Big-Endian)
	d.SrcPort = uint16(data[0])<<8 | uint16(data[1])
	d.DstPort = uint16(data[2])<<8 | uint16(data[3])
	d.Length = uint16(data[4])<<8 | uint16(data[5])
	d.Checksum = uint16(data[6])<<8 | uint16(data[7])

	if len(data) < int(d.Length) {
		return nil, errors.New("ukuran data tidak sesuai dengan nilai Length di header UDP")
	}

	// Ekstraksi Payload
	payloadLen := d.Length - 8
	d.Payload = make([]byte, payloadLen)
	copy(d.Payload, data[8:d.Length])

	return d, nil
}

// ipToBytes adalah fungsi helper untuk mengubah string IP "192.168.1.1" menjadi []byte panjang 4
// Ini dibuat manual untuk menghindari import "net" yang dilarang.
func ipToBytes(ip string) ([]byte, error) {
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return nil, errors.New("format IP tidak valid")
	}
	
	res := make([]byte, 4)
	for i, p := range parts {
		val, err := strconv.Atoi(p)
		if err != nil || val < 0 || val > 255 {
			return nil, errors.New("oktet IP tidak valid")
		}
		res[i] = byte(val)
	}
	return res, nil
}

// CalculateUDPChecksum menghitung checksum dengan Pseudo-Header sesuai spesifikasi
func CalculateUDPChecksum(srcIP, dstIP string, d *UDPDatagram) uint16 {
	srcBytes, err := ipToBytes(srcIP)
	if err != nil {
		return 0
	}
	dstBytes, err := ipToBytes(dstIP)
	if err != nil {
		return 0
	}

	var sum uint32

	// 1. Pseudo-Header
	// Source IP (4 Bytes)
	sum += uint32(srcBytes[0])<<8 | uint32(srcBytes[1])
	sum += uint32(srcBytes[2])<<8 | uint32(srcBytes[3])
	// Destination IP (4 Bytes)
	sum += uint32(dstBytes[0])<<8 | uint32(dstBytes[1])
	sum += uint32(dstBytes[2])<<8 | uint32(dstBytes[3])
	// Zero (1 Byte) + Protocol (1 Byte) -> UDP = 17
	sum += 17
	// UDP Length (2 Bytes)
	sum += uint32(d.Length)

	// 2. UDP Header
	sum += uint32(d.SrcPort)
	sum += uint32(d.DstPort)
	sum += uint32(d.Length)
	// d.Checksum field diasumsikan 0 pada saat kalkulasi ini

	// 3. UDP Payload
	for i := 0; i < len(d.Payload)-1; i += 2 {
		sum += uint32(d.Payload[i])<<8 | uint32(d.Payload[i+1])
	}
	// Handle odd length payload (byte ganjil terakhir)
	if len(d.Payload)%2 != 0 {
		sum += uint32(d.Payload[len(d.Payload)-1]) << 8
	}

	// 4. Lipat (fold) hasil 32-bit menjadi 16-bit
	for sum > 0xFFFF {
		sum = (sum & 0xFFFF) + (sum >> 16)
	}

	// Kembalikan one's complement
	return ^uint16(sum)
}

// ValidateUDPChecksum verifies a received UDP datagram's checksum using the
// pseudo-header. Returns true if the checksum is valid (or if checksum is 0,
// meaning the sender chose not to compute it — allowed by RFC 768).
func ValidateUDPChecksum(srcIP, dstIP string, udpBytes []byte) bool {
	if len(udpBytes) < 8 {
		return false
	}
	// Checksum field at bytes 6-7; if zero, sender opted out
	ckField := uint16(udpBytes[6])<<8 | uint16(udpBytes[7])
	if ckField == 0 {
		return true
	}

	srcBytes, err := ipToBytes(srcIP)
	if err != nil {
		return false
	}
	dstBytes, err := ipToBytes(dstIP)
	if err != nil {
		return false
	}

	var sum uint32

	// Pseudo-header
	sum += uint32(srcBytes[0])<<8 | uint32(srcBytes[1])
	sum += uint32(srcBytes[2])<<8 | uint32(srcBytes[3])
	sum += uint32(dstBytes[0])<<8 | uint32(dstBytes[1])
	sum += uint32(dstBytes[2])<<8 | uint32(dstBytes[3])
	sum += 17 // protocol UDP
	sum += uint32(len(udpBytes))

	// UDP bytes (header + payload, checksum field included)
	for i := 0; i < len(udpBytes)-1; i += 2 {
		sum += uint32(udpBytes[i])<<8 | uint32(udpBytes[i+1])
	}
	if len(udpBytes)%2 != 0 {
		sum += uint32(udpBytes[len(udpBytes)-1]) << 8
	}

	for sum > 0xFFFF {
		sum = (sum & 0xFFFF) + (sum >> 16)
	}

	return ^uint16(sum) == 0
}