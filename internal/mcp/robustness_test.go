package mcp

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto"
)

func TestServerSurvivesMalformedTypeTemplate(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "views")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/mcp\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	const src = "@template ListPage(names: []string, title: string?)\n<ul></ul>\n"
	if err := os.WriteFile(filepath.Join(dir, "list_page.lbt"), []byte(src), 0o600); err != nil {
		t.Fatalf("write template: %v", err)
	}
	s := New(libretto.Workspace{Dir: root})
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"template.validate","arguments":{}}}`,
		"",
	}, "\n")
	var out bytes.Buffer
	if err := s.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("serve: %v", err)
	}
	text := out.String()
	if !strings.Contains(text, `"id":2`) || !strings.Contains(text, "LB") {
		t.Fatalf("validate did not report a diagnostic:\n%s", text)
	}
}
