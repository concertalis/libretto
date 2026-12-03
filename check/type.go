package check

import (
	"fmt"
	"go/types"
	"strings"

	"github.com/concertalis/libretto/markup"
)

// Type is the template-level type. It is not go/types.Type: a template type has
// to survive into generated code and documentation, and reflect.Type cannot.
type Type interface {
	String() string
	Underlying() Type
}

// Basic is one of the language's built-in types: string, bool, int or decimal.
type Basic struct{ Name string }

// String reports the type's name.
func (b Basic) String() string { return b.Name }

// Underlying reports the type itself; a built-in has no other representation.
func (b Basic) Underlying() Type { return b }

// List is a homogeneous sequence.
type List struct{ Elem Type }

// String renders the element type.
func (l List) String() string { return "list(" + l.Elem.String() + ")" }

// Underlying reports the type itself.
func (l List) Underlying() Type { return l }

// Map is a mapping with a defined iteration order.
type Map struct{ Key, Elem Type }

// String renders both type arguments.
func (m Map) String() string {
	return "map(" + m.Key.String() + ", " + m.Elem.String() + ")"
}

// Underlying reports the type itself.
func (m Map) Underlying() Type { return m }

// Optional is a value that may be absent. It must be narrowed with .exists
// before use; there is no implicit unwrapping.
type Optional struct{ Elem Type }

// String renders the element type.
func (o Optional) String() string { return "optional(" + o.Elem.String() + ")" }

// Underlying reports the type itself.
func (o Optional) Underlying() Type { return o }

// Enum is a closed set of string values.
type Enum struct{ Values []string }

// String renders the allowed values.
func (e Enum) String() string {
	quoted := make([]string, len(e.Values))
	for i, v := range e.Values {
		quoted[i] = `"` + v + `"`
	}
	return "enum(" + strings.Join(quoted, ", ") + ")"
}

// Underlying reports the type itself.
func (e Enum) Underlying() Type { return e }

// Trusted is output that was already escaped for one context. A plain string is
// not assignable to it, which is what keeps an unescaped value out of a sink.
type Trusted struct{ Kind markup.Kind }

// String renders the trusted context.
func (t Trusted) String() string { return t.Kind.String() }

// Underlying reports the type itself.
func (t Trusted) Underlying() Type { return t }

// Signature is a callable's parameter and result types.
type Signature struct{ Params, Results []Type }

// String renders the signature.
func (s Signature) String() string {
	params := make([]string, len(s.Params))
	for i, p := range s.Params {
		params[i] = p.String()
	}
	results := make([]string, len(s.Results))
	for i, r := range s.Results {
		results[i] = r.String()
	}
	switch len(results) {
	case 0:
		return "func(" + strings.Join(params, ", ") + ")"
	case 1:
		return "func(" + strings.Join(params, ", ") + ") " + results[0]
	default:
		return "func(" + strings.Join(params, ", ") + ") (" + strings.Join(results, ", ") + ")"
	}
}

// Underlying reports the type itself.
func (s Signature) Underlying() Type { return s }

// named is a Go type that has no structural template equivalent: a named struct
// reaches the template surface by name, and its exported fields stay
// accessible. It is unexported because the seven public types are the contract.
type named struct {
	goType types.Type
	name   string
}

func (n named) String() string { return n.name }

func (n named) Underlying() Type { return n }

// invalid marks a type the checker could not resolve. It is deliberately
// assignable to and from everything so one error does not produce a cascade.
type invalid struct{}

func (invalid) String() string { return "invalid" }

func (invalid) Underlying() Type { return invalid{} }

// The built-in value types, shared so comparisons can rely on equality.
var (
	stringType  = Basic{Name: "string"}
	boolType    = Basic{Name: "bool"}
	intType     = Basic{Name: "int"}
	decimalType = Basic{Name: "decimal"}
	htmlType    = Trusted{Kind: markup.HTML}
)

// builtinType maps a type name written in a declaration to its type.
func builtinType(name string) (Type, bool) {
	switch name {
	case "string":
		return stringType, true
	case "bool":
		return boolType, true
	case "int":
		return intType, true
	case "decimal":
		return decimalType, true
	case "HTML":
		return htmlType, true
	default:
		return nil, false
	}
}

// templateType converts a Go type into the template surface. It reports false
// when the Go type has no template meaning, such as a channel or a function.
func templateType(t types.Type) (Type, bool) {
	switch u := t.(type) {
	case *types.Basic:
		return basicType(u), basicType(u) != nil
	case *types.Named:
		return namedType(u)
	case *types.Slice:
		elem, ok := templateType(u.Elem())
		if !ok {
			return nil, false
		}
		return List{Elem: elem}, true
	case *types.Array:
		elem, ok := templateType(u.Elem())
		if !ok {
			return nil, false
		}
		return List{Elem: elem}, true
	case *types.Map:
		key, ok := templateType(u.Key())
		if !ok {
			return nil, false
		}
		elem, ok := templateType(u.Elem())
		if !ok {
			return nil, false
		}
		return Map{Key: key, Elem: elem}, true
	case *types.Pointer:
		elem, ok := templateType(u.Elem())
		if !ok {
			return nil, false
		}
		return Optional{Elem: elem}, true
	case *types.Alias:
		return templateType(types.Unalias(u))
	default:
		return nil, false
	}
}

// basicType maps the Go basic kinds the language exposes.
func basicType(b *types.Basic) Type {
	if b.Info()&types.IsBoolean != 0 {
		return boolType
	}
	if b.Info()&types.IsString != 0 {
		return stringType
	}
	if b.Info()&types.IsInteger != 0 {
		return intType
	}
	if b.Info()&types.IsFloat != 0 {
		return decimalType
	}
	return nil
}

// namedType turns a named Go type into a template type. A struct keeps its name
// and its Go identity so field selection can consult go/types; a named basic or
// collection lowers to the structural type it wraps.
func namedType(n *types.Named) (Type, bool) {
	switch n.Underlying().(type) {
	case *types.Struct:
		return named{goType: n, name: n.Obj().Name()}, true
	case *types.Basic, *types.Slice, *types.Array, *types.Map, *types.Pointer:
		return templateType(n.Underlying())
	default:
		return named{goType: n, name: n.Obj().Name()}, true
	}
}

// isInvalid reports whether the type is the checker's error placeholder.
func isInvalid(t Type) bool {
	_, ok := t.(invalid)
	return ok
}

// assignable reports whether a value of type src may be stored where dst is
// expected. Unknown types suppress the comparison so a single missing type does
// not emit a cascade.
func assignable(src, dst Type) bool {
	if src == nil || dst == nil || isInvalid(src) || isInvalid(dst) {
		return true
	}
	switch d := dst.(type) {
	case Optional:
		if s, ok := src.(Optional); ok {
			return assignable(s.Elem, d.Elem)
		}
		// optional(optional(T)) is not the same as optional(T); require the
		// caller to write the optional type it means.
		return false
	case Enum:
		switch s := src.(type) {
		case Enum:
			return sameStrings(s.Values, d.Values)
		case Basic:
			// The literal membership check runs at the call site, where the
			// value is known. A bare string variable cannot be proven to be in
			// the enum, so it is rejected.
			return false
		default:
			return false
		}
	case Trusted:
		s, ok := src.(Trusted)
		return ok && s.Kind == d.Kind
	case Basic:
		s, ok := src.(Basic)
		return ok && s.Name == d.Name
	case List:
		s, ok := src.(List)
		return ok && assignable(s.Elem, d.Elem)
	case Map:
		s, ok := src.(Map)
		return ok && assignable(s.Key, d.Key) && assignable(s.Elem, d.Elem)
	case Signature:
		s, ok := src.(Signature)
		if !ok {
			return false
		}
		if len(s.Params) != len(d.Params) || len(s.Results) != len(d.Results) {
			return false
		}
		for i := range s.Params {
			if !assignable(s.Params[i], d.Params[i]) {
				return false
			}
		}
		for i := range s.Results {
			if !assignable(s.Results[i], d.Results[i]) {
				return false
			}
		}
		return true
	case named:
		s, ok := src.(named)
		return ok && types.Identical(s.goType, d.goType)
	default:
		return fmt.Sprintf("%T", src) == fmt.Sprintf("%T", dst)
	}
}

// sameStrings reports whether two enums list the same values in the same order.
func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// stringable reports whether a value can be written into text or an attribute.
func stringable(t Type) bool {
	if t == nil || isInvalid(t) {
		return true
	}
	switch t.(type) {
	case Basic, Enum, Trusted:
		return true
	default:
		return false
	}
}

// numeric reports whether a value takes part in arithmetic.
func numeric(t Type) bool {
	b, ok := t.(Basic)
	return ok && (b.Name == "int" || b.Name == "decimal")
}
