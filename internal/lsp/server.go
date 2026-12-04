package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/concertalis/libretto"
)

// Server answers Language Server Protocol requests for one workspace.
type Server struct {
	docs          map[string]*document
	workspace     libretto.Workspace
	shutdown      bool
	markdownHover bool
}

// document is one open buffer.
type document struct {
	URI        string
	Path       string
	Text       string
	LanguageID string
	Version    int
}

// New builds a server over one workspace. Each connection gets its own Server;
// compiled metadata is immutable and may be shared once the compiler caches.
func New(workspace libretto.Workspace) *Server {
	return &Server{workspace: workspace, docs: map[string]*document{}}
}

// Serve speaks LSP over the streams and returns when the client disconnects or
// ctx is done. It is the same server `libretto lsp` runs on stdio.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	reader := bufio.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		body, err := read(ctx, reader)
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

// handle answers one message. done reports that the client asked the server to
// stop.
func (s *Server) handle(msg message, w io.Writer) (bool, error) {
	if msg.Method == "" {
		return false, nil
	}
	if len(msg.ID) == 0 {
		switch msg.Method {
		case "exit":
			return true, nil
		case "textDocument/didOpen":
			return false, s.didOpen(msg.Params, w)
		case "textDocument/didChange":
			return false, s.didChange(msg.Params, w)
		case "textDocument/didClose":
			return false, s.didClose(msg.Params, w)
		case "textDocument/didSave":
			return false, s.didSave(msg.Params, w)
		default:
			return false, nil
		}
	}
	switch msg.Method {
	case "initialize":
		return false, s.initialize(msg.ID, msg.Params, w)
	case "shutdown":
		s.shutdown = true
		return false, writeResponse(w, msg.ID, nil)
	case "textDocument/completion":
		return false, s.completion(msg.ID, msg.Params, w)
	case "textDocument/hover":
		return false, s.hover(msg.ID, msg.Params, w)
	case "textDocument/definition":
		return false, s.definition(msg.ID, msg.Params, w)
	case "textDocument/references":
		return false, s.references(msg.ID, msg.Params, w)
	case "textDocument/rename":
		return false, s.rename(msg.ID, msg.Params, w)
	case "textDocument/formatting":
		return false, s.formatting(msg.ID, msg.Params, w)
	case "textDocument/codeAction":
		return false, s.codeAction(msg.ID, msg.Params, w)
	case "codeAction/resolve":
		return false, s.resolveCodeAction(msg.ID, msg.Params, w)
	default:
		return false, writeError(w, msg.ID, -32601, "method not found: "+msg.Method)
	}
}

// initialize negotiates capabilities and takes the workspace root from the
// client when it names one.
func (s *Server) initialize(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	var init struct {
		RootURI          string `json:"rootUri"`
		RootPath         string `json:"rootPath"`
		WorkspaceFolders []struct {
			URI string `json:"uri"`
		} `json:"workspaceFolders"`
		Capabilities struct {
			TextDocument struct {
				Hover struct {
					ContentFormat []string `json:"contentFormat"`
				} `json:"hover"`
			} `json:"textDocument"`
		} `json:"capabilities"`
	}
	if len(params) > 0 {
		_ = json.Unmarshal(params, &init)
	}
	s.markdownHover = false
	for _, format := range init.Capabilities.TextDocument.Hover.ContentFormat {
		if format == "markdown" {
			s.markdownHover = true
		}
	}
	root := s.workspace.Dir
	switch {
	case init.RootURI != "":
		if path := uriToPath(init.RootURI); path != "" {
			root = path
		}
	case len(init.WorkspaceFolders) > 0:
		if path := uriToPath(init.WorkspaceFolders[0].URI); path != "" {
			root = path
		}
	case init.RootPath != "":
		root = init.RootPath
	}
	if root != "" {
		s.workspace.Dir = root
	}
	result := map[string]any{
		"capabilities": map[string]any{
			"positionEncoding": "utf-16",
			"textDocumentSync": map[string]any{
				"openClose": true,
				"change":    1,
				"save":      map[string]any{"includeText": false},
			},
			"completionProvider": map[string]any{
				"triggerCharacters": []string{"{", ".", "@"},
			},
			"hoverProvider":              true,
			"definitionProvider":         true,
			"referencesProvider":         true,
			"renameProvider":             true,
			"documentFormattingProvider": true,
			"codeActionProvider": map[string]any{
				"codeActionKinds": []string{"quickfix"},
				"resolveProvider": true,
			},
		},
		"serverInfo": map[string]any{"name": "libretto", "version": libretto.Version},
	}
	return writeResponse(w, id, result)
}

// didOpen stores a buffer and publishes its diagnostics.
func (s *Server) didOpen(params json.RawMessage, w io.Writer) error {
	var open struct {
		TextDocument struct {
			URI        string `json:"uri"`
			LanguageID string `json:"languageId"`
			Text       string `json:"text"`
			Version    int    `json:"version"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(params, &open); err != nil {
		return err
	}
	doc := &document{
		URI:        open.TextDocument.URI,
		Path:       uriToPath(open.TextDocument.URI),
		Text:       open.TextDocument.Text,
		LanguageID: open.TextDocument.LanguageID,
		Version:    open.TextDocument.Version,
	}
	if doc.Path == "" {
		return nil
	}
	s.docs[doc.URI] = doc
	return s.publish(doc, w)
}

// didChange applies the full-text change the server advertised.
func (s *Server) didChange(params json.RawMessage, w io.Writer) error {
	var change struct {
		TextDocument struct {
			URI     string `json:"uri"`
			Version int    `json:"version"`
		} `json:"textDocument"`
		ContentChanges []struct {
			Text string `json:"text"`
		} `json:"contentChanges"`
	}
	if err := json.Unmarshal(params, &change); err != nil {
		return err
	}
	doc, err := s.document(change.TextDocument.URI)
	if err != nil {
		return nil //nolint:nilerr // a notification has no error channel; the next didOpen re-publishes
	}
	if len(change.ContentChanges) > 0 {
		doc.Text = change.ContentChanges[len(change.ContentChanges)-1].Text
	}
	doc.Version = change.TextDocument.Version
	return s.publish(doc, w)
}

// didClose forgets a buffer and clears its diagnostics.
func (s *Server) didClose(params json.RawMessage, w io.Writer) error {
	var closeParams struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(params, &closeParams); err != nil {
		return err
	}
	delete(s.docs, closeParams.TextDocument.URI)
	return writeNotification(w, "textDocument/publishDiagnostics", map[string]any{
		"uri":         closeParams.TextDocument.URI,
		"diagnostics": []Diagnostic{},
	})
}

// didSave re-publishes after a save.
func (s *Server) didSave(params json.RawMessage, w io.Writer) error {
	var save struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(params, &save); err != nil {
		return err
	}
	doc, err := s.document(save.TextDocument.URI)
	if err != nil {
		return nil //nolint:nilerr // a notification has no error channel; the next didOpen re-publishes
	}
	return s.publish(doc, w)
}

// publish analyzes a buffer and sends its diagnostics.
func (s *Server) publish(doc *document, w io.Writer) error {
	a, err := s.analyze(doc)
	if err != nil {
		return writeNotification(w, "textDocument/publishDiagnostics", map[string]any{
			"uri":         doc.URI,
			"version":     doc.Version,
			"diagnostics": []Diagnostic{},
		})
	}
	return writeNotification(w, "textDocument/publishDiagnostics", map[string]any{
		"uri":         doc.URI,
		"version":     doc.Version,
		"diagnostics": diagnosticsFor(doc, a),
	})
}

// document returns an open buffer, loading it from disk when the client asks
// about a file it never opened.
func (s *Server) document(uri string) (*document, error) {
	if doc, ok := s.docs[uri]; ok {
		return doc, nil
	}
	path := uriToPath(uri)
	if path == "" {
		return nil, fmt.Errorf("lsp: %s is not a file URI", uri)
	}
	// #nosec G304 -- path comes from the editor's file URI.
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc := &document{URI: uri, Path: path, Text: string(content)}
	s.docs[uri] = doc
	return doc, nil
}

// uriToPath converts a file URI to a local path. A Windows editor sends
// file:///C:/dir/file, whose path carries a slash before the drive that
// Windows does not accept.
func uriToPath(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "file" {
		return ""
	}
	path, err := url.PathUnescape(parsed.Path)
	if err != nil {
		return ""
	}
	if parsed.Host != "" {
		// file://server/share/dir is a UNC share. FromSlash turns the
		// leading double slash into the backslashes Windows expects.
		return filepath.FromSlash("//" + parsed.Host + path)
	}
	if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && isDriveLetter(path[1]) && path[2] == ':' {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}

// pathToURI converts a local path to a file URI. A Windows drive path has no
// leading slash, and a file URI needs the drive in the path rather than the
// authority, so the slash is added before the path is encoded.
func pathToURI(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		absolute = path
	}
	slashed := filepath.ToSlash(absolute)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

// isDriveLetter reports whether b is the letter of a Windows drive.
func isDriveLetter(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}
