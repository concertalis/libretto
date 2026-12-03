package syntax_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

func TestRoundTrip(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob("testdata/grammar/*.lbt")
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
			file, _ := parseSource(t, filepath.Base(path), string(src))
			if got := string(file.Tree.Print()); got != string(src) {
				t.Fatalf("Print() did not reproduce the source\n got: %q\nwant: %q", got, src)
			}
		})
	}
}

func TestFixturesParseWithoutErrors(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob("testdata/grammar/*.lbt")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	for _, path := range paths {
		switch filepath.Base(path) {
		case "unterminated.lbt", "mismatch.lbt":
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			_, diags := parseSource(t, filepath.Base(path), string(src))
			if diags.HasErrors() {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}

func TestTemplateExample(t *testing.T) {
	t.Parallel()

	file, diags := parseFixture(t, "template.lbt")
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	if file.Template == nil {
		t.Fatal("no template")
	}
	if got := file.Template.Name.Name; got != "UserProfile" {
		t.Fatalf("template name = %q", got)
	}
	if len(file.Template.Params) != 2 {
		t.Fatalf("params = %d, want 2", len(file.Template.Params))
	}

	var imp *syntax.ImportDecl
	for _, n := range file.Tree.Nodes {
		if got, ok := n.(*syntax.ImportDecl); ok {
			imp = got
		}
	}
	if imp == nil {
		t.Fatal("no import")
	}
	if imp.Path != "app/viewmodels" || imp.Name.Name != "UserView" {
		t.Fatalf("import = %q %q, want app/viewmodels UserView", imp.Path, imp.Name.Name)
	}

	heading, ok := findNode(file.Template.Body, syntax.ElementKind).(*syntax.Element)
	if !ok || heading.Name != "h1" {
		t.Fatalf("first element = %#v, want h1", heading)
	}

	cond, ok := findNode(file.Template.Body, syntax.IfKind).(*syntax.If)
	if !ok {
		t.Fatal("no if")
	}
	ident, ok := cond.Cond.(*syntax.Ident)
	if !ok || ident.Name != "canAdminister" {
		t.Fatalf("condition = %#v, want canAdminister", cond.Cond)
	}
	if len(cond.Else) != 0 {
		t.Fatalf("else = %d nodes, want 0", len(cond.Else))
	}

	link, ok := findNode(cond.Then, syntax.ElementKind).(*syntax.Element)
	if !ok || link.Name != "a" {
		t.Fatalf("then element = %#v, want a", link)
	}
	href := findAttr(link, "href")
	if href == nil {
		t.Fatal("link has no href")
	}
	call, ok := href.Value.(*syntax.Call)
	if !ok {
		t.Fatalf("href value = %T, want *syntax.Call", href.Value)
	}
	if fn, ok := call.Fn.(*syntax.Ident); !ok || fn.Name != "route" {
		t.Fatalf("href call = %#v, want route", call.Fn)
	}
	if len(call.Args) != 1 {
		t.Fatalf("href args = %d, want 1", len(call.Args))
	}
	if lit, ok := call.Args[0].Value.(*syntax.Literal); !ok || lit.Value != "admin_dashboard" {
		t.Fatalf("href arg = %#v, want the admin_dashboard literal", call.Args[0].Value)
	}
}

func TestComponentExample(t *testing.T) {
	t.Parallel()

	file, diags := parseFixture(t, "component.lbt")
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	if file.Component == nil {
		t.Fatal("no component")
	}
	if got := file.Component.Name.Name; got != "Card" {
		t.Fatalf("component name = %q", got)
	}
	if len(file.Component.Props) != 2 {
		t.Fatalf("props = %d, want 2", len(file.Component.Props))
	}
	if got := file.Component.Props[0].Type.(*syntax.Ident).Name; got != "string" {
		t.Fatalf("title type = %q", got)
	}
	variant := file.Component.Props[1]
	enum, ok := variant.Type.(*syntax.Call)
	if !ok {
		t.Fatalf("variant type = %T, want *syntax.Call", variant.Type)
	}
	if fn, isIdent := enum.Fn.(*syntax.Ident); !isIdent || fn.Name != "enum" {
		t.Fatalf("variant type call = %#v, want enum", enum.Fn)
	}
	if def, isLiteral := variant.Default.(*syntax.Literal); !isLiteral || def.Value != "default" {
		t.Fatalf("variant default = %#v", variant.Default)
	}

	if len(file.Component.Slots) != 2 {
		t.Fatalf("slots = %d, want 2", len(file.Component.Slots))
	}
	if !file.Component.Slots[0].Required || file.Component.Slots[0].Name.Name != "body" {
		t.Fatalf("slot 0 = %#v, want body required", file.Component.Slots[0])
	}
	if file.Component.Slots[1].Required || file.Component.Slots[1].Name.Name != "footer" {
		t.Fatalf("slot 1 = %#v, want footer optional", file.Component.Slots[1])
	}

	article, ok := findNode(file.Component.Body, syntax.ElementKind).(*syntax.Element)
	if !ok || article.Name != "article" {
		t.Fatalf("body element = %#v, want article", article)
	}
	class := findAttr(article, "class")
	if class == nil {
		t.Fatal("article has no class")
	}
	concat, ok := class.Value.(*syntax.Concat)
	if !ok {
		t.Fatalf("class value = %T, want *syntax.Concat", class.Value)
	}
	if len(concat.Parts) != 2 {
		t.Fatalf("class parts = %d, want 2", len(concat.Parts))
	}
	if lit, isLiteral := concat.Parts[0].(*syntax.Literal); !isLiteral || lit.Value != "card card-" {
		t.Fatalf("class prefix = %#v", concat.Parts[0])
	}

	render, ok := findRender(article.Body, "body")
	if !ok {
		t.Fatal("no childless @render body")
	}
	if len(render.Body) != 0 {
		t.Fatalf("childless render body = %d, want 0", len(render.Body))
	}

	cond, ok := findNode(article.Body, syntax.IfKind).(*syntax.If)
	if !ok {
		t.Fatal("no if inside the article")
	}
	sel, ok := cond.Cond.(*syntax.Selector)
	if !ok {
		t.Fatalf("condition = %T, want *syntax.Selector", cond.Cond)
	}
	if recv, isIdent := sel.Receiver.(*syntax.Ident); !isIdent || recv.Name != "footer" || sel.Name != "exists" {
		t.Fatalf("condition = %#v, want footer.exists", sel)
	}
	footer, ok := findNode(cond.Then, syntax.ElementKind).(*syntax.Element)
	if !ok || footer.Name != "footer" {
		t.Fatalf("then element = %#v, want footer", footer)
	}
	if _, ok := findRender(footer.Body, "footer"); !ok {
		t.Fatal("footer does not render its slot")
	}
}

func TestRenderFills(t *testing.T) {
	t.Parallel()

	file, diags := parseFixture(t, "fills.lbt")
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	section, ok := findNode(file.Component.Body, syntax.ElementKind).(*syntax.Element)
	if !ok || section.Name != "section" {
		t.Fatalf("body element = %#v, want section", section)
	}
	render, ok := findNode(section.Body, syntax.RenderKind).(*syntax.Render)
	if !ok {
		t.Fatal("no render")
	}
	call, ok := render.Target.(*syntax.Call)
	if !ok {
		t.Fatalf("render target = %T, want *syntax.Call", render.Target)
	}
	if len(call.Args) != 1 || call.Args[0].Name == nil || call.Args[0].Name.Name != "title" {
		t.Fatalf("render args = %#v, want the named title argument", call.Args)
	}
	if len(render.Body) != 2 {
		t.Fatalf("fills = %d, want 2", len(render.Body))
	}
	names := make([]string, 0, 2)
	for _, n := range render.Body {
		fill, ok := n.(*syntax.SlotFill)
		if !ok {
			t.Fatalf("fill = %T, want *syntax.SlotFill", n)
		}
		names = append(names, fill.Name.Name)
		if len(fill.Body) == 0 {
			t.Fatalf("fill %q is empty", fill.Name.Name)
		}
	}
	if strings.Join(names, ",") != "default,footer" {
		t.Fatalf("fill names = %v, want default,footer", names)
	}
}

func TestExpressionPrecedence(t *testing.T) {
	t.Parallel()

	file, diags := parseFixture(t, "expressions.lbt")
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	var exprs []syntax.Expr
	for _, n := range file.Template.Body {
		el, ok := n.(*syntax.Element)
		if !ok || el.Name != "p" {
			continue
		}
		interp, ok := el.Body[0].(*syntax.Interpolation)
		if !ok {
			t.Fatalf("paragraph body = %T, want *syntax.Interpolation", el.Body[0])
		}
		exprs = append(exprs, interp.Expr)
	}
	if len(exprs) != 4 {
		t.Fatalf("expressions = %d, want 4", len(exprs))
	}

	add, ok := exprs[0].(*syntax.Binary)
	if !ok || add.Op != "+" {
		t.Fatalf("expr 0 = %#v, want +", exprs[0])
	}
	if mul, isBinary := add.Y.(*syntax.Binary); !isBinary || mul.Op != "*" {
		t.Fatalf("right side = %#v, want *", add.Y)
	}

	or, ok := exprs[1].(*syntax.Binary)
	if !ok || or.Op != "||" {
		t.Fatalf("expr 1 = %#v, want ||", exprs[1])
	}
	if not, isUnary := or.X.(*syntax.Unary); !isUnary || not.Op != "!" {
		t.Fatalf("left side = %#v, want !", or.X)
	}

	call, ok := exprs[2].(*syntax.Call)
	if !ok {
		t.Fatalf("expr 2 = %T, want *syntax.Call", exprs[2])
	}
	if len(call.Args) != 2 || call.Args[0].Name != nil {
		t.Fatalf("call args = %#v, want two positional arguments", call.Args)
	}
	if _, ok := exprs[3].(*syntax.Ident); !ok {
		t.Fatalf("expr 3 = %T, want *syntax.Ident", exprs[3])
	}
}

func TestInlineDirectives(t *testing.T) {
	t.Parallel()

	file, diags := parseFixture(t, "inline.lbt")
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	paragraphs := elementsNamed(file.Template.Body, "p")
	if len(paragraphs) != 2 {
		t.Fatalf("paragraphs = %d, want 2", len(paragraphs))
	}
	cond, ok := findNode(paragraphs[0].Body, syntax.IfKind).(*syntax.If)
	if !ok {
		t.Fatalf("first paragraph body = %#v, want an if", paragraphs[0].Body)
	}
	if bold, isElement := findNode(cond.Then, syntax.ElementKind).(*syntax.Element); !isElement || bold.Name != "b" {
		t.Fatalf("if body = %#v, want <b>", cond.Then)
	}
	render, ok := findNode(paragraphs[1].Body, syntax.RenderKind).(*syntax.Render)
	if !ok {
		t.Fatalf("second paragraph body = %#v, want a render", paragraphs[1].Body)
	}
	if len(render.Body) != 0 {
		t.Fatalf("inline render body = %d, want 0", len(render.Body))
	}
}

func TestElseIf(t *testing.T) {
	t.Parallel()

	file, diags := parseFixture(t, "elseif.lbt")
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	outer, ok := findNode(file.Template.Body, syntax.IfKind).(*syntax.If)
	if !ok {
		t.Fatal("no if")
	}
	if len(outer.Else) != 1 {
		t.Fatalf("outer else = %d, want 1 nested if", len(outer.Else))
	}
	nested, ok := outer.Else[0].(*syntax.If)
	if !ok {
		t.Fatalf("outer else = %T, want *syntax.If", outer.Else[0])
	}
	if eq, ok := nested.Cond.(*syntax.Binary); !ok || eq.Op != "==" {
		t.Fatalf("nested condition = %#v, want ==", nested.Cond)
	}
	if len(nested.Else) == 0 {
		t.Fatal("nested if has no final else")
	}
	if p, ok := findNode(nested.Else, syntax.ElementKind).(*syntax.Element); !ok || p.Name != "p" {
		t.Fatalf("final else = %#v, want a paragraph", nested.Else)
	}
}

func TestLessThanInHeader(t *testing.T) {
	t.Parallel()

	file, diags := parseFixture(t, "compare.lbt")
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	var conds []syntax.Expr
	for _, n := range file.Template.Body {
		if cond, ok := n.(*syntax.If); ok {
			conds = append(conds, cond.Cond)
		}
	}
	if len(conds) != 2 {
		t.Fatalf("conditions = %d, want 2", len(conds))
	}
	for i, cond := range conds {
		bin, ok := cond.(*syntax.Binary)
		if !ok || bin.Op != "<" {
			t.Fatalf("condition %d = %#v, want <", i, cond)
		}
	}
}

func TestUnterminatedDirectiveSpan(t *testing.T) {
	t.Parallel()

	_, diags := parseFixture(t, "unterminated.lbt")
	var found *diag.Diagnostic
	for i := range diags {
		if diags[i].Code == "LB1006" && strings.Contains(diags[i].Message, "missing @end") {
			found = &diags[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("no missing-@end diagnostic in %v", diags)
	}
	want := source.Pos{Line: 2, Column: 1}
	if found.Span.Start != want {
		t.Fatalf("diagnostic span = %v, want %v", found.Span.Start, want)
	}
	if found.Span.End.Line < 2 {
		t.Fatalf("diagnostic span has no extent: %v", found.Span)
	}
}

func TestMismatchedTag(t *testing.T) {
	t.Parallel()

	_, diags := parseFixture(t, "mismatch.lbt")
	for _, d := range diags {
		if d.Code == "LB1007" {
			return
		}
	}
	t.Fatalf("no mismatched-tag diagnostic in %v", diags)
}

func TestUnterminatedInterpolation(t *testing.T) {
	t.Parallel()

	_, diags := parseSource(t, "bad.lbt", "@template T()\n<p>{{ 1 </p>\n")
	for _, d := range diags {
		if d.Code == "LB1004" {
			return
		}
	}
	t.Fatalf("no unterminated-interpolation diagnostic in %v", diags)
}

func TestMissingDeclaration(t *testing.T) {
	t.Parallel()

	_, diags := parseSource(t, "empty.lbt", "")
	for _, d := range diags {
		if d.Code == "LB1012" {
			return
		}
	}
	t.Fatalf("no missing-declaration diagnostic in %v", diags)
}

func TestNonASCIIPositions(t *testing.T) {
	t.Parallel()

	file, diags := parseFixture(t, "nonascii.lbt")
	if diags.HasErrors() {
		t.Fatalf("diagnostics: %v", diags)
	}
	el, ok := findNode(file.Template.Body, syntax.ElementKind).(*syntax.Element)
	if !ok {
		t.Fatal("no paragraph")
	}
	text, ok := el.Body[1].(*syntax.Text)
	if !ok {
		t.Fatalf("second body node = %T, want *syntax.Text", el.Body[1])
	}
	if !strings.Contains(text.Value, "café") {
		t.Fatalf("text = %q, want café", text.Value)
	}
	width := text.Span().End.Column - text.Span().Start.Column
	if width != len(text.Value) {
		t.Fatalf("span width = %d bytes, want %d", width, len(text.Value))
	}
}

func parseFixture(t *testing.T, name string) (*syntax.File, diag.List) {
	t.Helper()

	src, err := os.ReadFile(filepath.Join("testdata", "grammar", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return parseSource(t, name, string(src))
}

func parseSource(t *testing.T, name, src string) (*syntax.File, diag.List) {
	t.Helper()

	file, diags := syntax.Parse(source.File{Name: name, Content: []byte(src)})
	if file == nil {
		t.Fatal("Parse returned a nil File")
	}
	if file.Tree == nil {
		t.Fatal("Parse returned a nil Tree")
	}
	return file, diags
}

func findNode(nodes []syntax.Node, kind syntax.Kind) syntax.Node {
	for _, n := range nodes {
		if n.Kind() == kind {
			return n
		}
	}
	return nil
}

func findAttr(el *syntax.Element, name string) *syntax.Attribute {
	for _, a := range el.Attrs {
		if a.Name == name {
			return a
		}
	}
	return nil
}

func elementsNamed(nodes []syntax.Node, name string) []*syntax.Element {
	var found []*syntax.Element
	for _, n := range nodes {
		if el, ok := n.(*syntax.Element); ok && el.Name == name {
			found = append(found, el)
		}
	}
	return found
}

func findRender(nodes []syntax.Node, target string) (*syntax.Render, bool) {
	for _, n := range nodes {
		render, ok := n.(*syntax.Render)
		if !ok {
			continue
		}
		if ident, ok := render.Target.(*syntax.Ident); ok && ident.Name == target {
			return render, true
		}
	}
	return nil, false
}

func TestInlineEventHandlerRejected(t *testing.T) {
	t.Parallel()
	_, diags := syntax.Parse(source.File{Name: "event.lbt", Content: []byte("@template T()\n<button onclick=\"alert(1)\">x</button>\n")})
	for _, d := range diags {
		if string(d.Code) == "LB1016" {
			return
		}
	}
	t.Fatalf("expected LB1016, got %v", diags)
}
