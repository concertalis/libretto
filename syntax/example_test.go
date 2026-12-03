package syntax_test

import (
	"fmt"
	"log"

	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// Parse turns a buffer into the lossless tree and the template declaration it
// contains. A parser never returns an empty result for a non-empty buffer: the
// nodes it recovered and the diagnostics come back together.
func ExampleParse() {
	file, diags := syntax.Parse(source.File{
		Name:    "greeting.lbt",
		Content: []byte("@template Greeting(name: string)\n<p>Hello, {{ name }}!</p>\n"),
	})
	if diags.HasErrors() {
		log.Fatal(diags)
	}
	fmt.Println(file.Template.Name.Name)
	fmt.Println(file.Template.Body[0].Kind())
	// Output:
	// Greeting
	// Element
}
