// Package lsp is the editor surface of the contract: a server over one
// workspace, reachable in process through Serve.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// maxMessageBytes caps one framed LSP message so a wrong Content-Length cannot
// make the server allocate unbounded memory.
const maxMessageBytes = 64 << 20 // 64 MiB

// Position is a zero-based line and UTF-16 code-unit column.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is a half-open LSP range.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Location is a document URI and a range.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// TextEdit replaces a range with new text.
type TextEdit struct {
	NewText string `json:"newText"`
	Range   Range  `json:"range"`
}

// Diagnostic is one published problem.
type Diagnostic struct {
	Code     string `json:"code,omitempty"`
	Source   string `json:"source,omitempty"`
	Message  string `json:"message"`
	Range    Range  `json:"range"`
	Severity int    `json:"severity,omitempty"`
}

// CompletionItem is one completion proposal.
type CompletionItem struct {
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Kind   int    `json:"kind,omitempty"`
}

// MarkupContent is a hover body.
type MarkupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Hover is the result of textDocument/hover.
type Hover struct {
	Range    *Range        `json:"range,omitempty"`
	Contents MarkupContent `json:"contents"`
}

// WorkspaceEdit is a set of edits keyed by document URI.
type WorkspaceEdit struct {
	Changes map[string][]TextEdit `json:"changes,omitempty"`
}

// CodeAction is one quick fix.
type CodeAction struct {
	Edit        *WorkspaceEdit `json:"edit,omitempty"`
	Title       string         `json:"title"`
	Kind        string         `json:"kind,omitempty"`
	Diagnostics []Diagnostic   `json:"diagnostics,omitempty"`
	IsPreferred bool           `json:"isPreferred,omitempty"`
}

// message is one JSON-RPC message. An id is kept raw so a string id stays a
// string.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// read decodes one framed message, giving up when ctx is done.
func read(ctx context.Context, r *bufio.Reader) ([]byte, error) {
	type result struct {
		err  error
		body []byte
	}
	done := make(chan result, 1)
	go func() {
		body, err := readMessage(r)
		done <- result{body: body, err: err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-done:
		return res.body, res.err
	}
}

// readMessage reads the headers and then the body of one protocol message.
func readMessage(r *bufio.Reader) ([]byte, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return nil, errors.New("lsp: malformed Content-Length: " + err.Error())
		}
		if n < 0 {
			return nil, fmt.Errorf("lsp: negative Content-Length: %d", n)
		}
		length = n
	}
	if length < 0 {
		return nil, errors.New("lsp: message has no Content-Length")
	}
	if length > maxMessageBytes {
		return nil, fmt.Errorf("lsp: Content-Length %d exceeds the 64 MiB limit (%d bytes)", length, maxMessageBytes)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

// writeResponse answers a request with a result.
func writeResponse(w io.Writer, id json.RawMessage, result any) error {
	return writeMessage(w, map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// writeError answers a request with a JSON-RPC error.
func writeError(w io.Writer, id json.RawMessage, code int, text string) error {
	return writeMessage(w, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": text},
	})
}

// writeNotification sends a server notification.
func writeNotification(w io.Writer, method string, params any) error {
	return writeMessage(w, map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// writeMessage frames and writes one message.
func writeMessage(w io.Writer, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, writeErr := io.WriteString(w, "Content-Length: "+strconv.Itoa(len(body))+"\r\n\r\n"); writeErr != nil {
		return writeErr
	}
	_, err = w.Write(body)
	return err
}
