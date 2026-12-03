// Package markup holds the trusted values generated code writes without
// escaping them again. It is the whole runtime dependency of generated code,
// so it imports nothing outside the standard library and never the compiler.
package markup

// Kind is the output context a Value was escaped for.
type Kind uint8

// The five output contexts.
const (
	HTML Kind = iota + 1
	Attr
	URL
	JS
	CSS
)

// Value is a string that has already been escaped for one context. A plain
// string cannot be passed where a Value is required, which is the point: the
// type system, not a code review, keeps an unescaped string out of a sink.
type Value struct {
	text string
	kind Kind
}

// Kind reports the context the value was escaped for.
func (v Value) Kind() Kind { return v.kind }

// String returns the escaped text, for the generated writer only.
func (v Value) String() string { return v.text }

// TrustHTML marks s as already escaped for HTML text.
func TrustHTML(s string) Value { return Value{text: s, kind: HTML} }

// TrustAttr marks s as already escaped for an attribute value.
func TrustAttr(s string) Value { return Value{text: s, kind: Attr} }

// TrustURL marks s as already escaped for a URL.
func TrustURL(s string) Value { return Value{text: s, kind: URL} }

// TrustJS marks s as already escaped for a JavaScript context.
func TrustJS(s string) Value { return Value{text: s, kind: JS} }

// TrustCSS marks s as already escaped for a CSS context.
func TrustCSS(s string) Value { return Value{text: s, kind: CSS} }
