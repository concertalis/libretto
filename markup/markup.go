// Package markup holds the trusted values generated code writes without
// escaping them again. It is the runtime dependency of generated code, so it
// imports only the standard library and the standard-library-only
// internal/escape package: it never imports the compiler, the checker or a Go
// type checker.
package markup

import (
	"context"
	"errors"
	"io"

	"github.com/concertalis/libretto/internal/escape"
)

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

// String names the context for diagnostics and tests.
func (k Kind) String() string {
	switch k {
	case HTML:
		return "HTML"
	case Attr:
		return "Attribute"
	case URL:
		return "URL"
	case JS:
		return "JavaScript"
	case CSS:
		return "CSS"
	default:
		return "Kind(unknown)"
	}
}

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

// EscapeHTML escapes s for an element body.
func EscapeHTML(s string) string { return escape.HTML(s) }

// EscapeAttr escapes s for a quoted attribute value.
func EscapeAttr(s string) string { return escape.Attr(s) }

// EscapeURL normalises s as a URL and escapes it for a quoted attribute. It
// returns an error for a script-bearing scheme, which generated code turns into
// a render error rather than an unsafe write.
func EscapeURL(s string) (string, error) { return escape.URL(s) }

// EscapeJS escapes s for the body of a script element.
func EscapeJS(s string) string { return escape.JS(s) }

// EscapeCSS escapes s for the body of a style element or a style attribute.
func EscapeCSS(s string) string { return escape.CSS(s) }

// Writer is the small error-latching writer generated render functions use. It
// keeps a render body linear: every method is a no-op once Err is set, and the
// function returns Err at the end.
type Writer struct {
	W   io.Writer
	Err error
}

// NewWriter wraps w in a Writer.
func NewWriter(w io.Writer) *Writer { return &Writer{W: w} }

// String writes s as-is. It is for template text and for a trusted value whose
// kind the generator has already checked.
func (w *Writer) String(s string) {
	if w.Err != nil {
		return
	}
	_, w.Err = io.WriteString(w.W, s)
}

// HTML escapes s for an element body and writes it.
func (w *Writer) HTML(s string) { w.String(escape.HTML(s)) }

// Attr escapes s for a quoted attribute value and writes it.
func (w *Writer) Attr(s string) { w.String(escape.Attr(s)) }

// URL normalises s as a URL, escapes it for a quoted attribute and writes it.
func (w *Writer) URL(s string) {
	if w.Err != nil {
		return
	}
	v, err := escape.URL(s)
	if err != nil {
		w.Err = err
		return
	}
	w.String(v)
}

// JS escapes s for the body of a script element and writes it.
func (w *Writer) JS(s string) { w.String(escape.JS(s)) }

// CSS escapes s for the body of a style element or a style attribute and
// writes it.
func (w *Writer) CSS(s string) { w.String(escape.CSS(s)) }

// MaxDepth bounds component recursion. A layout that renders itself through a
// component cycle is a template bug; a bound turns it into a render error
// instead of a stack overflow.
const MaxDepth = 100

// depthKey is the context key Enter uses. It is unexported so two packages
// cannot accidentally share a depth.
type depthKey struct{}

// ErrMaxDepth is returned when a render exceeds MaxDepth.
var ErrMaxDepth = errors.New("markup: render depth exceeded")

// Enter returns a context carrying one more render level. Generated code calls
// it at the top of every render function and passes the result to a nested
// render, so a component cycle stops at MaxDepth.
func Enter(ctx context.Context) (context.Context, error) {
	depth, _ := ctx.Value(depthKey{}).(int)
	if depth >= MaxDepth {
		return ctx, ErrMaxDepth
	}
	return context.WithValue(ctx, depthKey{}, depth+1), nil
}
