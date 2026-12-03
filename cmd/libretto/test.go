package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/internal/testdsl"
)

// testReport is the versioned JSON document `libretto test --format=json` emits.
type testReport struct {
	Schema      string           `json:"schema"`
	Version     string           `json:"version"`
	Target      string           `json:"target"`
	Error       string           `json:"error,omitempty"`
	Tests       []testResult     `json:"tests"`
	Diagnostics []jsonDiagnostic `json:"diagnostics"`
}

// testResult is one @test block's outcome.
type testResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Output string `json:"output,omitempty"`
}

// runTest compiles the package and runs its provisional @test blocks.
func runTest(args []string) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	output := fs.String("format", "text", "output format: text or json")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *output != "text" && *output != "json" {
		return usageError("test", fmt.Errorf("unknown format %q", *output))
	}
	if fs.NArg() > 1 {
		return usageError("test", fmt.Errorf("want at most one entry, got %d", fs.NArg()))
	}
	target := "."
	if fs.NArg() == 1 {
		target = fs.Arg(0)
	}

	results, err := testdsl.Run(libretto.Config{Entry: target})
	if err != nil {
		var diags diag.List
		code := exitUsage
		if errors.As(err, &diags) {
			code = exitFailure
		}
		if *output == "json" {
			_ = writeJSON(testReport{
				Schema:      "libretto.test.v1",
				Version:     libretto.Version,
				Target:      filepath.Clean(target),
				Error:       err.Error(),
				Tests:       []testResult{},
				Diagnostics: toJSONDiagnostics(diags),
			})
			return code
		}
		if len(diags) > 0 {
			printDiagnostics(os.Stderr, diags)
		} else {
			fmt.Fprintf(os.Stderr, "libretto test: %v\n", err)
		}
		return code
	}

	report := testReport{
		Schema:      "libretto.test.v1",
		Version:     libretto.Version,
		Target:      filepath.Clean(target),
		Tests:       make([]testResult, 0, len(results)),
		Diagnostics: []jsonDiagnostic{},
	}
	failures := 0
	for _, result := range results {
		report.Tests = append(report.Tests, testResult{Name: result.Name, Status: result.Status, Output: result.Output})
		if result.Status != "pass" {
			failures++
		}
	}
	if *output == "json" {
		if err := writeJSON(report); err != nil {
			fmt.Fprintf(os.Stderr, "libretto test: %v\n", err)
			return exitFailure
		}
	} else {
		if len(results) == 0 {
			_, _ = fmt.Fprintln(os.Stdout, "no @test blocks")
		}
		for _, result := range results {
			if result.Status == "pass" {
				_, _ = fmt.Fprintln(os.Stdout, "PASS", result.Name)
				continue
			}
			_, _ = fmt.Fprintln(os.Stdout, "FAIL", result.Name)
			if result.Output != "" {
				_, _ = fmt.Fprintln(os.Stdout, indent(result.Output))
			}
		}
	}
	if failures > 0 {
		return exitFailure
	}
	return exitOK
}

// indent prefixes every line of a failure output.
func indent(text string) string {
	return "    " + strings.ReplaceAll(text, "\n", "\n    ")
}
