package syntax

import "github.com/concertalis/libretto/source"

// Node is one parsed construct. Every node carries the source span it came
// from, so a diagnostic or an LSP position can point at it.
type Node interface {
	Kind() Kind
	Span() source.Span
}

// Expr is a node that produces a value.
type Expr interface {
	Node
	expr()
}

// node is embedded by every exported node. The ADR sketches a Span field on the
// small types; a field cannot share a name with the Span method, so the field
// lives here and the method promotes.
type node struct {
	span source.Span
}

// Span reports the node's source range.
func (n node) Span() source.Span { return n.span }

// File is one parsed template file: its lossless tree, and the template or
// component it declares. Exactly one of Template and Component is set when the
// file parses.
type File struct {
	Tree      *Tree
	Template  *Template
	Component *Component
	Path      string
}

// Template is a typed, callable template declaration.
type Template struct {
	Name   *Ident
	Params []*Param
	Body   []Node
	node
}

// Kind reports TemplateDeclKind.
func (*Template) Kind() Kind { return TemplateDeclKind }

// Component is a typed component declaration with named slots.
type Component struct {
	Name  *Ident
	Props []*Param
	Slots []*Slot
	Body  []Node
	node
}

// Kind reports ComponentDeclKind.
func (*Component) Kind() Kind { return ComponentDeclKind }

// Param is one declared parameter or prop. It is not itself a Node; it carries a
// span for diagnostics.
type Param struct {
	Type    Expr
	Default Expr
	Name    *Ident
	node
}

// Slot is one slot declaration on a component.
type Slot struct {
	Type Expr
	Name *Ident
	node
	Required bool
}

// Kind reports SlotDeclKind.
func (*Slot) Kind() Kind { return SlotDeclKind }

// SlotFill is one named fill passed to a component render.
type SlotFill struct {
	Name *Ident
	Body []Node
	node
}

// Kind reports SlotFillKind.
func (*SlotFill) Kind() Kind { return SlotFillKind }

// ImportDecl brings one symbol from a module-relative package into scope. Path
// is the package path with slashes; Name is the symbol.
type ImportDecl struct {
	Name *Ident
	Path string
	node
}

// Kind reports ImportDeclKind.
func (*ImportDecl) Kind() Kind { return ImportDeclKind }

// Text is a run of literal template text.
type Text struct {
	Value string
	node
}

// Kind reports TextKind.
func (*Text) Kind() Kind { return TextKind }

// Element is one HTML element with its attributes and body.
type Element struct {
	Name  string
	Attrs []*Attribute
	Body  []Node
	node
}

// Kind reports ElementKind.
func (*Element) Kind() Kind { return ElementKind }

// Attribute is one attribute. Value is a Literal for a plain quoted string, or a
// Concat when the value mixes text and interpolations.
type Attribute struct {
	Value Expr
	Name  string
	node
}

// Kind reports AttributeKind.
func (*Attribute) Kind() Kind { return AttributeKind }

// Interpolation is one {{ ... }} expression in text or an attribute value.
type Interpolation struct {
	Expr Expr
	node
	TrimLeft  bool
	TrimRight bool
}

// Kind reports InterpolationKind.
func (*Interpolation) Kind() Kind { return InterpolationKind }

// If is a conditional, with an optional else branch. An else-if is an If in
// Else.
type If struct {
	Cond Expr
	Then []Node
	Else []Node
	node
}

// Kind reports IfKind.
func (*If) Kind() Kind { return IfKind }

// For is a loop over a list or map, with an optional empty branch.
type For struct {
	Expr     Expr
	Bindings []*Ident
	Body     []Node
	Empty    []Node
	node
}

// Kind reports ForKind.
func (*For) Kind() Kind { return ForKind }

// Render renders a component, template or slot, with optional named fills.
type Render struct {
	Target Expr
	Body   []Node
	node
}

// Kind reports RenderKind.
func (*Render) Kind() Kind { return RenderKind }

// Ident is a name.
type Ident struct {
	Name string
	node
}

// Kind reports IdentKind.
func (*Ident) Kind() Kind { return IdentKind }

func (*Ident) expr() {}

// Selector is a field access such as user.Name or footer.exists.
type Selector struct {
	Receiver Expr
	Name     string
	node
}

// Kind reports SelectorKind.
func (*Selector) Kind() Kind { return SelectorKind }

func (*Selector) expr() {}

// Literal is a string, integer, decimal or boolean literal. Value is decoded
// for strings and the source text for numbers and booleans.
type Literal struct {
	Value string
	node
}

// Kind reports LiteralKind.
func (*Literal) Kind() Kind { return LiteralKind }

func (*Literal) expr() {}

// Call is a helper call or a component/type constructor. Args may be positional
// or named; a component render uses named arguments.
type Call struct {
	Fn   Expr
	Args []*Argument
	node
}

// Kind reports CallKind.
func (*Call) Kind() Kind { return CallKind }

func (*Call) expr() {}

// Argument is one call argument. Name is nil for a positional argument.
type Argument struct {
	Value Expr
	Name  *Ident
	node
}

// Unary is a prefix operator such as !x or -x.
type Unary struct {
	X  Expr
	Op string
	node
}

// Kind reports UnaryKind.
func (*Unary) Kind() Kind { return UnaryKind }

func (*Unary) expr() {}

// Binary is an infix operator such as a && b or x == y.
type Binary struct {
	X  Expr
	Y  Expr
	Op string
	node
}

// Kind reports BinaryKind.
func (*Binary) Kind() Kind { return BinaryKind }

func (*Binary) expr() {}

// Concat is a string concatenation, used for an attribute value that mixes text
// and interpolations.
type Concat struct {
	Parts []Expr
	node
}

// Kind reports ConcatKind.
func (*Concat) Kind() Kind { return ConcatKind }

func (*Concat) expr() {}
