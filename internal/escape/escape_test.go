package escape

import (
	"strings"
	"testing"
)

func TestHTML(t *testing.T) {
	got := HTML(`<a href="x">&'+` + "\x00" + `</a>`)
	want := "&lt;a href=&#34;x&#34;&gt;&amp;&#39;&#43;\uFFFD&lt;/a&gt;"
	if got != want {
		t.Fatalf("HTML = %q, want %q", got, want)
	}
}

func TestAttr(t *testing.T) {
	got := Attr("a\"b'c&d")
	want := "a&#34;b&#39;c&amp;d"
	if got != want {
		t.Fatalf("Attr = %q, want %q", got, want)
	}
}

func TestURLAllowsRelativeAndHTTP(t *testing.T) {
	cases := map[string]string{
		"/profile?id=1&tab=posts": "/profile?id=1&amp;tab=posts",
		"https://example.com/a b": "https://example.com/a%20b",
		"mailto:a@example.com":    "mailto:a@example.com",
		"a%2Fb":                   "a%2Fb",
	}
	for in, want := range cases {
		got, err := URL(in)
		if err != nil {
			t.Fatalf("URL(%q): %v", in, err)
		}
		if got != want {
			t.Fatalf("URL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestURLRejectsScriptSchemes(t *testing.T) {
	for _, in := range []string{
		"javascript:alert(1)",
		"JavaScript:alert(1)",
		"  javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
	} {
		if _, err := URL(in); err == nil {
			t.Fatalf("URL(%q) accepted an unsafe scheme", in)
		}
	}
}

func TestURLDoesNotTreatAControlByteAsAScheme(t *testing.T) {
	got, err := URL("java\tscript:alert(1)")
	if err != nil {
		t.Fatalf("a control byte should make the value a relative URL: %v", err)
	}
	if !strings.HasPrefix(got, "java%09script:") {
		t.Fatalf("URL should percent-encode the control byte, got %q", got)
	}
}

func TestJS(t *testing.T) {
	got := JS("</script>\"x\"")
	want := "\\u003C\\u002Fscript\\u003E\\u0022x\\u0022"
	if got != want {
		t.Fatalf("JS = %q, want %q", got, want)
	}
}

func TestCSS(t *testing.T) {
	got := CSS("</style>red")
	want := "\\00003C \\00002F style\\00003E red"
	if got != want {
		t.Fatalf("CSS = %q, want %q", got, want)
	}
}
