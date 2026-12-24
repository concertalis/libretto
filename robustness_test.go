package libretto_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto"
)

const malformedTypeTemplate = "@template ListPage(names: []string, title: string?)\n<ul></ul>\n"

func TestMalformedTypeTemplateReportsDiagnostic(t *testing.T) {
	root := filepath.Join(t.TempDir(), "checkout")
	writePortableModule(t, root, map[string]string{
		"views/list_page.lbt": malformedTypeTemplate,
	})
	cfg := libretto.Config{Workspace: libretto.Workspace{Dir: root}, Entry: "views"}

	info, diags, err := libretto.Check(context.Background(), cfg)
	if err != nil {
		t.Fatalf("check environment error: %v", err)
	}
	if info == nil {
		t.Fatal("Check returned nil Info")
	}
	if !diags.HasErrors() {
		t.Fatalf("check reported no error diagnostic: %v", diags)
	}

	program, err := libretto.Compile(context.Background(), cfg)
	if program == nil {
		t.Fatal("Compile returned nil Program")
	}
	if !program.Diags.HasErrors() {
		t.Fatalf("compile reported no error diagnostic: %v (err=%v)", program.Diags, err)
	}
}

func TestDiagnosticsAndSymbolsKeepFullPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "checkout")
	writePortableModule(t, root, map[string]string{
		"internal/views/broken.lbt": "@template Broken(title: string)\n<h1>{{ missing }}</h1>\n",
		"internal/good/ok.lbt":      portableTemplate,
	})
	brokenPath := filepath.Join(root, "internal", "views", "broken.lbt")
	t.Chdir(filepath.Join(root, "internal"))

	cfg := libretto.Config{Entry: "./views"}
	info, diags, err := libretto.Check(context.Background(), cfg)
	if err != nil {
		t.Fatalf("check environment error: %v", err)
	}
	if !diags.HasErrors() {
		t.Fatalf("check reported no error diagnostic: %v", diags)
	}
	found := false
	for _, d := range diags {
		if d.Span.File != brokenPath {
			t.Fatalf("diagnostic path = %q, want %q (%s)", d.Span.File, brokenPath, d)
		}
		found = true
	}
	if !found {
		t.Fatal("no diagnostics reported")
	}
	for _, key := range []string{"Broken", "Broken.title"} {
		sym, ok := info.Symbols[key]
		if !ok {
			t.Fatalf("symbol %q missing from info", key)
		}
		if sym.Span.File != brokenPath {
			t.Fatalf("symbol %q span path = %q, want %q", key, sym.Span.File, brokenPath)
		}
	}
	for _, d := range diags {
		if d.Span.File != brokenPath {
			t.Fatalf("Check diagnostic path = %q, want %q", d.Span.File, brokenPath)
		}
	}

	program, _ := libretto.Compile(context.Background(), cfg)
	if program == nil || !program.Diags.HasErrors() {
		t.Fatalf("compile did not report diagnostics: %#v", program)
	}
	for _, d := range program.Diags {
		if d.Span.File != brokenPath {
			t.Fatalf("Compile diagnostic path = %q, want %q", d.Span.File, brokenPath)
		}
	}

	goodCfg := libretto.Config{Entry: "./good"}
	pkg := compilePackage(t, goodCfg)
	goodPath := filepath.Join(root, "internal", "good", "ok.lbt")
	sym, ok := pkg.Types.Symbols["UserPage"]
	if !ok {
		t.Fatal("UserPage symbol missing from compiled program")
	}
	if sym.Span.File != goodPath {
		t.Fatalf("compiled symbol path = %q, want %q", sym.Span.File, goodPath)
	}
	if len(pkg.Files) != 1 || !strings.Contains(string(pkg.Files[0].Content), "// RenderUserPage renders internal/good/ok.lbt.") {
		t.Fatalf("generated file did not keep the portable path:\n%s", pkg.Files[0].Content)
	}
	for _, entry := range pkg.SourceMaps[0].Entries {
		if entry.Original.File != "internal/good/ok.lbt" {
			t.Fatalf("source map path = %q, want internal/good/ok.lbt", entry.Original.File)
		}
	}
}
