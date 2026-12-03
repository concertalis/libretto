package gen_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/gen"
	"github.com/concertalis/libretto/markup"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// securityCase is one fixture's expected outcome. A case either rejects with a
// code or must generate code containing every marker.
type securityCase struct {
	helpers map[string]check.Signature
	reject  string
	contain []string
}

// securityCases is the manifest for testdata/security. The corpus is the files
// on disk; this table names the outcome so a fixture cannot be added without an
// expectation.
var securityCases = map[string]securityCase{
	"html_text.lbt": {
		contain: []string{"bw.HTML(props.Value)"},
	},
	"attribute.lbt": {
		contain: []string{"bw.Attr(props.Value)"},
	},
	"url.lbt": {
		contain: []string{"bw.URL(props.Value)"},
	},
	"js_body.lbt": {
		contain: []string{"bw.JS(props.Value)"},
	},
	"css_body.lbt": {
		contain: []string{"bw.CSS(props.Value)"},
	},
	"css_attr.lbt": {
		contain: []string{"bw.CSS(props.Value)"},
	},
	"url_concat.lbt": {
		contain: []string{"bw.URL(\"/search?q=\" + props.Value)"},
	},
	"trusted_html.lbt": {
		contain: []string{"bw.String(props.Html.String())"},
	},
	"dangerous_javascript.lbt": {
		reject: "LB3001",
	},
	"dangerous_data.lbt": {
		reject: "LB3001",
	},
	"event_handler.lbt": {
		reject: "LB1016",
	},
	"wrong_trusted.lbt": {
		reject: "LB3002",
		helpers: map[string]check.Signature{
			"jsValue": {
				Params:  []check.Type{check.Basic{Name: "string"}},
				Results: []check.Type{check.Trusted{Kind: markup.JS}},
			},
		},
	},
	"wrong_trusted_attr.lbt": {
		reject: "LB3002",
	},
}

func TestSecurityCorpus(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "testdata", "security")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".lbt") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("the security corpus is empty")
	}
	for _, name := range names {
		if _, ok := securityCases[name]; !ok {
			t.Fatalf("%s has no expectation in securityCases", name)
		}
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			runSecurityCase(t, dir, name, securityCases[name])
		})
	}
}

func runSecurityCase(t *testing.T, dir, name string, want securityCase) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	file, parseDiags := syntax.Parse(source.File{Name: name, Content: content})
	if reject(t, want.reject, parseDiags) {
		return
	}
	if parseDiags.HasErrors() {
		t.Fatalf("fixture did not parse:\n%s", dump(parseDiags))
	}
	info, checkDiags := check.Resolve([]*syntax.File{file}, check.Options{Helpers: want.helpers})
	if reject(t, want.reject, checkDiags) {
		return
	}
	if checkDiags.HasErrors() {
		t.Fatalf("check failed:\n%s", dump(checkDiags))
	}
	files, _, genDiags := gen.Generate([]*syntax.File{file}, info)
	if reject(t, want.reject, genDiags) {
		if files != nil {
			t.Fatal("a rejected generation returned files")
		}
		return
	}
	if genDiags.HasErrors() {
		t.Fatalf("generation failed:\n%s", dump(genDiags))
	}
	if len(files) != 1 {
		t.Fatalf("generated %d files, want 1", len(files))
	}
	body := string(files[0].Content)
	for _, marker := range want.contain {
		if !strings.Contains(body, marker) {
			t.Fatalf("generated code does not contain %q:\n%s", marker, body)
		}
	}
}

// reject reports whether the expected code is present.
func reject(t *testing.T, code string, diags diag.List) bool {
	t.Helper()
	if code == "" {
		return false
	}
	for _, d := range diags {
		if string(d.Code) == code {
			return true
		}
	}
	return false
}
