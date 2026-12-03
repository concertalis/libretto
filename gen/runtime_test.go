package gen_test

import "testing"

// TestGeneratedCodeEscapesAtRuntime renders a generated template with a hostile
// payload and checks the output, not just the generated source. It is the
// security corpus's executable half: every sink must escape at runtime and an
// unsafe URL must fail the render.
func TestGeneratedCodeEscapesAtRuntime(t *testing.T) {
	compile(t, fixture{
		templates: map[string]string{
			"views/runtime.lbt": `@template Runtime(value: string, link: string)
<p title="{{ value }}">{{ value }}</p>
<a href="{{ link }}">x</a>
<script>var x = "{{ value }}";</script>
<style>.x { content: "{{ value }}"; }</style>
<pre>{{ value }}</pre>
`,
		},
		testFiles: map[string]string{
			"views/runtime_test.go": `package views

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestGeneratedEscaping(t *testing.T) {
	payload := "<script>alert(\"x\")</script>&'"
	var b bytes.Buffer
	err := RenderRuntime(context.Background(), &b, RuntimeProps{Value: payload, Link: "/ok?x=1&y=2"})
	if err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Contains(out, "<script>alert") {
		t.Fatalf("raw script payload survived: %s", out)
	}
	if !strings.Contains(out, "&lt;script&gt;") {
		t.Fatalf("text was not HTML-escaped: %s", out)
	}
	if !strings.Contains(out, "\\u003Cscript\\u003E") {
		t.Fatalf("script body was not JS-escaped: %s", out)
	}
	if !strings.Contains(out, "\\00003C script") {
		t.Fatalf("style body was not CSS-escaped: %s", out)
	}
	if !strings.Contains(out, "href=\"/ok?x=1&amp;y=2\"") {
		t.Fatalf("URL was not attribute-escaped: %s", out)
	}
	err = RenderRuntime(context.Background(), &b, RuntimeProps{Value: payload, Link: "javascript:alert(1)"})
	if err == nil {
		t.Fatal("an unsafe URL should fail the render")
	}
}
`,
		},
	})
}
