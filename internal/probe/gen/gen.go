// Package gen holds the generated-file types the facade names in section 2 of
// docs/adr/0001-public-contract.md. The code-generation wave replaces this file
// with the section 7 contract, including Generate and Write.
package gen

import "github.com/concertalis/libretto/internal/probe/source"

// File is one generated Go file: header, package clause, imports and bodies,
// already formatted. Path is relative to the template package.
type File struct {
	Path    string
	Content []byte
}

// Mapping ties one generated position to the template span it came from.
type Mapping struct {
	Original  source.Span
	Generated source.Pos
}

// SourceMap is the mappings for one generated file.
type SourceMap struct {
	File    string
	Entries []Mapping
}
