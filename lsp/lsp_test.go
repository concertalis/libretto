package lsp_test

import (
	"context"
	"io"
	"testing"

	"github.com/phillarmonic/lspdev/lspdevtest"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/lsp"
)

// serve builds a fresh server for every in-process session. The suite's
// initialize supplies the workspace root, so New needs no directory here.
func serve(r io.Reader, w io.Writer) error {
	return lsp.New(libretto.Workspace{}).Serve(context.Background(), r, w)
}

// TestSuites runs the same declarative suites the CLI gate runs, so -race sees
// the server's own goroutines.
func TestSuites(t *testing.T) {
	lspdevtest.Run(t, "../testdata/protocol/lsp/*.yaml", lspdevtest.InProcess(serve))
}

// TestConformance runs the zero-authoring probe battery in process.
func TestConformance(t *testing.T) {
	lspdevtest.Check(t,
		lspdevtest.InProcess(serve),
		lspdevtest.WithWorkspace("../testdata/protocol/lsp/workspace"),
		lspdevtest.WithClientProfile("vscode"),
		lspdevtest.WithSpec("3.17", "3.18"),
	)
}
