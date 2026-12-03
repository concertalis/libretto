package tmpltest_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/internal/testdsl"
	"github.com/concertalis/libretto/tmpltest"
)

// TestRunPassesAndReportsFailure compiles a real fixture module, generates the
// render functions, and runs the provisional DSL through a child go test.
func TestRunPassesAndReportsFailure(t *testing.T) {
	root := t.TempDir()
	repo := repoRoot(t)
	writeFile(t, root, "go.mod", "module example.com/fixture\n\ngo 1.27\n\nrequire github.com/concertalis/libretto v0.0.0\n\nreplace github.com/concertalis/libretto => "+repo+"\n")
	copyFile(t, filepath.Join(repo, "go.sum"), filepath.Join(root, "go.sum"))
	writeFile(t, root, "views/card.lbt", "@template Card(title: string)\n<h1>{{ title }}</h1>\n")

	cfg := libretto.Config{
		Workspace: libretto.Workspace{Dir: root, ModulePath: "example.com/fixture"},
		Entry:     "views",
	}

	writeFile(t, root, "views/card_test.lbt", `@test "card shows the title"
render Card(title: "Alice")
expect element("h1").text == "Alice"
@end
`)
	results, err := testdsl.Run(cfg)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(results) != 1 || results[0].Status != "pass" {
		t.Fatalf("results = %+v", results)
	}

	writeFile(t, root, "views/card_test.lbt", `@test "card shows the wrong title"
render Card(title: "Alice")
expect element("h1").text == "Bob"
@end
`)
	results, err = testdsl.Run(cfg)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(results) != 1 || results[0].Status != "fail" {
		t.Fatalf("results = %+v", results)
	}
	if !strings.Contains(results[0].Output, "Bob") {
		t.Fatalf("failure output = %q", results[0].Output)
	}
}

// TestRunWrapper exercises the stable tmpltest.Run surface, including the
// subtest it creates for each @test block.
func TestRunWrapper(t *testing.T) {
	root := t.TempDir()
	repo := repoRoot(t)
	writeFile(t, root, "go.mod", "module example.com/fixture\n\ngo 1.27\n\nrequire github.com/concertalis/libretto v0.0.0\n\nreplace github.com/concertalis/libretto => "+repo+"\n")
	copyFile(t, filepath.Join(repo, "go.sum"), filepath.Join(root, "go.sum"))
	writeFile(t, root, "views/card.lbt", "@template Card(title: string)\n<h1>{{ title }}</h1>\n")
	writeFile(t, root, "views/card_test.lbt", `@test "card shows the title"
render Card(title: "Alice")
expect element("h1").text == "Alice"
@end
`)
	tmpltest.Run(t, libretto.Config{
		Workspace: libretto.Workspace{Dir: root, ModulePath: "example.com/fixture"},
		Entry:     "views",
	})
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	content, err := os.ReadFile(from)
	if err != nil {
		t.Fatalf("read %s: %v", from, err)
	}
	if err := os.WriteFile(to, content, 0o600); err != nil {
		t.Fatalf("write %s: %v", to, err)
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Dir(dir)
}
