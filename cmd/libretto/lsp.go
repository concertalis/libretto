package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/lsp"
)

// runLSP serves the language server on stdio.
func runLSP(args []string) int {
	fs := flag.NewFlagSet("lsp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	root := fs.String("root", "", "workspace root (default: current directory)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		return usageError("lsp", fmt.Errorf("unexpected argument %q", fs.Arg(0)))
	}
	dir := *root
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "libretto lsp: %v\n", err)
			return exitFailure
		}
		dir = cwd
	}
	server := lsp.New(libretto.Workspace{Dir: dir})
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "libretto lsp: %v\n", err)
		return exitFailure
	}
	return exitOK
}
