package web

import (
	"encoding/json"
	"fmt"
	"magi/core"
	"magi/event"
	"magi/layer2"
	"magi/layer3"
	"magi/layer7"
	"magi/utils"
	"net/http"
	"strconv"
	"strings"
)

// ─── Response helpers ───────────────────────────────────────────────────────

func jsonResponse(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}

func errorResponse(w http.ResponseWriter, status int, msg string) {
	jsonResponse(w, status, map[string]string{"error": msg})
}

func enableCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

// ─── APIServer ──────────────────────────────────────────────────────────────

type APIServer struct {
	sim *core.Simulator
	bus *event.Bus
	ts  *TopologyState
}

func NewAPIServer(sim *core.Simulator, bus *event.Bus, ts *TopologyState) *APIServer {
	return &APIServer{sim: sim, bus: bus, ts: ts}
}

func (api *APIServer) RegisterRoutes() {
	http.HandleFunc("/api/topology", api.handleTopology)
	http.HandleFunc("/api/nodes", api.handleNodes)
	http.HandleFunc("/api/topology/create", api.handleCreate)
	http.HandleFunc("/api/topology/link", api.handleLink)
	http.HandleFunc("/api/topology/unlink", api.handleUnlink)
	http.HandleFunc("/api/topology/delete", api.handleDelete)
	http.HandleFunc("/api/topology/position", api.handlePosition)
	http.HandleFunc("/api/topology/load", api.handleLoad)
	http.HandleFunc("/api/topology/save", api.handleSave)
	http.HandleFunc("/api/topology/link-delay", api.handleLinkDelay)
	http.HandleFunc("/api/command", api.handleCommand)
}

// ─── GET /api/topology ──────────────────────────────────────────────────────

func (api *APIServer) handleTopology(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodGet {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	nodes := api.sim.AllNodes()
	links := api.sim.AllPendingLinks()

	type routerInterfaceInfo struct {
		Name    string `json:"name"`
		IP      string `json:"ip"`
		Netmask string `json:"netmask"`
	}

	type routerRouteInfo struct {
		Destination string `json:"destination"`
		Gateway     string `json:"gateway"`
		Interface   string `json:"interface"`
	}

	type nodeInfo struct {
		Name       string                `json:"name"`
		Type       string                `json:"type"`
		Meta       map[string]string     `json:"meta"`
		Position   *NodePosition         `json:"position,omitempty"`
		Interfaces []routerInterfaceInfo `json:"interfaces,omitempty"`
		Routes     []routerRouteInfo     `json:"routes,omitempty"`
	}

	type linkInfo struct {
		EndpointA string `json:"endpoint_a"`
		EndpointB string `json:"endpoint_b"`
		DelayMs   int    `json:"delay_ms"`
	}

	resp := struct {
		Nodes []nodeInfo `json:"nodes"`
		Links []linkInfo `json:"links"`
	}{
		Nodes: make([]nodeInfo, 0, len(nodes)),
		Links: make([]linkInfo, 0, len(links)),
	}

	for _, n := range nodes {
		ni := nodeInfo{
			Name: n.GetName(),
			Type: string(n.GetType()),
			Meta: n.GetMeta(),
		}
		if pos, ok := api.ts.GetPosition(n.GetName()); ok {
			ni.Position = &pos
		}
		if r, ok := n.(*layer3.Router); ok {
			base := r.Base()
			ni.Interfaces = make([]routerInterfaceInfo, 0, len(base.Interfaces))
			for port, iface := range base.Interfaces {
				ni.Interfaces = append(ni.Interfaces, routerInterfaceInfo{
					Name:    fmt.Sprintf("port %d", port),
					IP:      iface.IPAddress,
					Netmask: iface.SubnetMask,
				})
			}
			ni.Routes = make([]routerRouteInfo, 0, len(r.RoutingTable))
			for _, entry := range r.RoutingTable {
				ni.Routes = append(ni.Routes, routerRouteInfo{
					Destination: entry.DestNetwork,
					Gateway:     entry.NextHopIP,
					Interface:   fmt.Sprintf("port %d", entry.OutInterface),
				})
			}
		}
		resp.Nodes = append(resp.Nodes, ni)
	}

	for _, l := range links {
		resp.Links = append(resp.Links, linkInfo{
			EndpointA: l.EndpointA,
			EndpointB: l.EndpointB,
			DelayMs:   l.DelayMs,
		})
	}

	jsonResponse(w, http.StatusOK, resp)
}

// ─── GET /api/nodes ───────────────────────────────────────────────────────

func (api *APIServer) handleNodes(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodGet {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	names := api.sim.NodeNames()
	jsonResponse(w, http.StatusOK, map[string]interface{}{"nodes": names})
}

// ─── POST /api/topology/create ────────────────────────────────────────────

func (api *APIServer) handleCreate(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		Type    string `json:"type"`
		Name    string `json:"name"`
		IP      string `json:"ip,omitempty"`
		Gateway string `json:"gateway,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if req.Name == "" {
		errorResponse(w, http.StatusBadRequest, "name is required")
		return
	}
	if _, exists := api.sim.GetNode(req.Name); exists {
		errorResponse(w, http.StatusConflict, fmt.Sprintf("node '%s' already exists", req.Name))
		return
	}

	var node core.Node
	switch strings.ToLower(req.Type) {
	case string(core.NodeTypeHost):
		ip := req.IP
		if ip == "" {
			ip = "0.0.0.0/24"
		}
		node = layer3.NewHost(req.Name, ip, req.Gateway, api.bus)
		layer7.RegisterHostCommands(node.(*layer3.Host))
	case string(core.NodeTypeRouter):
		node = layer3.NewRouter(req.Name, api.bus)
	case string(core.NodeTypeSwitch):
		node = layer2.NewSwitch(req.Name, api.bus)
	default:
		errorResponse(w, http.StatusBadRequest, fmt.Sprintf("unknown type '%s'", req.Type))
		return
	}

	api.sim.AddNode(node)
	go node.Run()

	api.publishTopologyChange("create", req.Name, req.Type)

	jsonResponse(w, http.StatusCreated, map[string]string{
		"status": "created",
		"name":   req.Name,
		"type":   req.Type,
	})
}

// ─── POST /api/topology/link ──────────────────────────────────────────────

func (api *APIServer) handleLink(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		EndpointA string `json:"endpoint_a"`
		EndpointB string `json:"endpoint_b"`
		Delay     int    `json:"delay,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if req.EndpointA == "" || req.EndpointB == "" {
		errorResponse(w, http.StatusBadRequest, "both endpoints are required")
		return
	}

	nodeNameA, portA := parseEndpoint(req.EndpointA)
	nodeNameB, portB := parseEndpoint(req.EndpointB)

	nodeA, okA := api.sim.GetNode(nodeNameA)
	if !okA {
		errorResponse(w, http.StatusNotFound, fmt.Sprintf("node '%s' not found", nodeNameA))
		return
	}
	nodeB, okB := api.sim.GetNode(nodeNameB)
	if !okB {
		errorResponse(w, http.StatusNotFound, fmt.Sprintf("node '%s' not found", nodeNameB))
		return
	}

	if api.sim.GetLink(req.EndpointA, req.EndpointB) != nil {
		errorResponse(w, http.StatusConflict, "link already exists")
		return
	}

	ifaceA := getOrCreateInterface(nodeA, portA)
	ifaceB := getOrCreateInterface(nodeB, portB)
	link := core.NewLink(ifaceA, ifaceB, req.Delay)

	api.sim.AddLink(req.EndpointA, req.EndpointB, link)
	api.sim.AddPendingLink(core.PendingLink{EndpointA: req.EndpointA, EndpointB: req.EndpointB, DelayMs: req.Delay})

	api.publishTopologyChange("link", req.EndpointA, req.EndpointB)

	jsonResponse(w, http.StatusOK, map[string]string{
		"status":     "linked",
		"endpoint_a": req.EndpointA,
		"endpoint_b": req.EndpointB,
	})
}

// ─── POST /api/topology/unlink ────────────────────────────────────────────

func (api *APIServer) handleUnlink(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		EndpointA string `json:"endpoint_a"`
		EndpointB string `json:"endpoint_b"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	realRemoved := api.sim.RemoveLink(req.EndpointA, req.EndpointB)
	pendingRemoved := api.sim.RemovePendingLink(req.EndpointA, req.EndpointB)

	if !realRemoved && !pendingRemoved {
		errorResponse(w, http.StatusNotFound, "link not found")
		return
	}

	api.publishTopologyChange("unlink", req.EndpointA, req.EndpointB)

	jsonResponse(w, http.StatusOK, map[string]string{
		"status":     "unlinked",
		"endpoint_a": req.EndpointA,
		"endpoint_b": req.EndpointB,
	})
}

// ─── POST /api/topology/delete ────────────────────────────────────────────

func (api *APIServer) handleDelete(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if req.Name == "" {
		errorResponse(w, http.StatusBadRequest, "name is required")
		return
	}

	node, ok := api.sim.GetNode(req.Name)
	if !ok {
		errorResponse(w, http.StatusNotFound, fmt.Sprintf("node '%s' not found", req.Name))
		return
	}

	// Remove any links connected to this node first
	for _, pl := range api.sim.AllPendingLinks() {
		nodeNameA, _ := parseEndpoint(pl.EndpointA)
		nodeNameB, _ := parseEndpoint(pl.EndpointB)
		if nodeNameA == req.Name || nodeNameB == req.Name {
			api.sim.RemoveLink(pl.EndpointA, pl.EndpointB)
			api.sim.RemovePendingLink(pl.EndpointA, pl.EndpointB)
		}
	}

	api.sim.RemoveNode(req.Name)
	api.ts.RemovePosition(req.Name)

	// Signal the node to stop if it has a StopChan
	if base, ok := node.(*core.NodeBase); ok {
		close(base.StopChan)
	} else if bg, ok2 := node.(interface{ Base() *core.NodeBase }); ok2 {
		close(bg.Base().StopChan)
	}

	api.publishTopologyChange("delete", req.Name, string(node.GetType()))

	jsonResponse(w, http.StatusOK, map[string]string{
		"status": "deleted",
		"name":   req.Name,
	})
}

// ─── POST /api/command ────────────────────────────────────────────────────

func (api *APIServer) handleCommand(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		Node    string `json:"node"`
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if req.Node == "" || req.Command == "" {
		errorResponse(w, http.StatusBadRequest, "node and command are required")
		return
	}

	node, ok := api.sim.GetNode(req.Node)
	if !ok {
		errorResponse(w, http.StatusNotFound, fmt.Sprintf("node '%s' not found", req.Node))
		return
	}

	result := node.SendCommand(req.Command)

	jsonResponse(w, http.StatusOK, map[string]string{
		"node":   req.Node,
		"output": result,
	})
}

// ─── POST /api/topology/position ──────────────────────────────────────────

func (api *APIServer) handlePosition(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		Name string  `json:"name"`
		X    float64 `json:"x"`
		Y    float64 `json:"y"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if req.Name == "" {
		errorResponse(w, http.StatusBadRequest, "name is required")
		return
	}

	api.ts.SetPosition(req.Name, req.X, req.Y)

	jsonResponse(w, http.StatusOK, map[string]string{
		"status": "position_updated",
		"name":   req.Name,
	})
}

// ─── POST /api/topology/load ──────────────────────────────────────────────

func (api *APIServer) handleLoad(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		Filename string `json:"filename"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.Filename == "" {
		errorResponse(w, http.StatusBadRequest, "filename is required")
		return
	}

	// Clear current nodes and links first to avoid duplicates/leftovers
	api.sim.Clear()

	// Load new topology
	if err := utils.LoadTopology(req.Filename, api.sim); err != nil {
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Register commands for host nodes
	for _, n := range api.sim.AllNodes() {
		if h, ok := n.(*layer3.Host); ok {
			layer7.RegisterHostCommands(h)
		}
	}

	// Spawn goroutines for newly loaded nodes
	for _, node := range api.sim.AllNodes() {
		go node.Run()
	}

	api.publishTopologyChange("load", req.Filename, "topology")
	jsonResponse(w, http.StatusOK, map[string]string{"status": "loaded", "file": req.Filename})
}

// ─── POST /api/topology/save ──────────────────────────────────────────────

func (api *APIServer) handleSave(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		Filename string `json:"filename"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.Filename == "" {
		errorResponse(w, http.StatusBadRequest, "filename is required")
		return
	}

	if err := utils.SaveTopology(req.Filename, api.sim); err != nil {
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	jsonResponse(w, http.StatusOK, map[string]string{"status": "saved", "file": req.Filename})
}


// ─── Helpers ──────────────────────────────────────────────────────────────

// parseEndpoint splits "NodeName:Port" → (nodeName, port). Default port = 1.
func parseEndpoint(ep string) (string, int) {
	parts := strings.SplitN(ep, ":", 2)
	if len(parts) == 1 {
		return parts[0], 1
	}
	port, err := strconv.Atoi(parts[1])
	if err != nil {
		return parts[0], 1
	}
	return parts[0], port
}

// getOrCreateInterface gets or creates an Interface on the given port of a node.
func getOrCreateInterface(node core.Node, port int) *core.Interface {
	var base *core.NodeBase
	if nb, ok := node.(*core.NodeBase); ok {
		base = nb
	} else if bg, ok := node.(interface{ Base() *core.NodeBase }); ok {
		base = bg.Base()
	}
	if base == nil {
		return core.NewInterface(node, port)
	}
	if iface, exists := base.Interfaces[port]; exists {
		return iface
	}
	iface := core.NewInterface(node, port)
	base.AddInterface(port, iface)
	return iface
}

// publishTopologyChange emits a TOPOLOGY_CHANGE event on the bus.
func (api *APIServer) publishTopologyChange(action, target, detail string) {
	if api.bus == nil {
		return
	}
	api.bus.Publish(event.SimEvent{
		Type:    "TOPOLOGY_CHANGE",
		From:    "API",
		To:      target,
		Layer:   0,
		Summary: fmt.Sprintf("[API] Topology %s: %s (%s)", action, target, detail),
	})
}

func (api *APIServer) handleLinkDelay(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		EndpointA string `json:"endpoint_a"`
		EndpointB string `json:"endpoint_b"`
		Delay     int    `json:"delay"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if req.EndpointA == "" || req.EndpointB == "" {
		errorResponse(w, http.StatusBadRequest, "both endpoints are required")
		return
	}

	link := api.sim.GetLink(req.EndpointA, req.EndpointB)
	if link == nil {
		errorResponse(w, http.StatusNotFound, "link not found")
		return
	}
	link.DelayMs = req.Delay

	api.sim.RemovePendingLink(req.EndpointA, req.EndpointB)
	api.sim.AddPendingLink(core.PendingLink{
		EndpointA: req.EndpointA,
		EndpointB: req.EndpointB,
		DelayMs:   req.Delay,
	})

	api.publishTopologyChange("link-delay", req.EndpointA, req.EndpointB)
	jsonResponse(w, http.StatusOK, map[string]string{"status": "updated"})
}
