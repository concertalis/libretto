package libretto_test

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/concertalis/libretto"
)

// Compile is the whole compiler in one call: analyze a template package and
// return generated Go in memory. This example points at the fixture module in
// testdata/example, so it runs offline and needs no Go build cache warm-up.
func ExampleCompile() {
	program, err := libretto.Compile(context.Background(), libretto.Config{
		Workspace: libretto.Workspace{Dir: "testdata/example"},
		Entry:     "views",
	})
	if err != nil {
		log.Fatal(err)
	}
	for _, pkg := range program.Packages {
		for _, file := range pkg.Files {
			fmt.Println(file.Path)
		}
	}
	// Output:
	// greeting_lbt.go
}

// Check is the analysis half of Compile: the editor surface asks for
// diagnostics and symbols without generating a file.
func ExampleCheck() {
	info, diags, err := libretto.Check(context.Background(), libretto.Config{
		Workspace: libretto.Workspace{Dir: "testdata/example"},
		Entry:     "views/greeting.lbt",
	})
	if err != nil {
		log.Fatal(err)
	}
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
