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
