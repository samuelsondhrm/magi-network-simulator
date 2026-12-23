const WSClient = {
    ws: null,
    reconnectInterval: 3000,
    capturedEvents: [],
    isCapturing: false,

    startCapture() {
        this.capturedEvents = [];
        this.isCapturing = true;
    },

    stopCapture() {
        this.isCapturing = false;
    },

    connect() {
        this.ws = new WebSocket(`ws://${location.host}/ws`);

        this.ws.onopen = () => {
            console.log('[WS] Connected');
            if (typeof ui !== 'undefined' && ui.updateConnectionStatus) {
                ui.updateConnectionStatus('connected');
            }
        };

        this.ws.onclose = () => {
            console.log('[WS] Disconnected');
            if (typeof ui !== 'undefined' && ui.updateConnectionStatus) {
                ui.updateConnectionStatus('disconnected');
            }
            setTimeout(() => this.connect(), this.reconnectInterval);
        };

        this.ws.onerror = (error) => {
            console.error('[WS] Error:', error);
        };

        this.ws.onmessage = (event) => {
            try {
                const data = JSON.parse(event.data);
                this.handleMessage(data);
            } catch (err) {
                console.error('[WS] Failed to parse message:', err);
            }
        };
    },

    handleMessage(data) {
        const eventType = data.event || data.type;

        switch (eventType) {
            case 'PACKET_SENT':
            case 'ARP_REQUEST':
            case 'ARP_REPLY':
            case 'ICMP_ECHO':
            case 'ICMP_REPLY':
            case 'ICMP_UNREACHABLE':
            case 'TCP_SYN':
            case 'TCP_SYN_ACK':
            case 'TCP_ACK':
            case 'TCP_FIN':
            case 'TCP_RETRANSMIT':
            case 'TCP_ERROR':
            case 'RIP_UPDATE':
            case 'DHCP_DISCOVER':
            case 'DHCP_OFFER':
            case 'DHCP_ACK':
            case 'DNS_QUERY':
            case 'DNS_REPLY':
            case 'HTTP_GET':
            case 'HTTP_RESPONSE':
                if (typeof PacketAnimator !== 'undefined' && PacketAnimator.animatePacket) {
                    PacketAnimator.animatePacket(data);
                    if (this.isCapturing) {
                        this.capturedEvents.push(data);
                    }
                }
                if (typeof ui !== 'undefined' && ui.addEvent) {
                    ui.addEvent(data);
                }
                break;

            case 'TOPOLOGY_CHANGE':
                if (typeof api !== 'undefined' && api.getTopology) {
                    api.getTopology().then((topology) => {
                        if (typeof ui !== 'undefined' && ui.loadTopology) {
                            ui.loadTopology(topology);
                        }
                    }).catch((err) => {
                        console.error('[WS] Failed to refresh topology:', err);
                    });
                }
                if (typeof ui !== 'undefined' && ui.addEvent) {
                    ui.addEvent(data);
                }
                break;

            default:
                if (typeof ui !== 'undefined' && ui.addEvent) {
                    ui.addEvent(data);
                }
                break;
        }
    },

    send(data) {
        if (this.ws && this.ws.readyState === WebSocket.OPEN) {
            this.ws.send(JSON.stringify(data));
        } else {
            console.warn('[WS] Cannot send: not connected');
        }
    }
};
