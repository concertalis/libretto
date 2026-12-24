package gen_test

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/gen"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

const fixtureModule = "example.com/fixture"

// fixture is one template package: its templates, the Go files beside them and
// the helpers the checker registers.
type fixture struct {
	goFiles   map[string]string
	testFiles map[string]string
	templates map[string]string
	helpers   map[string]check.Signature
}

// compile writes a fixture module, resolves and generates it, writes the output
// and builds the package. It returns the generated files and source maps.
func compile(t *testing.T, f fixture) ([]gen.File, []gen.SourceMap) {
	t.Helper()
	root := t.TempDir()
	module := fmt.Sprintf("module %s\n\ngo 1.27\n\nrequire github.com/concertalis/libretto v0.0.0\n\nreplace github.com/concertalis/libretto => %s\n", fixtureModule, repoRoot(t))
	writeFile(t, root, "go.mod", module)
	for name, content := range f.goFiles {
		writeFile(t, root, name, content)
	}
	for name, content := range f.testFiles {
		writeFile(t, root, name, content)
	}
	for name, content := range f.templates {
		writeFile(t, root, name, content)
	}

	names := make([]string, 0, len(f.templates))
	for name := range f.templates {
		names = append(names, name)
	}
	sort.Strings(names)
	files := make([]*syntax.File, 0, len(names))
	for _, name := range names {
		file, diags := syntax.Parse(source.File{Name: name, Content: []byte(f.templates[name])})
		if diags.HasErrors() {
			t.Fatalf("%s did not parse:\n%s", name, dump(diags))
		}
		files = append(files, file)
	}
	info, diags := check.Resolve(files, check.Options{
		WorkspaceRoot: root,
		ModulePath:    fixtureModule,
		Helpers:       f.helpers,
	})
	if diags.HasErrors() {
		t.Fatalf("check failed:\n%s", dump(diags))
	}
	out, maps, diags := gen.Generate(files, info)
	if diags.HasErrors() {
		t.Fatalf("generation failed:\n%s", dump(diags))
	}
	again, _, diags := gen.Generate(files, info)
	if diags.HasErrors() {
		t.Fatalf("second generation failed:\n%s", dump(diags))
	}
	if len(out) != len(again) {
		t.Fatalf("generation is not deterministic: %d and %d files", len(out), len(again))
	}
	for i := range out {
		if out[i].Path != again[i].Path || string(out[i].Content) != string(again[i].Content) {
			t.Fatalf("%s is not byte-stable", out[i].Path)
		}
	}
	if err := gen.Write(filepath.Join(root, "views"), out); err != nil {
		t.Fatalf("write: %v", err)
	}
	runGo(t, root, "build", "./...")
	if len(f.testFiles) > 0 {
		runGo(t, root, "test", "./...")
	}
	return out, maps
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test file")
	}
	return filepath.Dir(filepath.Dir(file))
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", name, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func runGo(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func dump(diags diag.List) string {
	var b strings.Builder
	for _, d := range diags {
		b.WriteString("  ")
		b.WriteString(d.Span.String())
		b.WriteString(" [")
		b.WriteString(string(d.Code))
		b.WriteString("] ")
		b.WriteString(d.Message)
		b.WriteString("\n")
	}
	if b.Len() == 0 {
		b.WriteString("  (no diagnostics)\n")
	}
	return b.String()
}

func viewmodels() map[string]string {
	return map[string]string{
		"viewmodels/viewmodel.go": "package viewmodels\n\ntype UserView struct {\n\tName  string\n\tEmail string\n\tAdmin bool\n\tTags  []string\n}\n",
	}
}

func routeHelper() map[string]check.Signature {
	return map[string]check.Signature{
		"route": {
			Params:  []check.Type{check.Basic{Name: "string"}},
			Results: []check.Type{check.Basic{Name: "string"}},
		},
	}
}

func TestGenerateEscapingFixtures(t *testing.T) {
	files, maps := compile(t, fixture{
		templates: map[string]string{
			"views/page.lbt": `@template Page(title: string, count: int, ratio: decimal, active: bool, url: string, tags: list(string), prefs: map(string, string))
<h1 class="page page-{{ title }}">{{ title }}</h1>
@if active
    <p data-count="{{ count }}">{{ count }} / {{ ratio }}</p>
@else
    <p>inactive</p>
@end
@for i, tag in tags
    <li id="tag-{{ i }}">{{ tag }}</li>
@empty
    <li>none</li>
@end
@for k, v in prefs
    <p>{{ k }}={{ v }}</p>
@end
<a href="{{ url }}">link</a>
<script>var title = "{{ title }}";</script>
<style>.title { color: {{ title }}; }</style>
<pre>{{ title }}</pre>
`,
		},
	})
	if len(files) != 1 {
		t.Fatalf("generated %d files, want 1", len(files))
	}
	body := string(files[0].Content)
	for _, want := range []string{
		"bw.HTML(props.Title)",
		"bw.Attr(props.Title)",
		"bw.URL(props.Url)",
		"bw.JS(props.Title)",
		"bw.CSS(props.Title)",
		"bw.String(\"<pre\")",
		"slices.Sort",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("generated code does not contain %q:\n%s", want, body)
		}
	}
	if len(maps) != 1 || len(maps[0].Entries) == 0 {
		t.Fatalf("expected source-map entries, got %+v", maps)
	}
}

func TestGenerateImportedStructAndHelper(t *testing.T) {
	compile(t, fixture{
		goFiles: merge(viewmodels(), map[string]string{
			"views/helpers.go": "package views\n\nfunc route(name string) string { return \"/\" + name }\n",
		}),
		helpers: routeHelper(),
		templates: map[string]string{
			"views/profile.lbt": `@import viewmodels.UserView
@template Profile(user: UserView, canAdminister: bool)
<h2>{{ user.Name }}</h2>
<p>{{ user.Email }}</p>
@if canAdminister
    <a href="{{ route("admin") }}">Admin</a>
@end
@for tag in user.Tags
    <span>{{ tag }}</span>
@end
`,
		},
	})
}

func TestGenerateComponentsAndSlots(t *testing.T) {
	compile(t, fixture{
		templates: map[string]string{
			"views/card.lbt": `@component Card(title: string, variant: enum("default", "danger") = "default")
@slot body: HTML required
@slot footer: HTML optional
<article class="card card-{{ variant }}">
    <h2>{{ title }}</h2>
    @render body
    @if footer.exists
        <footer>@render footer</footer>
    @end
</article>
`,
			"views/landing.lbt": `@template Landing(name: string)
@render Card(title: name, variant: "danger")
    @slot body
        <p>Hello {{ name }}</p>
    @end
@end
`,
		},
	})
}

func TestGenerateOptionalAndTrusted(t *testing.T) {
	compile(t, fixture{
		templates: map[string]string{
			"views/panel.lbt": `@template Panel(note: optional(string), html: HTML)
@if note.exists
    <p>{{ note }}</p>
@end
{{ html }}
`,
		},
	})
}

func TestSourceMapPointsAtInterpolation(t *testing.T) {
	files, maps := compile(t, fixture{
		templates: map[string]string{
			"views/small.lbt": "@template Small(name: string)\n<p>{{ name }}</p>\n",
		},
	})
	lines := strings.Split(string(files[0].Content), "\n")
	wantLine := 0
	for i, line := range lines {
		if strings.Contains(line, "bw.HTML(props.Name)") {
			wantLine = i + 1
			break
		}
	}
	if wantLine == 0 {
		t.Fatalf("generated code has no HTML write:\n%s", files[0].Content)
	}
	for _, m := range maps[0].Entries {
		if m.Generated.Line != wantLine {
			continue
		}
		if m.Original.Start.Line != 2 {
			t.Fatalf("mapping points at template line %d, want 2", m.Original.Start.Line)
		}
		return
	}
	t.Fatalf("no mapping at generated line %d: %+v", wantLine, maps[0].Entries)
}

func TestGenerateToleratesIncompleteTrees(t *testing.T) {
	sources := []string{
		"@template T(a: string?)\n<p>{{ a }}</p>\n",
		"@template T()\n@if\n@end\n@for x in\n@end\n@render\n{{ }}\n",
		"@component C()\n@slot body: ? required\n<p></p>\n",
	}
	for _, src := range sources {
		file, _ := syntax.Parse(source.File{Name: "broken.lbt", Content: []byte(src)})
		info, _ := check.Resolve([]*syntax.File{file}, check.Options{ModulePath: fixtureModule})
		if info == nil {
			t.Fatalf("%q: Resolve returned nil Info", src)
		}
		_, _, _ = gen.Generate([]*syntax.File{file}, info)
	}
}

func TestWriteRejectsEscapingPath(t *testing.T) {
	err := gen.Write(t.TempDir(), []gen.File{{Path: "../escape.go", Content: []byte("package x")}})
	if err == nil {
		t.Fatal("Write accepted a path outside the package")
	}
}

func TestGenerateUsesForwardSlashesInPaths(t *testing.T) {
	parse := func(name string) []*syntax.File {
		file, diags := syntax.Parse(source.File{
			Name:    name,
			Content: []byte("@template UserPage(title: string)\n<p>{{ title }}</p>\n"),
		})
		if diags.HasErrors() {
			t.Fatalf("%s did not parse:\n%s", name, dump(diags))
		}
		return []*syntax.File{file}
	}
	generate := func(name string) (string, []gen.SourceMap) {
		files := parse(name)
		info, diags := check.Resolve(files, check.Options{ModulePath: fixtureModule})
		if diags.HasErrors() {
			t.Fatalf("%s check failed:\n%s", name, dump(diags))
		}
		out, maps, diags := gen.Generate(files, info)
		if diags.HasErrors() {
			t.Fatalf("%s generation failed:\n%s", name, dump(diags))
		}
		if len(out) != 1 {
			t.Fatalf("%s generated %d files, want 1", name, len(out))
		}
		return string(out[0].Content), maps
	}
	forward, forwardMaps := generate("views/user_page.lbt")
	backslash, backslashMaps := generate(`views\user_page.lbt`)
	if forward != backslash {
		t.Fatalf("backslash paths change generated output:\nforward:\n%s\nbackslash:\n%s", forward, backslash)
	}
	for _, want := range []string{
		"// RenderUserPage renders views/user_page.lbt.",
		"//line user_page.lbt:1:1",
	} {
		if !strings.Contains(backslash, want) {
			t.Fatalf("generated code does not contain %q:\n%s", want, backslash)
		}
	}
	if strings.Contains(backslash, `views\user_page`) || strings.Contains(backslash, `\\user_page.lbt`) {
		t.Fatalf("generated code contains a backslash path:\n%s", backslash)
	}
	for _, maps := range [][]gen.SourceMap{forwardMaps, backslashMaps} {
		for _, entry := range maps[0].Entries {
			if entry.Original.File != "views/user_page.lbt" {
				t.Fatalf("source map points at %q, want views/user_page.lbt", entry.Original.File)
			}
		}
	}
}

func merge(a, b map[string]string) map[string]string {
	out := make(map[string]string, len(a)+len(b))
	maps.Copy(out, a)
	maps.Copy(out, b)
	return out
}
