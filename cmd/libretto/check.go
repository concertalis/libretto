package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/concertalis/libretto"
)

// checkReport is the versioned JSON document `libretto check --format=json`
// emits. Diagnostics keep their stable codes so a contracts consumer can diff
// them.
type checkReport struct {
	Schema      string           `json:"schema"`
	Version     string           `json:"version"`
	Target      string           `json:"target"`
	Error       string           `json:"error,omitempty"`
	Diagnostics []jsonDiagnostic `json:"diagnostics"`
}

// runCheck reports diagnostics without generating output.
func runCheck(args []string) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	format := fs.String("format", "text", "output format: text or json")
	strict := fs.Bool("strict", false, "report warnings as errors")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		return usageError("check", fmt.Errorf("unknown format %q", *format))
	}
	if fs.NArg() > 1 {
		return usageError("check", fmt.Errorf("want at most one entry, got %d", fs.NArg()))
	}
	target := "."
	if fs.NArg() == 1 {
		target = fs.Arg(0)
	}

	_, diags, err := libretto.Check(context.Background(), libretto.Config{Entry: target, Strict: *strict})
	if err != nil {
		if *format == "json" {
			_ = writeJSON(checkReport{
				Schema:      "libretto.check.v1",
				Version:     libretto.Version,
				Target:      filepath.Clean(target),
				Error:       err.Error(),
				Diagnostics: []jsonDiagnostic{},
			})
			return exitUsage
		}
		fmt.Fprintf(os.Stderr, "libretto check: %v\n", err)
		return exitUsage
	}
	if *format == "json" {
		if err := writeJSON(checkReport{
			Schema:      "libretto.check.v1",
			Version:     libretto.Version,
			Target:      filepath.Clean(target),
			Diagnostics: toJSONDiagnostics(diags),
		}); err != nil {
			fmt.Fprintf(os.Stderr, "libretto check: %v\n", err)
			return exitFailure
		}
	} else {
		printDiagnostics(os.Stderr, diags)
	}
	if diags.HasErrors() {
		return exitFailure
	}
	return exitOK
}
