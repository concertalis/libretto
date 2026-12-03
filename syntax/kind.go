// Package syntax lexes and parses Libretto templates into a lossless token
// stream and a semantic AST.
//
// The token stream is the concrete syntax: printing it reproduces the source
// exactly, including whitespace and comments. The AST is the semantic view over
// the same parse, carrying spans that point back into the source. Parse builds
// both in one pass, so there is no second lowering step to drift.
//
// Struct field order follows the repository's fieldalignment setting; it is
// layout, not contract.
package syntax

import "strconv"

// Kind is the kind of a syntax node.
type Kind uint8

// The node kinds of ADR 0001 §4, with the constants suffixed so they can share
// a package with the structs that carry them.
const (
	FileKind Kind = iota + 1
	TemplateDeclKind
	ComponentDeclKind
	SlotDeclKind
	ImportDeclKind
	TextKind
	ElementKind
	AttributeKind
	InterpolationKind
	IfKind
	ForKind
	RenderKind
	IdentKind
	SelectorKind
	LiteralKind
	CallKind
	SlotFillKind
	ConcatKind
	UnaryKind
	BinaryKind
)

// String names the kind for diagnostics and tests.
func (k Kind) String() string {
	switch k {
	case FileKind:
		return "File"
	case TemplateDeclKind:
		return "TemplateDecl"
	case ComponentDeclKind:
		return "ComponentDecl"
	case SlotDeclKind:
		return "SlotDecl"
	case ImportDeclKind:
		return "ImportDecl"
	case TextKind:
		return "Text"
	case ElementKind:
		return "Element"
	case AttributeKind:
		return "Attribute"
	case InterpolationKind:
		return "Interpolation"
	case IfKind:
		return "If"
	case ForKind:
		return "For"
	case RenderKind:
		return "Render"
	case IdentKind:
		return "Ident"
	case SelectorKind:
		return "Selector"
	case LiteralKind:
		return "Literal"
	case CallKind:
		return "Call"
	case SlotFillKind:
		return "SlotFill"
	case ConcatKind:
		return "Concat"
	case UnaryKind:
		return "Unary"
	case BinaryKind:
		return "Binary"
	default:
		return "Kind(" + strconv.Itoa(int(k)) + ")"
	}
}
