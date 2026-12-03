package check_test

import (
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// Resolve is the static half of the compiler: it names every template, prop,
// slot and parameter and records the type of each expression. The symbol table
// is what an editor answers hover and completion from.
func ExampleResolve() {
	file, diags := syntax.Parse(source.File{
		Name:    "greeting.lbt",
		Content: []byte("@template Greeting(name: string)\n<p>Hello, {{ name }}!</p>\n"),
	})
	if diags.HasErrors() {
		log.Fatal(diags)
	}
	info, diags := check.Resolve([]*syntax.File{file}, check.Options{ModulePath: "example.com/demo"})
	if diags.HasErrors() {
		log.Fatal(diags)
	}
	names := make([]string, 0, len(info.Symbols))
	for name := range info.Symbols {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Println(strings.Join(names, ", "))
	// Output:
	// Greeting, Greeting.name
}
