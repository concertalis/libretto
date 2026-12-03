package format_test

import (
	"fmt"
	"log"

	"github.com/concertalis/libretto/format"
)

// Source formats a template without changing what it renders. Formatting is
// idempotent and returns the input unchanged when it does not parse, so an
// editor never loses a buffer it is still typing.
func ExampleSource() {
	out, diags := format.Source([]byte("@template T()\n<p>Hello</p>\n\n\n"))
	if diags.HasErrors() {
		log.Fatal(diags)
	}
	fmt.Print(string(out))
	// Output:
	// @template T()
	// <p>Hello</p>
}
