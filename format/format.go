// Package format formats Libretto source without changing what it renders.
//
// The public entry point is Source; the implementation lives in
// internal/format so the package can grow without widening the v0.1.0 contract.
package format

import (
	"github.com/concertalis/libretto/diag"
	internalformat "github.com/concertalis/libretto/internal/format"
)

// Source formats a template. It preserves comments, text and the semantic output
// of whitespace. On a parse error it returns the input unchanged and the
// diagnostics, so an editor never loses a buffer it is still typing.
//
// Formatting is idempotent: Source(Source(x)) == Source(x) for every input that
// parses.
func Source(src []byte) ([]byte, diag.List) {
	return internalformat.Source(src)
}
