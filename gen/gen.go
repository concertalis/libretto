// Package gen turns analyzed templates into Go render functions.
//
// Generation is pure: the same templates, type information and compiler
// produce byte-identical output, and nothing is written to disk. Generated code
// imports the standard library and libretto/markup only, so an application
// binary never carries the compiler or a Go type checker.
package gen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// CompilerVersion is written into every generated file so a stale artifact is
// visible without rebuilding. The facade's Version is the same value.
const CompilerVersion = "0.1.2"

// File is one generated Go file: header, package clause, imports and bodies,
// already formatted. Path is relative to the template package.
type File struct {
	Path    string
	Content []byte
}

// Mapping ties one generated position to the template span it came from.
type Mapping struct {
	Original  source.Span
	Generated source.Pos
}

// SourceMap is the mappings for one generated file.
type SourceMap struct {
	File    string
	Entries []Mapping
}

// Generate turns analyzed files into Go source. It is pure: no file is written
// and no previous output is touched. When any error diagnostic exists it
// returns no files, because a package is generated all or nothing.
func Generate(files []*syntax.File, info *check.Info) ([]File, []SourceMap, diag.List) {
	if info == nil {
		info = &check.Info{Types: map[syntax.Node]check.Type{}, Symbols: map[string]check.Symbol{}}
	}
	g := newGenerator(files, info)
	g.collect()
	if g.diags.HasErrors() {
		return nil, nil, g.diags
	}
	var out []File
	var maps []SourceMap
	for _, f := range g.sorted {
		if f.Template == nil && f.Component == nil {
			continue
		}
		file, sm := g.emitFile(f)
		out = append(out, file)
		maps = append(maps, sm)
	}
	if g.diags.HasErrors() {
		return nil, nil, g.diags
	}
	return out, maps, g.diags
}

// Write replaces a package's generated files atomically: every file is written
// to a temporary sibling and renamed into place only after every temporary has
// been written, so a failure leaves the previous generation intact rather than
// a half-written package.
func Write(dir string, files []File) error {
	type pending struct {
		temp string
		dst  string
	}
	pendingFiles := make([]pending, 0, len(files))
	defer func() {
		for _, p := range pendingFiles {
			if p.temp != "" {
				_ = os.Remove(p.temp)
			}
		}
	}()
	for _, f := range files {
		if !filepath.IsLocal(f.Path) {
			return fmt.Errorf("gen: generated path %q is not relative to the package", f.Path)
		}
		dst := filepath.Join(dir, f.Path)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return fmt.Errorf("gen: create %s: %w", filepath.Dir(dst), err)
		}
		tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*")
		if err != nil {
			return fmt.Errorf("gen: create temporary for %s: %w", dst, err)
		}
		if _, err := tmp.Write(f.Content); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("gen: write %s: %w", dst, err)
		}
		if err := tmp.Close(); err != nil {
			return fmt.Errorf("gen: close %s: %w", dst, err)
		}
		if err := os.Chmod(tmp.Name(), 0o600); err != nil {
			return fmt.Errorf("gen: chmod %s: %w", dst, err)
		}
		pendingFiles = append(pendingFiles, pending{temp: tmp.Name(), dst: dst})
	}
	for i := range pendingFiles {
		if err := os.Rename(pendingFiles[i].temp, pendingFiles[i].dst); err != nil {
			return fmt.Errorf("gen: rename %s: %w", pendingFiles[i].dst, err)
		}
		pendingFiles[i].temp = ""
	}
	return nil
}

// generator holds one generation run.
type generator struct {
	info    *check.Info
	root    string
	files   []*syntax.File
	sorted  []*syntax.File
	imports map[string]importSpec
	perFile map[*syntax.File]map[string]string
	decls   map[string]*declInfo
	pkgName string
	hash    string
	diags   diag.List
}

// importSpec is one Go package the generated files import.
type importSpec struct {
	path string
	name string
}

// declInfo is one template or component the generator emits.
type declInfo struct {
	file   *syntax.File
	tmpl   *syntax.Template
	comp   *syntax.Component
	name   string
	params []*syntax.Param
	slots  []*syntax.Slot
	span   source.Span
	kind   check.SymbolKind
}

func newGenerator(files []*syntax.File, info *check.Info) *generator {
	return &generator{
		info:    info,
		root:    info.WorkspaceRoot,
		files:   files,
		imports: map[string]importSpec{},
		perFile: map[*syntax.File]map[string]string{},
		decls:   map[string]*declInfo{},
	}
}

// collect orders the files, records imports and declarations, and hashes the
// sources. Every map is read in a sorted order later, so no output depends on
// map iteration.
func (g *generator) collect() {
	g.sorted = append([]*syntax.File(nil), g.files...)
	sort.SliceStable(g.sorted, func(i, j int) bool { return g.sourcePath(g.sorted[i].Path) < g.sourcePath(g.sorted[j].Path) })
	h := sha256.New()
	for _, f := range g.sorted {
		g.perFile[f] = map[string]string{}
		if f.Tree != nil {
			h.Write([]byte(g.sourcePath(f.Path)))
			h.Write([]byte{0})
			h.Write(f.Tree.Print())
			h.Write([]byte{0})
			for _, node := range f.Tree.Nodes {
				imp, ok := node.(*syntax.ImportDecl)
				if !ok || imp == nil || imp.Name == nil {
					continue
				}
				full := g.importPath(imp.Path)
				g.perFile[f][imp.Name.Name] = full
				if _, ok := g.imports[full]; !ok {
					g.imports[full] = importSpec{path: full, name: goPackageName(pathBase(full))}
				}
			}
		}
	}
	g.hash = hex.EncodeToString(h.Sum(nil))
	g.resolveImportNames()
	if len(g.sorted) > 0 {
		g.pkgName = packageNameFromPath(g.sourcePath(g.sorted[0].Path))
	}
	for _, f := range g.sorted {
		switch {
		case f.Template != nil && f.Template.Name != nil && f.Template.Name.Name != "":
			g.addDecl(&declInfo{
				file: f, tmpl: f.Template, name: f.Template.Name.Name,
				params: f.Template.Params, kind: check.TemplateSymbol, span: f.Template.Span(),
			})
		case f.Component != nil && f.Component.Name != nil && f.Component.Name.Name != "":
			g.addDecl(&declInfo{
				file: f, comp: f.Component, name: f.Component.Name.Name,
				params: f.Component.Props, slots: f.Component.Slots,
				kind: check.ComponentSymbol, span: f.Component.Span(),
			})
		}
	}
}

func (g *generator) addDecl(d *declInfo) {
	if d == nil || d.name == "" {
		return
	}
	if _, exists := g.decls[d.name]; !exists {
		g.decls[d.name] = d
	}
}

// resolveImportNames gives two packages with the same last path segment a
// deterministic alias rather than letting one silently shadow the other.
func (g *generator) resolveImportNames() {
	byName := map[string][]string{}
	for path, spec := range g.imports {
		byName[spec.name] = append(byName[spec.name], path)
	}
	for _, paths := range byName {
		if len(paths) < 2 {
			continue
		}
		sort.Strings(paths)
		for _, path := range paths {
			spec := g.imports[path]
			spec.name = spec.name + "_" + shortHash(path)
			g.imports[path] = spec
		}
	}
}

// importPath turns the module-relative path the parser kept into a Go import
// path. The checker resolved against the same module, so the generator asks the
// checker's Info for it.
func (g *generator) importPath(path string) string {
	if path == "" {
		return g.info.ModulePath
	}
	if g.info.ModulePath == "" {
		return path
	}
	return strings.TrimSuffix(g.info.ModulePath, "/") + "/" + path
}

// pathBase returns the last slash-separated segment of an import path.
func pathBase(path string) string {
	_, base, ok := strings.CutLast(path, "/")
	if ok {
		return base
	}
	return path
}

// shortHash is the first six hex characters of sha256(s), used only for a
// deterministic import alias.
func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:6]
}

// slashPath normalizes separators so generated output uses forward slashes on
// every platform.
func slashPath(path string) string {
	return strings.ReplaceAll(filepath.ToSlash(path), "\\", "/")
}

// slashBase returns the last slash-separated segment of a normalized path.
func slashBase(path string) string {
	s := slashPath(path)
	if _, base, ok := strings.CutLast(s, "/"); ok {
		return base
	}
	return s
}

// isAbsoluteSlashPath reports whether a slash-normalized path names an
// absolute location on Unix or Windows.
func isAbsoluteSlashPath(path string) bool {
	if strings.HasPrefix(path, "/") {
		return true
	}
	return len(path) >= 2 && path[1] == ':'
}

// sourcePath is the portable module-relative path a generated file writes into
// comments, source maps and the fingerprint. Diagnostics and symbol spans keep
// the full source path the checker saw.
func (g *generator) sourcePath(path string) string {
	return portableSourcePath(g.root, path)
}

// portableSourcePath renders path from root with forward slashes. A path that
// is already relative stays as written, so direct callers of gen.Generate can
// still pass package-relative paths. An absolute path with no usable root, or
// outside the root, keeps only its base name so no local folder leaks.
func portableSourcePath(root, path string) string {
	s := slashPath(path)
	if isAbsoluteSlashPath(s) {
		if root != "" {
			if rel, ok := relativeInside(root, path); ok {
				return rel
			}
		}
		return slashBase(s)
	}
	cleaned := pathpkg.Clean(s)
	if cleaned == "." || cleaned == "" {
		return slashBase(s)
	}
	return cleaned
}

// relativeInside renders path relative to root when it stays inside, resolving
// symlinks on either side when the lexical paths do not line up.
func relativeInside(root, path string) (string, bool) {
	if rel, err := filepath.Rel(root, path); err == nil && !escapesRoot(rel) {
		return filepath.ToSlash(rel), true
	}
	resolvedRoot, rootErr := filepath.EvalSymlinks(root)
	resolvedPath, pathErr := filepath.EvalSymlinks(path)
	if rootErr != nil || pathErr != nil {
		return "", false
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedPath)
	if err != nil || escapesRoot(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// escapesRoot reports whether a relative path leaves its root.
func escapesRoot(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// linePath is the name a //line directive uses. Go resolves a relative //line
// name against the directory of the generated file, which is the template
// package directory, so the template's base name names the real file.
func linePath(path string) string {
	return slashBase(path)
}

// packageNameFromPath derives the generated package name from the directory a
// template lives in. Generation receives file paths, not a package object, so
// the directory is the only stable source of that name.
func packageNameFromPath(path string) string {
	s := slashPath(path)
	base := pathpkg.Base(pathpkg.Dir(s))
	if base == "." || base == "/" || base == "" || (len(base) == 2 && base[1] == ':') {
		return "templates"
	}
	return goPackageName(base)
}

// goPackageName turns a directory name into a valid Go package identifier.
func goPackageName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := b.String()
	if name == "" {
		return "templates"
	}
	if r := rune(name[0]); !unicode.IsLetter(r) && r != '_' {
		name = "pkg" + name
	}
	if goKeywords[name] {
		name += "_"
	}
	return name
}

var goKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true, "var": true,
}
