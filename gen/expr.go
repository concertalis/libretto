package gen

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/markup"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// namedType is an imported Go type the generator only needs to name. The
// checker already resolved it; the generator keeps the qualified spelling so a
// props struct can mention it.
type namedType struct{ name string }

func (n namedType) String() string         { return n.name }
func (n namedType) Underlying() check.Type { return n }

// genScope is the generator's lexical scope. It mirrors the names the checker
// resolved, but it also records the Go expression and whether a value is an
// optional that must be dereferenced after exists narrowed it.
type genScope struct {
	parent   *genScope
	bindings map[string]*genBinding
}

// genBinding is one name in scope.
type genBinding struct {
	typ  check.Type
	expr string
	opt  bool
	slot bool
}

func newGenScope(parent *genScope) *genScope {
	return &genScope{parent: parent, bindings: map[string]*genBinding{}}
}

func (s *genScope) declare(name string, b *genBinding) { s.bindings[name] = b }

func (s *genScope) lookup(name string) (*genBinding, bool) {
	for sc := s; sc != nil; sc = sc.parent {
		if b, ok := sc.bindings[name]; ok {
			return b, true
		}
	}
	return nil, false
}

// narrow returns a child scope with one optional unwrapped, the way the checker
// narrows the branch that proves exists.
func (s *genScope) narrow(name string) *genScope {
	child := newGenScope(s)
	b, ok := s.lookup(name)
	if !ok {
		return child
	}
	if opt, ok := b.typ.(check.Optional); ok {
		child.declare(name, &genBinding{expr: "(*" + b.expr + ")", typ: opt.Elem})
		return child
	}
	child.declare(name, b)
	return child
}

// existsSelector mirrors the checker: it reports an optional's exists test and
// whether the test is negated.
func existsSelector(e syntax.Expr) (string, bool, bool) {
	negated := false
	if u, ok := e.(*syntax.Unary); ok && u != nil && u.Op == "!" {
		negated = true
		e = u.X
	}
	sel, ok := e.(*syntax.Selector)
	if !ok || sel == nil || sel.Name != "exists" {
		return "", false, false
	}
	id, ok := sel.Receiver.(*syntax.Ident)
	if !ok || id == nil {
		return "", false, false
	}
	return id.Name, negated, true
}

// value renders an expression as Go. It returns the expression's template type
// so the caller can choose an escaping method.
func (em *emitter) value(e syntax.Expr) (string, check.Type) {
	if e == nil {
		em.report("LB4001", source.Span{}, "cannot generate this expression")
		return "\"\"", check.Basic{Name: "string"}
	}
	switch e := e.(type) {
	case *syntax.Ident:
		if e == nil {
			return "\"\"", check.Basic{Name: "string"}
		}
		if b, ok := em.scope.lookup(e.Name); ok {
			if b.opt {
				return "(*" + b.expr + ")", b.typ
			}
			return b.expr, b.typ
		}
		return goLocal(e.Name), em.typeAt(e)
	case *syntax.Literal:
		if e == nil {
			return "\"\"", check.Basic{Name: "string"}
		}
		t := em.typeAt(e)
		return em.literalValue(e, t), t
	case *syntax.Selector:
		if e == nil {
			return "\"\"", check.Basic{Name: "string"}
		}
		if e.Name == "exists" {
			if id, ok := e.Receiver.(*syntax.Ident); ok && id != nil {
				if b, ok := em.scope.lookup(id.Name); ok {
					return b.expr + " != nil", check.Basic{Name: "bool"}
				}
			}
		}
		recv, _ := em.value(e.Receiver)
		return recv + "." + e.Name, em.typeAt(e)
	case *syntax.Call:
		if e == nil {
			return "\"\"", check.Basic{Name: "string"}
		}
		fn, _ := em.value(e.Fn)
		args := make([]string, 0, len(e.Args))
		for _, arg := range e.Args {
			if arg == nil {
				continue
			}
			v, _ := em.value(arg.Value)
			args = append(args, v)
		}
		return fn + "(" + strings.Join(args, ", ") + ")", em.typeAt(e)
	case *syntax.Unary:
		if e == nil {
			return "\"\"", check.Basic{Name: "string"}
		}
		x, _ := em.value(e.X)
		return e.Op + x, em.typeAt(e)
	case *syntax.Binary:
		if e == nil {
			return "\"\"", check.Basic{Name: "string"}
		}
		x, _ := em.value(e.X)
		y, _ := em.value(e.Y)
		return x + " " + e.Op + " " + y, em.typeAt(e)
	case *syntax.Concat:
		if e == nil {
			return "\"\"", check.Basic{Name: "string"}
		}
		parts := make([]string, 0, len(e.Parts))
		for _, part := range e.Parts {
			op := em.operand(part)
			parts = append(parts, em.stringify(op))
		}
		return strings.Join(parts, " + "), check.Basic{Name: "string"}
	default:
		em.report("LB4001", e.Span(), "cannot generate this expression")
		return "\"\"", check.Basic{Name: "string"}
	}
}

// typeAt returns the checker's type for an expression, or a conservative string
// type when the checker left it invalid. A wrong type here cannot make output
// unsafe: every sink escapes a plain string, and only a Trusted type is written
// raw.
func (em *emitter) typeAt(e syntax.Expr) check.Type {
	if t, ok := em.g.info.Types[e]; ok && t != nil {
		return t
	}
	return check.Basic{Name: "string"}
}

// literalValue renders a literal as Go. The AST keeps decoded string text and
// source text for numbers, so the type decides whether to quote it.
func (em *emitter) literalValue(lit *syntax.Literal, typ check.Type) string {
	if lit == nil {
		return "\"\""
	}
	if b, ok := typ.(check.Basic); ok {
		switch b.Name {
		case "int", "decimal", "bool":
			return lit.Value
		}
	}
	return strconv.Quote(lit.Value)
}

// operand is an expression plus the template type the checker gave it.
type operand struct {
	typ  check.Type
	expr string
}

func (em *emitter) operand(e syntax.Expr) operand {
	v, t := em.value(e)
	return operand{expr: v, typ: t}
}

// stringify turns a value into a Go string expression. A trusted value keeps
// its escaped text; a scalar is formatted; a string is itself.
func (em *emitter) stringify(op operand) string {
	switch t := op.typ.(type) {
	case check.Basic:
		if t.Name == "string" {
			return op.expr
		}
		em.use("fmt")
		return "fmt.Sprint(" + op.expr + ")"
	case check.Enum:
		return op.expr
	case check.Trusted:
		return op.expr + ".String()"
	default:
		em.use("fmt")
		return "fmt.Sprint(" + op.expr + ")"
	}
}

// trustedKind reports the context a value was trusted for.
func trustedKind(t check.Type) (markup.Kind, bool) {
	tr, ok := t.(check.Trusted)
	return tr.Kind, ok
}

// typeOf maps a type expression to the generator's type view. It is used for
// scopes, where only Optional, List, Map and Trusted need to be distinguished.
func (em *emitter) typeOf(e syntax.Expr, f *syntax.File) check.Type {
	if e == nil {
		return check.Basic{Name: "string"}
	}
	switch e := e.(type) {
	case *syntax.Ident:
		if e == nil {
			return check.Basic{Name: "string"}
		}
		switch e.Name {
		case "string":
			return check.Basic{Name: "string"}
		case "bool":
			return check.Basic{Name: "bool"}
		case "int":
			return check.Basic{Name: "int"}
		case "decimal":
			return check.Basic{Name: "decimal"}
		case "HTML":
			return check.Trusted{Kind: markup.HTML}
		}
		if path, ok := em.g.perFile[f][e.Name]; ok {
			spec := em.g.imports[path]
			return namedType{name: spec.name + "." + e.Name}
		}
		return check.Basic{Name: "string"}
	case *syntax.Call:
		if e == nil {
			return check.Basic{Name: "string"}
		}
		id, ok := e.Fn.(*syntax.Ident)
		if !ok || id == nil {
			return check.Basic{Name: "string"}
		}
		switch id.Name {
		case "list":
			if len(e.Args) == 1 {
				return check.List{Elem: em.typeOf(e.Args[0].Value, f)}
			}
		case "map":
			if len(e.Args) == 2 {
				return check.Map{Key: em.typeOf(e.Args[0].Value, f), Elem: em.typeOf(e.Args[1].Value, f)}
			}
		case "optional":
			if len(e.Args) == 1 {
				return check.Optional{Elem: em.typeOf(e.Args[0].Value, f)}
			}
		case "enum":
			return check.Enum{}
		}
	}
	return check.Basic{Name: "string"}
}

// goType maps a type expression to the Go spelling a props struct uses. A
// module-relative import becomes a qualified name and marks the package used.
func (em *emitter) goType(e syntax.Expr, f *syntax.File) (string, bool) {
	if e == nil {
		em.report("LB4001", source.Span{File: f.Path}, "missing type")
		return "", false
	}
	switch e := e.(type) {
	case *syntax.Ident:
		if e == nil {
			em.report("LB4001", source.Span{File: f.Path}, "missing type")
			return "", false
		}
		switch e.Name {
		case "string":
			return "string", true
		case "bool":
			return "bool", true
		case "int":
			return "int", true
		case "decimal":
			return "float64", true
		case "HTML":
			return "markup.Value", true
		}
		path, ok := em.g.perFile[f][e.Name]
		if !ok {
			em.report("LB4001", e.Span(), "unknown type "+e.Name)
			return "", false
		}
		spec := em.g.imports[path]
		em.use(path)
		return spec.name + "." + e.Name, true
	case *syntax.Call:
		if e == nil {
			em.report("LB4001", source.Span{File: f.Path}, "missing type")
			return "", false
		}
		id, ok := e.Fn.(*syntax.Ident)
		if !ok || id == nil {
			em.report("LB4001", e.Span(), "cannot map this type to Go")
			return "", false
		}
		switch id.Name {
		case "list":
			if len(e.Args) != 1 {
				break
			}
			elem, ok := em.goType(e.Args[0].Value, f)
			return "[]" + elem, ok
		case "optional":
			if len(e.Args) != 1 {
				break
			}
			elem, ok := em.goType(e.Args[0].Value, f)
			return "*" + elem, ok
		case "map":
			if len(e.Args) != 2 {
				break
			}
			key, ok := em.goType(e.Args[0].Value, f)
			if !ok {
				return "", false
			}
			elem, ok := em.goType(e.Args[1].Value, f)
			return "map[" + key + "]" + elem, ok
		case "enum":
			return "string", true
		}
	}
	em.report("LB4001", e.Span(), "cannot map this type to Go")
	return "", false
}

// exportName makes a template parameter or slot name an exported Go field.
func exportName(s string) string {
	if s == "" {
		return "X"
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	name := string(r)
	if r[0] == '_' || !unicode.IsLetter(r[0]) {
		name = "X" + name
	}
	return name
}

// goLocal makes a loop binding a valid Go local name.
func goLocal(s string) string { return goPackageName(s) }

// report appends one diagnostic.
func (em *emitter) report(code string, span source.Span, message string) {
	em.g.diags = append(em.g.diags, diag.Diagnostic{
		Code:     diag.Code(code),
		Severity: diag.Error,
		Span:     span,
		Message:  message,
	})
}
