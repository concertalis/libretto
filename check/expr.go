package check

import (
	"go/types"
	"slices"
	"strings"

	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// valueExpr checks one expression in value position and records its type.
func (c *checker) valueExpr(e syntax.Expr, sc *scope) Type {
	if e == nil {
		return invalid{}
	}
	t := c.expr(e, sc)
	if t == nil {
		t = invalid{}
	}
	c.info.Types[e] = t
	return t
}

// expr checks an expression and returns its type.
func (c *checker) expr(e syntax.Expr, sc *scope) Type {
	if e == nil {
		return invalid{}
	}
	switch e := e.(type) {
	case *syntax.Ident:
		return c.ident(e, sc)
	case *syntax.Literal:
		return c.literal(e)
	case *syntax.Selector:
		return c.selector(e, sc)
	case *syntax.Call:
		return c.call(e, sc)
	case *syntax.Unary:
		return c.unary(e, sc)
	case *syntax.Binary:
		return c.binary(e, sc)
	case *syntax.Concat:
		return c.concat(e, sc)
	default:
		c.report("LB2001", e.Span(), "unsupported expression")
		return invalid{}
	}
}

// exprSpan returns an expression's span, or a fallback when the parser
// recovered without an expression.
func exprSpan(e syntax.Expr, fallback source.Span) source.Span {
	if e == nil {
		return fallback
	}
	return e.Span()
}

// ident resolves a name to its binding.
func (c *checker) ident(id *syntax.Ident, sc *scope) Type {
	if id == nil {
		return invalid{}
	}
	if b, ok := sc.lookup(id.Name); ok {
		if b.typeOnly {
			c.report("LB2001", id.Span(), id.Name+" is a type and cannot be used as a value")
			return invalid{}
		}
		return b.typ
	}
	if _, ok := c.decls[id.Name]; ok {
		// A declaration is only callable through a render or a call; naming it
		// in value position has no meaning yet.
		c.report("LB2001", id.Span(), id.Name+" is a declaration and cannot be used as a value")
		return invalid{}
	}
	if _, ok := c.opts.Helpers[id.Name]; ok {
		c.report("LB2001", id.Span(), id.Name+" is a helper and must be called")
		return invalid{}
	}
	c.report("LB2001", id.Span(), "unknown name "+id.Name)
	return invalid{}
}

// literal types a literal by asking the concrete syntax which token it came
// from. The AST keeps only the decoded text, and a string "42" is not the
// integer 42.
func (c *checker) literal(lit *syntax.Literal) Type {
	if lit == nil {
		return invalid{}
	}
	if tok, ok := c.tokens[c.file][lit.Span().Start]; ok {
		switch tok.Kind {
		case syntax.TokenString:
			return stringType
		case syntax.TokenInt:
			return intType
		case syntax.TokenDecimal:
			return decimalType
		}
	}
	switch lit.Value {
	case "true", "false":
		return boolType
	}
	return stringType
}

// selector checks a field access or an optional's exists property.
func (c *checker) selector(sel *syntax.Selector, sc *scope) Type {
	if sel == nil {
		return invalid{}
	}
	recv := c.valueExpr(sel.Receiver, sc)
	switch r := recv.(type) {
	case Optional:
		if sel.Name == "exists" {
			return boolType
		}
		c.report("LB2009", sel.Span(), "optional "+r.String()+" has no field "+sel.Name+"; narrow it with .exists first")
		return invalid{}
	case named:
		return c.goField(r, sel)
	case invalid:
		return invalid{}
	default:
		c.report("LB2004", sel.Span(), r.String()+" has no field "+sel.Name)
		return invalid{}
	}
}

// goField looks a field up in go/types. Methods are not callable in v0.1.0, and
// an unexported field is named as such rather than reported as missing.
func (c *checker) goField(recv named, sel *syntax.Selector) Type {
	base := recv.goType
	if ptr, ok := base.(*types.Pointer); ok {
		base = ptr.Elem()
	}
	var pkg *types.Package
	if n, ok := base.(*types.Named); ok {
		pkg = n.Obj().Pkg()
	}
	obj, _, _ := types.LookupFieldOrMethod(base, false, pkg, sel.Name)
	if obj == nil {
		if alt, ok := suggestField(base, sel.Name); ok {
			c.report("LB2004", sel.Span(), recv.name+" has no field "+sel.Name+"; did you mean "+alt+"?")
			return invalid{}
		}
		c.report("LB2004", sel.Span(), recv.name+" has no field "+sel.Name)
		return invalid{}
	}
	if !obj.Exported() {
		c.report("LB2004", sel.Span(), "field "+recv.name+"."+sel.Name+" is not exported")
		return invalid{}
	}
	if _, ok := obj.(*types.Func); ok {
		c.report("LB2002", sel.Span(), "method "+recv.name+"."+sel.Name+" is not callable from a template")
		return invalid{}
	}
	field, ok := obj.(*types.Var)
	if !ok {
		c.report("LB2004", sel.Span(), recv.name+"."+sel.Name+" is not a field")
		return invalid{}
	}
	typ, ok := templateType(field.Type())
	if !ok {
		c.report("LB2012", sel.Span(), "field "+recv.name+"."+sel.Name+" has type "+field.Type().String()+", which a template cannot use")
		return invalid{}
	}
	return typ
}

// suggestField finds the nearest exported field name, so a typo names the field
// the author probably meant.
func suggestField(t types.Type, name string) (string, bool) {
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return "", false
	}
	best := ""
	bestDistance := 3
	for f := range st.Fields() {
		if !f.Exported() || f.Name() == name {
			continue
		}
		if d := editDistance(strings.ToLower(f.Name()), strings.ToLower(name)); d < bestDistance {
			best, bestDistance = f.Name(), d
		}
	}
	return best, best != ""
}

// editDistance is the Levenshtein distance between two short names.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// call checks a helper, component or template call.
func (c *checker) call(call *syntax.Call, sc *scope) Type {
	if call == nil {
		return invalid{}
	}
	if id, ok := call.Fn.(*syntax.Ident); ok {
		if id == nil {
			c.report("LB2011", call.Span(), "only a named component, template or helper can be called")
			return invalid{}
		}
		if d, ok := c.decls[id.Name]; ok {
			c.checkArgs(d, call.Args, sc, id.Span())
			return htmlType
		}
		if sig, ok := c.opts.Helpers[id.Name]; ok {
			return c.checkHelper(id, sig, call.Args, sc)
		}
		if b, ok := sc.lookup(id.Name); ok && !b.typeOnly {
			c.report("LB2011", id.Span(), b.typ.String()+" is not callable")
			return invalid{}
		}
		c.report("LB2001", id.Span(), "unknown function "+id.Name)
		return invalid{}
	}
	c.report("LB2011", exprSpan(call.Fn, call.Span()), "only a named component, template or helper can be called")
	return invalid{}
}

// checkHelper validates a helper call against its registered signature.
func (c *checker) checkHelper(id *syntax.Ident, sig Signature, args []*syntax.Argument, sc *scope) Type {
	if len(args) != len(sig.Params) {
		c.report("LB2011", id.Span(), id.Name+" takes "+itoa(len(sig.Params))+" arguments, got "+itoa(len(args)))
	}
	for i, arg := range args {
		if arg == nil {
			continue
		}
		got := c.valueExpr(arg.Value, sc)
		if i >= len(sig.Params) {
			continue
		}
		if !c.assignableValue(got, sig.Params[i], arg.Value) {
			c.report("LB2002", exprSpan(arg.Value, arg.Span()), "argument "+itoa(i+1)+" of "+id.Name+" is "+got.String()+", want "+sig.Params[i].String())
		}
	}
	if len(sig.Results) == 0 {
		return invalid{}
	}
	return sig.Results[0]
}

// unary checks a prefix operator.
func (c *checker) unary(u *syntax.Unary, sc *scope) Type {
	if u == nil {
		return invalid{}
	}
	x := c.valueExpr(u.X, sc)
	switch u.Op {
	case "!":
		c.requireBool(x, u.Span(), "operand of !")
		return boolType
	case "-":
		if !numeric(x) && !isInvalid(x) {
			c.report("LB2002", u.Span(), "operand of - is "+x.String()+", want a number")
		}
		return x
	default:
		c.report("LB2006", u.Span(), "unknown operator "+u.Op)
		return invalid{}
	}
}

// binary checks an infix operator.
func (c *checker) binary(b *syntax.Binary, sc *scope) Type {
	if b == nil {
		return invalid{}
	}
	x := c.valueExpr(b.X, sc)
	y := c.valueExpr(b.Y, sc)
	switch b.Op {
	case "&&", "||":
		c.requireBool(x, exprSpan(b.X, b.Span()), "left operand of "+b.Op)
		c.requireBool(y, exprSpan(b.Y, b.Span()), "right operand of "+b.Op)
		return boolType
	case "==", "!=":
		if !c.comparable(x, y) {
			c.report("LB2002", b.Span(), "cannot compare "+x.String()+" with "+y.String())
		}
		return boolType
	case "<", "<=", ">", ">=":
		if !c.ordered(x, y) {
			c.report("LB2002", b.Span(), "cannot order "+x.String()+" against "+y.String())
		}
		return boolType
	case "+", "-", "*", "/", "%":
		if !numeric(x) {
			c.report("LB2002", exprSpan(b.X, b.Span()), "left operand of "+b.Op+" is "+x.String()+", want a number")
		}
		if !numeric(y) {
			c.report("LB2002", exprSpan(b.Y, b.Span()), "right operand of "+b.Op+" is "+y.String()+", want a number")
		}
		if basic, ok := x.(Basic); ok && numeric(x) {
			return basic
		}
		return invalid{}
	default:
		c.report("LB2006", b.Span(), "unknown operator "+b.Op)
		return invalid{}
	}
}

// concat checks a mixed attribute value. Each part must be writable as text.
func (c *checker) concat(concat *syntax.Concat, sc *scope) Type {
	if concat == nil {
		return stringType
	}
	for _, part := range concat.Parts {
		t := c.valueExpr(part, sc)
		if !stringable(t) {
			c.report("LB2002", exprSpan(part, concat.Span()), t.String()+" cannot be written into a string")
		}
	}
	return stringType
}

// comparable reports whether two values may be compared for equality.
func (c *checker) comparable(x, y Type) bool {
	if isInvalid(x) || isInvalid(y) {
		return true
	}
	return assignable(x, y) || assignable(y, x)
}

// ordered reports whether two values may be ordered.
func (c *checker) ordered(x, y Type) bool {
	if isInvalid(x) || isInvalid(y) {
		return true
	}
	xb, xok := x.(Basic)
	yb, yok := y.(Basic)
	if !xok || !yok || xb.Name != yb.Name {
		return false
	}
	if xb.Name == "bool" {
		return false
	}
	return true
}

// requireBool reports an error unless t is bool. Libretto has no truthiness.
func (c *checker) requireBool(t Type, span source.Span, what string) {
	if isInvalid(t) {
		return
	}
	if b, ok := t.(Basic); ok && b.Name == "bool" {
		return
	}
	c.report("LB2003", span, what+" is "+t.String()+", want bool (Libretto has no truthiness)")
}

// typeExpr resolves a type expression written in a declaration.
func (c *checker) typeExpr(e syntax.Expr, f *syntax.File, fallback source.Span) Type {
	if e == nil {
		c.report("LB2010", fallback, "expected a type")
		return invalid{}
	}
	switch e := e.(type) {
	case *syntax.Ident:
		if e == nil {
			c.report("LB2010", fallback, "expected a type")
			return invalid{}
		}
		if t, ok := builtinType(e.Name); ok {
			return t
		}
		if imp, ok := c.imports[f][e.Name]; ok {
			return imp.typ
		}
		if _, ok := c.decls[e.Name]; ok {
			c.report("LB2010", e.Span(), e.Name+" is a declaration, not a type")
			return invalid{}
		}
		c.report("LB2010", e.Span(), "unknown type "+e.Name)
		return invalid{}
	case *syntax.Call:
		return c.typeCall(e, f, fallback)
	default:
		c.report("LB2010", e.Span(), "expected a type")
		return invalid{}
	}
}

// typeCall resolves the type constructors: list, map, optional and enum.
func (c *checker) typeCall(call *syntax.Call, f *syntax.File, fallback source.Span) Type {
	if call == nil {
		c.report("LB2010", fallback, "expected a type")
		return invalid{}
	}
	id, ok := call.Fn.(*syntax.Ident)
	if !ok || id == nil {
		c.report("LB2010", call.Span(), "expected a type")
		return invalid{}
	}
	argSpan := func(i int) source.Span {
		if i < len(call.Args) && call.Args[i] != nil && call.Args[i].Value != nil {
			return call.Args[i].Value.Span()
		}
		return call.Span()
	}
	switch id.Name {
	case "list":
		if len(call.Args) != 1 {
			c.report("LB2010", call.Span(), "list takes one type")
			return invalid{}
		}
		seg := argSpan(0)
		var elem syntax.Expr
		if call.Args[0] != nil {
			elem = call.Args[0].Value
		}
		return List{Elem: c.typeExpr(elem, f, seg)}
	case "optional":
		if len(call.Args) != 1 {
			c.report("LB2010", call.Span(), "optional takes one type")
			return invalid{}
		}
		seg := argSpan(0)
		var elem syntax.Expr
		if call.Args[0] != nil {
			elem = call.Args[0].Value
		}
		return Optional{Elem: c.typeExpr(elem, f, seg)}
	case "map":
		if len(call.Args) != 2 {
			c.report("LB2010", call.Span(), "map takes a key type and a value type")
			return invalid{}
		}
		var keyExpr, elemExpr syntax.Expr
		if call.Args[0] != nil {
			keyExpr = call.Args[0].Value
		}
		if call.Args[1] != nil {
			elemExpr = call.Args[1].Value
		}
		key := c.typeExpr(keyExpr, f, argSpan(0))
		if !validMapKey(key) {
			c.report("LB2010", argSpan(0), "map key must be string, int or decimal, not "+key.String())
		}
		return Map{Key: key, Elem: c.typeExpr(elemExpr, f, argSpan(1))}
	case "enum":
		return c.enumType(call, f)
	default:
		c.report("LB2010", call.Span(), id.Name+" is not a type constructor")
		return invalid{}
	}
}

// enumType builds an enum from string literals.
func (c *checker) enumType(call *syntax.Call, _ *syntax.File) Type {
	values := make([]string, 0, len(call.Args))
	for _, arg := range call.Args {
		if arg == nil {
			c.report("LB2015", call.Span(), "enum values must be string literals")
			continue
		}
		lit, ok := arg.Value.(*syntax.Literal)
		if !ok || lit == nil || c.literal(lit) != stringType {
			c.report("LB2015", exprSpan(arg.Value, arg.Span()), "enum values must be string literals")
			continue
		}
		values = append(values, lit.Value)
	}
	if len(values) == 0 {
		c.report("LB2015", call.Span(), "enum needs at least one value")
		return invalid{}
	}
	return Enum{Values: values}
}

// validMapKey reports whether a type may be a map key. Map iteration is
// deterministic only for a bounded key set.
func validMapKey(t Type) bool {
	b, ok := t.(Basic)
	if !ok {
		return isInvalid(t)
	}
	return b.Name == "string" || b.Name == "int" || b.Name == "decimal"
}

// assignableValue reports whether a checked value may be assigned to the target
// type, including an enum literal's membership.
func (c *checker) assignableValue(got, want Type, e syntax.Expr) bool {
	if isInvalid(got) || isInvalid(want) {
		return true
	}
	if enum, ok := want.(Enum); ok {
		if lit, ok := e.(*syntax.Literal); ok && c.literal(lit) == stringType {
			return contains(enum.Values, lit.Value)
		}
	}
	return assignable(got, want)
}

// contains reports whether values holds s.
func contains(values []string, s string) bool {
	return slices.Contains(values, s)
}

// itoa avoids importing strconv into every small formatting site.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
