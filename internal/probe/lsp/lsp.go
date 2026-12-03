// Package lsp is the editor surface of the contract: a server over one
// workspace, reachable in process through Serve.
//
// The probe speaks enough of the protocol to prove the streams work: initialize,
// shutdown and exit, framed as JSON-RPC 2.0 over Content-Length. Analysis and the
// rest of the capabilities arrive in the tooling wave.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/concertalis/libretto/internal/probe"
)

// Server answers Language Server Protocol requests for one workspace.
type Server struct {
	workspace probe.Workspace
}

// New builds a server over one workspace. Each connection gets its own Server;
// compiled metadata is immutable and may be shared once the compiler caches.
func New(workspace probe.Workspace) *Server {
	return &Server{workspace: workspace}
}

// Serve speaks LSP over the streams and returns when the client disconnects or
// ctx is done. It is the same server `libretto lsp` runs on stdio.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	br := bufio.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		body, err := read(ctx, br)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var msg message
		if decodeErr := json.Unmarshal(body, &msg); decodeErr != nil {
			return decodeErr
		}
		done, err := s.handle(msg, w)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
}

// message is what Serve reads. encoding/json matches the lower-case protocol
// keys to these fields without tags, and keeps an ID's own JSON form so a string
// ID stays a string.
type message struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
}

// handle answers one message. done reports that the client asked the server to
// stop.
func (s *Server) handle(msg message, w io.Writer) (bool, error) {
	if msg.Method == "" {
		return false, nil // a response to a request this probe never sent
	}
	if len(msg.ID) == 0 {
		return msg.Method == "exit", nil
	}
	switch msg.Method {
	case "initialize":
		return false, writeResponse(w, msg.ID, map[string]any{
			"capabilities": map[string]any{
				"textDocumentSync": 1,
				"workspace":        map[string]any{"workspaceFolders": map[string]any{"supported": false}},
			},
			"serverInfo": map[string]any{"name": "libretto-probe", "version": probe.Version},
		})
	case "shutdown":
		return false, writeResponse(w, msg.ID, nil)
	default:
		return false, writeError(w, msg.ID, -32601, "method not found: "+msg.Method)
	}
}

// read decodes one message, giving up when ctx is done. The stream carries no
// deadline, so a read already in progress can outlive Serve; it ends with the
// connection, and the goroutine is one per message rather than per server.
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
		length = n
	}
	if length < 0 {
		return nil, errors.New("lsp: message has no Content-Length")
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

// writeResponse answers a request with a result. A nil result is written as
// null, which is what shutdown requires.
func writeResponse(w io.Writer, id json.RawMessage, result any) error {
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return writeMessage(w, map[string]any{"jsonrpc": "2.0", "id": id, "result": json.RawMessage(body)})
}

// writeError answers a request with a JSON-RPC error.
func writeError(w io.Writer, id json.RawMessage, code int, text string) error {
	return writeMessage(w, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": text},
	})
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
