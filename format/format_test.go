package format_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto/format"
)

// TestSourceIsIdempotentOnFixtures is the v0.1.0 formatter contract: a second
// pass changes nothing, including the malformed fixtures, where Source returns
// the input unchanged.
func TestSourceIsIdempotentOnFixtures(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob("../syntax/testdata/grammar/*.lbt")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("no grammar fixtures")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			once, _ := format.Source(src)
			twice, _ := format.Source(once)
			if !bytes.Equal(once, twice) {
				t.Fatalf("not idempotent:\nfirst:\n%s\nsecond:\n%s", once, twice)
			}
		})
	}
}

func TestSourceNormalisesBodyLineEndings(t *testing.T) {
	t.Parallel()

	src := "@template T()\r\n<p>one</p>\r\n<p>two</p>\r\n"
	got, diags := format.Source([]byte(src))
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	if strings.Contains(string(got), "\r") {
		t.Fatalf("body still has a carriage return: %q", got)
	}
	if !strings.HasSuffix(string(got), "\n") || strings.HasSuffix(string(got), "\n\n") {
		t.Fatalf("want exactly one trailing newline, got %q", got)
	}
}

func TestSourcePreservesCommentsAndRawText(t *testing.T) {
	t.Parallel()

	src := "@template T()\r\n{{!-- keep\r\nthis --}}\r\n<pre>  a\r\n  b</pre>\r\n"
	got, diags := format.Source([]byte(src))
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	out := string(got)
	if !strings.Contains(out, "keep\r\nthis") {
		t.Fatalf("comment changed: %q", out)
	}
	if !strings.Contains(out, "<pre>  a\r\n  b</pre>") {
		t.Fatalf("preformatted text changed: %q", out)
	}
}

func TestSourcePreservesAttributeValues(t *testing.T) {
	t.Parallel()

	src := "@template T()\n<a title=\"first\r\nsecond\">x</a>\n"
	got, _ := format.Source([]byte(src))
	if !strings.Contains(string(got), "first\r\nsecond") {
		t.Fatalf("attribute value changed: %q", got)
	}
}

func TestSourceReturnsInputOnParseError(t *testing.T) {
	t.Parallel()

	src := []byte("@template T()\n<p>{{ name </p>\n")
	got, diags := format.Source(src)
	if !diags.HasErrors() {
		t.Fatal("expected a parse error")
	}
	if !bytes.Equal(got, src) {
		t.Fatalf("a parse error must return the input unchanged:\n got %q\nwant %q", got, src)
	}
}

func TestSourceTrimsTrailingBlankLines(t *testing.T) {
	t.Parallel()

	got, _ := format.Source([]byte("@template T()\n<p>x</p>\n\n\n"))
	if want := "@template T()\n<p>x</p>\n"; string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
