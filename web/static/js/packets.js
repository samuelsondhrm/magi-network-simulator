const PacketAnimator = {
    layer: null,

    init(stage) {
        this.layer = new Konva.Layer();
        stage.add(this.layer);
        this.layer.moveToTop();
    },

    animatePacket(eventData) {
        const { from, to, type } = eventData;

        // Resolver: coba nama langsung, fallback ke IP lookup (casing port / IP)
        const resolve = (id) => {
            if (!id) return null;
            const cleanId = id.split(':')[0];
            if (TopologyRenderer.nodes[cleanId]) return cleanId;
            const byIP = TopologyRenderer.ipToNode?.[cleanId];
            if (byIP && TopologyRenderer.nodes[byIP]) return byIP;
            return null; // BROADCAST, SYSTEM, unknown → skip
        };

        const fromName = resolve(from);
        const toName = resolve(to);

        if (!fromName || !toName) return; // skip unannotatable events

        const sourceNode = TopologyRenderer.nodes[fromName];
        const destNode = TopologyRenderer.nodes[toName];

        // Increment packet counter in status bar
        const countEl = document.getElementById('packet-count');
        if (countEl) countEl.textContent = parseInt(countEl.textContent || '0') + 1;

        let color;
        const upperType = (type || '').toUpperCase();
        if (upperType.startsWith('ARP') || upperType === 'PACKET_SENT') {
            color = '#00d9a5'; // Teal (Layer 2)
        } else if (upperType.startsWith('ICMP')) {
            color = '#4a9eff'; // Blue (Layer 3)
        } else if (upperType.startsWith('TCP') || ['SYN', 'ACK', 'FIN', 'RETRANSMIT'].includes(upperType)) {
            color = '#a855f7'; // Purple (Layer 4)
        } else if (upperType.startsWith('HTTP') || upperType.startsWith('DNS') || upperType.startsWith('DHCP') || upperType === 'UDP') {
            color = '#f59e0b'; // Amber (Layer 7)
        } else if (upperType.startsWith('RIP')) {
            color = '#ff8c42'; // Orange (Routing)
        } else {
            color = '#ffffff';
        }

        const packet = new Konva.Circle({
            radius: 6,
            fill: color,
            shadowColor: color,
            shadowBlur: 15,
            shadowOpacity: 0.8,
        });

        const startX = sourceNode.x();
        const startY = sourceNode.y();
        const endX = destNode.x();
        const endY = destNode.y();

        packet.x(startX);
        packet.y(startY);
        this.layer.add(packet);

        const duration = 1000;
        const startTime = Date.now();

        const anim = new Konva.Animation((frame) => {
            const elapsed = Date.now() - startTime;
            const progress = Math.min(elapsed / duration, 1);
            const x = startX + (endX - startX) * progress;
            const y = startY + (endY - startY) * progress;
            packet.x(x);
            packet.y(y);
            if (progress >= 1) {
                anim.stop();
                packet.destroy();
            }
        }, this.layer);
        anim.start();
    },

    flashNode(nodeName, color) {
        const node = TopologyRenderer.nodes[nodeName];
        if (!node) {
            return;
        }

        const circle = node.findOne('Circle') || node.findOne('Rect') || node;
        const originalFill = circle.fill();

        circle.fill(color);
        this.layer.batchDraw();

        setTimeout(() => {
            circle.fill(originalFill);
            this.layer.batchDraw();
        }, 300);
    }
};
