package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// workspace is one loaded snapshot of the template package.
type workspace struct {
	info   *check.Info
	byPath map[string]*syntax.File
	root   string
	module string
	files  []*syntax.File
	diags  diag.List
}

// catalogEntry is one template or component in the catalog.
type catalogEntry struct {
	Name      string       `json:"name"`
	Kind      string       `json:"kind"`
	Signature string       `json:"signature"`
	Doc       string       `json:"doc,omitempty"`
	File      string       `json:"file"`
	Props     []memberJSON `json:"props"`
	Slots     []memberJSON `json:"slots"`
	Line      int          `json:"line"`
}

// memberJSON is one prop or slot.
type memberJSON struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

// diagnosticJSON is one validation diagnostic.
type diagnosticJSON struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
}

// referenceJSON is one symbol occurrence.
type referenceJSON struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// load parses and type-checks every template under the root.
func (s *Server) load() (*workspace, error) {
	root, err := filepath.Abs(s.workspace.Dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path == root {
				return nil
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "bin" || name == "dist" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".lbt") && !strings.HasSuffix(name, "_test.lbt") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	w := &workspace{root: root, byPath: map[string]*syntax.File{}}
	for _, path := range paths {
		// #nosec G304 -- path is a template under the configured workspace root.
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, readErr
		}
		parsed, fileDiags := syntax.Parse(source.File{Name: path, Content: content})
		w.files = append(w.files, parsed)
		w.diags = append(w.diags, fileDiags...)
		w.byPath[path] = parsed
	}
	moduleRoot, modulePath := moduleFor(root)
	w.module = modulePath
	info, checkDiags := check.Resolve(w.files, check.Options{
		WorkspaceRoot: moduleRoot,
		ModulePath:    modulePath,
		GoVersion:     "1.27",
	})
	w.info = info
	w.diags = append(w.diags, checkDiags...)
	return w, nil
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

// path resolves a workspace-relative file and rejects a traversal.
func (w *workspace) path(rel string) (string, error) {
	if rel == "" {
		return "", &toolError{Code: "INVALID_ARGUMENT", Message: "file is required"}
	}
	if filepath.IsAbs(rel) {
		return "", &toolError{Code: "PATH_ESCAPE", Message: "file must be relative to the workspace root"}
	}
	abs := filepath.Join(w.root, filepath.FromSlash(rel))
	inside, err := filepath.Rel(w.root, abs)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", &toolError{Code: "PATH_ESCAPE", Message: "file escapes the workspace root"}
	}
	return abs, nil
}

// read returns the absolute path and text of a workspace file.
func (w *workspace) read(rel string) (string, string, error) {
	abs, err := w.path(rel)
	if err != nil {
		return "", "", err
	}
	// #nosec G304 -- abs is resolved and checked against the workspace root.
	content, readErr := os.ReadFile(abs)
	if readErr != nil {
		return "", "", &toolError{Code: "NOT_FOUND", Message: "read " + rel + ": " + readErr.Error()}
	}
	return abs, string(content), nil
}

// parseFile parses one workspace file, reusing the loaded tree when possible.
func (w *workspace) parseFile(rel string) (string, *syntax.File, error) {
	abs, text, err := w.read(rel)
	if err != nil {
		return "", nil, err
	}
	if parsed, ok := w.byPath[abs]; ok {
		return abs, parsed, nil
	}
	parsed, _ := syntax.Parse(source.File{Name: abs, Content: []byte(text)})
	return abs, parsed, nil
}

// revision hashes the template sources and go.mod under the root.
func (w *workspace) revision() string {
	var paths []string
	_ = filepath.WalkDir(w.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // skip an entry the walk could not read
		}
		if entry.IsDir() {
			if path == w.root {
				return nil
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "bin" || name == "dist" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".lbt") || name == "go.mod" {
			paths = append(paths, path)
		}
		return nil
	})
	sort.Strings(paths)
	hasher := sha256.New()
	for _, path := range paths {
		rel, relErr := filepath.Rel(w.root, path)
		if relErr != nil {
			continue
		}
		hasher.Write([]byte(filepath.ToSlash(rel)))
		hasher.Write([]byte{0})
		// #nosec G304 -- path was discovered under the workspace root.
		content, readErr := os.ReadFile(path)
		if readErr == nil {
			hasher.Write(content)
		}
		hasher.Write([]byte{0})
	}
	sum := hex.EncodeToString(hasher.Sum(nil))
	return sum[:12]
}

// catalog lists every template and component.
func (w *workspace) catalog() []catalogEntry {
	entries := make([]catalogEntry, 0)
	for key, sym := range w.info.Symbols {
		if strings.Contains(key, ".") {
			continue
		}
		if sym.Kind != check.TemplateSymbol && sym.Kind != check.ComponentSymbol {
			continue
		}
		entry := catalogEntry{
			Name:      sym.Name,
			Kind:      kindName(sym.Kind),
			Signature: typeString(sym.Type),
			Doc:       sym.Doc,
			File:      relPath(w.root, sym.Span.File),
			Line:      sym.Span.Start.Line,
			Props:     []memberJSON{},
			Slots:     []memberJSON{},
		}
		prefix := sym.Name + "."
		for memberKey, member := range w.info.Symbols {
			if !strings.HasPrefix(memberKey, prefix) {
				continue
			}
			item := memberJSON{Name: member.Name, Type: typeString(member.Type), Required: member.Kind == check.ParamSymbol}
			switch member.Kind {
			case check.ParamSymbol:
				entry.Props = append(entry.Props, item)
			case check.SlotSymbol:
				entry.Slots = append(entry.Slots, item)
			}
		}
		sort.Slice(entry.Props, func(i, j int) bool { return entry.Props[i].Name < entry.Props[j].Name })
		sort.Slice(entry.Slots, func(i, j int) bool { return entry.Slots[i].Name < entry.Slots[j].Name })
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries
}

// findEntry returns one catalog entry.
func (w *workspace) findEntry(name string) (catalogEntry, bool) {
	for _, entry := range w.catalog() {
		if entry.Name == name {
			return entry, true
		}
	}
	return catalogEntry{}, false
}

// diagnosticsFor returns diagnostics, optionally narrowed to one file.
func (w *workspace) diagnosticsFor(rel string) ([]diagnosticJSON, error) {
	var only string
	if rel != "" {
		abs, err := w.path(rel)
		if err != nil {
			return nil, err
		}
		only = abs
	}
	out := make([]diagnosticJSON, 0, len(w.diags))
	for _, d := range w.diags {
		if only != "" && d.Span.File != only {
			continue
		}
		out = append(out, diagnosticJSON{
			Code:     string(d.Code),
			Severity: severityName(d.Severity),
			Message:  d.Message,
			File:     relPath(w.root, d.Span.File),
			Line:     d.Span.Start.Line,
			Column:   d.Span.Start.Column,
		})
	}
	return out, nil
}

// references scans every template for the symbol name.
func (w *workspace) references(symbol string) []referenceJSON {
	out := make([]referenceJSON, 0)
	for _, file := range w.files {
		for _, token := range file.Tree.Tokens {
			if token.Kind != syntax.TokenName || token.Text != symbol {
				continue
			}
			out = append(out, referenceJSON{
				File:   relPath(w.root, file.Path),
				Line:   token.Span.Start.Line,
				Column: token.Span.Start.Column,
			})
		}
	}
	return out
}

// kindName renders a symbol kind.
func kindName(kind check.SymbolKind) string {
	switch kind {
	case check.TemplateSymbol:
		return "template"
	case check.ComponentSymbol:
		return "component"
	case check.SlotSymbol:
		return "slot"
	default:
		return "param"
	}
}

// typeString renders a template type, tolerating an unresolved one.
func typeString(typ check.Type) string {
	if typ == nil {
		return ""
	}
	return typ.String()
}

// relPath renders a path relative to the root.
func relPath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

// severityName renders a diagnostic severity.
func severityName(severity diag.Severity) string {
	switch severity {
	case diag.Error:
		return "error"
	case diag.Warning:
		return "warning"
	case diag.Info:
		return "info"
	default:
		return "unknown"
	}
}
