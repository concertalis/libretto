package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/concertalis/libretto"
)

// Server exposes the template.* tools over stdio.
type Server struct {
	workspace libretto.Workspace
}

// New builds a server scoped to one workspace root.
func New(workspace libretto.Workspace) *Server {
	return &Server{workspace: workspace}
}

// toolResult is one successful tool answer.
type toolResult struct {
	Structured any
	Text       string
}

// toolError is a structured tool failure. Code is stable; Message names the
// offending field or file.
type toolError struct {
	Code    string
	Message string
}

// Error renders the message.
func (e *toolError) Error() string { return e.Message }

// unknownToolError is a JSON-RPC error, not a tool error: the server never ran a
// handler.
type unknownToolError struct {
	Name string
}

// Error names the unknown tool.
func (e *unknownToolError) Error() string { return "unknown tool: " + e.Name }

// Serve speaks MCP over newline-delimited JSON-RPC on stdio.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg message
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		if len(msg.ID) == 0 {
			continue // notifications need no answer
		}
		if err := s.respond(msg, w); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// respond handles one request.
func (s *Server) respond(msg message, w io.Writer) error {
	switch msg.Method {
	case "initialize":
		return writeResult(w, msg.ID, map[string]any{
			"protocolVersion": "2025-11-25",
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
				"resources": map[string]any{"listChanged": false, "subscribe": false},
			},
			"serverInfo": map[string]any{"name": "libretto", "version": libretto.Version},
		})
	case "server/discover":
		// Advertise only the stateful 2025-11-25 era; mcpdev's auto probe then
		// falls back to initialize, which is the handshake this server speaks.
		return writeResult(w, msg.ID, map[string]any{"supportedVersions": []string{"2025-11-25"}})
	case "ping", "logging/setLevel":
		return writeResult(w, msg.ID, map[string]any{})
	case "tools/list":
		return writeResult(w, msg.ID, map[string]any{"tools": toolDefinitions()})
	case "tools/call":
		return s.callTool(msg.ID, msg.Params, w)
	case "prompts/list":
		return writeResult(w, msg.ID, map[string]any{"prompts": []any{}})
	case "resources/list":
		return writeResult(w, msg.ID, map[string]any{"resources": []any{}})
	case "resources/templates/list":
		return writeResult(w, msg.ID, map[string]any{"resourceTemplates": []any{}})
	default:
		return writeError(w, msg.ID, -32601, "method not found: "+msg.Method)
	}
}

// callTool runs one tools/call request.
func (s *Server) callTool(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	var call struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &call); err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	result, err := s.invoke(call.Name, call.Arguments)
	if err != nil {
		if _, ok := errors.AsType[*unknownToolError](err); ok {
			return writeError(w, id, -32602, err.Error())
		}
		code := "TOOL_ERROR"
		message := err.Error()
		if typed, ok := errors.AsType[*toolError](err); ok {
			code = typed.Code
			message = typed.Message
		}
		return writeResult(w, id, map[string]any{
			"content":           []map[string]any{{"type": "text", "text": message}},
			"structuredContent": map[string]any{"code": code, "message": message},
			"isError":           true,
		})
	}
	text := result.Text
	if text == "" {
		text = "ok"
	}
	return writeResult(w, id, map[string]any{
		"content":           []map[string]any{{"type": "text", "text": text}},
		"structuredContent": result.Structured,
		"isError":           false,
	})
}
