package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

var githubMcpMutatingVerbs = map[string]bool{
	"add": true, "approve": true, "archive": true, "assign": true, "cancel": true,
	"close": true, "create": true, "decline": true, "delete": true, "deploy": true,
	"dismiss": true, "dispatch": true, "edit": true, "enable": true, "fork": true,
	"label": true, "lock": true, "mark": true, "merge": true, "modify": true,
	"move": true, "patch": true, "pin": true, "push": true, "remove": true,
	"reopen": true, "replace": true, "request": true, "rerun": true, "resolve": true,
	"run": true, "set": true, "star": true, "submit": true, "transfer": true,
	"trigger": true, "unarchive": true, "unlabel": true, "unlock": true, "unpin": true,
	"unstar": true, "update": true, "upload": true, "write": true,
}

func githubMcpToolIsReadOnly(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, token := range strings.FieldsFunc(lower, func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
		if githubMcpMutatingVerbs[token] {
			return false
		}
	}
	return lower != ""
}

func rpcErrorResponse(w http.ResponseWriter, status int, id json.RawMessage, code int, message string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": message},
	})
}

// mcpHandler exposes the official GitHub MCP server through the Hub in
// read-only mode. Workers authenticate with the dedicated github_mcp_token;
// the Hub mints a read-only, repository-scoped App token and forwards the
// streamable HTTP request to GitHub with read-only/toolset headers.
func (s *githubAppService) mcpHandler(cfg config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected, err := readSecretFile(cfg.githubMcpTokenFile)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "GitHub MCP token is not configured")
			return
		}
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if !strings.HasPrefix(header, prefix) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(header, prefix))), []byte(expected)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid GitHub MCP token")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "unable to read MCP request")
			return
		}
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 && trimmed[0] == '[' {
			writeError(w, http.StatusBadRequest, "JSON-RPC batches are not supported")
			return
		}
		var rpc struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(trimmed, &rpc); err != nil {
			rpcErrorResponse(w, http.StatusBadRequest, nil, -32700, "parse error")
			return
		}
		if rpc.Method == "tools/call" {
			var params struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(rpc.Params, &params); err == nil && !githubMcpToolIsReadOnly(params.Name) {
				rpcErrorResponse(w, http.StatusOK, rpc.ID, -32001, "tool is not available in read-only mode: "+params.Name)
				return
			}
		}
		repos := make([]string, 0, len(s.store.ListRepos()))
		for _, repo := range s.store.ListRepos() {
			if repo.Slug != "app-template" {
				repos = append(repos, repo.FullName)
			}
		}
		token, err := s.readOnlyToken(r.Context(), repos)
		if err != nil {
			rpcErrorResponse(w, http.StatusServiceUnavailable, rpc.ID, -32000, "GitHub MCP token unavailable: "+err.Error())
			return
		}
		target := strings.TrimSpace(cfg.githubMcpURL)
		if target == "" {
			target = "https://api.githubcopilot.com/mcp/"
		}
		upstreamReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(body))
		if err != nil {
			rpcErrorResponse(w, http.StatusInternalServerError, rpc.ID, -32603, "unable to build upstream request")
			return
		}
		upstreamReq.Header.Set("Authorization", "Bearer "+token)
		upstreamReq.Header.Set("Content-Type", "application/json")
		accept := r.Header.Get("Accept")
		if accept == "" {
			accept = "application/json, text/event-stream"
		}
		upstreamReq.Header.Set("Accept", accept)
		upstreamReq.Header.Set("User-Agent", "ele-a-be-hub/"+version)
		upstreamReq.Header.Set("X-MCP-Readonly", "true")
		upstreamReq.Header.Set("X-MCP-Toolsets", "repos,pull_requests,actions,issues")
		for _, name := range []string{"Mcp-Session-Id", "MCP-Protocol-Version"} {
			if value := r.Header.Get(name); value != "" {
				upstreamReq.Header.Set(name, value)
			}
		}
		client := &http.Client{Timeout: 60 * time.Second}
		resp, err := client.Do(upstreamReq)
		if err != nil {
			rpcErrorResponse(w, http.StatusBadGateway, rpc.ID, -32000, "GitHub MCP upstream is unreachable")
			return
		}
		defer resp.Body.Close()
		for _, name := range []string{"Content-Type", "Mcp-Session-Id", "MCP-Protocol-Version", "Cache-Control"} {
			if value := resp.Header.Get(name); value != "" {
				w.Header().Set(name, value)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, io.LimitReader(resp.Body, 4<<20))
	}
}
