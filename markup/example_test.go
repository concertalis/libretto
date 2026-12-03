package markup_test

import (
	"fmt"
	"strings"

	"github.com/concertalis/libretto/markup"
)

// TrustHTML is one of the five constructors for a value that is already
// escaped. A plain string cannot be passed where a Value is required, which is
// what keeps an unescaped value out of a sink.
func ExampleTrustHTML() {
	value := markup.TrustHTML("<strong>trusted</strong>")
	fmt.Println(value.Kind())
	fmt.Println(value.String())
	// Output:
	// HTML
	// <strong>trusted</strong>
}

// Writer is the small error-latching sink generated code writes through. HTML
// escapes its argument for an element body; String writes template text as-is.
func ExampleWriter_HTML() {
	var b strings.Builder
	w := markup.NewWriter(&b)
	w.HTML("<script>alert(1)</script>")
	w.String("<p>done</p>")
	fmt.Println(b.String())
	// Output:
	// &lt;script&gt;alert(1)&lt;/script&gt;<p>done</p>
}
