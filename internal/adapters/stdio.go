package adapters

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	maxRPCFrameBytes     = 256 << 10
	maxResourceReadBytes = 64 << 10

	rpcErrParse          = -32700
	rpcErrInvalidRequest = -32600
	rpcErrMethodNotFound = -32601
	rpcErrInvalidParams  = -32602
	rpcErrInternal       = -32603
	rpcErrDisabled       = -32001
	rpcErrPermission     = -32003
)

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

// RequireEnabled verifies that adapterID is explicitly listed in .wefto/config.yaml integrations.
func RequireEnabled(w *workspace.Workspace, adapterID string) error {
	records, err := w.ReadRecords()
	if err != nil {
		return err
	}
	if !slices.Contains(records.Config.Integrations, adapterID) {
		return ErrDisabled
	}
	return nil
}

// ServeMCP runs a bounded, read-only JSON-RPC 2.0 MCP stdio server (pinned 2025-03-26).
func ServeMCP(w *workspace.Workspace, stdin io.Reader, stdout, stderr io.Writer, version string) error {
	if err := RequireEnabled(w, "mcp"); err != nil {
		return err
	}
	return serveStdioJSONRPC(stdin, stdout, stderr, func(req jsonRPCRequest) (any, *jsonRPCError) {
		return dispatchMCP(w, req, version)
	})
}

// ServeACP runs a bounded, read-only JSON-RPC 2.0 ACP stdio server (pinned 0.1).
func ServeACP(w *workspace.Workspace, stdin io.Reader, stdout, stderr io.Writer, version string) error {
	if err := RequireEnabled(w, "acp"); err != nil {
		return err
	}
	return serveStdioJSONRPC(stdin, stdout, stderr, func(req jsonRPCRequest) (any, *jsonRPCError) {
		return dispatchACP(w, req, version)
	})
}

func serveStdioJSONRPC(stdin io.Reader, stdout, stderr io.Writer, handler func(jsonRPCRequest) (any, *jsonRPCError)) error {
	reader := bufio.NewReaderSize(stdin, 64<<10)
	writeResp := func(resp jsonRPCResponse) error {
		data, err := json.Marshal(resp)
		if err != nil {
			return err
		}
		data = append(data, '\n')
		_, err = stdout.Write(data)
		return err
	}

	for {
		line, oversized, err := readBoundedLine(reader, maxRPCFrameBytes)
		if errors.Is(err, io.EOF) && len(line) == 0 && !oversized {
			return nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if oversized {
			if stderr != nil {
				fmt.Fprintln(stderr, "wefto stdio: rejected oversized JSON-RPC frame")
			}
			if wErr := writeResp(jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &jsonRPCError{Code: rpcErrInvalidRequest, Message: "Frame exceeds maximum allowed size."},
			}); wErr != nil {
				return wErr
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}

		var req jsonRPCRequest
		if jErr := json.Unmarshal(trimmed, &req); jErr != nil {
			if wErr := writeResp(jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &jsonRPCError{Code: rpcErrParse, Message: "Malformed JSON-RPC frame."},
			}); wErr != nil {
				return wErr
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}
		isNotification := len(bytes.TrimSpace(req.ID)) == 0
		if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
			if !isNotification {
				if wErr := writeResp(jsonRPCResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Error:   &jsonRPCError{Code: rpcErrInvalidRequest, Message: "Expected JSON-RPC 2.0 request with nonblank method."},
				}); wErr != nil {
					return wErr
				}
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}

		result, rpcErr := handler(req)
		if !isNotification {
			resp := jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
			}
			if rpcErr != nil {
				resp.Error = rpcErr
			} else {
				resp.Result = result
			}
			if wErr := writeResp(resp); wErr != nil {
				return wErr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

func readBoundedLine(r *bufio.Reader, limit int) ([]byte, bool, error) {
	var buf []byte
	oversized := false
	for {
		chunk, err := r.ReadSlice('\n')
		if !oversized {
			if len(buf)+len(chunk) > limit {
				oversized = true
				buf = nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return buf, oversized, err
	}
}

func decodeParamsMap(raw json.RawMessage) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if m == nil {
		return map[string]any{}, nil
	}
	return m, nil
}

func dispatchMCP(w *workspace.Workspace, req jsonRPCRequest, version string) (any, *jsonRPCError) {
	if err := RequireEnabled(w, "mcp"); err != nil {
		return nil, &jsonRPCError{Code: rpcErrDisabled, Message: ErrDisabled.Error()}
	}
	params, err := decodeParamsMap(req.Params)
	if err != nil {
		return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: "Invalid params object."}
	}

	switch req.Method {
	case "initialize":
		if pv, ok := params["protocolVersion"].(string); ok && pv != "" && pv != MCPProtocolVersion {
			return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: fmt.Sprintf("Unsupported MCP protocolVersion %q; expected %s.", pv, MCPProtocolVersion)}
		}
		return map[string]any{
			"protocolVersion": MCPProtocolVersion,
			"serverInfo": map[string]any{
				"name":    "wefto-mcp",
				"version": version,
			},
			"capabilities": map[string]any{
				"tools":     map[string]any{},
				"resources": map[string]any{},
			},
			"permissions": []string{"read_only"},
		}, nil

	case "notifications/initialized", "ping":
		return map[string]any{}, nil

	case "tools/list":
		return map[string]any{
			"tools": []map[string]any{
				{
					"name":        "wefto_status",
					"description": "Read-only workspace status, revision, drift, and evidence freshness.",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
				},
				{
					"name":        "wefto_resume",
					"description": "Read-only active task summary, checkpoint comparison, and continuity handoff packet.",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
				},
				{
					"name":        "wefto_context_export",
					"description": "Export a deterministic UTF-8 byte-budgeted continuity handoff packet.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"budget_bytes": map[string]any{"type": "integer"},
						},
					},
				},
				{
					"name":        "wefto_skills_list",
					"description": "Discover progressive Agent Skills metadata without loading full instructions.",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
				},
			},
		}, nil

	case "tools/call":
		toolName, _ := params["name"].(string)
		args, _ := params["arguments"].(map[string]any)
		if args == nil {
			args = map[string]any{}
		}
		switch toolName {
		case "wefto_status":
			st, err := w.Status()
			if err != nil {
				return nil, &jsonRPCError{Code: rpcErrInternal, Message: err.Error()}
			}
			return mcpToolJSONResult(st)
		case "wefto_resume":
			res, err := w.Resume()
			if err != nil {
				return nil, &jsonRPCError{Code: rpcErrInternal, Message: err.Error()}
			}
			return mcpToolJSONResult(res)
		case "wefto_context_export":
			var override *int
			if raw, ok := args["budget_bytes"]; ok {
				n, ok := asInt(raw)
				if !ok || n <= 0 {
					return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: "budget_bytes must be a positive integer."}
				}
				override = &n
			}
			exp, err := w.ExportContext(override)
			if err != nil {
				return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: err.Error()}
			}
			return mcpToolJSONResult(exp)
		case "wefto_skills_list":
			disc, err := w.DiscoverSkills()
			if err != nil {
				return nil, &jsonRPCError{Code: rpcErrInternal, Message: err.Error()}
			}
			return mcpToolJSONResult(disc)
		default:
			return nil, &jsonRPCError{Code: rpcErrPermission, Message: "Tool is unknown or unauthorized on read-only MCP server."}
		}

	case "resources/list":
		return map[string]any{
			"resources": []map[string]any{
				{"uri": "wefto://state", "name": "Workspace state", "mimeType": "application/json"},
				{"uri": "wefto://memory", "name": "Project memory", "mimeType": "text/markdown"},
				{"uri": "wefto://config", "name": "Workspace config", "mimeType": "text/yaml"},
				{"uri": "wefto://agents", "name": "Project instructions", "mimeType": "text/markdown"},
			},
		}, nil

	case "resources/read":
		uri, _ := params["uri"].(string)
		rel, mime, ok := resolveMCPResourceURI(uri)
		if !ok {
			return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: "Unsupported or invalid resource URI."}
		}
		if workspace.IsSensitivePath(rel) {
			return nil, &jsonRPCError{Code: rpcErrPermission, Message: "Sensitive paths cannot be read through MCP."}
		}
		data, err := w.ReadFile(rel)
		if err != nil {
			if errors.Is(err, workspace.ErrUnsafePath) {
				return nil, &jsonRPCError{Code: rpcErrPermission, Message: "Path is outside workspace boundaries or uses an unsafe link."}
			}
			return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: "Resource is unavailable."}
		}
		if len(data) > maxResourceReadBytes {
			data = data[:maxResourceReadBytes]
		}
		redacted := workspace.RedactText(string(data))
		return map[string]any{
			"contents": []map[string]any{
				{
					"uri":      uri,
					"mimeType": mime,
					"text":     redacted,
				},
			},
		}, nil

	default:
		return nil, &jsonRPCError{Code: rpcErrPermission, Message: "Method is unknown or unauthorized on read-only MCP server."}
	}
}

func resolveMCPResourceURI(uri string) (string, string, bool) {
	switch uri {
	case "wefto://state":
		return workspace.StatePath, "application/json", true
	case "wefto://memory":
		return workspace.MemoryPath, "text/markdown", true
	case "wefto://config":
		return workspace.ConfigPath, "text/yaml", true
	case "wefto://agents":
		return "AGENTS.md", "text/markdown", true
	}
	if rel, ok := strings.CutPrefix(uri, "wefto://file/"); ok && rel != "" {
		return rel, "text/plain", true
	}
	return "", "", false
}

func mcpToolJSONResult(payload any) (any, *jsonRPCError) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, &jsonRPCError{Code: rpcErrInternal, Message: err.Error()}
	}
	return map[string]any{
		"content": []map[string]any{
			{
				"type": "text",
				"text": string(encoded),
			},
		},
		"structuredContent": payload,
		"isError":           false,
	}, nil
}

func dispatchACP(w *workspace.Workspace, req jsonRPCRequest, version string) (any, *jsonRPCError) {
	if err := RequireEnabled(w, "acp"); err != nil {
		return nil, &jsonRPCError{Code: rpcErrDisabled, Message: ErrDisabled.Error()}
	}
	params, err := decodeParamsMap(req.Params)
	if err != nil {
		return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: "Invalid params object."}
	}

	switch req.Method {
	case "initialize":
		if pv, ok := params["protocolVersion"].(string); ok && pv != "" && pv != ACPProtocolVersion {
			return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: fmt.Sprintf("Unsupported ACP protocolVersion %q; expected %s.", pv, ACPProtocolVersion)}
		}
		return map[string]any{
			"protocolVersion": ACPProtocolVersion,
			"agentInfo": map[string]any{
				"name":    "wefto-acp",
				"version": version,
			},
			"capabilities": map[string]any{
				"session": []string{"session/status", "session/handoff", "session/context", "session/skills"},
			},
			"permissions": []string{"read_only"},
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "session/status":
		st, err := w.Status()
		if err != nil {
			return nil, &jsonRPCError{Code: rpcErrInternal, Message: err.Error()}
		}
		return map[string]any{"status": st}, nil

	case "session/handoff":
		res, err := w.Resume()
		if err != nil {
			return nil, &jsonRPCError{Code: rpcErrInternal, Message: err.Error()}
		}
		return map[string]any{"resume": res}, nil

	case "session/context":
		var override *int
		if raw, ok := params["budget_bytes"]; ok {
			n, ok := asInt(raw)
			if !ok || n <= 0 {
				return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: "budget_bytes must be a positive integer."}
			}
			override = &n
		}
		exp, err := w.ExportContext(override)
		if err != nil {
			return nil, &jsonRPCError{Code: rpcErrInvalidParams, Message: err.Error()}
		}
		return map[string]any{"export": exp}, nil

	case "session/skills":
		disc, err := w.DiscoverSkills()
		if err != nil {
			return nil, &jsonRPCError{Code: rpcErrInternal, Message: err.Error()}
		}
		return map[string]any{"skills": disc}, nil

	default:
		return nil, &jsonRPCError{Code: rpcErrPermission, Message: "Method is unknown or unauthorized on read-only ACP server."}
	}
}
