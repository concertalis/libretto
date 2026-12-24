package check_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// module is the Go module every test template resolves against. Its UserView is
// the fixture the specification's §10.1 example names.
const module = "example.com"

const userView = `package viewmodels

type UserView struct {
	Name  string
	Email string
	Admin bool
	Tags  []string
	Prefs map[string]string
	secret string
}

type Settings struct {
	Theme string
}
`

// workspace writes a Go module holding optional extra files and returns its
// root. The module path is fixed so a template can import app.viewmodels.
func workspace(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "go.mod", "module "+module+"\n\ngo 1.27\n")
	write(t, root, "app/viewmodels/viewmodel.go", userView)
	for name, content := range files {
		write(t, root, name, content)
	}
	return root
}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", name, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// parse parses one template and fails the test on a syntax error, so a checker
// test never passes because its fixture did not parse.
func parse(t *testing.T, name, src string) *syntax.File {
	t.Helper()
	file, diags := syntax.Parse(source.File{Name: name, Content: []byte(src)})
	if len(diags) > 0 {
		t.Fatalf("%s did not parse: %v", name, diags)
	}
	return file
}

// resolve checks the given templates as one package.
func resolve(t *testing.T, root string, templates map[string]string, helpers ...map[string]check.Signature) (*check.Info, diag.List) {
	t.Helper()
	var registered map[string]check.Signature
	if len(helpers) > 0 {
		registered = helpers[0]
	}
	names := make([]string, 0, len(templates))
	for name := range templates {
		names = append(names, name)
	}
	sort.Strings(names)
	files := make([]*syntax.File, 0, len(names))
	for _, name := range names {
		files = append(files, parse(t, name, templates[name]))
	}
	info, diags := check.Resolve(files, check.Options{
		WorkspaceRoot: root,
		ModulePath:    module,
		Helpers:       registered,
	})
	if info == nil {
		t.Fatal("Resolve returned no Info")
	}
	return info, diags
}

// wants finds a diagnostic with the given code whose message contains every
// fragment.
func wants(t *testing.T, diags diag.List, code string, fragments ...string) diag.Diagnostic {
	t.Helper()
	for _, d := range diags {
		if string(d.Code) != code {
			continue
		}
		ok := true
		for _, fragment := range fragments {
			if !strings.Contains(d.Message, fragment) {
				ok = false
				break
			}
		}
		if ok {
			return d
		}
	}
	t.Fatalf("no %s diagnostic containing %q in:\n%s", code, fragments, dump(diags))
	return diag.Diagnostic{}
}

func dump(diags diag.List) string {
	if len(diags) == 0 {
		return "  (no diagnostics)"
	}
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
	return b.String()
}

func TestMalformedTypeExpressionsAreDiagnostics(t *testing.T) {
	sources := []string{
		"@template ListPage(names: []string, title: string?)\n<ul></ul>\n",
		"@template T(a: list())\n<p></p>\n",
		"@template T(a: map(string))\n<p></p>\n",
		"@template T(a: optional())\n<p></p>\n",
		"@template T(a: enum())\n<p></p>\n",
		"@component C()\n@slot body: ? required\n<p></p>\n",
		"@template T()\n@if\n@end\n@for x in\n@end\n@render\n{{ }}\n",
	}
	for _, src := range sources {
		file, parseDiags := syntax.Parse(source.File{Name: "broken.lbt", Content: []byte(src)})
		info, checkDiags := check.Resolve([]*syntax.File{file}, check.Options{})
		if info == nil {
			t.Fatalf("%q: Resolve returned nil Info", src)
		}
		all := make(diag.List, 0, len(parseDiags)+len(checkDiags))
		all = append(all, parseDiags...)
		all = append(all, checkDiags...)
		if !all.HasErrors() {
			t.Fatalf("%q: no error diagnostic", src)
		}
	}
}

func TestSpecificationExamplesTypeCheck(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView, canAdminister: bool)
<h1>{{ user.Name }}</h1>
@if canAdminister
    <a href="{{ route("admin_dashboard") }}">Administration</a>
@end
`,
		"card.lbt": `@component Card(title: string, variant: enum("default", "danger") = "default")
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
	}, map[string]check.Signature{
		"route": {Params: []check.Type{check.Basic{Name: "string"}}, Results: []check.Type{check.Basic{Name: "string"}}},
	})
	if len(diags) != 0 {
		t.Fatalf("the specification examples should type-check:\n%s", dump(diags))
	}
}

func TestMisspelledFieldFailsInUnexecutedBranch(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView)
@if false
    <p>{{ user.Nme }}</p>
@end
`,
	})
	d := wants(t, diags, "LB2004", "Nme", "UserView")
	if !strings.Contains(d.Message, "Name") {
		t.Fatalf("a near miss should suggest the field: %s", d.Message)
	}
}

func TestUnknownPropNamesComponentAndProp(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"card.lbt": `@component Card(title: string)
@slot body: HTML required
<article>{{ title }}@render body</article>
`,
		"page.lbt": `@template Page()
@render Card(titel: "Hello")
    @slot body
        <p>Body</p>
    @end
@end
`,
	})
	_ = wants(t, diags, "LB2005", "Card", "titel")
}

func TestMissingRequiredSlot(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"card.lbt": `@component Card(title: string)
@slot body: HTML required
<article>{{ title }}@render body</article>
`,
		"page.lbt": `@template Page()
@render Card(title: "Hello")
`,
	})
	_ = wants(t, diags, "LB2008", "Card", "body")
}

func TestUnknownSlot(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"card.lbt": `@component Card(title: string)
@slot body: HTML required
<article>{{ title }}@render body</article>
`,
		"page.lbt": `@template Page()
@render Card(title: "Hello")
    @slot body
        <p>Body</p>
    @end
    @slot sidebar
        <p>Extra</p>
    @end
@end
`,
	})
	_ = wants(t, diags, "LB2007", "Card", "sidebar")
}

func TestTruthinessRejected(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView)
@if user.Name
    <p>yes</p>
@end
`,
	})
	_ = wants(t, diags, "LB2003", "bool", "truthiness")
}

func TestOptionalMustBeNarrowed(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"card.lbt": `@component Card()
@slot footer: HTML optional
<footer>@render footer</footer>
`,
	})
	_ = wants(t, diags, "LB2009", "footer", "exists")
}

func TestOptionalNarrowsInsideExists(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"card.lbt": `@component Card()
@slot footer: HTML optional
@if footer.exists
    <footer>@render footer</footer>
@end
`,
	})
	if len(diags) != 0 {
		t.Fatalf("narrowed optional should render:\n%s", dump(diags))
	}
}

func TestInvalidEnumValue(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"card.lbt": `@component Card(variant: enum("default", "danger") = "default")
<article class="{{ variant }}">Card</article>
`,
		"page.lbt": `@template Page()
@render Card(variant: "success")
`,
	})
	_ = wants(t, diags, "LB2015", "variant", "success")
}

func TestMissingRequiredProp(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"card.lbt": `@component Card(title: string)
<article>{{ title }}</article>
`,
		"page.lbt": `@template Page()
@render Card()
`,
	})
	_ = wants(t, diags, "LB2006", "Card", "title")
}

func TestUnexportedFieldRejected(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView)
<p>{{ user.secret }}</p>
`,
	})
	_ = wants(t, diags, "LB2004", "secret", "not exported")
}

func TestGoMethodsAreNotCallable(t *testing.T) {
	root := workspace(t, map[string]string{
		"app/viewmodels/method.go": `package viewmodels

func (u UserView) Display() string { return u.Name }
`,
	})
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView)
<p>{{ user.Display }}</p>
`,
	})
	_ = wants(t, diags, "LB2002", "Display", "not callable")
}

func TestListFieldAndParameterTypeMiss(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView, count: int)
<p>{{ count }}</p>
`,
		"page.lbt": `@import app.viewmodels.UserView
@template Page(user: UserView)
@render UserProfile(user: user, count: "many")
`,
	})
	_ = wants(t, diags, "LB2002", "count", "int")
}

func TestForBindingsAreScoped(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView)
@for tag in user.Tags
    <li>{{ tag }}</li>
@end
<p>{{ tag }}</p>
`,
	})
	_ = wants(t, diags, "LB2001", "tag")
}

func TestForBindsListIndexAndValue(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView)
@for i, tag in user.Tags
    <li>{{ i }}: {{ tag }}</li>
@end
`,
	})
	if len(diags) != 0 {
		t.Fatalf("list loop should type-check:\n%s", dump(diags))
	}
}

func TestShadowingIsDiagnosed(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@import app.viewmodels.UserView
@template UserProfile(user: UserView)
@for user in user.Tags
    <p>{{ user }}</p>
@end
`,
	})
	d := wants(t, diags, "LB2013", "shadows")
	if d.Severity != diag.Warning {
		t.Fatalf("shadowing should be a warning, got severity %d", d.Severity)
	}
}

func TestUnknownPropOnTemplate(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"profile.lbt": `@template UserProfile(name: string)
<p>{{ name }}</p>
`,
		"page.lbt": `@template Page()
@render UserProfile(titel: "x")
`,
	})
	_ = wants(t, diags, "LB2005", "UserProfile", "titel")
}

func TestImportWithoutWorkspace(t *testing.T) {
	file := parse(t, "profile.lbt", `@import app.viewmodels.UserView
@template UserProfile(user: UserView)
<p>{{ user.Name }}</p>
`)
	info, diags := check.Resolve([]*syntax.File{file}, check.Options{})
	if info == nil {
		t.Fatal("Resolve must return non-nil Info")
	}
	_ = wants(t, diags, "LB2014", "workspace")
}

func TestHelperCallTypeChecks(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"page.lbt": `@template Page()
<p>{{ upper(1) }}</p>
`,
	}, map[string]check.Signature{
		"upper": {Params: []check.Type{check.Basic{Name: "string"}}, Results: []check.Type{check.Basic{Name: "string"}}},
	})
	_ = wants(t, diags, "LB2002", "upper", "int")
}

func TestUnknownHelperRejected(t *testing.T) {
	root := workspace(t, nil)
	_, diags := resolve(t, root, map[string]string{
		"page.lbt": `@template Page()
<p>{{ os.Getenv("HOME") }}</p>
`,
	})
	_ = wants(t, diags, "LB2011")
}
