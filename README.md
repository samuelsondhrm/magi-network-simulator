# MAGI System: OSI Layer Network Simulator

**_(Silahkan merombak file README.md ini sepuasnya kalian)_**

<p align="center">
  <img src="https://raw.githubusercontent.com/TomaszRewak/MAGI/master/examples/example_1.gif" width=800/>
</p>

**STATUS: DARURAT LEVEL 1 (SITUASI MERAH)**

**LOKASI: Markas Besar NERV, Tokyo-3 (Geofront)**

Malaikat ke-11, Ireul, telah menginfeksi dan menghancurkan seluruh protokol komunikasi standar NERV. Komandan Ikari telah memberikan mandat mutlak: kru teknis elit Divisi Jaringan harus membangun kembali seluruh sistem komunikasi MAGI dari titik nol. Kehancuran Tokyo-3 menanti jika ada satu _bit_ saja yang salah dalam implementasi ini.

## Prerequisites & Setup

- **Bahasa Pemrograman:** [Go (Golang)](https://go.dev/) v1.22+
- **Setup:**
    1. Pastikan Go sudah terinstal di sistem Anda.
    2. Jalankan `go mod tidy` untuk mengunduh _dependencies_ (seperti `gorilla/websocket`).
    3. Simulator ini tidak menggunakan API jaringan bawaan OS sesuai spesifikasi tugas.

## Cara Menjalankan Program

- **Menjalankan CLI:** Gunakan perintah `make run` atau `./run.sh` di root repository.
- **Interactive Mode:** Program akan masuk ke mode _interactive prompt_ (contoh: `Magi>`).
- **Topologi:** File `topology.json` akan dimuat secara otomatis saat startup jika tersedia.
- **Web Dashboard:** Setelah dijalankan, visualisasi dapat diakses melalui [http://localhost:8080](http://localhost:8080).

## Daftar Periksa Pencapaian (Milestones)

Centang (_checklist_) kotak di bawah ini sesuai dengan _layer_ yang telah kelompok kalian selesaikan:

- [x] **Milestone 0: Fondasi Simulasi** - Pembuatan kelas fisik (_Interface_, _Link_), struktur dasar _Packet_ yang mendukung konversi ke _byte_ mentah, dan memuat topologi JSON.
- [x] **Milestone 1: Data Link Layer (L2)** - Implementasi _Ethernet Frame_, logika _Switching_ (_VLAN-aware_), dan antrean IP Packet menggunakan _ARP Cache_.
- [x] **Milestone 2: Network Layer (L3)** - Implementasi resolusi _Longest Prefix Match Routing_, _Inter-VLAN Routing_, modifikasi parameter TTL, kalkulasi _Checksum_ IPv4, dan pengiriman _ICMP Error Messages_.
- [x] **Milestone 3: Transport Layer (L4)** - Penyusunan _State Machine_ TCP (_3-Way Handshake_, _Receive Buffers_, _4-Way Teardown_), protokol UDP, dan kalkulasi _Pseudo-Header_.
- [x] **Milestone 4: Application Layer (L7)** - Pembuatan _Wrapper API_ `MagiSocket` untuk mengabstraksi komunikasi OS, serta perakitan layanan mandiri DHCP, DNS, dan server HTTP.
- [x] **Milestone 5: Fitur Bonus** - RIPv2 (+5), Concurrent Engine (+15) — sudah menjadi fondasi arsitektur. Web Dashboard (+8) tersedia sebagai visualisasi.

## Pembagian Tugas

### Milestone 0

| Anggota                                        | Tugas                                                                                     |
| :--------------------------------------------- | :---------------------------------------------------------------------------------------- |
| **Samuelson Dharmawan Tanuraharja (13524001)** | `packet.go`, `node.go`, Packet interface + Node base                                      |
| **Mikhael Benrael Tampubolon (13524009)**      | `web/server.go`, WebSocket server skeleton                                                |
| **Nicholas Wise Saragih Sumbayak (13524037)**  | `main.go` + `cli.go`, `Makefile` + `topology.go`, Entry point + CLI loop + JSON save/load |
| **Muhammad Jordan Ferimeison (13524047) **     | `interface.go`, `link.go`, Channel-based Interface + Link (goroutine delay)               |
| **Miguel Rangga Deardo Sinaga (13524069)**     | `event/bus.go`, Pub/sub event bus (SimEvent chan)                                         |

### Milestone 1

| Anggota                                        | Tugas                                                                                                     |
| :--------------------------------------------- | :-------------------------------------------------------------------------------------------------------- |
| **Samuelson Dharmawan Tanuraharja (13524001)** | `layer2/ethernet.go`, Ethernet Frame serialization/deserialization (802.1Q VLAN tagging)                  |
| **Mikhael Benrael Tampubolon (13524009)**      | `layer2/host.go`, Host node dengan ARP cache, pending queue, dan pengiriman Ethernet frame                |
| **Nicholas Wise Saragih Sumbayak (13524037)**  | L2 CLI commands (`mac`, `arp`), real Link wiring di topology loader & CLI, integration testing end-to-end |
| **Muhammad Jordan Ferimeison (13524047)**      | `layer2/arp.go`, ARP message serialization/deserialization + ARPCache struct                              |
| **Miguel Rangga Deardo Sinaga (13524069)**     | `layer2/switch.go`, Switch node dengan MAC Table (VLAN-aware), flooding, dan unicast forwarding           |

### Milestone 3

| Anggota                                        | Tugas                                                                                                     |
| :--------------------------------------------- | :-------------------------------------------------------------------------------------------------------- |
| **Samuelson Dharmawan Tanuraharja (13524001)** | `layer4/tcp.go`, TCP Segment serialization/deserialization + Pseudo-Header checksum                       |
| **Muhammad Jordan Ferimeison (13524047)**      | `layer4/tcp_socket.go` (state machine), TCP State Machine: 3-Way Handshake, FIN handling, TIME_WAIT       |
| **Miguel Rangga Deardo Sinaga (13524069)**     | `layer4/tcp_socket.go` (buffer + teardown), Receive Buffer reassembly, 4-Way Teardown, Close()            |
| **Mikhael Benrael Tampubolon (13524009)**      | `layer4/udp.go`, UDP Datagram serialization/deserialization + Pseudo-Header checksum                      |
| **Nicholas Wise Saragih Sumbayak (13524037)**  | L4 CLI commands (`tcp_connect`, `http_server`), Host TCP socket registry & dispatch, integration testing  |

### Milestone 4

| Anggota                                        | Tugas                                                                                                     |
| :--------------------------------------------- | :-------------------------------------------------------------------------------------------------------- |
| **Samuelson Dharmawan Tanuraharja (13524001)** | `layer7/magi_socket.go`, MagiSocket BSD-style API (Bind, Listen, Accept, Connect, Send, Recv, Close)     |
| **Mikhael Benrael Tampubolon (13524009)**      | `layer7/http_app.go`, HTTPServer + HTTPClient using MagiSocket TCP                                        |
| **Muhammad Jordan Ferimeison (13524047)**      | `layer7/dhcp.go`, DHCPMessage binary format + DHCPServer/DHCPClient DORA flow                             |
| **Miguel Rangga Deardo Sinaga (13524069)**     | `layer7/dns.go`, DNSServer + DNSClient over UDP port 53 with QUERY/REPLY protocol                         |
| **Nicholas Wise Saragih Sumbayak (13524037)**  | `layer7/wire.go`, M4 CLI integration (cmd extension mechanism), M4 end-to-end tests                      |

### Bonus

| Anggota                                        | Tugas                                                                                                     |
| :--------------------------------------------- | :-------------------------------------------------------------------------------------------------------- |
| **Nicholas Wise Saragih Sumbayak (13524037)**  | `rip/rip.go` + `rip/rip_engine.go`, RIPv2 implementation: packet format, engine, router integration, CLI |

## Perintah CLI Tersedia

### Host Commands
```
<host> ping <ip>                    # ICMP Echo Request
<host> traceroute <ip>             # Hop-by-hop trace
<host> tcp_connect <ip> <port>     # TCP 3-way handshake
<host> http_get <url>              # HTTP GET via MagiSocket
<host> http_server start [file]    # Start HTTP server on port 80
<host> http_server stop            # Stop HTTP server
<host> dns_server start [rec]      # Start DNS server (domain=ip)
<host> dns_server stop             # Stop DNS server
<host> dns_resolve <domain>        # Resolve domain via DNS
<host> dhcp_discover               # DHCP DORA request
<host> udp_send <ip> <port> <msg>  # Send UDP datagram
<host> udp_listen <port>           # Listen for UDP
<host> arp                         # Show ARP cache
```

### Router Commands
```
<router> route                     # Show static routing table
<router> rip enable                # Enable RIPv2 dynamic routing
<router> rip disable               # Disable RIPv2
<router> rip neighbors <ip> ...  # Set RIPv2 neighbors
<router> rip status                # Show RIPv2 learned routes
<router> arp                       # Show ARP cache
```

### Switch Commands
```
<switch> mac                       # Show MAC address table
```

### Topology Commands
```
create <host|router|switch> <name> # Create node
link <device1> <device2>           # Connect devices
unlink <device1> <device2>         # Disconnect devices
topology                           # Show topology
save [filename]                    # Save to JSON
load [filename]                    # Load from JSON
```
