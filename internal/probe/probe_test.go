package probe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/concertalis/libretto/internal/probe"
	"github.com/concertalis/libretto/internal/probe/diag"
	"github.com/concertalis/libretto/internal/probe/lsp"
	"github.com/concertalis/libretto/internal/probe/markup"
	"github.com/concertalis/libretto/internal/probe/source"
)

func TestVersion(t *testing.T) {
	t.Parallel()

	if probe.Version != "0.1.1" {
		t.Fatalf("Version = %q, want 0.1.1", probe.Version)
	}
}

func TestCompileReturnsAProgram(t *testing.T) {
	t.Parallel()

	program, err := probe.Compile(t.Context(), config(t))
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if program == nil {
		t.Fatal("Compile returned a nil Program")
	}
}

func TestCompileRejectsAnIncompleteConfig(t *testing.T) {
	t.Parallel()

	program, err := probe.Compile(t.Context(), probe.Config{})
	if err == nil {
		t.Fatal("Compile with no workspace: got nil error")
	}
	if program == nil {
		t.Fatal("Compile must return a non-nil Program on failure")
	}
}

func TestCompileHonoursCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	program, err := probe.Compile(ctx, config(t))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Compile: got %v, want context.Canceled", err)
	}
	if program == nil {
		t.Fatal("Compile must return a non-nil Program on cancellation")
	}
}

func TestCheckSeparatesEnvironmentFromDiagnostics(t *testing.T) {
	t.Parallel()

	info, diags, err := probe.Check(t.Context(), config(t))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info == nil {
		t.Fatal("Check returned a nil Info")
	}
	if len(diags) != 0 {
		t.Fatalf("Check: got %d diagnostics, want 0", len(diags))
	}

	info, _, err = probe.Check(t.Context(), probe.Config{})
	if err == nil {
		t.Fatal("Check with no workspace: got nil error")
	}
	if info == nil {
		t.Fatal("Check must return a non-nil Info on failure")
	}
}

func TestSpanString(t *testing.T) {
	t.Parallel()

	span := source.Span{
		File:  "templates/user.lbt",
		Start: source.Pos{Line: 12, Column: 7},
		End:   source.Pos{Line: 12, Column: 14},
	}
	if got, want := span.String(), "templates/user.lbt:12:7"; got != want {
		t.Fatalf("Span.String() = %q, want %q", got, want)
	}
}

func TestDiagnosticList(t *testing.T) {
	t.Parallel()

	warning := diag.Diagnostic{
		Code:     "LB3001",
		Severity: diag.Warning,
		Span:     source.Span{File: "a.lbt", Start: source.Pos{Line: 1, Column: 2}},
		Message:  "unclosed element",
	}
	failure := diag.Diagnostic{
		Code:     "LB2001",
		Severity: diag.Error,
		Span:     source.Span{File: "a.lbt", Start: source.Pos{Line: 4, Column: 1}},
		Message:  "unknown field",
	}

	if got, want := warning.Error(), "a.lbt:1:2: unclosed element"; got != want {
		t.Fatalf("Diagnostic.Error() = %q, want %q", got, want)
	}
	if (diag.List{warning}).HasErrors() {
		t.Error("a warning list reported an error")
	}
	list := diag.List{warning, failure}
	if !list.HasErrors() {
		t.Error("a list with an error diagnostic reported none")
	}
	if got := list.Error(); !strings.Contains(got, "unclosed element") || !strings.Contains(got, "2 diagnostics") {
		t.Errorf("List.Error() = %q, want the first diagnostic and the count", got)
	}

	// A nil List still satisfies error and does not render empty, which is why
	// Compile returns nil rather than an empty List when it succeeds.
	var empty diag.List
	if empty.HasErrors() {
		t.Error("the empty list reported an error")
	}
	if empty.Error() == "" {
		t.Error("the empty list rendered an empty string")
	}
}

func TestMarkupTrustedValues(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		wantText string
		got      markup.Value
		wantKind markup.Kind
	}{
		{"html", "<b>hi</b>", markup.TrustHTML("<b>hi</b>"), markup.HTML},
		{"attr", "a&b", markup.TrustAttr("a&b"), markup.Attr},
		{"url", "/a?b=c", markup.TrustURL("/a?b=c"), markup.URL},
		{"js", "1 < 2", markup.TrustJS("1 < 2"), markup.JS},
		{"css", "color: red", markup.TrustCSS("color: red"), markup.CSS},
	} {
		if tc.got.Kind() != tc.wantKind {
			t.Errorf("%s: Kind() = %d, want %d", tc.name, tc.got.Kind(), tc.wantKind)
		}
		if tc.got.String() != tc.wantText {
			t.Errorf("%s: String() = %q, want %q", tc.name, tc.got.String(), tc.wantText)
		}
	}
}

func TestLSPServeHandshake(t *testing.T) {
	t.Parallel()

	in := new(bytes.Buffer)
	frame(t, in, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}})
	frame(t, in, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "shutdown"})
	frame(t, in, map[string]any{"jsonrpc": "2.0", "method": "exit"})

	out := new(bytes.Buffer)
	server := lsp.New(probe.Workspace{Dir: t.TempDir()})
	if err := server.Serve(t.Context(), in, out); err != nil {
		t.Fatalf("Serve: %v", err)
	}

	got := responses(t, out.Bytes())
	if len(got) != 2 {
		t.Fatalf("got %d responses, want 2", len(got))
	}
	result, ok := got[0]["result"].(map[string]any)
	if !ok {
		t.Fatalf("initialize result = %v, want an object", got[0]["result"])
	}
	if _, hasCapabilities := result["capabilities"]; !hasCapabilities {
		t.Error("initialize result has no capabilities")
	}
	shutdown, ok := got[1]["result"]
	if !ok {
		t.Fatal("shutdown response has no result")
	}
	if shutdown != nil {
		t.Errorf("shutdown result = %v, want null", shutdown)
	}
	if _, ok := got[1]["error"]; ok {
		t.Error("shutdown returned an error")
	}
}

func TestLSPServeStopsOnCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := lsp.New(probe.Workspace{Dir: t.TempDir()}).Serve(ctx, new(bytes.Buffer), new(bytes.Buffer))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Serve: got %v, want context.Canceled", err)
	}
}

func config(t *testing.T) probe.Config {
	t.Helper()

	return probe.Config{
		Workspace: probe.Workspace{Dir: t.TempDir(), ModulePath: "example.com/app"},
		Entry:     "templates",
	}
}

// frame writes one Content-Length framed JSON message.
func frame(t *testing.T, w *bytes.Buffer, payload map[string]any) {
	t.Helper()

	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal %v: %v", payload, err)
	}
	if _, err := w.WriteString("Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n"); err != nil {
		t.Fatalf("write header: %v", err)
	}
	if _, err := w.Write(body); err != nil {
		t.Fatalf("write body: %v", err)
	}
}

// responses decodes every framed message the server wrote.
func responses(t *testing.T, out []byte) []map[string]any {
	t.Helper()

	var got []map[string]any
	rest := out
	for len(rest) > 0 {
		headerEnd := bytes.Index(rest, []byte("\r\n\r\n"))
		if headerEnd < 0 {
			t.Fatalf("response has no header terminator: %q", rest)
		}
		length := contentLength(t, string(rest[:headerEnd]))
		body := rest[headerEnd+4:]
		if len(body) < length {
			t.Fatalf("response body is %d bytes, want %d", len(body), length)
		}
		decoded := map[string]any{}
		if err := json.Unmarshal(body[:length], &decoded); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		got = append(got, decoded)
		rest = body[length:]
	}
	return got
}

func contentLength(t *testing.T, header string) int {
	t.Helper()

	for line := range strings.SplitSeq(header, "\r\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			continue
		}
		length, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			t.Fatalf("Content-Length %q: %v", value, err)
		}
		return length
	}
	t.Fatalf("header has no Content-Length: %q", header)
	return 0
}
