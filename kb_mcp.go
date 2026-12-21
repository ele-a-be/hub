package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (kb *KnowledgeBase) mcpHandler(cfg config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected, err := readSecretFile(cfg.kbMcpTokenFile)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "knowledge MCP token is not configured")
			return
		}
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if !strings.HasPrefix(header, prefix) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(header, prefix))), []byte(expected)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid knowledge MCP token")
			return
		}

		var req mcpRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"jsonrpc": "2.0",
				"error":   map[string]any{"code": -32700, "message": "parse error"},
			})
			return
		}
		if req.Method == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   map[string]any{"code": -32600, "message": "invalid request"},
			})
			return
		}
		// Notifications carry no id and expect no JSON-RPC response.
		if len(req.ID) == 0 || strings.TrimSpace(string(req.ID)) == "null" {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		result, rpcErr := kb.handleMCPMethod(req.Method, req.Params)
		if rpcErr != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   rpcErr,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		})
	}
}

func (kb *KnowledgeBase) handleMCPMethod(method string, rawParams json.RawMessage) (any, map[string]any) {
	switch method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(rawParams, &params)
		protocol := strings.TrimSpace(params.ProtocolVersion)
		if protocol == "" {
			protocol = "2025-11-25"
		}
		return map[string]any{
			"protocolVersion": protocol,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "ele-a-be-knowledge",
				"version": version,
			},
			"instructions": "Read-only access to the ele-a-be OFK v0.3 knowledge base. Search concepts before starting work and fetch the full concept when a result is relevant. To record durable knowledge, edit the knowledge git repository on the worker (/home/lucas/ele-a-be/knowledge), run scripts/kb_lint.py, commit and push to main.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": kbMCPTools()}, nil
	case "tools/call":
		return kb.handleMCPToolCall(rawParams)
	case "resources/list":
		return map[string]any{"resources": []any{}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{}}, nil
	default:
		return nil, map[string]any{"code": -32601, "message": "method not found: " + method}
	}
}

func kbMCPTools() []map[string]any {
	return []map[string]any{
		{
			"name":        "kb_search",
			"description": "Search the ele-a-be knowledge base. Returns matching concept ids, types, titles, descriptions, tags, scores and snippets. Call kb_get with an id to read the full concept.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Space-separated keywords. Empty lists concepts by recency."},
					"type":  map[string]any{"type": "string", "description": "Optional exact concept type filter (Documentation, Runbook, Decision, Gotcha, Pattern, Reference, ...)."},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Maximum results (default 20)."},
				},
			},
		},
		{
			"name":        "kb_get",
			"description": "Fetch one complete knowledge base concept by id, including its Markdown body and resolved links.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id": map[string]any{"type": "string", "description": "Concept id without the .md suffix, e.g. projects/infra/vps1."},
				},
				"required": []string{"id"},
			},
		},
		{
			"name":        "kb_list",
			"description": "List knowledge base concepts (id, type, title, description, status, tags), optionally filtered by type.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"type": map[string]any{"type": "string", "description": "Optional exact concept type filter."},
				},
			},
		},
		{
			"name":        "kb_lint",
			"description": "Lint the knowledge base bundle and return validation issues (frontmatter, links, index coverage, possible secrets).",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

func (kb *KnowledgeBase) handleMCPToolCall(rawParams json.RawMessage) (any, map[string]any) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, map[string]any{"code": -32602, "message": "invalid tool call params"}
	}
	args := params.Arguments
	if len(args) == 0 || strings.TrimSpace(string(args)) == "null" {
		args = json.RawMessage("{}")
	}
	switch params.Name {
	case "kb_search":
		var input struct {
			Query string `json:"query"`
			Type  string `json:"type"`
			Limit int    `json:"limit"`
		}
		if err := json.Unmarshal(args, &input); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid kb_search arguments"}
		}
		if input.Limit <= 0 {
			input.Limit = 20
		}
		if input.Limit > 100 {
			input.Limit = 100
		}
		response, err := kb.search(input.Query, input.Type, input.Limit)
		if err != nil {
			return mcpToolResult("knowledge base is not available yet: "+err.Error(), true), nil
		}
		return mcpToolJSON(response), nil
	case "kb_get":
		var input struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(args, &input); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid kb_get arguments"}
		}
		id := strings.Trim(strings.TrimSpace(input.ID), "/")
		if strings.HasSuffix(id, ".md") {
			id = strings.TrimSuffix(id, ".md")
		}
		if id == "" || strings.Contains(id, "..") {
			return mcpToolResult("invalid concept id", true), nil
		}
		concepts, err := kb.load()
		if err != nil {
			return mcpToolResult("knowledge base is not available yet: "+err.Error(), true), nil
		}
		concept, ok := concepts[id]
		if !ok {
			return mcpToolResult("concept not found: "+id, true), nil
		}
		return mcpToolJSON(concept), nil
	case "kb_list":
		var input struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(args, &input); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid kb_list arguments"}
		}
		response, err := kb.search("", input.Type, 100)
		if err != nil {
			return mcpToolResult("knowledge base is not available yet: "+err.Error(), true), nil
		}
		for i := range response.Results {
			response.Results[i].Snippet = ""
			response.Results[i].Score = 0
		}
		return mcpToolJSON(response), nil
	case "kb_lint":
		report := lintKnowledgeBase(kb.dir)
		return mcpToolJSON(report), nil
	default:
		return mcpToolResult("unknown tool: "+params.Name, true), nil
	}
}

func mcpToolJSON(value any) map[string]any {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return mcpToolResult("unable to encode result: "+err.Error(), true)
	}
	return mcpToolResult(string(encoded), false)
}

func mcpToolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func readSecretFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return "", fmt.Errorf("empty secret file %s", path)
	}
	return value, nil
}
