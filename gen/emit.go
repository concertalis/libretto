package gen

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/internal/escape"
	"github.com/concertalis/libretto/markup"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// posWriter tracks the generated position while it writes, so a source map can
// point back at the template without a second pass.
type posWriter struct {
	normalize func(string) string
	file      string
	maps      []Mapping
	buf       bytes.Buffer
	line      int
	col       int
}

func newPosWriter(file string, normalize func(string) string) *posWriter {
	return &posWriter{file: file, normalize: normalize, line: 1, col: 1}
}

func (w *posWriter) write(s string) {
	w.buf.WriteString(s)
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			w.line++
			w.col = 1
			continue
		}
		w.col++
	}
}

func (w *posWriter) pos() source.Pos { return source.Pos{Line: w.line, Column: w.col} }

func (w *posWriter) mark(span source.Span) {
	if w.normalize != nil {
		span.File = w.normalize(span.File)
	}
	w.maps = append(w.maps, Mapping{Generated: w.pos(), Original: span})
}

// emitter writes one generated file.
type emitter struct {
	g             *generator
	w             *posWriter
	file          *syntax.File
	decl          *declInfo
	scope         *genScope
	used          map[string]bool
	tmp           int
	level         int
	markedLine    int
	directiveLine int
}

// emitFile generates one file and shifts its source-map lines by the preamble
// the file only knows after its body is written.
func (g *generator) emitFile(f *syntax.File) (File, SourceMap) {
	path := generatedPath(g.sourcePath(f.Path))
	body := newPosWriter(path, g.sourcePath)
	em := &emitter{g: g, w: body, file: f, used: map[string]bool{}}
	switch {
	case f.Template != nil && f.Template.Name != nil:
		em.decl = g.decls[f.Template.Name.Name]
		em.emitTemplate(em.decl)
	case f.Component != nil && f.Component.Name != nil:
		em.decl = g.decls[f.Component.Name.Name]
		em.emitComponent(em.decl)
	}
	preamble := em.preamble()
	offset := strings.Count(preamble, "\n")
	for i := range body.maps {
		body.maps[i].Generated.Line += offset
	}
	return File{Path: path, Content: []byte(preamble + body.buf.String())}, SourceMap{File: path, Entries: body.maps}
}

// generatedPath names the Go file for one template source.
func generatedPath(path string) string {
	base := strings.TrimSuffix(slashBase(path), ".lbt")
	if base == "" {
		base = "template"
	}
	return base + "_lbt.go"
}

func (em *emitter) line(s string) {
	for range em.level {
		em.w.write("\t")
	}
	em.w.write(s)
	em.w.write("\n")
}

// directive writes a //line directive at column one for the generated code
// that follows, so compiler errors and panic traces name the template line.
// Repeated calls for the same source line are skipped.
func (em *emitter) directive(span source.Span) {
	if span.Start.Line <= 0 {
		return
	}
	if span.Start.Line == em.markedLine && em.w.line == em.directiveLine {
		return
	}
	em.w.write(fmt.Sprintf("//line %s:%d:1\n", linePath(em.g.sourcePath(em.file.Path)), span.Start.Line))
	em.markedLine = span.Start.Line
	em.directiveLine = em.w.line
}

func (em *emitter) linef(format string, args ...any) { em.line(fmt.Sprintf(format, args...)) }

func (em *emitter) use(path string) { em.used[path] = true }

// identName reports an identifier's text, tolerating a missing name.
func identName(id *syntax.Ident) string {
	if id == nil {
		return ""
	}
	return id.Name
}

// exprSpan returns an expression's span, or a fallback when the parser
// recovered without an expression.
func exprSpan(e syntax.Expr, fallback source.Span) source.Span {
	if e == nil {
		return fallback
	}
	return e.Span()
}

// enter writes the context and writer prologue every render function shares.
func (em *emitter) enter() {
	em.line("if err := ctx.Err(); err != nil {")
	em.level++
	em.line("return err")
	em.level--
	em.line("}")
	em.line("ctx, err := markup.Enter(ctx)")
	em.line("if err != nil {")
	em.level++
	em.line("return err")
	em.level--
	em.line("}")
	em.line("bw := markup.NewWriter(w)")
}

func (em *emitter) temp(prefix string) string {
	em.tmp++
	return prefix + strconv.Itoa(em.tmp)
}

// emitTemplate writes a props struct, its constructor and the render function.
func (em *emitter) emitTemplate(d *declInfo) {
	if d == nil {
		return
	}
	em.emitProps(d)
	em.line("")
	em.linef("// Render%s renders %s.", d.name, em.g.sourcePath(d.file.Path))
	em.markedLine, em.directiveLine = 0, 0
	em.directive(d.tmpl.Span())
	em.linef("func Render%s(ctx context.Context, w io.Writer, props %sProps) error {", d.name, d.name)
	em.level++
	em.enter()
	saved := em.scope
	em.scope = newGenScope(nil)
	for _, p := range d.params {
		if p == nil {
			continue
		}
		em.scope.declare(identName(p.Name), &genBinding{
			expr: "props." + exportName(identName(p.Name)),
			typ:  em.typeOf(p.Type, d.file),
		})
	}
	em.writeNodes(d.tmpl.Body, markup.HTML)
	em.scope = saved
	em.line("return bw.Err")
	em.level--
	em.line("}")
}

// emitComponent writes props, slots and the render function.
func (em *emitter) emitComponent(d *declInfo) {
	if d == nil {
		return
	}
	em.emitProps(d)
	em.line("")
	em.linef("// %sSlots are the fills %s accepts.", d.name, d.name)
	em.linef("type %sSlots struct {", d.name)
	em.level++
	for _, slot := range d.slots {
		em.linef("%s func(context.Context, io.Writer) error", exportName(identName(slot.Name)))
	}
	em.level--
	em.line("}")
	em.line("")
	em.linef("// Render%s renders %s.", d.name, em.g.sourcePath(d.file.Path))
	em.markedLine, em.directiveLine = 0, 0
	em.directive(d.comp.Span())
	em.linef("func Render%s(ctx context.Context, w io.Writer, props %sProps, slots %sSlots) error {", d.name, d.name, d.name)
	em.level++
	em.enter()
	saved := em.scope
	em.scope = newGenScope(nil)
	for _, p := range d.params {
		if p == nil {
			continue
		}
		em.scope.declare(identName(p.Name), &genBinding{
			expr: "props." + exportName(identName(p.Name)),
			typ:  em.typeOf(p.Type, d.file),
		})
	}
	for _, slot := range d.slots {
		if slot == nil {
			continue
		}
		em.scope.declare(identName(slot.Name), &genBinding{
			expr: "slots." + exportName(identName(slot.Name)),
			typ:  check.Trusted{Kind: markup.HTML},
			slot: true,
		})
	}
	em.writeNodes(d.comp.Body, markup.HTML)
	em.scope = saved
	em.line("return bw.Err")
	em.level--
	em.line("}")
}

// emitProps writes the props struct and its default-applying constructor.
func (em *emitter) emitProps(d *declInfo) {
	em.linef("// %sProps are the typed parameters of %s.", d.name, d.name)
	em.linef("type %sProps struct {", d.name)
	em.level++
	for _, p := range d.params {
		if p == nil {
			continue
		}
		typ, ok := em.goType(p.Type, d.file)
		if !ok {
			continue
		}
		em.linef("%s %s", exportName(identName(p.Name)), typ)
	}
	em.level--
	em.line("}")
	em.line("")
	em.linef("// New%sProps returns the props with their declared defaults.", d.name)
	em.linef("func New%sProps() %sProps {", d.name, d.name)
	em.level++
	hasDefault := false
	for _, p := range d.params {
		if p != nil && p.Default != nil {
			hasDefault = true
			break
		}
	}
	if !hasDefault {
		em.linef("return %sProps{}", d.name)
		em.level--
		em.line("}")
		return
	}
	em.linef("return %sProps{", d.name)
	em.level++
	for _, p := range d.params {
		if p == nil || p.Default == nil {
			continue
		}
		v, ok := em.defaultExpr(p)
		if !ok {
			continue
		}
		em.directive(exprSpan(p.Default, p.Span()))
		em.linef("%s: %s,", exportName(identName(p.Name)), v)
	}
	em.level--
	em.line("}")
	em.level--
	em.line("}")
}

// defaultExpr renders a declared default. v0.1.0 accepts a literal so the
// constructor stays an ordinary Go composite literal.
func (em *emitter) defaultExpr(p *syntax.Param) (string, bool) {
	if p == nil {
		return "", false
	}
	lit, ok := p.Default.(*syntax.Literal)
	if !ok || lit == nil {
		em.report("LB4001", exprSpan(p.Default, p.Span()), "default for "+identName(p.Name)+" must be a literal in v0.1.0")
		return "", false
	}
	return em.literalValue(lit, em.typeAt(lit)), true
}

// preamble writes the header, package clause and only the imports the body
// actually used.
func (em *emitter) preamble() string {
	em.use("context")
	em.use("io")
	em.use("github.com/concertalis/libretto/markup")
	var std, other []string
	for path := range em.used {
		if isStdlib(path) {
			std = append(std, path)
			continue
		}
		other = append(other, path)
	}
	sort.Strings(std)
	sort.Strings(other)
	var b strings.Builder
	fmt.Fprintf(&b, "// Code generated by libretto v%s; DO NOT EDIT.\n", CompilerVersion)
	fmt.Fprintf(&b, "// source-sha256: %s\n\n", em.g.hash)
	fmt.Fprintf(&b, "package %s\n\n", em.g.pkgName)
	b.WriteString("import (\n")
	for _, path := range std {
		fmt.Fprintf(&b, "\t%s\n", importLine(path, ""))
	}
	if len(other) > 0 {
		b.WriteString("\n")
		for _, path := range other {
			name := ""
			if spec, ok := em.g.imports[path]; ok && spec.name != goPackageName(path) {
				name = spec.name
			}
			fmt.Fprintf(&b, "\t%s\n", importLine(path, name))
		}
	}
	b.WriteString(")\n\n")
	return b.String()
}

// importLine renders one import spec, quoting the path.
func importLine(path, name string) string {
	if name == "" {
		return strconv.Quote(path)
	}
	return name + " " + strconv.Quote(path)
}

// isStdlib reports whether the first path segment has no dot. That is the
// convention the Go toolchain uses to separate the standard library from a
// module path.
func isStdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

// writeNodes writes a sequence of body nodes in one output context.
func (em *emitter) writeNodes(nodes []syntax.Node, sink markup.Kind) {
	for _, node := range nodes {
		em.writeNode(node, sink)
	}
}

func (em *emitter) writeNode(node syntax.Node, sink markup.Kind) {
	if node == nil {
		return
	}
	switch n := node.(type) {
	case *syntax.Text:
		if n != nil {
			em.line("bw.String(" + strconv.Quote(n.Value) + ")")
		}
	case *syntax.Interpolation:
		if n != nil {
			em.writeInterpolation(n, sink)
		}
	case *syntax.Element:
		if n != nil {
			em.writeElement(n)
		}
	case *syntax.If:
		if n != nil {
			em.writeIf(n, sink)
		}
	case *syntax.For:
		if n != nil {
			em.writeFor(n, sink)
		}
	case *syntax.Render:
		if n != nil {
			em.writeRender(n, sink)
		}
	case *syntax.SlotFill:
		if n != nil {
			em.writeNodes(n.Body, sink)
		}
	default:
		em.report("LB4001", node.Span(), "cannot generate this node")
	}
}

// writeInterpolation escapes one value for the sink.
func (em *emitter) writeInterpolation(n *syntax.Interpolation, sink markup.Kind) {
	em.directive(n.Span())
	em.w.mark(n.Span())
	op := em.operand(n.Expr)
	if kind, ok := trustedKind(op.typ); ok {
		if kind != sink {
			em.report("LB3002", n.Span(), "trusted "+kind.String()+" value written into "+sink.String())
			return
		}
		em.line("bw.String(" + op.expr + ".String())")
		return
	}
	value := em.stringify(op)
	switch sink {
	case markup.HTML:
		em.line("bw.HTML(" + value + ")")
	case markup.Attr:
		em.line("bw.Attr(" + value + ")")
	case markup.JS:
		em.line("bw.JS(" + value + ")")
	case markup.CSS:
		em.line("bw.CSS(" + value + ")")
	default:
		em.line("bw.HTML(" + value + ")")
	}
}

// writeElement writes an element and its body. A raw-text element picks the
// sink for its body from its name.
func (em *emitter) writeElement(el *syntax.Element) {
	em.line("bw.String(" + strconv.Quote("<"+el.Name) + ")")
	for _, attr := range el.Attrs {
		if attr != nil {
			em.writeAttr(attr)
		}
	}
	em.line("bw.String(" + strconv.Quote(">") + ")")
	if isVoidElement(el.Name) {
		return
	}
	sink := markup.HTML
	switch el.Name {
	case "script":
		sink = markup.JS
	case "style":
		sink = markup.CSS
	}
	em.writeNodes(el.Body, sink)
	em.line("bw.String(" + strconv.Quote("</"+el.Name+">") + ")")
}

// writeAttr writes one attribute. Inline event handlers are rejected rather
// than escaped: an author who wants behaviour writes a script.
func (em *emitter) writeAttr(attr *syntax.Attribute) {
	if attr == nil {
		return
	}
	name := attr.Name
	if strings.HasPrefix(name, "on") && len(name) > 2 {
		em.report("LB1016", attr.Span(), "inline event handler "+name+" is not allowed")
		return
	}
	if attr.Value == nil {
		em.line("bw.String(" + strconv.Quote(" "+name) + ")")
		return
	}
	switch {
	case urlAttributes[name]:
		em.writeURLAttr(name, attr)
	case name == "style":
		em.writeSinkAttr(name, attr, markup.CSS)
	default:
		em.writeSinkAttr(name, attr, markup.Attr)
	}
}

// writeURLAttr writes the whole attribute value as one URL so a value assembled
// from literal and interpolated parts is filtered as a unit, not part by part.
func (em *emitter) writeURLAttr(name string, attr *syntax.Attribute) {
	em.line("bw.String(" + strconv.Quote(" "+name+"=\"") + ")")
	defer em.line("bw.String(" + strconv.Quote("\"") + ")")
	parts := concatParts(attr.Value)
	if len(parts) == 0 {
		em.directive(attr.Value.Span())
		em.line("bw.URL(\"\")")
		return
	}
	if lit, ok := parts[0].(*syntax.Literal); ok {
		if _, err := escape.URL(lit.Value); err != nil {
			em.report("LB3001", lit.Span(), "unsafe "+name+" URL: "+err.Error())
			return
		}
	}
	if len(parts) == 1 {
		if parts[0] == nil {
			em.line("bw.URL(\"\")")
			return
		}
		op := em.operand(parts[0])
		em.directive(parts[0].Span())
		if kind, ok := trustedKind(op.typ); ok {
			if kind != markup.URL {
				em.report("LB3002", parts[0].Span(), "trusted "+kind.String()+" value written into URL")
				return
			}
			em.line("bw.String(" + op.expr + ".String())")
			return
		}
		em.line("bw.URL(" + em.stringify(op) + ")")
		return
	}
	exprs := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == nil {
			continue
		}
		if lit, ok := part.(*syntax.Literal); ok {
			if lit != nil {
				exprs = append(exprs, strconv.Quote(lit.Value))
			}
			continue
		}
		op := em.operand(part)
		if kind, ok := trustedKind(op.typ); ok {
			if kind != markup.URL {
				em.report("LB3002", part.Span(), "trusted "+kind.String()+" value written into URL")
				continue
			}
			em.report("LB3003", part.Span(), "a trusted URL cannot be concatenated with other URL parts")
			continue
		}
		exprs = append(exprs, em.stringify(op))
	}
	if len(exprs) == 0 {
		exprs = append(exprs, "\"\"")
	}
	em.directive(attr.Value.Span())
	em.line("bw.URL(" + strings.Join(exprs, " + ") + ")")
}

// writeSinkAttr writes an attribute whose context is Attr or CSS.
func (em *emitter) writeSinkAttr(name string, attr *syntax.Attribute, sink markup.Kind) {
	em.line("bw.String(" + strconv.Quote(" "+name+"=\"") + ")")
	for _, part := range concatParts(attr.Value) {
		if part == nil {
			continue
		}
		if lit, ok := part.(*syntax.Literal); ok {
			if lit == nil {
				continue
			}
			em.line("bw.String(" + strconv.Quote(lit.Value) + ")")
			continue
		}
		op := em.operand(part)
		em.directive(part.Span())
		if kind, ok := trustedKind(op.typ); ok {
			if kind != sink {
				em.report("LB3002", part.Span(), "trusted "+kind.String()+" value written into "+sink.String())
				continue
			}
			em.line("bw.String(" + op.expr + ".String())")
			continue
		}
		if sink == markup.CSS {
			em.line("bw.CSS(" + em.stringify(op) + ")")
			continue
		}
		em.line("bw.Attr(" + em.stringify(op) + ")")
	}
	em.line("bw.String(" + strconv.Quote("\"") + ")")
}

// concatParts returns the parts of a mixed attribute value.
func concatParts(e syntax.Expr) []syntax.Expr {
	if c, ok := e.(*syntax.Concat); ok {
		return c.Parts
	}
	return []syntax.Expr{e}
}

// writeIf writes a conditional and narrows an optional in the branch that
// proves it exists, matching the checker.
func (em *emitter) writeIf(n *syntax.If, sink markup.Kind) {
	cond, _ := em.value(n.Cond)
	thenScope, elseScope := em.scope, em.scope
	if name, negated, ok := existsSelector(n.Cond); ok {
		if negated {
			elseScope = em.scope.narrow(name)
		} else {
			thenScope = em.scope.narrow(name)
		}
	}
	em.directive(exprSpan(n.Cond, n.Span()))
	em.line("if " + cond + " {")
	em.level++
	saved := em.scope
	em.scope = thenScope
	em.writeNodes(n.Then, sink)
	em.scope = saved
	em.level--
	if len(n.Else) == 0 {
		em.line("}")
		return
	}
	em.line("} else {")
	em.level++
	em.scope = elseScope
	em.writeNodes(n.Else, sink)
	em.scope = saved
	em.level--
	em.line("}")
}

// writeFor writes a loop. A map is iterated through sorted keys because the
// language promises a defined iteration order.
func (em *emitter) writeFor(n *syntax.For, sink markup.Kind) {
	seq, typ := em.value(n.Expr)
	span := exprSpan(n.Expr, n.Span())
	switch t := typ.(type) {
	case check.List:
		em.directive(span)
		em.line("if len(" + seq + ") == 0 {")
		em.level++
		em.writeNodes(n.Empty, sink)
		em.level--
		em.line("} else {")
		em.level++
		child := newGenScope(em.scope)
		var locals []string
		if len(n.Bindings) >= 2 {
			keyName := identName(n.Bindings[0])
			valueName := identName(n.Bindings[1])
			key := goLocal(keyName)
			value := goLocal(valueName)
			em.directive(span)
			em.line("for " + key + ", " + value + " := range " + seq + " {")
			child.declare(keyName, &genBinding{expr: key, typ: check.Basic{Name: "int"}})
			child.declare(valueName, &genBinding{expr: value, typ: t.Elem})
			locals = append(locals, key, value)
		} else if len(n.Bindings) == 1 {
			valueName := identName(n.Bindings[0])
			value := goLocal(valueName)
			em.directive(span)
			em.line("for _, " + value + " := range " + seq + " {")
			child.declare(valueName, &genBinding{expr: value, typ: t.Elem})
			locals = append(locals, value)
		}
		em.level++
		for _, local := range locals {
			em.line("_ = " + local)
		}
		saved := em.scope
		em.scope = child
		em.writeNodes(n.Body, sink)
		em.scope = saved
		em.level--
		em.line("}")
		em.level--
		em.line("}")
	case check.Map:
		keyType, ok := em.goType(typeExprOf(t.Key), em.file)
		if !ok {
			keyType = "any"
		}
		keys := em.temp("keys")
		keyVar := em.temp("key")
		em.use("slices")
		em.directive(span)
		em.line("if len(" + seq + ") == 0 {")
		em.level++
		em.writeNodes(n.Empty, sink)
		em.level--
		em.line("} else {")
		em.level++
		em.directive(span)
		em.line(keys + " := make([]" + keyType + ", 0, len(" + seq + "))")
		em.directive(span)
		em.line("for k := range " + seq + " {")
		em.level++
		em.line(keys + " = append(" + keys + ", k)")
		em.level--
		em.line("}")
		em.line("slices.Sort(" + keys + ")")
		em.line("for _, " + keyVar + " := range " + keys + " {")
		em.level++
		child := newGenScope(em.scope)
		if len(n.Bindings) >= 2 {
			valueName := identName(n.Bindings[1])
			value := goLocal(valueName)
			em.directive(span)
			em.line(value + " := " + seq + "[" + keyVar + "]")
			em.line("_ = " + value)
			child.declare(identName(n.Bindings[0]), &genBinding{expr: keyVar, typ: t.Key})
			child.declare(valueName, &genBinding{expr: value, typ: t.Elem})
		} else if len(n.Bindings) == 1 {
			valueName := identName(n.Bindings[0])
			value := goLocal(valueName)
			em.directive(span)
			em.line(value + " := " + seq + "[" + keyVar + "]")
			em.line("_ = " + value)
			child.declare(valueName, &genBinding{expr: value, typ: t.Elem})
		}
		saved := em.scope
		em.scope = child
		em.writeNodes(n.Body, sink)
		em.scope = saved
		em.level--
		em.line("}")
		em.level--
		em.line("}")
	default:
		em.report("LB4001", span, "cannot generate a loop over "+typ.String())
	}
}

// writeRender writes a slot, a trusted value or a call to a generated
// template or component.
func (em *emitter) writeRender(r *syntax.Render, sink markup.Kind) {
	if call, ok := r.Target.(*syntax.Call); ok && call != nil {
		if id, ok := call.Fn.(*syntax.Ident); ok && id != nil {
			if d, ok := em.g.decls[id.Name]; ok {
				if sink != markup.HTML {
					em.report("LB3003", r.Span(), "@render of "+d.name+" is only valid in an HTML body")
					return
				}
				em.writeRenderDecl(r, d, call)
				return
			}
		}
	}
	if id, ok := r.Target.(*syntax.Ident); ok && id != nil {
		if b, ok := em.scope.lookup(id.Name); ok && b.slot {
			em.line("if " + b.expr + " != nil {")
			em.level++
			em.line("if err := " + b.expr + "(ctx, w); err != nil {")
			em.level++
			em.line("return err")
			em.level--
			em.line("}")
			em.level--
			em.line("}")
			return
		}
	}
	targetSpan := exprSpan(r.Target, r.Span())
	op := em.operand(r.Target)
	if kind, ok := trustedKind(op.typ); ok {
		if kind != sink {
			em.report("LB3002", targetSpan, "trusted "+kind.String()+" value written into "+sink.String())
			return
		}
		em.directive(targetSpan)
		em.line("bw.String(" + op.expr + ".String())")
		return
	}
	em.report("LB4001", targetSpan, "cannot generate this render")
}

// writeRenderDecl writes the props, fills and call for one generated
// template or component.
func (em *emitter) writeRenderDecl(r *syntax.Render, d *declInfo, call *syntax.Call) {
	em.w.mark(call.Span())
	propsVar := em.temp(lowerFirst(d.name) + "Props")
	em.line(propsVar + " := New" + d.name + "Props()")
	for i, arg := range call.Args {
		if arg == nil {
			continue
		}
		var field string
		switch {
		case arg.Name != nil:
			field = exportName(arg.Name.Name)
		case i < len(d.params) && d.params[i] != nil:
			field = exportName(identName(d.params[i].Name))
		default:
			continue
		}
		v, _ := em.value(arg.Value)
		em.directive(exprSpan(arg.Value, arg.Span()))
		em.line(propsVar + "." + field + " = " + v)
	}
	if d.kind == check.ComponentSymbol {
		slotsVar := em.temp(lowerFirst(d.name) + "Slots")
		em.line(slotsVar + " := " + d.name + "Slots{}")
		for _, node := range r.Body {
			fill, ok := node.(*syntax.SlotFill)
			if !ok || fill == nil {
				continue
			}
			name := identName(fill.Name)
			if name == "" {
				continue
			}
			em.line(slotsVar + "." + exportName(name) + " = func(ctx context.Context, w io.Writer) error {")
			em.level++
			em.line("bw := markup.NewWriter(w)")
			saved := em.scope
			em.writeNodes(fill.Body, markup.HTML)
			em.scope = saved
			em.line("return bw.Err")
			em.level--
			em.line("}")
		}
		em.directive(call.Span())
		em.line("if err := Render" + d.name + "(ctx, w, " + propsVar + ", " + slotsVar + "); err != nil {")
	} else {
		em.directive(call.Span())
		em.line("if err := Render" + d.name + "(ctx, w, " + propsVar + "); err != nil {")
	}
	em.level++
	em.line("return err")
	em.level--
	em.line("}")
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// typeExprOf rebuilds a type expression from a checker type for the loop key
// helper. The checker has already validated the key, so this is only used for
// its Go spelling.
func typeExprOf(t check.Type) syntax.Expr {
	switch t := t.(type) {
	case check.Basic:
		return &syntax.Ident{Name: t.Name}
	default:
		return &syntax.Ident{Name: "string"}
	}
}

var urlAttributes = map[string]bool{
	"href": true, "src": true, "action": true, "formaction": true,
	"poster": true, "cite": true, "data": true, "srcset": true, "xlink:href": true,
}

func isVoidElement(name string) bool {
	switch name {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	default:
		return false
	}
}
