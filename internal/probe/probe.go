// Package probe compiles the Libretto public contract as Go before a wave
// implements it.
//
// The declarations here are the sketch in docs/adr/0001-public-contract.md, not
// an implementation. Compile and Check establish the facade's shape and reject a
// configuration they cannot accept; neither analyzes a template. source, diag,
// markup and lsp carry the shapes their waves copy. gen and check are the
// placeholders the facade names, and their waves replace them with the section
// 7 and section 6 contracts.
//
// Anything the ADR does not name stays unexported here, so a later wave cannot
// mistake a probe helper for a promise.
//
// Struct field order follows the repository's govet fieldalignment setting
// rather than the ADR's presentation order. Go layout is not part of the
// contract; the names, types and meanings are.
package probe

import (
	"context"
	"errors"

	"github.com/concertalis/libretto/internal/probe/check"
	"github.com/concertalis/libretto/internal/probe/diag"
	"github.com/concertalis/libretto/internal/probe/gen"
)

// Version is the module's semantic version.
const Version = "0.1.0"

// Workspace identifies the Go module a template package belongs to. Template
// compilation resolves Go types through this module, never through the caller's
// build list.
type Workspace struct {
	Dir        string
	ModulePath string
}

// Config selects one template package.
type Config struct {
	Workspace Workspace
	Entry     string // a .lbt file or a directory of them, relative to Workspace.Dir
	Strict    bool   // report warnings as errors
}

// Program is the result of a successful analysis: generated files in memory, the
// type information behind them, and every diagnostic the compiler produced.
type Program struct {
	Packages []Package
	Diags    diag.List
}

// Package is one template package, which is one directory.
type Package struct {
	Types      *check.Info
	Dir        string
	Files      []gen.File
	SourceMaps []gen.SourceMap
}

// errNoWorkspace reports a Config that names no workspace directory.
var errNoWorkspace = errors.New("libretto: workspace directory is empty")

// errNoEntry reports a Config that names no entry file or directory.
var errNoEntry = errors.New("libretto: config names no entry")

// Compile analyzes and generates; it never writes. The caller decides where
// generated files go, which keeps the compiler usable from a test, a watch
// process and the CLI without a temporary directory.
//
// The probe establishes the contract only and returns an empty Program. An error
// is a diag.List when the program has error diagnostics; an environment failure
// is its own error. Program is non-nil in every case, so a caller such as the
// LSP can use whatever analysis completed.
func Compile(ctx context.Context, cfg Config) (*Program, error) {
	program := &Program{}
	if err := cfg.validate(); err != nil {
		return program, err
	}
	if err := ctx.Err(); err != nil {
		return program, err
	}
	return program, nil
}

// Check analyzes without generating. An editor wants diagnostics and types; it
// does not want the output.
//
// The error is the environment failure section 12 separates from a diagnostic: a
// missing go.mod, an unreadable entry, a go/packages failure or cancellation.
// Info is non-nil in every case, as Program is.
func Check(ctx context.Context, cfg Config) (*check.Info, diag.List, error) {
	info := &check.Info{}
	if err := cfg.validate(); err != nil {
		return info, nil, err
	}
	if err := ctx.Err(); err != nil {
		return info, nil, err
	}
	return info, nil, nil
}

// validate reports the configuration failures that are environment errors rather
// than diagnostics.
func (c Config) validate() error {
	if c.Workspace.Dir == "" {
		return errNoWorkspace
	}
	if c.Entry == "" {
		return errNoEntry
	}
	return nil
}
