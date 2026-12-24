package check

import (
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// body checks a sequence of body nodes.
func (c *checker) body(nodes []syntax.Node, sc *scope) {
	for _, node := range nodes {
		c.node(node, sc)
	}
}

// node checks one body node.
func (c *checker) node(node syntax.Node, sc *scope) {
	if node == nil {
		return
	}
	switch n := node.(type) {
	case *syntax.Text:
		// Literal text carries no names or types.
	case *syntax.Element:
		if n != nil {
			c.element(n, sc)
		}
	case *syntax.Interpolation:
		if n == nil {
			return
		}
		t := c.valueExpr(n.Expr, sc)
		if !stringable(t) {
			c.report("LB2002", n.Span(), t.String()+" cannot be written into HTML")
		}
	case *syntax.If:
		if n != nil {
			c.ifNode(n, sc)
		}
	case *syntax.For:
		if n != nil {
			c.forNode(n, sc)
		}
	case *syntax.Render:
		if n != nil {
			c.render(n, sc)
		}
	case *syntax.SlotFill:
		if n == nil {
			return
		}
		// A fill is checked by its render; outside one the parser has already
		// rejected it.
		c.body(n.Body, sc)
	}
}

// element checks an element's attributes and body.
func (c *checker) element(el *syntax.Element, sc *scope) {
	for _, attr := range el.Attrs {
		if attr == nil || attr.Value == nil {
			continue
		}
		t := c.valueExpr(attr.Value, sc)
		if !stringable(t) {
			c.report("LB2002", attr.Value.Span(), "attribute "+attr.Name+" is "+t.String()+", which cannot be written as text")
		}
	}
	c.body(el.Body, sc)
}

// ifNode checks a conditional and narrows an optional in the branch that proves
// it exists.
func (c *checker) ifNode(n *syntax.If, sc *scope) {
	cond := c.valueExpr(n.Cond, sc)
	c.requireBool(cond, exprSpan(n.Cond, n.Span()), "condition")
	thenScope, elseScope := sc, sc
	if name, negated, ok := existsSelector(n.Cond); ok {
		if negated {
			elseScope = narrowedScope(sc, name)
		} else {
			thenScope = narrowedScope(sc, name)
		}
	}
	c.body(n.Then, thenScope)
	c.body(n.Else, elseScope)
}

// existsSelector reports whether e is an optional's .exists test and whether it
// is negated.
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

// narrowedScope copies a scope with one optional binding unwrapped.
func narrowedScope(parent *scope, name string) *scope {
	sc := newScope(parent)
	b, ok := parent.lookup(name)
	if !ok {
		return sc
	}
	if opt, ok := b.typ.(Optional); ok {
		sc.declare(name, binding{typ: opt.Elem})
	}
	return sc
}

// forNode checks a loop and its bindings. Bindings are scoped to the body and
// immutable, so a name declared outside may not be shadowed silently.
func (c *checker) forNode(n *syntax.For, sc *scope) {
	seq := c.valueExpr(n.Expr, sc)
	body := newScope(sc)
	switch s := seq.(type) {
	case List:
		if len(n.Bindings) == 1 {
			c.bindLoop(body, sc, n.Bindings[0], s.Elem)
		} else if len(n.Bindings) >= 2 {
			c.bindLoop(body, sc, n.Bindings[0], intType)
			c.bindLoop(body, sc, n.Bindings[1], s.Elem)
		}
	case Map:
		if len(n.Bindings) == 1 {
			c.bindLoop(body, sc, n.Bindings[0], s.Elem)
		} else if len(n.Bindings) >= 2 {
			c.bindLoop(body, sc, n.Bindings[0], s.Key)
			c.bindLoop(body, sc, n.Bindings[1], s.Elem)
		}
	case invalid:
		return
	default:
		if len(n.Bindings) > 2 {
			c.report("LB2011", n.Span(), "a loop declares at most two bindings")
		}
		c.report("LB2002", exprSpan(n.Expr, n.Span()), "cannot loop over "+seq.String()+"; want a list or a map")
		for _, id := range n.Bindings {
			c.bindLoop(body, sc, id, invalid{})
		}
	}
	c.body(n.Body, body)
	c.body(n.Empty, sc)
}

// bindLoop declares one loop binding, warning when it shadows an outer name.
func (c *checker) bindLoop(body, outer *scope, id *syntax.Ident, typ Type) {
	if id == nil {
		return
	}
	if _, ok := outer.lookup(id.Name); ok {
		c.warn("LB2013", id.Span(), "loop binding "+id.Name+" shadows an outer name")
	}
	body.declare(id.Name, binding{typ: typ})
}

// render checks an @render. A component or template target takes fills and
// named arguments; anything else is a slot and must be HTML.
func (c *checker) render(r *syntax.Render, sc *scope) {
	if call, ok := r.Target.(*syntax.Call); ok && call != nil {
		if id, ok := call.Fn.(*syntax.Ident); ok && id != nil {
			if d, ok := c.decls[id.Name]; ok {
				c.checkArgs(d, call.Args, sc, id.Span())
				c.fill(d, r, sc)
				c.info.Types[r.Target] = htmlType
				return
			}
		}
	}
	t := c.valueExpr(r.Target, sc)
	switch t.(type) {
	case Optional:
		c.report("LB2009", exprSpan(r.Target, r.Span()), "cannot render "+targetName(r.Target)+" ("+t.String()+"); narrow it with .exists first")
	case Trusted:
		// A trusted value is already output.
	case invalid:
	default:
		c.report("LB2002", exprSpan(r.Target, r.Span()), "cannot render "+t.String()+"; want HTML or a component")
	}
	if len(r.Body) > 0 {
		c.report("LB2007", r.Span(), "fills are only allowed on a component render")
	}
}

// targetName renders an expression for a diagnostic as the author wrote it,
// falling back to the type description when it has no simple name.
func targetName(e syntax.Expr) string {
	switch e := e.(type) {
	case *syntax.Ident:
		if e == nil {
			return "this value"
		}
		return e.Name
	case *syntax.Selector:
		if e == nil {
			return "this value"
		}
		return targetName(e.Receiver) + "." + e.Name
	default:
		return "this value"
	}
}

// fill validates a component's fills: each names a declared slot, each required
// slot is present, and each fill body is checked in the caller's scope.
func (c *checker) fill(d *decl, r *syntax.Render, sc *scope) {
	if len(r.Body) == 0 {
		for _, slot := range d.slots {
			if slot.required {
				c.report("LB2008", r.Span(), d.kind.String()+" "+d.name+" is missing required slot "+slot.name)
			}
		}
		return
	}
	seen := map[string]bool{}
	for _, node := range r.Body {
		fill, ok := node.(*syntax.SlotFill)
		if !ok || fill == nil {
			span := r.Span()
			if node != nil {
				span = node.Span()
			}
			c.report("LB2007", span, d.kind.String()+" "+d.name+" fills must be @slot blocks")
			continue
		}
		name := identName(fill.Name)
		slot := findSlot(d, name)
		if slot == nil {
			c.report("LB2007", fill.Span(), d.kind.String()+" "+d.name+" has no slot "+name)
			continue
		}
		if seen[name] {
			c.report("LB2007", fill.Span(), "slot "+name+" is filled twice")
		}
		seen[name] = true
		c.body(fill.Body, sc)
	}
	for _, slot := range d.slots {
		if slot.required && !seen[slot.name] {
			c.report("LB2008", r.Span(), d.kind.String()+" "+d.name+" is missing required slot "+slot.name)
		}
	}
}

// findSlot returns a declared slot by name.
func findSlot(d *decl, name string) *slotField {
	for _, slot := range d.slots {
		if slot.name == name {
			return slot
		}
	}
	return nil
}

// checkArgs validates the arguments of a component or template call.
func (c *checker) checkArgs(d *decl, args []*syntax.Argument, sc *scope, span source.Span) {
	bound := make([]bool, len(d.params))
	seen := map[string]bool{}
	for i, arg := range args {
		if arg == nil {
			continue
		}
		var index int
		if arg.Name != nil {
			name := arg.Name.Name
			index = fieldIndex(d, name)
			if index < 0 {
				c.report("LB2005", arg.Name.Span(), d.kind.String()+" "+d.name+" has no prop "+name)
				c.valueExpr(arg.Value, sc)
				continue
			}
			if seen[name] {
				c.report("LB2011", arg.Name.Span(), "prop "+name+" is passed twice")
			}
			seen[name] = true
		} else {
			if d.kind == ComponentSymbol {
				c.report("LB2011", arg.Span(), "component "+d.name+" takes named props")
			}
			index = i
			if index >= len(d.params) {
				c.report("LB2011", arg.Span(), d.kind.String()+" "+d.name+" takes "+itoa(len(d.params))+" arguments")
				c.valueExpr(arg.Value, sc)
				continue
			}
		}
		want := d.params[index]
		bound[index] = true
		got := c.valueExpr(arg.Value, sc)
		if enum, ok := want.typ.(Enum); ok {
			if lit, ok := arg.Value.(*syntax.Literal); ok && lit != nil && c.literal(lit) == stringType && !contains(enum.Values, lit.Value) {
				c.report("LB2015", exprSpan(arg.Value, arg.Span()), "prop "+want.name+" of "+d.name+" must be one of "+enum.String()+", got \""+lit.Value+"\"")
				continue
			}
		}
		if !c.assignableValue(got, want.typ, arg.Value) {
			c.report("LB2002", exprSpan(arg.Value, arg.Span()), "prop "+want.name+" of "+d.name+" is "+got.String()+", want "+want.typ.String())
		}
	}
	for i, p := range d.params {
		if p.def == nil && !bound[i] {
			c.report("LB2006", span, d.kind.String()+" "+d.name+" is missing required prop "+p.name)
		}
	}
}

// fieldIndex returns the position of a prop, or -1 when it is unknown.
func fieldIndex(d *decl, name string) int {
	for i, p := range d.params {
		if p.name == name {
			return i
		}
	}
	return -1
}
