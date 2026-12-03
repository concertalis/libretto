package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto/syntax"
)

// updateTokens rewrites the token golden after an intentional lexer change.
var updateTokens = flag.Bool("update-tokens", false, "rewrite testdata/tokens/golden.json")

// TestTokensGolden pins the token dump for the LSP fixture workspace. Running
// with -update-tokens refreshes it in the same commit as the lexer change.
func TestTokensGolden(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	report, err := buildTokens(filepath.Join("testdata", "protocol", "lsp", "workspace"))
	if err != nil {
		t.Fatalf("buildTokens: %v", err)
	}
	got, err := encodeTokens(report)
	if err != nil {
		t.Fatalf("encodeTokens: %v", err)
	}

	golden := filepath.Join("testdata", "tokens", "golden.json")
	if *updateTokens {
		if writeErr := os.WriteFile(golden, got, 0o600); writeErr != nil {
			t.Fatalf("write golden: %v", writeErr)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("token dump no longer matches the lexer; rerun with -update-tokens:\n%s", got)
	}
}

// TestTokensGoldenIncludesNonASCII proves the dump carries a multi-byte file
// and its text survives byte-for-byte, so a client's column arithmetic is
// tested against something wider than ASCII.
func TestTokensGoldenIncludesNonASCII(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	report, err := buildTokens(filepath.Join("testdata", "protocol", "lsp", "workspace"))
	if err != nil {
		t.Fatalf("buildTokens: %v", err)
	}
	var unicode *tokenFile
	for i := range report.Files {
		if strings.HasSuffix(report.Files[i].File, "unicode.lbt") {
			unicode = &report.Files[i]
			break
		}
	}
	if unicode == nil {
		t.Fatal("the golden dump has no unicode.lbt file")
	}
	var text strings.Builder
	for _, tok := range unicode.Tokens {
		text.WriteString(tok.Text)
	}
	for _, want := range []string{"é", "—", "ünïcode"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("unicode.lbt token text lost %q: %q", want, text.String())
		}
	}
}

// TestTokenKindsComeFromTheLexer proves the wire vocabulary is the lexer's own:
// every kind constant has a name, and every kind in the dump is one of those
// names.
func TestTokenKindsComeFromTheLexer(t *testing.T) {
	names := make(map[string]bool, int(syntax.TokenPercent)+1)
	for kind := syntax.TokenEOF; kind <= syntax.TokenPercent; kind++ {
		name := kind.String()
		if strings.HasPrefix(name, "TokenKind(") {
			t.Fatalf("kind %d has no name", kind)
		}
		names[name] = true
	}

	t.Chdir(filepath.Join("..", ".."))
	report, err := buildTokens(filepath.Join("testdata", "protocol", "lsp", "workspace"))
	if err != nil {
		t.Fatalf("buildTokens: %v", err)
	}
	seen := make(map[string]bool)
	for _, file := range report.Files {
		for _, tok := range file.Tokens {
			if !names[tok.Kind] {
				t.Errorf("%s: kind %q is not a lexer constant", file.File, tok.Kind)
			}
			seen[tok.Kind] = true
		}
	}
	if len(seen) < 10 {
		t.Errorf("the fixtures exercise only %d token kinds: %v", len(seen), seen)
	}
}

// TestTokensJSONCommand runs the command a client runs and checks the document
// shape promised by the CLI reference.
func TestTokensJSONCommand(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir)
	write(t, dir, "views/card.lbt", "@template Card(title: string)\n<h1>{{ title }}</h1>\n")

	code, out := captureStdout(t, func() int {
		return run([]string{"tokens", "--json", filepath.Join(dir, "views")})
	})
	if code != exitOK {
		t.Fatalf("exit = %d, want %d\n%s", code, exitOK, out)
	}
	var report tokensReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if report.Schema != "libretto.tokens.v1" {
		t.Fatalf("schema = %q", report.Schema)
	}
	if len(report.Files) != 1 {
		t.Fatalf("files = %d, want 1", len(report.Files))
	}
	file := report.Files[0]
	if !strings.HasSuffix(file.File, "views/card.lbt") {
		t.Fatalf("file = %q", file.File)
	}
	if len(file.Tokens) == 0 {
		t.Fatal("no tokens emitted")
	}
	first := file.Tokens[0]
	if first.Kind != syntax.TokenAt.String() || first.Text != "@" {
		t.Fatalf("first token = %+v", first)
	}
	if first.Span.File != file.File || first.Span.StartLine != 1 || first.Span.StartColumn != 1 {
		t.Fatalf("first span = %+v", first.Span)
	}
	if last := file.Tokens[len(file.Tokens)-1]; last.Kind != syntax.TokenEOF.String() {
		t.Fatalf("last kind = %q, want %q", last.Kind, syntax.TokenEOF)
	}
}
