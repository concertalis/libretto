package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/diag"
	lbtformat "github.com/concertalis/libretto/format"
)

// fmtReport is the versioned JSON document `libretto fmt --format=json` emits.
type fmtReport struct {
	Schema      string           `json:"schema"`
	Version     string           `json:"version"`
	Targets     []string         `json:"targets"`
	Changed     []string         `json:"changed"`
	Diagnostics []jsonDiagnostic `json:"diagnostics"`
}

// runFmt formats .lbt files in place.
func runFmt(args []string) int {
	fs := flag.NewFlagSet("fmt", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	output := fs.String("format", "text", "output format: text or json")
	check := fs.Bool("check", false, "report files that would change without writing")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *output != "text" && *output != "json" {
		return usageError("fmt", fmt.Errorf("unknown format %q", *output))
	}
	targets := fs.Args()
	if len(targets) == 0 {
		targets = []string{"."}
	}

	var changed []string
	var diags diag.List
	for _, target := range targets {
		paths, err := collectTemplates(target)
		if err != nil {
			fmt.Fprintf(os.Stderr, "libretto fmt: %v\n", err)
			return exitUsage
		}
		for _, path := range paths {
			// #nosec G304 -- the path came from the user's fmt target.
			src, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintf(os.Stderr, "libretto fmt: %v\n", err)
				return exitUsage
			}
			formatted, fileDiags := lbtformat.Source(src)
			diags = append(diags, fileDiags...)
			if bytes.Equal(src, formatted) {
				continue
			}
			changed = append(changed, path)
			if *check {
				continue
			}
			if err := writePreservingMode(path, formatted); err != nil {
				fmt.Fprintf(os.Stderr, "libretto fmt: %v\n", err)
				return exitFailure
			}
		}
	}

	if *output == "json" {
		if err := writeJSON(fmtReport{
			Schema:      "libretto.fmt.v1",
			Version:     libretto.Version,
			Targets:     cleanAll(targets),
			Changed:     cleanAll(changed),
			Diagnostics: toJSONDiagnostics(diags),
		}); err != nil {
			fmt.Fprintf(os.Stderr, "libretto fmt: %v\n", err)
			return exitFailure
		}
	} else {
		for _, path := range changed {
			if *check {
				_, _ = fmt.Fprintln(os.Stdout, path)
			}
		}
		printDiagnostics(os.Stderr, diags)
	}
	if diags.HasErrors() || (*check && len(changed) > 0) {
		return exitFailure
	}
	return exitOK
}

// collectTemplates lists the .lbt files under a file or directory. Test files
// use the provisional @test grammar and are left for the test runner.
func collectTemplates(target string) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", target, err)
	}
	if !info.IsDir() {
		if !strings.HasSuffix(target, ".lbt") || strings.HasSuffix(target, "_test.lbt") {
			return nil, fmt.Errorf("%s is not a template file", target)
		}
		return []string{target}, nil
	}
	var paths []string
	err = filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if path == target {
				return nil
			}
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".lbt") || strings.HasSuffix(name, "_test.lbt") {
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}

// writePreservingMode rewrites a file without changing the mode the user chose.
func writePreservingMode(path string, content []byte) error {
	// #nosec G304 -- the path came from the user's fmt target.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	return file.Close()
}

// cleanAll cleans each path for deterministic output.
func cleanAll(paths []string) []string {
	out := make([]string, len(paths))
	for i, path := range paths {
		out[i] = filepath.Clean(path)
	}
	return out
}
