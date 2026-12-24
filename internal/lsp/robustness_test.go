package lsp

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto"
)

func TestMalformedTypeBufferPublishesDiagnostic(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "views")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/lsp\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	const src = "@template ListPage(names: []string, title: string?)\n<ul></ul>\n"
	path := filepath.Join(dir, "list_page.lbt")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatalf("write template: %v", err)
	}
	s := New(libretto.Workspace{Dir: root})
	doc := &document{URI: pathToURI(path), Path: path, Text: src, Version: 1}
	var out bytes.Buffer
	if err := s.publish(doc, &out); err != nil {
		t.Fatalf("publish: %v", err)
	}
	text := out.String()
	if !strings.Contains(text, "publishDiagnostics") || !strings.Contains(text, "LB") {
		t.Fatalf("server did not publish a diagnostic:\n%s", text)
	}
}
