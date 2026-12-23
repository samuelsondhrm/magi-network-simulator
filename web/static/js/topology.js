const TopologyRenderer = {
    stage: null,
    layer: null,
    gridLayer: null,
    nodes: {},
    links: {},
    selectedNode: null,
    scale: 1,
    ipToNode: {},

    init(containerId) { 
        const container = document.getElementById(containerId);
        if (!container) {
            console.error(`[TopologyRenderer] Container #${containerId} not found`);
            return;
        }

        const width = window.innerWidth - 580;
        const height = window.innerHeight;

        this.stage = new Konva.Stage({
            container: containerId,
            width: width,
            height: height,
        });

        this.gridLayer = new Konva.Layer();
        this.stage.add(this.gridLayer);

        this.layer = new Konva.Layer();
        this.stage.add(this.layer);

        this.drawGrid(width, height);

        window.addEventListener('resize', () => {
            const newWidth = window.innerWidth - 580;
            const newHeight = window.innerHeight;
            this.stage.width(newWidth);
            this.stage.height(newHeight);
            this.drawGrid(newWidth, newHeight);
        });
    },

    drawGrid(width, height) {
        this.gridLayer.destroyChildren();

        const gridSize = 40;
        const gridColor = '#1a1a2e';

        for (let x = 0; x <= width; x += gridSize) {
            const line = new Konva.Line({
                points: [x, 0, x, height],
                stroke: gridColor,
                strokeWidth: 1,
            });
            this.gridLayer.add(line);
        }

        for (let y = 0; y <= height; y += gridSize) {
            const line = new Konva.Line({
                points: [0, y, width, y],
                stroke: gridColor,
                strokeWidth: 1,
            });
            this.gridLayer.add(line);
        }

        this.gridLayer.batchDraw();
    },

    addNode(nodeData) {
        const name = nodeData.name;
        const type = nodeData.type;
        let x = 100;
        let y = 100;
        if (nodeData.position && nodeData.position.x !== undefined && nodeData.position.y !== undefined) {
            x = nodeData.position.x;
            y = nodeData.position.y;
        } else if (nodeData.x !== undefined && nodeData.y !== undefined) {
            x = nodeData.x;
            y = nodeData.y;
        }

        if (this.nodes[name]) {
            console.warn(`[TopologyRenderer] Node "${name}" already exists`);
            return;
        }

        let color;
        let icon;
        switch (type) {
            case 'host':
                color = '#4a9eff';
                icon = '💻';
                break;
            case 'router':
                color = '#00d9a5';
                icon = '🔄';
                break;
            case 'switch':
                color = '#ff8c42';
                icon = '🔀';
                break;
            default:
                color = '#888888';
                icon = '❓';
        }

        const group = new Konva.Group({
            x: x,
            y: y,
            draggable: true,
        });

        const selectionRing = new Konva.Circle({
            radius: 36,
            stroke: '#4a9eff',
            strokeWidth: 2,
            dash: [5, 5],
            visible: false,
        });

        const circle = new Konva.Circle({
            radius: 30,
            fill: color,
            stroke: '#ffffff',
            strokeWidth: 2,
            shadowColor: color,
            shadowBlur: 10,
            shadowOpacity: 0.5,
        });

        const iconText = new Konva.Text({
            text: icon,
            fontSize: 24,
            align: 'center',
            verticalAlign: 'middle',
        });
        iconText.offsetX(iconText.width() / 2);
        iconText.offsetY(iconText.height() / 2);

        const label = new Konva.Text({
            text: name,
            fontSize: 12,
            fill: '#cccccc',
            align: 'center',
            y: 38,
        });
        label.offsetX(label.width() / 2);

        group.add(selectionRing);
        group.add(circle);
        group.add(iconText);
        group.add(label);

        group.selectionRing = selectionRing;
        group.data = nodeData;
        group.links = [];

        group.on('click', (e) => {
            e.cancelBubble = true;
            if (typeof ui !== 'undefined' && ui.handleNodeClick) {
                ui.handleNodeClick(name);
            } else {
                this.selectNode(name);
            }
        });

        group.on('dragend', () => {
            const nx = group.x();
            const ny = group.y();
            nodeData.x = nx;
            nodeData.y = ny;
            if (!nodeData.position) {
                nodeData.position = {};
            }
            nodeData.position.x = nx;
            nodeData.position.y = ny;
            this.updateLink(name);
            this.layer.batchDraw();

            if (typeof api !== 'undefined' && api.savePosition) {
                api.savePosition(name, nx, ny).catch(err => {
                    console.error('[TopologyRenderer] Failed to save node position:', err);
                });
            }
        });

        group.on('contextmenu', (e) => {
            e.evt.preventDefault();
            if (typeof ui !== 'undefined' && ui.showNodeMenu) {
                ui.showNodeMenu(name, e.evt.clientX, e.evt.clientY);
            } else {
                const event = new CustomEvent('nodeContextMenu', {
                    detail: { name, x: e.evt.clientX, y: e.evt.clientY }
                });
                window.dispatchEvent(event);
            }
        });

        this.layer.add(group);
        this.nodes[name] = group;

        // Build IP lookup
        if (!this.ipToNode) {
            this.ipToNode = {};
        }
        const ip = nodeData.meta?.ip_address?.split('/')[0];
        if (ip) this.ipToNode[ip] = name;
        if (nodeData.interfaces) {
            nodeData.interfaces.forEach(iface => {
                const ifaceIp = iface.ip?.split('/')[0];
                if (ifaceIp) this.ipToNode[ifaceIp] = name;
            });
        }

        this.layer.draw();
    },

    addLink(linkData) {
        const epA = linkData.endpoint_a || linkData.endpointA || linkData.nodeA;
        const epB = linkData.endpoint_b || linkData.endpointB || linkData.nodeB;
        const delay = linkData.delay_ms !== undefined ? linkData.delay_ms : (linkData.delay || 0);

        if (!epA || !epB) {
            console.error(`[TopologyRenderer] Cannot link: missing endpoint data`, linkData);
            return;
        }

        const nodeA = epA.split(':')[0];
        const nodeB = epB.split(':')[0];

        const key = this._linkKey(nodeA, nodeB);
        const reverseKey = this._linkKey(nodeB, nodeA);

        if (this.links[key] || this.links[reverseKey]) {
            return;
        }

        const groupA = this.nodes[nodeA];
        const groupB = this.nodes[nodeB];

        if (!groupA || !groupB) {
            console.error(`[TopologyRenderer] Cannot link: one or both nodes not found`, nodeA, nodeB);
            return;
        }

        const line = new Konva.Line({
            points: [groupA.x(), groupA.y(), groupB.x(), groupB.y()],
            stroke: '#555555',
            strokeWidth: 2,
        });

        const delayLabel = new Konva.Text({
            text: `${delay}ms`,
            fontSize: 11,
            fill: '#888888',
            align: 'center',
        });

        const hitLine = new Konva.Line({
            points: [groupA.x(), groupA.y(), groupB.x(), groupB.y()],
            stroke: 'transparent',
            strokeWidth: 15,
            listening: true,
        });

        hitLine.on('contextmenu', (e) => {
            e.evt.preventDefault();
            if (typeof ui !== 'undefined' && ui.showLinkMenu) {
                ui.showLinkMenu(key, e.evt.clientX, e.evt.clientY);
            } else {
                const event = new CustomEvent('linkContextMenu', {
                    detail: { key, x: e.evt.clientX, y: e.evt.clientY }
                });
                window.dispatchEvent(event);
            }
        });

        hitLine.on('click', (e) => {
            e.cancelBubble = true;
            if (typeof ui !== 'undefined' && ui.currentTool === 'delete') {
                const [epA, epB] = key.split('|');
                ui.removeLink(epA, epB);
            }
        });

        this.layer.add(line);
        this.layer.add(delayLabel);
        this.layer.add(hitLine);
        // Keep links below the nodes, so a click on a node reaches the node
        hitLine.moveToBottom();
        line.moveToBottom();

        this._updateLinkPosition(line, delayLabel, hitLine, groupA, groupB);

        this.links[key] = { line, delayLabel, hitLine, nodeA, nodeB, epA, epB };

        if (!groupA.links) groupA.links = [];
        if (!groupB.links) groupB.links = [];
        groupA.links.push(key);
        groupB.links.push(key);

        this.layer.draw();
    },

    _linkKey(a, b) {
        return `${a}|${b}`;
    },

    _updateLinkPosition(line, delayLabel, hitLine, groupA, groupB) {
        const x1 = groupA.x();
        const y1 = groupA.y();
        const x2 = groupB.x();
        const y2 = groupB.y();

        line.points([x1, y1, x2, y2]);
        hitLine.points([x1, y1, x2, y2]);

        const midX = (x1 + x2) / 2;
        const midY = (y1 + y2) / 2;
        delayLabel.x(midX - delayLabel.width() / 2);
        delayLabel.y(midY - 6);
    },

    updateLink(nodeName) {
        const node = this.nodes[nodeName];
        if (!node || !node.links) return;

        for (const key of node.links) {
            const link = this.links[key];
            if (!link) continue;

            const groupA = this.nodes[link.nodeA];
            const groupB = this.nodes[link.nodeB];
            if (groupA && groupB) {
                this._updateLinkPosition(link.line, link.delayLabel, link.hitLine, groupA, groupB);
            }
        }

        this.layer.batchDraw();
    },

    selectNode(name) {
        this.deselectNode();

        const group = this.nodes[name];
        if (!group) return;

        if (group.selectionRing) {
            group.selectionRing.visible(true);
        }

        this.selectedNode = name;
        this.layer.batchDraw();

        if (typeof ui !== 'undefined' && ui.updateProperties) {
            ui.updateProperties(group.data);
        }
    },

    deselectNode() {
        if (this.selectedNode && this.nodes[this.selectedNode]) {
            const group = this.nodes[this.selectedNode];
            if (group.selectionRing) {
                group.selectionRing.visible(false);
            }
        }
        this.selectedNode = null;
        this.layer.batchDraw();
    },

    removeNode(name) {
        const group = this.nodes[name];
        if (!group) return;

        const linkKeys = group.links ? [...group.links] : [];
        for (const key of linkKeys) {
            this.removeLink(key);
        }

        // Clean up IP lookup entries
        if (this.ipToNode) {
            Object.keys(this.ipToNode).forEach(ip => {
                if (this.ipToNode[ip] === name) {
                    delete this.ipToNode[ip];
                }
            });
        }

        group.destroy();
        delete this.nodes[name];

        if (this.selectedNode === name) {
            this.selectedNode = null;
        }

        this.layer.draw();
    },

    removeLink(linkKey) {
        const link = this.links[linkKey];
        if (!link) return;

        link.line.destroy();
        link.delayLabel.destroy();
        link.hitLine.destroy();

        const groupA = this.nodes[link.nodeA];
        const groupB = this.nodes[link.nodeB];
        if (groupA && groupA.links) {
            groupA.links = groupA.links.filter(k => k !== linkKey);
        }
        if (groupB && groupB.links) {
            groupB.links = groupB.links.filter(k => k !== linkKey);
        }

        delete this.links[linkKey];
        this.layer.draw();
    },

    zoomIn() {
        this.scale = Math.min(this.scale + 0.1, 3);
        this._applyZoom();
    },

    zoomOut() {
        this.scale = Math.max(this.scale - 0.1, 0.3);
        this._applyZoom();
    },

    zoomReset() {
        this.scale = 1;
        this._applyZoom();
    },

    _applyZoom() {
        this.stage.scale({ x: this.scale, y: this.scale });
        this.stage.batchDraw();
    },
};
