package testdsl_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto/internal/testdsl"
)

func TestParseSpecExample(t *testing.T) {
	t.Parallel()

	src := `@test "administrator sees administration link"
    render UserProfile(user: fixture("users.alice"), canAdminister: true)
    expect element("h1").text == "Alice"
    expect element("a").withText("Administration").exists
@end
`
	suite, diags := testdsl.ParseFile("profile_test.lbt", []byte(src))
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	if len(suite.Tests) != 1 {
		t.Fatalf("tests = %d, want 1", len(suite.Tests))
	}
	test := suite.Tests[0]
	if test.Name != "administrator sees administration link" {
		t.Fatalf("name = %q", test.Name)
	}
	if test.Render.Template != "UserProfile" {
		t.Fatalf("template = %q", test.Render.Template)
	}
	if len(test.Render.Args) != 2 {
		t.Fatalf("args = %d, want 2", len(test.Render.Args))
	}
	if got := test.Render.Args[0]; got.Name != "user" || got.Value.Kind != testdsl.FixtureValue || got.Value.Text != "users.alice" {
		t.Fatalf("first arg = %+v", got)
	}
	if got := test.Render.Args[1]; got.Name != "canAdminister" || got.Value.Kind != testdsl.BoolValue || !got.Value.Bool {
		t.Fatalf("second arg = %+v", got)
	}
	if len(test.Expects) != 2 {
		t.Fatalf("expectations = %d, want 2", len(test.Expects))
	}
	if got := test.Expects[0]; got.Kind != testdsl.ElementText || got.Selector != "h1" || got.Text != "Alice" {
		t.Fatalf("first expectation = %+v", got)
	}
	if got := test.Expects[1]; got.Kind != testdsl.ElementWithText || got.Selector != "a" || got.Text != "Administration" {
		t.Fatalf("second expectation = %+v", got)
	}
}

func TestParseReportsMissingEnd(t *testing.T) {
	t.Parallel()

	_, diags := testdsl.ParseFile("x_test.lbt", []byte("@test \"x\"\nrender Foo()\n"))
	if !diags.HasErrors() {
		t.Fatal("expected a missing @end error")
	}
}

func TestParseReportsUnsupportedValue(t *testing.T) {
	t.Parallel()

	_, diags := testdsl.ParseFile("x_test.lbt", []byte("@test \"x\"\nrender Foo(count: count(1))\n@end\n"))
	if !diags.HasErrors() {
		t.Fatal("expected an unsupported value error")
	}
}

func TestCheckDOM(t *testing.T) {
	t.Parallel()

	html := []byte(`<div id="main" class="card wide"><h1>Alice</h1>` +
		`<a href="/admin" class="link">Administration</a><a href="/x">Other</a></div>`)
	expectations := []testdsl.Expectation{
		{Kind: testdsl.ElementExists, Selector: "h1"},
		{Kind: testdsl.ElementText, Selector: "h1", Text: "Alice"},
		{Kind: testdsl.ElementWithText, Selector: "a", Text: "Administration"},
		{Kind: testdsl.ElementAttr, Selector: "a", Attr: "href", Value: "/admin"},
		{Kind: testdsl.ElementCount, Selector: "a", Count: 2},
		{Kind: testdsl.ElementExists, Selector: "div#main.card.wide"},
		{Kind: testdsl.DocumentContains, Text: "Administration"},
	}
	if failures := testdsl.Check(html, expectations); len(failures) != 0 {
		t.Fatalf("unexpected failures: %+v", failures)
	}
}

func TestCheckReportsFailure(t *testing.T) {
	t.Parallel()

	failures := testdsl.Check([]byte(`<h1>Bob</h1>`), []testdsl.Expectation{
		{Kind: testdsl.ElementText, Selector: "h1", Text: "Alice", Line: 4},
		{Kind: testdsl.ElementExists, Selector: "a", Line: 5},
	})
	if len(failures) != 2 {
		t.Fatalf("failures = %d, want 2: %+v", len(failures), failures)
	}
	if failures[0].Line != 4 || !strings.Contains(failures[0].Message, "Alice") {
		t.Fatalf("first failure = %+v", failures[0])
	}
	if failures[1].Line != 5 || !strings.Contains(failures[1].Message, "a") {
		t.Fatalf("second failure = %+v", failures[1])
	}
}

// TestGenerateDoesNotWriteLocalPaths proves a fixture failure message in
// generated test code names the fixture, not the developer's folder.
func TestGenerateDoesNotWriteLocalPaths(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dir := filepath.Join(root, "views")
	if err := os.MkdirAll(filepath.Join(dir, "testdata", "fixtures"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "testdata", "fixtures", "user.json"), []byte(`{"Name":"Alice"}`), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	tests := []*testdsl.Test{{
		Name: "fixture",
		File: filepath.Join(dir, "profile_test.lbt"),
		Line: 1,
		Render: testdsl.Render{Template: "UserProfile", Line: 2, Args: []testdsl.Arg{
			{Name: "user", Value: testdsl.Value{Kind: testdsl.FixtureValue, Text: "user"}, Line: 2},
		}},
	}}
	src, diags := testdsl.Generate(testdsl.GenInput{
		Package: testdsl.Package{Name: "views", ImportPath: "example.com/app/views", Dir: dir},
		Tests:   tests,
	})
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	if strings.Contains(string(src), root) {
		t.Fatalf("generated test code contains the temporary folder %s:\n%s", root, src)
	}
}

func TestGenerateTestFile(t *testing.T) {
	t.Parallel()

	tests := []*testdsl.Test{{
		Name: "administrator",
		File: "/tmp/views/profile_test.lbt",
		Line: 1,
		Render: testdsl.Render{Template: "UserProfile", Line: 2, Args: []testdsl.Arg{
			{Name: "name", Value: testdsl.Value{Kind: testdsl.StringValue, Text: "Alice"}, Line: 2},
			{Name: "canAdminister", Value: testdsl.Value{Kind: testdsl.BoolValue, Bool: true}, Line: 2},
		}},
		Expects: []testdsl.Expectation{
			{Kind: testdsl.ElementText, Selector: "h1", Text: "Alice", Line: 3},
		},
	}}
	src, diags := testdsl.Generate(testdsl.GenInput{
		Package: testdsl.Package{Name: "views", ImportPath: "example.com/app/views", Dir: "/tmp/views"},
		Tests:   tests,
	})
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	text := string(src)
	for _, want := range []string{
		"//go:build libretto_test",
		"package views",
		"props := NewUserProfileProps()",
		`props.Name = "Alice"`,
		"props.CanAdminister = true",
		"RenderUserProfile(context.Background(), &buf, props)",
		`{Kind: tmpltest.ElementText, Selector: "h1", Text: "Alice", Line: 3}`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("generated file is missing %q:\n%s", want, text)
		}
	}
}
