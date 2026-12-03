// Package conformance holds checks a Libretto workspace must satisfy. An
// adapter calls Workspace with its own template package; All checks the module
// against a built-in fixture. The checks report through Reporter, so an adapter
// passes its own testing handle and imports no test framework.
//
// The checks are additive and are not part of the v0.1.0 public contract in
// docs/adr/0001-public-contract.md: an adapter can call them without depending
// on anything but this module.
package conformance

import (
	"bytes"
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/format"
	"github.com/concertalis/libretto/gen"
	"github.com/concertalis/libretto/markup"
)

// Reporter is the part of testing.TB the checks use. *testing.T satisfies it.
type Reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

const fixtureTemplate = "@template Greeting(name: string)\n<p>Hello, {{ name }}!</p>\n"

// All runs every check against a temporary fixture workspace: the compiler
// produces byte-stable output that imports no compiler package, the formatter
// is idempotent, and the escaping contract holds.
func All(r Reporter) {
	r.Helper()
	dir, err := os.MkdirTemp("", "libretto-conformance-*")
	if err != nil {
		r.Errorf("All: create a fixture workspace: %v", err)
		return
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			r.Errorf("All: remove %s: %v", dir, err)
		}
	}()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module conformance.example\n\ngo 1.27\n"), 0o600); err != nil {
		r.Errorf("All: write go.mod: %v", err)
		return
	}
	views := filepath.Join(dir, "views")
	if err := os.Mkdir(views, 0o750); err != nil {
		r.Errorf("All: create views: %v", err)
		return
	}
	if err := os.WriteFile(filepath.Join(views, "greeting.lbt"), []byte(fixtureTemplate), 0o600); err != nil {
		r.Errorf("All: write template: %v", err)
		return
	}

	Workspace(r, libretto.Config{
		Workspace: libretto.Workspace{Dir: dir},
		Entry:     "views",
	})
	FormatSource(r, "greeting.lbt", []byte(fixtureTemplate))
	Escaping(r)
}

// Workspace verifies one template package: it compiles without diagnostics,
// generation is byte-stable, every generated file imports no compiler package,
// and go.mod names no framework distribution. cfg.Workspace.Dir may be empty
// when cfg.Entry is already absolute; in that case the module check is skipped.
func Workspace(r Reporter, cfg libretto.Config) {
	r.Helper()
	first, err := libretto.Compile(context.Background(), cfg)
	if err != nil {
		r.Errorf("Workspace: compile: %v", err)
		return
	}
	second, err := libretto.Compile(context.Background(), cfg)
	if err != nil {
		r.Errorf("Workspace: compile again: %v", err)
		return
	}
	want := programFiles(first)
	got := programFiles(second)
	if len(want) == 0 {
		r.Errorf("Workspace: %q generated no files", cfg.Entry)
		return
	}
	if len(want) != len(got) {
		r.Errorf("Workspace: generation is not stable: %d and %d files", len(want), len(got))
		return
	}
	for i := range want {
		if want[i].Path != got[i].Path || !bytes.Equal(want[i].Content, got[i].Content) {
			r.Errorf("Workspace: generation is not byte-stable for %s", want[i].Path)
		}
		checkGeneratedImports(r, want[i])
	}
	if cfg.Workspace.Dir != "" {
		if err := FrameworkFree(cfg.Workspace.Dir); err != nil {
			r.Errorf("Workspace: %v", err)
		}
	}
}

// FormatSource verifies that format.Source is idempotent on one adapter source
// and that it never introduces a parse error. A formatter that changes what the
// browser renders is a bug, and so is one that needs a second pass.
func FormatSource(r Reporter, name string, src []byte) {
	r.Helper()
	once, diags := format.Source(src)
	if diags.HasErrors() {
		r.Errorf("%s: format: %v", name, diags)
		return
	}
	twice, diags := format.Source(once)
	if diags.HasErrors() {
		r.Errorf("%s: format the formatted output: %v", name, diags)
		return
	}
	if !bytes.Equal(once, twice) {
		r.Errorf("%s: format.Source is not idempotent", name)
	}
}

// Escaping verifies the trusted-value and escaping contract an adapter relies
// on: the HTML and attribute tables escape the metacharacters, a script-bearing
// URL is refused, and a trusted value keeps its kind.
func Escaping(r Reporter) {
	r.Helper()
	if got, want := markup.EscapeHTML("<b>"), "&lt;b&gt;"; got != want {
		r.Errorf("Escaping: EscapeHTML(<b>) = %q, want %q", got, want)
	}
	if got, want := markup.EscapeAttr(`"q"`), "&#34;q&#34;"; got != want {
		r.Errorf("Escaping: EscapeAttr(%q) = %q, want %q", `"q"`, got, want)
	}
	if _, err := markup.EscapeURL("javascript:alert(1)"); err == nil {
		r.Errorf("Escaping: EscapeURL accepted a javascript URL")
	}
	if got, err := markup.EscapeURL("https://example.com/a?b=1"); err != nil || got != "https://example.com/a?b=1" {
		r.Errorf("Escaping: EscapeURL(https URL) = %q, %v", got, err)
	}
	if got := markup.TrustHTML("<b>").Kind(); got != markup.HTML {
		r.Errorf("Escaping: TrustHTML kind = %v, want HTML", got)
	}
}

// FrameworkFree reports an error when dir/go.mod requires or replaces the
// framework distribution. A standalone component must not depend on it, and an
// adapter checks its own module the same way.
func FrameworkFree(dir string) error {
	path := filepath.Join(dir, "go.mod")
	// #nosec G304 -- path is <dir>/go.mod for a module the caller named.
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		for field := range strings.FieldsSeq(line) {
			if field == "github.com/concertalis/concertalis" || strings.HasPrefix(field, "github.com/concertalis/concertalis/") {
				return fmt.Errorf("%s names the framework distribution %s", path, field)
			}
		}
	}
	return nil
}

// programFiles flattens every generated file in a program.
func programFiles(program *libretto.Program) []gen.File {
	if program == nil {
		return nil
	}
	var files []gen.File
	for _, pkg := range program.Packages {
		files = append(files, pkg.Files...)
	}
	return files
}

// markupImport is the one libretto package generated code may import.
const markupImport = "github.com/concertalis/libretto/markup"

// checkGeneratedImports reports a generated file that carries the compiler. An
// application binary must not contain go/types or go/packages.
func checkGeneratedImports(r Reporter, file gen.File) {
	r.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), file.Path, file.Content, parser.ImportsOnly)
	if err != nil {
		r.Errorf("Workspace: generated %s does not parse: %v", file.Path, err)
		return
	}
	for _, spec := range parsed.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if isCompilerImport(path) {
			r.Errorf("Workspace: generated %s imports %s, which carries the compiler", file.Path, path)
		}
	}
}

// isCompilerImport reports a package that generated code must not carry.
func isCompilerImport(path string) bool {
	if path == markupImport {
		return false
	}
	if path == "github.com/concertalis/libretto" || strings.HasPrefix(path, "github.com/concertalis/libretto/") {
		return true
	}
	return path == "golang.org/x/tools" || strings.HasPrefix(path, "golang.org/x/tools/")
}
