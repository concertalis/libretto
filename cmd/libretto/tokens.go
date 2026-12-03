package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// tokensReport is the versioned JSON document `libretto tokens --json` emits.
// One object carries every file, so a client parses one document per target
// instead of reassembling a stream.
type tokensReport struct {
	Schema  string      `json:"schema"`
	Version string      `json:"version"`
	Files   []tokenFile `json:"files"`
}

// tokenFile is one file's lossless token stream.
type tokenFile struct {
	File   string       `json:"file"`
	Tokens []tokenToken `json:"tokens"`
}

// tokenToken is one token in the wire form. Kind is the name the lexer's
// TokenKind.String method reports, so the command never keeps a second table.
type tokenToken struct {
	Kind string    `json:"kind"`
	Text string    `json:"text"`
	Span tokenSpan `json:"span"`
}

// tokenSpan is the five-field contracts span, so an editor and the descriptor
// export agree on what a source range is.
type tokenSpan struct {
	File        string `json:"file"`
	StartLine   int    `json:"start_line"`
	StartColumn int    `json:"start_column"`
	EndLine     int    `json:"end_line"`
	EndColumn   int    `json:"end_column"`
}

// runTokens prints the lexer's token stream for a file or package.
func runTokens(args []string) int {
	fs := flag.NewFlagSet("tokens", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	jsonOut := fs.Bool("json", false, "emit the versioned JSON document")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 1 {
		return usageError("tokens", fmt.Errorf("want at most one entry, got %d", fs.NArg()))
	}
	target := "."
	if fs.NArg() == 1 {
		target = fs.Arg(0)
	}

	report, err := buildTokens(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "libretto tokens: %v\n", err)
		return exitUsage
	}
	if *jsonOut {
		if err := writeJSON(report); err != nil {
			fmt.Fprintf(os.Stderr, "libretto tokens: %v\n", err)
			return exitFailure
		}
		return exitOK
	}
	printTokens(os.Stdout, report)
	return exitOK
}

// buildTokens lexes every .lbt file under target. It includes *_test.lbt files
// because an editor highlights them too; the formatter skips them, not the
// lexer.
func buildTokens(target string) (tokensReport, error) {
	paths, err := collectTokenSources(target)
	if err != nil {
		return tokensReport{}, err
	}
	report := tokensReport{
		Schema:  "libretto.tokens.v1",
		Version: libretto.Version,
		Files:   make([]tokenFile, 0, len(paths)),
	}
	for _, path := range paths {
		// #nosec G304 -- the path came from the user's tokens target.
		content, err := os.ReadFile(path)
		if err != nil {
			return tokensReport{}, fmt.Errorf("%s: %w", path, err)
		}
		name := filepath.ToSlash(filepath.Clean(path))
		file, _ := syntax.Parse(source.File{Name: name, Content: content})
		tokens := make([]tokenToken, 0, len(file.Tree.Tokens))
		for _, tok := range file.Tree.Tokens {
			tokens = append(tokens, tokenToken{
				Kind: tok.Kind.String(),
				Span: tokenSpan{
					File:        tok.Span.File,
					StartLine:   tok.Span.Start.Line,
					StartColumn: tok.Span.Start.Column,
					EndLine:     tok.Span.End.Line,
					EndColumn:   tok.Span.End.Column,
				},
				Text: tok.Text,
			})
		}
		report.Files = append(report.Files, tokenFile{File: name, Tokens: tokens})
	}
	return report, nil
}

// collectTokenSources lists the .lbt files under a file or directory, including
// test files, and skips the directories nobody wants lexed.
func collectTokenSources(target string) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", target, err)
	}
	if !info.IsDir() {
		if !strings.HasSuffix(target, ".lbt") {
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
		if strings.HasSuffix(name, ".lbt") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}

// printTokens writes the text form. Text is quoted because it may contain
// whitespace, a newline or a rune a terminal would swallow.
func printTokens(w *os.File, report tokensReport) {
	for _, file := range report.Files {
		_, _ = fmt.Fprintf(w, "%s\n", file.File)
		for _, tok := range file.Tokens {
			_, _ = fmt.Fprintf(w, "  %d:%d %s %q\n", tok.Span.StartLine, tok.Span.StartColumn, tok.Kind, tok.Text)
		}
	}
}

// encodeTokens renders the golden form: indented JSON with a trailing newline.
// The command's writeJSON produces the same bytes, so a golden file and the
// command output can be compared directly.
func encodeTokens(report tokensReport) ([]byte, error) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
