const api = {
    baseUrl: 'http://localhost:8080',

    async getTopology() {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology`);
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] getTopology failed:', error);
            throw error;
        }
    },

    async getNodes() {
        try {
            const response = await fetch(`${this.baseUrl}/api/nodes`);
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] getNodes failed:', error);
            throw error;
        }
    },

    async createNode(type, name, ip, gateway) {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology/create`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ type, name, ip, gateway })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] createNode failed:', error);
            throw error;
        }
    },

    async createLink(endpointA, endpointB, delay) {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology/link`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ endpoint_a: endpointA, endpoint_b: endpointB, delay })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] createLink failed:', error);
            throw error;
        }
    },

    async removeLink(endpointA, endpointB) {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology/unlink`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ endpoint_a: endpointA, endpoint_b: endpointB })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] removeLink failed:', error);
            throw error;
        }
    },

    async deleteNode(name) {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology/delete`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ name })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] deleteNode failed:', error);
            throw error;
        }
    },

    async savePosition(name, x, y) {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology/position`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ name, x, y })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] savePosition failed:', error);
            throw error;
        }
    },

    async loadTopology(filename) {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology/load`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ filename })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] loadTopology failed:', error);
            throw error;
        }
    },

    async saveTopology(filename) {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology/save`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ filename })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] saveTopology failed:', error);
            throw error;
        }
    },

    async updateLinkDelay(endpointA, endpointB, delay) {
        try {
            const response = await fetch(`${this.baseUrl}/api/topology/link-delay`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ endpoint_a: endpointA, endpoint_b: endpointB, delay })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] updateLinkDelay failed:', error);
            throw error;
        }
    },

    async sendCommand(target, command) {
        try {
            const response = await fetch(`${this.baseUrl}/api/command`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ node: target, command })
            });
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return await response.json();
        } catch (error) {
            console.error('[API] sendCommand failed:', error);
            throw error;
        }
    }
};
