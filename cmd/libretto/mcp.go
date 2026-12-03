package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/internal/mcp"
)

// runMCP serves the template.* tools on stdio.
func runMCP(args []string) int {
	if len(args) == 0 || args[0] != "serve" {
		return usageError("mcp", errors.New("want `mcp serve`"))
	}
	fs := flag.NewFlagSet("mcp serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	root := fs.String("root", ".", "workspace root")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		return usageError("mcp serve", fmt.Errorf("unexpected argument %q", fs.Arg(0)))
	}
	server := mcp.New(libretto.Workspace{Dir: *root})
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "libretto mcp serve: %v\n", err)
		return exitFailure
	}
	return exitOK
}
