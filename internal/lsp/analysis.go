package lsp

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// analysis is one package snapshot with the document being asked about checked
// against its in-memory text.
type analysis struct {
	doc   *document
	files []*syntax.File
	info  *check.Info
	diags diag.List
}

// analyze parses and type-checks the package that contains doc. The open
// document's buffer wins over the bytes on disk, so an editor asks about what it
// is showing rather than the last save.
func (s *Server) analyze(doc *document) (*analysis, error) {
	dir := filepath.Dir(doc.Path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []*syntax.File
	var parseDiags diag.List
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".lbt") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		// #nosec G304 -- path is a template file in the package the editor opened.
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, readErr
		}
		if path == doc.Path {
			content = []byte(doc.Text)
		}
		parsed, fileDiags := syntax.Parse(source.File{Name: path, Content: content})
		files = append(files, parsed)
		parseDiags = append(parseDiags, fileDiags...)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	root, modulePath := moduleFor(dir)
	info, checkDiags := check.Resolve(files, check.Options{
		WorkspaceRoot: root,
		ModulePath:    modulePath,
		GoVersion:     "1.27",
	})
	parseDiags = append(parseDiags, checkDiags...)
	return &analysis{doc: doc, files: files, info: info, diags: parseDiags}, nil
}

// moduleFor walks up to a go.mod and reads its module directive.
func moduleFor(dir string) (root, modulePath string) {
	root = dir
	for {
		// #nosec G304 -- root is a directory discovered by walking up to go.mod.
		content, err := os.ReadFile(filepath.Join(root, "go.mod"))
		if err == nil {
			for line := range strings.SplitSeq(string(content), "\n") {
				line = strings.TrimSpace(line)
				if rest, ok := strings.CutPrefix(line, "module"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
					return root, strings.TrimSpace(rest)
				}
			}
			return root, ""
		}
		parent := filepath.Dir(root)
		if parent == root {
			return dir, ""
		}
		root = parent
	}
}

// fileFor returns the parsed file for a path.
func (a *analysis) fileFor(path string) *syntax.File {
	for _, file := range a.files {
		if file.Path == path {
			return file
		}
	}
	return nil
}

// diagnosticsFor converts the analysis diagnostics that belong to doc.
func diagnosticsFor(doc *document, a *analysis) []Diagnostic {
	out := make([]Diagnostic, 0, len(a.diags))
	for _, d := range a.diags {
		rng, ok := spanRange(doc.Text, d.Span, doc.Path)
		if !ok {
			continue
		}
		out = append(out, Diagnostic{
			Range:    rng,
			Severity: severity(d.Severity),
			Code:     string(d.Code),
			Source:   "libretto",
			Message:  d.Message,
		})
	}
	return out
}

// severity maps a diagnostic severity to the LSP number.
func severity(value diag.Severity) int {
	switch value {
	case diag.Error:
		return 1
	case diag.Warning:
		return 2
	case diag.Info:
		return 3
	default:
		return 4
	}
}
