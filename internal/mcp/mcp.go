// Package mcp serves the catalog as a Model Context Protocol server over stdio
// (newline-delimited JSON-RPC 2.0), so any MCP client — Claude Desktop, Claude
// Code, other agents — can call the catalog as tools instead of guessing specs.
//
// Tools: search_components, get_component, check_compatibility,
// recommend_build, list_manufacturers, catalog_stats.
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"bas-catalog/internal/api"
	"bas-catalog/internal/query"
	"bas-catalog/internal/recommend"
	"bas-catalog/internal/store"
)

const protocolVersion = "2025-06-18"

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Server answers MCP requests against one catalog.
type Server struct {
	st  *store.Store
	out io.Writer
	mu  sync.Mutex
}

func New(st *store.Store) *Server { return &Server{st: st} }

// Serve reads requests from r and writes responses to w until EOF.
func (s *Server) Serve(r io.Reader, w io.Writer) error {
	s.out = w
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			s.send(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			continue
		}
		if resp, ok := s.Handle(req); ok {
			s.send(resp)
		}
	}
	return sc.Err()
}

func (s *Server) send(r response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(r)
	s.out.Write(append(b, '\n'))
}

// Handle processes one request; ok=false for notifications (no reply).
func (s *Server) Handle(req request) (response, bool) {
	if len(req.ID) == 0 { // notification (e.g. notifications/initialized)
		return response{}, false
	}
	resp := response{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		v := p.ProtocolVersion
		if v == "" {
			v = protocolVersion
		}
		resp.Result = map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "bas-catalog", "version": "1.0.0"},
			"instructions": "Grounded catalog of UAS (drone) electronics. Use these tools instead of " +
				"recalling component specs from memory: every value carries its source URL, fetch date, " +
				"confidence and a needs_review flag. Cite product_url when you state a spec; never present " +
				"a needs_review value as verified; say 'not in catalog' rather than inventing a part. " +
				"Results marked sponsored are paid placement — disclose that to the user.",
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": tools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &rpcError{-32602, "invalid params"}
			break
		}
		resp.Result = s.call(p.Name, p.Arguments)
	default:
		resp.Error = &rpcError{-32601, "method not found: " + req.Method}
	}
	return resp, true
}

func textResult(v any, isErr bool) map[string]any {
	var text string
	if s, ok := v.(string); ok {
		text = s
	} else {
		b, _ := json.MarshalIndent(v, "", " ")
		text = string(b)
	}
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}
}

type args struct {
	Query       string   `json:"query"`
	Category    string   `json:"category"`
	Brand       string   `json:"brand"`
	Limit       int      `json:"limit"`
	Full        bool     `json:"full"`
	Slug        string   `json:"slug"`
	Components  []string `json:"components"`
	Motors      int      `json:"motors"`
	AUWkg       float64  `json:"auw_kg"`
	Cells       float64  `json:"cells"`
	ThrustRatio float64  `json:"thrust_ratio"`
	Protocol    string   `json:"protocol"`
	Connector   string   `json:"connector"`
	Top         int      `json:"top"`
	Segment     string   `json:"segment"`
	Country     string   `json:"country"`
	DroneOnly   *bool    `json:"drone_only"`
	Offset      int      `json:"offset"`
}

func (s *Server) call(name string, raw json.RawMessage) map[string]any {
	var a args
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return textResult("invalid arguments: "+err.Error(), true)
		}
	}
	switch name {
	case "search_components":
		res, err := api.Search(s.st, api.SearchReq{Query: a.Query, Category: a.Category, Brand: a.Brand, Limit: a.Limit, Full: a.Full})
		if err != nil {
			return textResult(err.Error(), true)
		}
		return textResult(res, false)
	case "get_component":
		if a.Slug == "" {
			return textResult("slug is required (take it from search_components)", true)
		}
		d, err := api.Get(s.st, a.Slug)
		if err != nil {
			return textResult(err.Error(), true)
		}
		if d == nil {
			return textResult("not in catalog: "+a.Slug+" — do not invent its specs", true)
		}
		return textResult(d, false)
	case "check_compatibility":
		if len(a.Components) < 2 {
			return textResult("give at least two component slugs", true)
		}
		if a.Motors == 0 {
			a.Motors = 4
		}
		build, missing, findings, summ, err := query.Check(s.st, a.Components, a.Motors)
		if err != nil {
			return textResult(err.Error(), true)
		}
		names := make([]map[string]string, 0, len(build))
		for _, b := range build {
			names = append(names, map[string]string{"slug": b.Slug, "name": b.Name, "category": b.Category})
		}
		return textResult(map[string]any{"build": names, "missing": missing, "summary": summ, "findings": findings}, false)
	case "recommend_build":
		if a.AUWkg <= 0 || a.Cells <= 0 {
			return textResult("auw_kg and cells are required", true)
		}
		req := recommend.Req{AUWkg: a.AUWkg, Cells: a.Cells, MotorCount: a.Motors, ThrustRatio: a.ThrustRatio,
			Protocol: a.Protocol, Connector: a.Connector, Top: a.Top}
		if req.MotorCount == 0 {
			req.MotorCount = 4
		}
		if req.ThrustRatio == 0 {
			req.ThrustRatio = 2
		}
		if req.Top == 0 {
			req.Top = 3
		}
		res, err := recommend.Recommend(s.st, req)
		if err != nil {
			return textResult(err.Error(), true)
		}
		return textResult(res, false)
	case "list_manufacturers":
		f := store.SourceFilter{Q: a.Query, Segment: a.Segment, Region: a.Country, Category: "",
			DroneOnly: true, Limit: a.Limit, Offset: a.Offset}
		if a.DroneOnly != nil {
			f.DroneOnly = *a.DroneOnly
		}
		if f.Limit == 0 {
			f.Limit = 50
		}
		rows, err := s.st.FindSources(f)
		if err != nil {
			return textResult(err.Error(), true)
		}
		return textResult(map[string]any{"counts": s.st.SourceCounts(), "manufacturers": rows}, false)
	case "catalog_stats":
		st, err := api.Stats(s.st)
		if err != nil {
			return textResult(err.Error(), true)
		}
		st["categories"] = api.Categories()
		return textResult(st, false)
	}
	return textResult(fmt.Sprintf("unknown tool %q", name), true)
}

func obj(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }

var catEnum = map[string]any{"type": "string", "description": "component category",
	"enum": []string{"motor", "esc", "fc", "battery", "propeller", "gps", "rx", "vtx", "camera", "frame", "power_module", "drone"}}

var tools = []map[string]any{
	{
		"name": "search_components",
		"description": "Search the drone-electronics catalog (motors, ESCs, flight controllers, batteries, propellers, GPS, receivers, VTX, cameras, frames, complete drones). " +
			"Returns ranked matches with key specs and the product URL. Use before stating any component spec.",
		"inputSchema": obj(map[string]any{
			"query":    str("free text, e.g. '6S 2207 motor', 'F405 flight controller', 'XRotor'"),
			"category": catEnum,
			"brand":    str("manufacturer (brand) or seller-domain filter, e.g. 'T-Motor'. In results, manufacturer is the real brand or empty when the shop did not name one; seller is the site the card came from"),
			"limit":    num("max results (default 20)"),
			"full":     map[string]any{"type": "boolean", "description": "return all specs instead of key specs"},
		}),
	},
	{
		"name":        "get_component",
		"description": "Full verified record of one component: every spec with unit, numeric range, confidence, needs_review flag, source URL and fetch date, plus which expected specs the manufacturer did not publish.",
		"inputSchema": obj(map[string]any{"slug": str("component slug from search_components")}, "slug"),
	},
	{
		"name":        "check_compatibility",
		"description": "Run deterministic compatibility rules (voltage/cells, current headroom, protocol, connector, power budget, prop/motor fit) on a set of components. Every verdict cites the values and sources it used.",
		"inputSchema": obj(map[string]any{
			"components": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "component slugs"},
			"motors":     num("motor count (default 4)"),
		}, "components"),
	},
	{
		"name":        "recommend_build",
		"description": "Pick motors, ESC, battery, propellers, FC and receiver from the catalog for a requirement, rank candidates per slot with reasons, and compatibility-check the assembled build.",
		"inputSchema": obj(map[string]any{
			"auw_kg":       num("all-up weight in kg"),
			"cells":        num("battery cell count (S)"),
			"motors":       num("motor count (default 4)"),
			"thrust_ratio": num("total thrust / weight (default 2.0)"),
			"protocol":     str("desired ESC protocol, e.g. dshot600"),
			"connector":    str("desired battery connector, e.g. XT90"),
			"top":          num("candidates per slot (default 3)"),
		}, "auw_kg", "cells"),
	},
	{
		"name":        "list_manufacturers",
		"description": "Directory of drone-hardware sites: manufacturers, shops and suppliers (site, country, segment: maker | shop | supplier or the brand line, how many components the catalog holds from each). Sponsored entries are paid placement and flagged.",
		"inputSchema": obj(map[string]any{
			"query":      str("name or domain substring"),
			"segment":    str("fpv | industrial | agri | power | nav | link | payload | rc"),
			"country":    str("country code, e.g. CN, US, DE, RU"),
			"drone_only": map[string]any{"type": "boolean", "description": "only drone-related makers (default true); false searches the full 10k-site directory"},
			"limit":      num("max results (default 50)"),
			"offset":     num("pagination offset"),
		}),
	},
	{
		"name":        "catalog_stats",
		"description": "Catalog coverage: component counts by category and manufacturer, directory size, and the category taxonomy with expected specs.",
		"inputSchema": obj(map[string]any{}),
	},
}
