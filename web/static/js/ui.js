const ui = {
    currentTool: 'select',
    linkSource: null,
    events: [],

    init() {
        TopologyRenderer.init('stage');
        PacketAnimator.init(TopologyRenderer.stage);

        api.getTopology().then(topology => this.loadTopology(topology)).catch(err => {
            console.error('[UI] Failed to load initial topology:', err);
        });

        WSClient.connect();

        this.setupToolbar();
        this.setupSidebarTabs();
        this.setupStageInteractions();

        this.statusInterval = setInterval(() => this.updateStatusBar(), 5000);

        window.addEventListener('click', () => {
            this.hideContextMenu();
        });

        // Bind custom modal event listeners
        const closeBtn = document.getElementById('modal-close-btn');
        if (closeBtn) {
            closeBtn.addEventListener('click', () => this.hideOutputModal());
        }
        const modal = document.getElementById('output-modal');
        if (modal) {
            modal.addEventListener('click', (e) => {
                if (e.target === modal) {
                    this.hideOutputModal();
                }
            });
        }

        // Keyboard shortcuts
        window.addEventListener('keydown', (e) => {
            if (document.activeElement.tagName === 'INPUT' || document.activeElement.tagName === 'TEXTAREA') {
                return;
            }
            if (e.key === 'Delete' || e.key === 'Backspace') {
                if (TopologyRenderer.selectedNode) {
                    this.deleteNode(TopologyRenderer.selectedNode);
                }
            } else if (e.key.toLowerCase() === 'v') {
                this.setTool('select');
            } else if (e.key.toLowerCase() === 'l') {
                this.setTool('link');
            } else if (e.key.toLowerCase() === 'd') {
                this.setTool('delete');
            }
        });
    },

    loadTopology(topology) {
        const nodes = topology.nodes || (Array.isArray(topology) ? topology : []);
        const links = topology.links || [];

        // Clear existing
        Object.keys(TopologyRenderer.links).forEach(key => TopologyRenderer.removeLink(key));
        Object.keys(TopologyRenderer.nodes).forEach(name => TopologyRenderer.removeNode(name));
        TopologyRenderer.ipToNode = {};

        // Add nodes
        nodes.forEach(node => TopologyRenderer.addNode(node));

        // Add links
        links.forEach(link => TopologyRenderer.addLink(link));

        // Update sidebar
        this.updateNodeList(nodes);
        this.updateLinkList(links);

        // Update status bar counts
        document.getElementById('node-count').textContent = nodes.length;
        document.getElementById('link-count').textContent = links.length;
    },

    setupToolbar() {
        const toolbar = document.getElementById('toolbar');
        if (!toolbar) return;

        toolbar.addEventListener('click', (e) => {
            const btn = e.target.closest('.tool-btn');
            if (!btn) return;

            const tool = btn.dataset.tool;
            const action = btn.dataset.action;

            if (tool) {
                this.setTool(tool);
            } else if (action) {
                switch (action) {
                    case 'add-host':
                    case 'add-router':
                    case 'add-switch':
                        this.addNode(action.replace('add-', ''));
                        break;
                    case 'zoom-in':
                        TopologyRenderer.zoomIn();
                        break;
                    case 'zoom-out':
                        TopologyRenderer.zoomOut();
                        break;
                    case 'fit-view':
                        TopologyRenderer.zoomReset();
                        break;
                    case 'save':
                        const fname = prompt('Save as filename:', 'topology.json');
                        if (fname) {
                            api.saveTopology(fname).then(() => {
                                this.showOutputModal('Save Topology', `Topology saved successfully to ${fname}`);
                            }).catch(err => {
                                this.showOutputModal('Save Failed', 'Save failed: ' + err.message);
                            });
                        }
                        break;
                    case 'load': {
                        const file = prompt('Load topology file:', 'topology.json');
                        if (!file) break;
                        api.loadTopology(file)
                            .then(() => {
                                this.showToast('✅ Loaded', `Topology loaded from ${file}`);
                            })
                            .catch(err => {
                                this.showToast('❌ Load Failed', err.message);
                            });
                        break;
                    }
                    case 'replay':
                        this.replayLastCapture();
                        break;
                }
            }
        });
    },

    setTool(tool) {
        this.currentTool = tool;
        this.linkSource = null;

        document.querySelectorAll('.tool-btn[data-tool]').forEach(btn => {
            btn.classList.toggle('active', btn.dataset.tool === tool);
        });
    },

    addNode(type) {
        const name = prompt(`Enter ${type} name:`);
        if (!name) return;

        api.createNode(type, name).catch(err => {
            console.error('[UI] Failed to create node:', err);
            this.showOutputModal('Error', 'Failed to create node: ' + err.message);
        });
    },

    setupSidebarTabs() {
        const tabs = document.querySelectorAll('.sidebar-tab');
        tabs.forEach(tab => {
            tab.addEventListener('click', () => {
                tabs.forEach(t => t.classList.remove('active'));
                tab.classList.add('active');

                const panelId = tab.dataset.panel;
                document.querySelectorAll('.sidebar-panel').forEach(panel => {
                    panel.classList.toggle('active', panel.id === `panel-${panelId}`);
                });
            });
        });
    },

    setupStageInteractions() {
        TopologyRenderer.stage.on('click', (e) => {
            if (e.target === TopologyRenderer.stage) {
                TopologyRenderer.deselectNode();
                this.clearProperties();
            }
        });
    },

    updateNodeList(nodes) {
        const list = document.getElementById('node-list');
        if (!list) return;
        list.innerHTML = '';

        nodes.forEach(node => {
            let icon;
            switch (node.type) {
                case 'host':
                    icon = '💻';
                    break;
                case 'router':
                    icon = '🔄';
                    break;
                case 'switch':
                    icon = '🔀';
                    break;
                default:
                    icon = '❓';
            }

            const item = document.createElement('div');
            item.className = 'node-item';
            item.innerHTML = `<span class="node-icon">${icon}</span><span class="node-name">${node.name}</span><span class="node-type">${node.type}</span>`;
            item.addEventListener('click', () => {
                TopologyRenderer.selectNode(node.name);
            });

            list.appendChild(item);
        });
    },

    updateLinkList(links) {
        const list = document.getElementById('link-list');
        if (!list) return;
        list.innerHTML = '';

        links.forEach(link => {
            const epA = link.endpoint_a || link.endpointA || link.nodeA;
            const epB = link.endpoint_b || link.endpointB || link.nodeB;
            const item = document.createElement('div');
            item.className = 'link-item';
            item.textContent = `${epA} ↔ ${epB}`;
            item.addEventListener('click', () => {
                // Optional: highlight link
            });
            list.appendChild(item);
        });
    },

    addEvent(event) {
        const log = document.getElementById('event-log');
        if (!log) return;

        const time = new Date().toLocaleTimeString();
        const summary = event.summary || event.message || JSON.stringify(event);

        const layerColorMap = {
            2: '#00d9a5',  // L2 teal
            3: '#4a9eff',  // L3 blue
            4: '#a855f7',  // L4 purple
            7: '#f59e0b',  // L7 amber
            0: '#888888',  // system/topology
        };
        const color = layerColorMap[event.layer] || '#888888';

        const item = document.createElement('div');
        item.className = 'event-item';
        item.style.borderLeft = `3px solid ${color}`;
        item.innerHTML = `<span class="event-time">${time}</span> <span class="event-summary">${summary}</span>`;

        log.prepend(item);
        this.events.push(item);

        if (this.events.length > 100) {
            const old = this.events.shift();
            if (old && old.parentNode) {
                old.parentNode.removeChild(old);
            }
        }
    },

    updateProperties(nodeData) {
        const content = document.getElementById('properties-content');
        if (!content || !nodeData) return;

        let html = `
            <div class="prop-section">
                <div class="prop-label">Name</div>
                <div class="prop-value">${nodeData.name}</div>
            </div>
            <div class="prop-section">
                <div class="prop-label">Type</div>
                <div class="prop-value">${nodeData.type}</div>
            </div>
        `;

        if (nodeData.type === 'host') {
            const ipVal = nodeData.ip || (nodeData.meta && nodeData.meta.ip_address) || 'N/A';
            const gwVal = nodeData.gateway || (nodeData.meta && nodeData.meta.default_gateway) || 'N/A';
            html += `
                <div class="prop-section">
                    <div class="prop-label">IP Address</div>
                    <div class="prop-value">${ipVal}</div>
                </div>
                <div class="prop-section">
                    <div class="prop-label">Gateway</div>
                    <div class="prop-value">${gwVal}</div>
                </div>
            `;
        } else if (nodeData.type === 'router') {
            html += `<div class="prop-section"><div class="prop-label">Interfaces</div>`;
            if (nodeData.interfaces && nodeData.interfaces.length > 0) {
                html += `<table class="prop-table"><thead><tr><th>Name</th><th>IP</th><th>Netmask</th></tr></thead><tbody>`;
                nodeData.interfaces.forEach(iface => {
                    html += `<tr><td>${iface.name || ''}</td><td>${iface.ip || ''}</td><td>${iface.netmask || ''}</td></tr>`;
                });
                html += `</tbody></table>`;
            } else {
                html += `<div class="prop-value">No interfaces</div>`;
            }
            html += `</div>`;

            html += `<div class="prop-section"><div class="prop-label">Routes</div>`;
            if (nodeData.routes && nodeData.routes.length > 0) {
                html += `<table class="prop-table"><thead><tr><th>Destination</th><th>Gateway</th><th>Interface</th></tr></thead><tbody>`;
                nodeData.routes.forEach(route => {
                    html += `<tr><td>${route.destination || ''}</td><td>${route.gateway || ''}</td><td>${route.interface || ''}</td></tr>`;
                });
                html += `</tbody></table>`;
            } else {
                html += `<div class="prop-value">No routes</div>`;
            }
            html += `</div>`;
        }

        if (nodeData.type === 'host') {
            html += `
                <div class="prop-actions">
                    <button class="action-btn" data-action="ping" data-name="${nodeData.name}">Ping</button>
                    <button class="action-btn" data-action="traceroute" data-name="${nodeData.name}">Traceroute</button>
                    <button class="action-btn" data-action="arp" data-name="${nodeData.name}">Show ARP Cache</button>
                </div>
            `;
        } else if (nodeData.type === 'router') {
            html += `
                <div class="prop-actions">
                    <button class="action-btn" data-action="routes" data-name="${nodeData.name}">Show Routes</button>
                    <button class="action-btn" data-action="arp" data-name="${nodeData.name}">Show ARP Cache</button>
                </div>
            `;
        } else if (nodeData.type === 'switch') {
            html += `
                <div class="prop-actions">
                    <button class="action-btn" data-action="mac" data-name="${nodeData.name}">Show MAC Table</button>
                </div>
            `;
        }

        content.innerHTML = html;

        content.querySelectorAll('.action-btn').forEach(btn => {
            btn.addEventListener('click', () => {
                const action = btn.dataset.action;
                const name = btn.dataset.name;
                if (action === 'ping') {
                    this.pingNode(name);
                } else if (action === 'traceroute') {
                    this.tracerouteNode(name);
                } else if (action === 'routes') {
                    this.showRoutes(name);
                } else if (action === 'arp') {
                    api.sendCommand(name, 'arp').then(result => {
                        this.showOutputModal(`ARP Cache - ${name}`, result.output || JSON.stringify(result));
                    }).catch(err => this.showOutputModal('Error', 'ARP failed: ' + err.message));
                } else if (action === 'mac') {
                    api.sendCommand(name, 'mac').then(result => {
                        this.showOutputModal(`MAC Address Table - ${name}`, result.output || JSON.stringify(result));
                    }).catch(err => this.showOutputModal('Error', 'MAC table failed: ' + err.message));
                }
            });
        });
    },

    clearProperties() {
        const content = document.getElementById('properties-content');
        if (!content) return;
        content.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">⊘</div>
                Select a node or link to view properties
            </div>
        `;
    },

    handleNodeClick(name) {
        if (this.currentTool === 'link') {
            if (!this.linkSource) {
                this.linkSource = name;
                this.showOutputModal('Link Nodes', `Selected "${name}" as source node. Now click another node to connect them.`);
            } else {
                const target = name;
                if (this.linkSource === target) {
                    this.showOutputModal('Error', "Cannot link a node to itself.");
                    this.linkSource = null;
                    return;
                }

                const portA = prompt(`Enter port number for source node "${this.linkSource}" (default: 1):`, "1");
                if (portA === null) {
                    this.linkSource = null;
                    return;
                }

                const portB = prompt(`Enter port number for target node "${target}" (default: 1):`, "1");
                if (portB === null) {
                    this.linkSource = null;
                    return;
                }

                const delayStr = prompt(`Enter link propagation delay in ms (default: 10):`, "10");
                if (delayStr === null) {
                    this.linkSource = null;
                    return;
                }
                const delay = parseInt(delayStr, 10) || 10;

                const epA = `${this.linkSource}:${portA}`;
                const epB = `${target}:${portB}`;

                api.createLink(epA, epB, delay).then(() => {
                    this.setTool('select');
                }).catch(err => {
                    console.error('[UI] Failed to create link:', err);
                    this.showOutputModal('Error', 'Failed to create link: ' + err.message);
                    this.linkSource = null;
                });
            }
        } else if (this.currentTool === 'delete') {
            this.deleteNode(name);
        } else {
            TopologyRenderer.selectNode(name);
        }
    },

    showContextMenu(e, type, data) {
        const menu = document.getElementById('context-menu');
        if (!menu) return;

        menu.innerHTML = '';

        if (type === 'node') {
            const nodeGroup = TopologyRenderer.nodes[data.name];
            const nodeType = nodeGroup ? nodeGroup.data.type : 'host';
            let menuHtml = '';
            if (nodeType === 'host') {
                menuHtml = `
                    <div class="context-menu-item" data-action="ping" data-name="${data.name}">Ping</div>
                    <div class="context-menu-item" data-action="traceroute" data-name="${data.name}">Traceroute</div>
                    <div class="context-menu-item" data-action="arp" data-name="${data.name}">Show ARP Cache</div>
                `;
            } else if (nodeType === 'router') {
                menuHtml = `
                    <div class="context-menu-item" data-action="routes" data-name="${data.name}">Show Routes</div>
                    <div class="context-menu-item" data-action="arp" data-name="${data.name}">Show ARP Cache</div>
                `;
            } else if (nodeType === 'switch') {
                menuHtml = `
                    <div class="context-menu-item" data-action="mac" data-name="${data.name}">Show MAC Table</div>
                `;
            }
            menuHtml += `
                <div class="context-menu-separator"></div>
                <div class="context-menu-item" data-action="delete" data-name="${data.name}">Delete</div>
            `;
            menu.innerHTML = menuHtml;
        } else if (type === 'link') {
            const epA = data.epA || data.key.split('|')[0];
            const epB = data.epB || data.key.split('|')[1];
            menu.innerHTML = `
                <div class="context-menu-item" data-action="configure-delay" data-epa="${epA}" data-epb="${epB}">Configure Delay</div>
                <div class="context-menu-separator"></div>
                <div class="context-menu-item" data-action="delete-link" data-epa="${epA}" data-epb="${epB}">Delete</div>
            `;
        }

        menu.style.display = 'block';
        menu.style.left = `${e.clientX || e.x || 0}px`;
        menu.style.top = `${e.clientY || e.y || 0}px`;

        menu.querySelectorAll('.context-menu-item').forEach(item => {
            item.addEventListener('click', (ev) => {
                ev.stopPropagation();
                const action = item.dataset.action;
                const name = item.dataset.name;
                const epA = item.dataset.epa;
                const epB = item.dataset.epb;

                switch (action) {
                    case 'ping':
                        this.pingNode(name);
                        break;
                    case 'traceroute':
                        this.tracerouteNode(name);
                        break;
                    case 'routes':
                        this.showRoutes(name);
                        break;
                    case 'arp':
                        api.sendCommand(name, 'arp').then(result => {
                            this.showOutputModal(`ARP Cache - ${name}`, result.output || JSON.stringify(result));
                        }).catch(err => this.showOutputModal('Error', 'ARP failed: ' + err.message));
                        break;
                    case 'mac':
                        api.sendCommand(name, 'mac').then(result => {
                            this.showOutputModal(`MAC Address Table - ${name}`, result.output || JSON.stringify(result));
                        }).catch(err => this.showOutputModal('Error', 'MAC table failed: ' + err.message));
                        break;
                    case 'delete':
                        this.deleteNode(name);
                        break;
                    case 'configure-delay': {
                        const currentLink = TopologyRenderer.links[
                            Object.keys(TopologyRenderer.links).find(k => {
                                const l = TopologyRenderer.links[k];
                                return (l.epA === epA && l.epB === epB) || (l.epA === epB && l.epB === epA);
                            })
                        ];
                        const currentDelay = currentLink?.delayLabel?.text()?.replace('ms','') || '10';
                        const newDelay = prompt(`Set propagation delay for link ${epA} ↔ ${epB} (ms):`, currentDelay);
                        if (newDelay === null) break;
                        const delayVal = parseInt(newDelay, 10);
                        if (isNaN(delayVal) || delayVal < 0) {
                            this.showToast('❌ Invalid delay', 'Must be a non-negative number');
                            break;
                        }
                        api.updateLinkDelay(epA, epB, delayVal).then(() => {
                            this.showToast('✅ Delay Updated', `${epA} ↔ ${epB} → ${delayVal}ms`);
                        }).catch(err => {
                            this.showToast('❌ Error', err.message);
                        });
                        break;
                    }
                    case 'delete-link':
                        this.removeLink(epA, epB);
                        break;
                }

                this.hideContextMenu();
            });
        });
    },

    showNodeMenu(name, x, y) {
        this.showContextMenu({ clientX: x, clientY: y }, 'node', { name });
    },

    showLinkMenu(key, x, y) {
        const linkData = TopologyRenderer.links[key] || {};
        const epA = linkData.epA || key.split('|')[0];
        const epB = linkData.epB || key.split('|')[1];
        this.showContextMenu({ clientX: x, clientY: y }, 'link', { key, epA, epB });
    },

    hideContextMenu() {
        const menu = document.getElementById('context-menu');
        if (menu) menu.style.display = 'none';
    },

    pingNode(name) {
        const target = prompt('Enter target IP:');
        if (!target) return;

        // Switch to Events tab so user sees live event log during ping
        const eventsTab = document.querySelector('[data-panel="events"]');
        if (eventsTab) eventsTab.click();

        WSClient.startCapture();

        api.sendCommand(name, `ping ${target}`).then(result => {
            WSClient.stopCapture();
            this.showToast(`📡 Ping ${target} from ${name}`, result.output || 'No output');
            const replayBtn = document.getElementById('btn-replay');
            if (replayBtn) replayBtn.style.display = 'inline-flex';
        }).catch(err => {
            WSClient.stopCapture();
            this.showToast('❌ Ping Failed', err.message);
        });
    },

    tracerouteNode(name) {
        const target = prompt('Enter target IP:');
        if (!target) return;

        const eventsTab = document.querySelector('[data-panel="events"]');
        if (eventsTab) eventsTab.click();

        WSClient.startCapture();

        api.sendCommand(name, `traceroute ${target}`).then(result => {
            WSClient.stopCapture();
            this.showToast(`🔍 Traceroute ${target} from ${name}`, result.output || 'No output');
            const replayBtn = document.getElementById('btn-replay');
            if (replayBtn) replayBtn.style.display = 'inline-flex';
        }).catch(err => {
            WSClient.stopCapture();
            this.showToast('❌ Traceroute Failed', err.message);
        });
    },

    showRoutes(name) {
        api.sendCommand(name, 'route').then(result => {
            this.showOutputModal(`Routing Table - ${name}`, result.output || JSON.stringify(result));
        }).catch(err => {
            console.error('[UI] Show routes failed:', err);
            this.showOutputModal('Error', 'Show routes failed: ' + err.message);
        });
    },

    deleteNode(name) {
        if (!confirm(`Delete node "${name}"?`)) return;

        api.deleteNode(name).catch(err => {
            console.error('[UI] Failed to delete node:', err);
            this.showOutputModal('Error', 'Failed to delete node: ' + err.message);
        });
    },

    removeLink(epA, epB) {
        if (!confirm(`Remove link between "${epA}" and "${epB}"?`)) return;

        api.removeLink(epA, epB).catch(err => {
            console.error('[UI] Failed to remove link:', err);
            this.showOutputModal('Error', 'Failed to remove link: ' + err.message);
        });
    },

    updateConnectionStatus(connected) {
        const indicator = document.getElementById('ws-indicator');
        const status = document.getElementById('ws-status');
        if (!indicator || !status) return;

        const isConnected = connected === true || connected === 'connected';
        indicator.className = `status-indicator ${isConnected ? 'connected' : 'disconnected'}`;
        status.textContent = isConnected ? 'Connected' : 'Disconnected';
    },

    updateStatusBar() {
        api.getTopology().then(topology => {
            const nodes = topology.nodes || (Array.isArray(topology) ? topology : []);
            const links = topology.links || [];
            document.getElementById('node-count').textContent = nodes.length;
            document.getElementById('link-count').textContent = links.length;
        }).catch(err => {
            console.error('[UI] Failed to update status bar:', err);
        });
    },

    showOutputModal(title, contentText) {
        const modal = document.getElementById('output-modal');
        const titleText = document.getElementById('modal-title-text');
        const bodyText = document.getElementById('modal-body-text');
        if (!modal || !titleText || !bodyText) {
            alert(contentText);
            return;
        }
        titleText.textContent = title;
        bodyText.textContent = contentText;
        modal.style.display = 'flex';
    },

    hideOutputModal() {
        const modal = document.getElementById('output-modal');
        if (modal) modal.style.display = 'none';
    },

    showToast(title, message, duration = 6000) {
        let container = document.getElementById('toast-container');
        if (!container) {
            container = document.createElement('div');
            container.id = 'toast-container';
            document.body.appendChild(container);
        }
        const toast = document.createElement('div');
        toast.className = 'toast-item';
        toast.innerHTML = `<div class="toast-title">${title}</div><div class="toast-body">${message}</div>`;
        container.appendChild(toast);
        setTimeout(() => {
            toast.style.opacity = '0';
            setTimeout(() => toast.remove(), 400);
        }, duration);
    },

    replayLastCapture() {
        const events = WSClient.capturedEvents;
        if (!events || events.length === 0) {
            this.showToast('Replay', 'No captured events to replay.');
            return;
        }
        events.forEach((evt, i) => {
            setTimeout(() => PacketAnimator.animatePacket(evt), i * 900);
        });
        this.showToast('▶ Replaying', `Replaying ${events.length} packet events...`, 3000);
    },
};

document.addEventListener('DOMContentLoaded', () => {
    ui.init();
});
