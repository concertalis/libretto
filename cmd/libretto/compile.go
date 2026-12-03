package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/gen"
)

// compileReport is the versioned JSON document `libretto compile --format=json`
// emits.
type compileReport struct {
	Schema      string           `json:"schema"`
	Version     string           `json:"version"`
	Target      string           `json:"target"`
	Error       string           `json:"error,omitempty"`
	Files       []string         `json:"files"`
	Diagnostics []jsonDiagnostic `json:"diagnostics"`
}

// runCompile analyzes and writes the generated Go files.
func runCompile(args []string) int {
	fs := flag.NewFlagSet("compile", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	format := fs.String("format", "text", "output format: text or json")
	dryRun := fs.Bool("dry-run", false, "generate in memory without writing files")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		return usageError("compile", fmt.Errorf("unknown format %q", *format))
	}
	if fs.NArg() > 1 {
		return usageError("compile", fmt.Errorf("want at most one entry, got %d", fs.NArg()))
	}
	target := "."
	if fs.NArg() == 1 {
		target = fs.Arg(0)
	}

	program, err := libretto.Compile(context.Background(), libretto.Config{Entry: target})
	if err != nil {
		if program != nil && program.Diags.HasErrors() {
			if *format == "json" {
				_ = writeJSON(compileReport{
					Schema:      "libretto.compile.v1",
					Version:     libretto.Version,
					Target:      filepath.Clean(target),
					Files:       []string{},
					Diagnostics: toJSONDiagnostics(program.Diags),
				})
			} else {
				printDiagnostics(os.Stderr, program.Diags)
			}
			return exitFailure
		}
		if *format == "json" {
			_ = writeJSON(compileReport{
				Schema:      "libretto.compile.v1",
				Version:     libretto.Version,
				Target:      filepath.Clean(target),
				Error:       err.Error(),
				Files:       []string{},
				Diagnostics: []jsonDiagnostic{},
			})
		} else {
			fmt.Fprintf(os.Stderr, "libretto compile: %v\n", err)
		}
		return exitUsage
	}

	var files []string
	if len(program.Packages) > 0 {
		pkg := program.Packages[0]
		if !*dryRun && len(pkg.Files) > 0 {
			if writeErr := gen.Write(pkg.Dir, pkg.Files); writeErr != nil {
				fmt.Fprintf(os.Stderr, "libretto compile: %v\n", writeErr)
				return exitFailure
			}
		}
		files = make([]string, 0, len(pkg.Files))
		for _, file := range pkg.Files {
			files = append(files, filepath.Join(pkg.Dir, file.Path))
		}
	}

	if *format == "json" {
		if err := writeJSON(compileReport{
			Schema:      "libretto.compile.v1",
			Version:     libretto.Version,
			Target:      filepath.Clean(target),
			Files:       files,
			Diagnostics: toJSONDiagnostics(program.Diags),
		}); err != nil {
			fmt.Fprintf(os.Stderr, "libretto compile: %v\n", err)
			return exitFailure
		}
		return exitOK
	}
	for _, file := range files {
		_, _ = fmt.Fprintln(os.Stdout, file)
	}
	return exitOK
}
