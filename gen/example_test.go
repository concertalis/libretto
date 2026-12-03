package gen_test

import (
	"fmt"
	"log"
	"strings"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/gen"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// Generate turns analyzed templates into Go source in memory. It is pure: the
// same input produces byte-identical output, and Write is the only step that
// touches the filesystem.
func ExampleGenerate() {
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
	files, maps, diags := gen.Generate([]*syntax.File{file}, info)
	if diags.HasErrors() {
		log.Fatal(diags)
	}
	fmt.Println(files[0].Path)
	fmt.Println(strings.Contains(string(files[0].Content), "bw.HTML(props.Name)"))
	fmt.Println(len(maps[0].Entries) > 0)
	// Output:
	// greeting_lbt.go
	// true
	// true
}
