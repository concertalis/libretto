// Package mcp is the agent surface: the specification §10.5 template.* tools
// over stdio, with revision checks on every mutation.
package mcp

import (
	"encoding/json"
	"io"
)

// message is one JSON-RPC message on the stdio stream.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// writeResult answers a request with a result.
func writeResult(w io.Writer, id json.RawMessage, result any) error {
	return writeLine(w, map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// writeError answers a request with a JSON-RPC error.
func writeError(w io.Writer, id json.RawMessage, code int, text string) error {
	return writeLine(w, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": text},
	})
}

// writeLine writes one newline-delimited JSON-RPC message.
func writeLine(w io.Writer, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	body = append(body, '\n')
	_, err = w.Write(body)
	return err
}
