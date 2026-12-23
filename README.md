# MAGI Network Simulator

A network simulator written in Go that builds Ethernet, IP, TCP, UDP, and application protocols from scratch, with a live web dashboard.

<p align="center">
  <img src="docs/preview.gif" alt="The dashboard shows a network with two switches and two routers while a ping and a traceroute run" width="860">
</p>

It does not use the network API of the operating system for the simulated traffic. Every device runs in its own goroutine, and packets move between devices as raw bytes.

Course project for IF2230 Computer Networks, ITB.

## Features

- **Data link layer:** Ethernet frames, ARP, and switches with a MAC table and VLANs
- **Network layer:** IPv4 with checksum and TTL, longest prefix match routing, inter-VLAN routing, ICMP, and RIPv2
- **Transport layer:** UDP and a TCP state machine with handshake, retransmission, and teardown
- **Application layer:** a socket-style API (`MagiSocket`) with HTTP, DNS, and DHCP on top of it
- **Web dashboard:** topology view, live event log, and buttons to run commands
- **Topology files:** save and load a network as JSON

## How to run

You need [Go](https://go.dev/) 1.22 or newer.

```bash
make run
```

Without `make`, use `go run main.go`.

The program loads `topology.json` and opens a `Magi>` prompt. The dashboard is at <http://localhost:8080>.

Try this with the included topology:

```
H1 ping 10.0.0.5
H1 traceroute 10.0.0.5
R1 route
```

Run the tests with `go test ./...`.

## Project structure

```text
.
├── main.go          Entry point
├── topology.json    Example network
├── cli/             Interactive prompt and commands
├── core/            Simulator, nodes, interfaces, and links
├── event/           Event bus for the dashboard and logs
├── layer2/          Ethernet, ARP, and switch
├── layer3/          IPv4, ICMP, host, and router
├── layer4/          TCP and UDP
├── layer7/          MagiSocket, HTTP, DNS, and DHCP
├── rip/             RIPv2
├── utils/           Topology loader
└── web/             Dashboard server and page
```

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
<host> dhcp_server start <ip> ...   # Start DHCP server with an IP pool
<host> dhcp_server stop            # Stop DHCP server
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

## Pembagian Tugas

### Milestone 0

| Anggota                                        | Tugas                                                                                     |
| :--------------------------------------------- | :---------------------------------------------------------------------------------------- |
| **Samuelson Dharmawan Tanuraharja (13524001)** | `packet.go`, `node.go`, Packet interface + Node base                                      |
| **Mikhael Benrael Tampubolon (13524009)**      | `web/server.go`, WebSocket server skeleton                                                |
| **Nicholas Wise Saragih Sumbayak (13524037)**  | `main.go` + `cli.go`, `Makefile` + `topology.go`, Entry point + CLI loop + JSON save/load |
| **Muhammad Jordan Ferimeison (13524047)**     | `interface.go`, `link.go`, Channel-based Interface + Link (goroutine delay)               |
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

| Anggota                                        | Tugas                                                                                                    |
| :--------------------------------------------- | :------------------------------------------------------------------------------------------------------- |
| **Samuelson Dharmawan Tanuraharja (13524001)** | `layer4/tcp.go`, TCP Segment serialization/deserialization + Pseudo-Header checksum                      |
| **Muhammad Jordan Ferimeison (13524047)**      | `layer4/tcp_socket.go` (state machine), TCP State Machine: 3-Way Handshake, FIN handling, TIME_WAIT      |
| **Miguel Rangga Deardo Sinaga (13524069)**     | `layer4/tcp_socket.go` (buffer + teardown), Receive Buffer reassembly, 4-Way Teardown, Close()           |
| **Mikhael Benrael Tampubolon (13524009)**      | `layer4/udp.go`, UDP Datagram serialization/deserialization + Pseudo-Header checksum                     |
| **Nicholas Wise Saragih Sumbayak (13524037)**  | L4 CLI commands (`tcp_connect`, `http_server`), Host TCP socket registry & dispatch, integration testing |

### Milestone 4

| Anggota                                        | Tugas                                                                                                |
| :--------------------------------------------- | :--------------------------------------------------------------------------------------------------- |
| **Samuelson Dharmawan Tanuraharja (13524001)** | `layer7/magi_socket.go`, MagiSocket BSD-style API (Bind, Listen, Accept, Connect, Send, Recv, Close) |
| **Mikhael Benrael Tampubolon (13524009)**      | `layer7/http_app.go`, HTTPServer + HTTPClient using MagiSocket TCP                                   |
| **Muhammad Jordan Ferimeison (13524047)**      | `layer7/dhcp.go`, DHCPMessage binary format + DHCPServer/DHCPClient DORA flow                        |
| **Miguel Rangga Deardo Sinaga (13524069)**     | `layer7/dns.go`, DNSServer + DNSClient over UDP port 53 with QUERY/REPLY protocol                    |
| **Nicholas Wise Saragih Sumbayak (13524037)**  | `layer7/wire.go`, M4 CLI integration (cmd extension mechanism), M4 end-to-end tests                  |

### Bonus

| Anggota                                       | Tugas                                                                                                    |
| :-------------------------------------------- | :------------------------------------------------------------------------------------------------------- |
| **Nicholas Wise Saragih Sumbayak (13524037)** | `rip/rip.go` + `rip/rip_engine.go`, RIPv2 implementation: packet format, engine, router integration, CLI |
