package lsp_test

import (
	"fmt"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/lsp"
)

// New builds a server over one workspace. Serve speaks LSP over an io.Reader
// and io.Writer pair, which is what the `libretto lsp` command attaches to
// stdio.
func ExampleNew() {
	server := lsp.New(libretto.Workspace{Dir: "."})
	fmt.Println(server != nil)
	// Output:
	// true
}
