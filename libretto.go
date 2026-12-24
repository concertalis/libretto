// Package libretto is the compiler facade. One call analyzes a template package
// and, for Compile, produces generated Go in memory; the caller decides where
// the files go.
//
// The compiler may load Go types through go/packages while it runs. Generated
// code does not: it imports the standard library and libretto/markup only, so an
// application binary never carries the compiler or a type checker.
package libretto

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/gen"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// Version is the module's semantic version.
const Version = "0.1.2"

// Workspace identifies the Go module a template package belongs to. Template
// compilation resolves Go types through this module, never through the caller's
// build list.
type Workspace struct {
	Dir        string // module root
	ModulePath string
}

// Config selects one template package.
type Config struct {
	Workspace Workspace
	Entry     string // a .lbt file or a directory of them, relative to Workspace.Dir (or the working directory when Dir is empty)
	Strict    bool   // report warnings as errors
}

// Program is the result of a successful analysis: generated files in memory, the
// type information behind them, and every diagnostic the compiler produced.
type Program struct {
	Packages []Package
	Diags    diag.List
}

// Package is one template package, which is one directory.
type Package struct {
	Types      *check.Info
	Dir        string
	Files      []gen.File
	SourceMaps []gen.SourceMap
}

// analysis is the shared intermediate of Check and Compile.
type analysis struct {
	dir        string
	root       string
	modulePath string
	files      []*syntax.File
	info       *check.Info
	diags      diag.List
}

// Compile analyzes and generates; it never writes. The caller decides where
// generated files go, which keeps the compiler usable from a test, a watch
// process and the CLI without a temporary directory.
//
// An error that is a diag.List means the program has error diagnostics.
// Environment failures (a missing go.mod, an unreadable entry, a cancelled
// context) come back as their own errors. Program is non-nil in both cases.
func Compile(ctx context.Context, cfg Config) (*Program, error) {
	a, err := analyse(ctx, cfg)
	if err != nil {
		return &Program{}, err
	}
	if a.diags.HasErrors() {
		return &Program{Diags: a.diags}, a.diags
	}
	files, maps, genDiags := gen.Generate(a.files, a.info)
	a.diags = append(a.diags, genDiags...)
	program := &Program{
		Packages: []Package{{
			Dir:        a.dir,
			Files:      files,
			SourceMaps: maps,
			Types:      a.info,
		}},
		Diags: a.diags,
	}
	if a.diags.HasErrors() {
		return program, a.diags
	}
	return program, nil
}

// Check analyzes without generating. An editor wants diagnostics and types; it
// does not want the output. The error is the environment failure section 12
// keeps out of the diagnostics, and Info is non-nil in every case.
func Check(ctx context.Context, cfg Config) (*check.Info, diag.List, error) {
	a, err := analyse(ctx, cfg)
	if err != nil {
		return &check.Info{Types: map[syntax.Node]check.Type{}, Symbols: map[string]check.Symbol{}}, a.diagsOrEmpty(), err
	}
	return a.info, a.diags, nil
}

// analyse parses and type-checks the package selected by cfg.
func analyse(ctx context.Context, cfg Config) (*analysis, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, entry, err := resolveEntry(cfg)
	if err != nil {
		return nil, err
	}

	stat, err := os.Stat(entry)
	if err != nil {
		return nil, fmt.Errorf("libretto: entry %s: %w", entry, err)
	}
	var paths []string
	dir := entry
	if stat.IsDir() {
		paths, err = packageFiles(entry)
		if err != nil {
			return nil, err
		}
	} else {
		if !strings.HasSuffix(entry, ".lbt") {
			return nil, fmt.Errorf("libretto: entry %s is not a .lbt file", entry)
		}
		paths = []string{entry}
		dir = filepath.Dir(entry)
	}

	modulePath := cfg.Workspace.ModulePath
	if modulePath == "" {
		modulePath, err = readModulePath(root)
		if err != nil {
			return nil, err
		}
	}

	a := &analysis{dir: dir, root: root, modulePath: modulePath}
	for _, path := range paths {
		// #nosec G304 -- path is a file in the user-selected template package.
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("libretto: read %s: %w", path, err)
		}
		name, err := moduleRelative(root, path)
		if err != nil {
			return nil, err
		}
		parsed, diags := syntax.Parse(source.File{Name: name, Content: content})
		a.diags = append(a.diags, diags...)
		a.files = append(a.files, parsed)
	}

	a.info, a.diags = resolve(a.files, a.diags, root, modulePath, cfg.Strict)
	return a, nil
}

// resolve runs the checker and applies strict mode.
func resolve(files []*syntax.File, parsed diag.List, root, modulePath string, strict bool) (*check.Info, diag.List) {
	info, checkDiags := check.Resolve(files, check.Options{
		WorkspaceRoot: root,
		ModulePath:    modulePath,
		GoVersion:     "1.27",
	})
	parsed = append(parsed, checkDiags...)
	diags := parsed
	if strict {
		for i := range diags {
			if diags[i].Severity == diag.Warning {
				diags[i].Severity = diag.Error
			}
		}
	}
	return info, diags
}

// packageFiles lists the non-test templates in a directory, in a deterministic
// order.
func packageFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("libretto: read %s: %w", dir, err)
	}
	var paths []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".lbt") || strings.HasSuffix(name, "_test.lbt") {
			continue
		}
		paths = append(paths, filepath.Join(dir, name))
	}
	sort.Strings(paths)
	return paths, nil
}

// resolveEntry resolves the module root and the entry path. An explicit
// Workspace.Dir wins and a relative entry is resolved against it; an empty one
// resolves a relative entry against the working directory and walks up from
// there to the nearest go.mod, which is what makes the CLI usable from a nested
// package or another directory.
func resolveEntry(cfg Config) (string, string, error) {
	entry := cfg.Entry
	if entry == "" {
		entry = "."
	}
	if cfg.Workspace.Dir != "" {
		root, err := filepath.Abs(cfg.Workspace.Dir)
		if err != nil {
			return "", "", fmt.Errorf("libretto: workspace %s: %w", cfg.Workspace.Dir, err)
		}
		if !filepath.IsAbs(entry) {
			entry = filepath.Join(root, entry)
		}
		return root, filepath.Clean(entry), nil
	}
	abs, err := filepath.Abs(entry)
	if err != nil {
		return "", "", fmt.Errorf("libretto: entry %s: %w", entry, err)
	}
	entry = filepath.Clean(abs)
	root, err := findModuleRoot(entry)
	if err != nil {
		return "", "", err
	}
	return root, entry, nil
}

// moduleRelative renders a source file path from the module root with forward
// slashes, so generated code never names the developer's folder. Resolving
// both sides handles a symlink on either the workspace or the entry.
func moduleRelative(root, path string) (string, error) {
	rel, err := filepath.Rel(root, path)
	if err == nil && !escapesRoot(rel) {
		return filepath.ToSlash(rel), nil
	}
	resolvedRoot, rootErr := filepath.EvalSymlinks(root)
	resolvedPath, pathErr := filepath.EvalSymlinks(path)
	if rootErr == nil && pathErr == nil {
		if inside, relErr := filepath.Rel(resolvedRoot, resolvedPath); relErr == nil && !escapesRoot(inside) {
			return filepath.ToSlash(inside), nil
		}
	}
	if err != nil {
		return "", fmt.Errorf("libretto: path %s relative to workspace %s: %w", path, root, err)
	}
	return "", fmt.Errorf("libretto: %s is outside workspace %s", path, root)
}

// escapesRoot reports whether a relative path leaves its root.
func escapesRoot(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// findModuleRoot walks up from start to the first directory holding go.mod.
func findModuleRoot(start string) (string, error) {
	dir := start
	if stat, err := os.Stat(dir); err == nil && !stat.IsDir() {
		dir = filepath.Dir(dir)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("libretto: look for go.mod in %s: %w", dir, err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("libretto: no go.mod above %s", start)
		}
		dir = parent
	}
}

// readModulePath reads the module directive from a go.mod.
func readModulePath(root string) (string, error) {
	path := filepath.Join(root, "go.mod")
	// #nosec G304 -- path is <module root>/go.mod.
	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("libretto: read %s: %w", path, err)
	}
	for line := range strings.SplitSeq(string(content), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "module"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			if mod := strings.TrimSpace(rest); mod != "" {
				return mod, nil
			}
		}
	}
	return "", fmt.Errorf("libretto: %s has no module directive", path)
}

// diagsOrEmpty is a nil-safe accessor for the error path.
func (a *analysis) diagsOrEmpty() diag.List {
	if a == nil {
		return nil
	}
	return a.diags
}
