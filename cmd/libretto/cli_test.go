package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckJSONEmitsDiagnostics(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir)
	write(t, dir, "views/card.lbt", "@template Card(title: string)\n<h1>{{ missing }}</h1>\n")

	code, out := captureStdout(t, func() int {
		return run([]string{"check", "--format=json", filepath.Join(dir, "views")})
	})
	if code != exitFailure {
		t.Fatalf("exit = %d, want %d\n%s", code, exitFailure, out)
	}
	var report struct {
		Schema      string `json:"schema"`
		Diagnostics []struct {
			Code     string `json:"code"`
			Severity string `json:"severity"`
			Message  string `json:"message"`
			Line     int    `json:"line"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if report.Schema != "libretto.check.v1" {
		t.Fatalf("schema = %q", report.Schema)
	}
	if len(report.Diagnostics) == 0 {
		t.Fatalf("no diagnostics:\n%s", out)
	}
	if !strings.HasPrefix(report.Diagnostics[0].Code, "LB") {
		t.Fatalf("diagnostic code = %q", report.Diagnostics[0].Code)
	}
}

func TestFmtIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir)
	path := filepath.Join(dir, "views", "card.lbt")
	write(t, dir, "views/card.lbt", "@template Card(title: string)\r\n<h1>{{ title }}</h1>\r\n\r\n\r\n")

	if code, out := captureStdout(t, func() int { return run([]string{"fmt", path}) }); code != exitOK {
		t.Fatalf("first fmt exit = %d\n%s", code, out)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if bytes.Contains(first, []byte("\r")) {
		t.Fatalf("fmt left a carriage return: %q", first)
	}
	if code, out := captureStdout(t, func() int { return run([]string{"fmt", "--check", path}) }); code != exitOK {
		t.Fatalf("second fmt --check exit = %d\n%s", code, out)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("fmt is not idempotent:\nfirst:  %q\nsecond: %q", first, second)
	}
}

func TestCompileDryRunJSON(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir)
	write(t, dir, "views/card.lbt", "@template Card(title: string)\n<h1>{{ title }}</h1>\n")

	code, out := captureStdout(t, func() int {
		return run([]string{"compile", "--dry-run", "--format=json", filepath.Join(dir, "views")})
	})
	if code != exitOK {
		t.Fatalf("exit = %d\n%s", code, out)
	}
	var report struct {
		Schema string   `json:"schema"`
		Files  []string `json:"files"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if report.Schema != "libretto.compile.v1" {
		t.Fatalf("schema = %q", report.Schema)
	}
	if len(report.Files) != 1 {
		t.Fatalf("files = %v", report.Files)
	}
	if _, err := os.Stat(filepath.Join(dir, "views", "card_lbt.go")); !os.IsNotExist(err) {
		t.Fatalf("--dry-run wrote a file: %v", err)
	}
}

func TestCheckReportsFullPathsFromNestedDirectory(t *testing.T) {
	root := t.TempDir()
	writeModule(t, root)
	write(t, root, "internal/views/broken.lbt", "@template Broken(title: string)\n<h1>{{ missing }}</h1>\n")
	broken := filepath.Join(root, "internal", "views", "broken.lbt")
	t.Chdir(filepath.Join(root, "internal"))

	code, out := captureStdout(t, func() int {
		return run([]string{"check", "--format=json", "./views"})
	})
	if code != exitFailure {
		t.Fatalf("json exit = %d, want %d\n%s", code, exitFailure, out)
	}
	var report struct {
		Diagnostics []struct {
			File string `json:"file"`
			Code string `json:"code"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if len(report.Diagnostics) == 0 {
		t.Fatalf("no diagnostics:\n%s", out)
	}
	for _, d := range report.Diagnostics {
		if d.File != broken {
			t.Fatalf("json diagnostic file = %q, want %q", d.File, broken)
		}
	}

	code, errOut := captureStderr(t, func() int {
		return run([]string{"check", "./views"})
	})
	if code != exitFailure {
		t.Fatalf("text exit = %d, want %d\n%s", code, exitFailure, errOut)
	}
	if !strings.Contains(errOut, broken+":2:") {
		t.Fatalf("text diagnostic did not name %s:2:\n%s", broken, errOut)
	}
}

func TestCheckReportsDiagnosticForMalformedType(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir)
	write(t, dir, "views/list_page.lbt", "@template ListPage(names: []string, title: string?)\n<ul></ul>\n")
	code, errOut := captureStderr(t, func() int {
		return run([]string{"check", filepath.Join(dir, "views")})
	})
	if code != exitFailure {
		t.Fatalf("exit = %d, want %d\n%s", code, exitFailure, errOut)
	}
	if strings.TrimSpace(errOut) == "" {
		t.Fatal("malformed type produced no diagnostic")
	}
}

func TestCompileIsByteStableAcrossFoldersAndWorkingDirectories(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "a")
	rootB := filepath.Join(t.TempDir(), "deep", "b")
	template := "@template UserPage(title: string)\n<h1>{{ title }}</h1>\n"
	for _, root := range []string{rootA, rootB} {
		writeModule(t, root)
		write(t, root, "views/user_page.lbt", template)
	}
	compileAt := func(root, cwd, entry string) []byte {
		t.Helper()
		t.Chdir(cwd)
		code, out := captureStdout(t, func() int { return run([]string{"compile", entry}) })
		if code != exitOK {
			t.Fatalf("compile %q from %s: exit = %d\n%s", entry, cwd, code, out)
		}
		generated, err := os.ReadFile(filepath.Join(root, "views", "user_page_lbt.go"))
		if err != nil {
			t.Fatalf("read generated file: %v", err)
		}
		if strings.Contains(string(generated), root) || strings.Contains(string(generated), cwd) {
			t.Fatalf("generated file contains a local path:\n%s", generated)
		}
		return generated
	}

	baseline := compileAt(rootA, rootA, "views")
	for _, want := range []string{
		"// RenderUserPage renders views/user_page.lbt.",
		"//line user_page.lbt:1:1",
	} {
		if !strings.Contains(string(baseline), want) {
			t.Fatalf("generated file is missing %q:\n%s", want, baseline)
		}
	}
	if got := compileAt(rootB, rootB, "views"); !bytes.Equal(got, baseline) {
		t.Fatalf("another folder produced different bytes:\n%s", got)
	}
	outside := t.TempDir()
	relative, err := filepath.Rel(outside, filepath.Join(rootA, "views"))
	if err != nil {
		t.Fatalf("relative path: %v", err)
	}
	cases := []struct {
		name  string
		root  string
		cwd   string
		entry string
	}{
		{name: "relative entry from another directory", root: rootA, cwd: outside, entry: relative},
		{name: "absolute entry from another directory", root: rootA, cwd: outside, entry: filepath.Join(rootA, "views")},
		{name: "relative entry inside the package", root: rootA, cwd: filepath.Join(rootA, "views"), entry: "."},
	}
	for _, item := range cases {
		if got := compileAt(item.root, item.cwd, item.entry); !bytes.Equal(got, baseline) {
			t.Fatalf("%s produced different bytes:\n%s", item.name, got)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(rootA, link); err == nil {
		if got := compileAt(rootA, outside, filepath.Join(link, "views")); !bytes.Equal(got, baseline) {
			t.Fatalf("symlinked entry produced different bytes:\n%s", got)
		}
	}
}

func TestCompletionScripts(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		code, out := captureStdout(t, func() int { return run([]string{"completion", shell}) })
		if code != exitOK {
			t.Fatalf("%s exit = %d\n%s", shell, code, out)
		}
		if !strings.Contains(out, "libretto") {
			t.Fatalf("%s script does not name libretto:\n%s", shell, out)
		}
	}
	if code, _ := captureStdout(t, func() int { return run([]string{"completion", "tcsh"}) }); code != exitUsage {
		t.Fatalf("unknown shell exit = %d, want %d", code, exitUsage)
	}
}

// captureStdout runs fn with os.Stdout redirected to a pipe. The pipe is read
// while fn runs: a pipe holds only a few kilobytes on Windows, so a command
// that prints a JSON document larger than the buffer would block forever on
// its write if the read waited until fn returned.
func captureStdout(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	old := os.Stdout
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = write
	var readErr error
	done := make(chan string, 1)
	go func() {
		content, err := io.ReadAll(read)
		readErr = err
		done <- string(content)
	}()
	code := fn()
	if closeErr := write.Close(); closeErr != nil {
		t.Fatalf("close: %v", closeErr)
	}
	os.Stdout = old
	content := <-done
	if readErr != nil {
		t.Fatalf("read: %v", readErr)
	}
	return code, content
}

// captureStderr runs fn with os.Stderr redirected to a pipe.
func captureStderr(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	old := os.Stderr
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stderr = write
	var readErr error
	done := make(chan string, 1)
	go func() {
		content, err := io.ReadAll(read)
		readErr = err
		done <- string(content)
	}()
	code := fn()
	if closeErr := write.Close(); closeErr != nil {
		t.Fatalf("close: %v", closeErr)
	}
	os.Stderr = old
	content := <-done
	if readErr != nil {
		t.Fatalf("read: %v", readErr)
	}
	return code, content
}

// writeModule creates the minimal Go module a command needs.
func writeModule(t *testing.T, dir string) {
	t.Helper()
	write(t, dir, "go.mod", "module example.com/fixture\n\ngo 1.27\n")
}

// write creates one file under root.
func write(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
