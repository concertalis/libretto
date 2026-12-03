// Package source carries the file and position types every other Libretto
// package shares.
package source

import "strconv"

// File is one template source file.
type File struct {
	Name    string
	Content []byte
}

// Pos is a 1-based position within a file. Column counts bytes, not runes,
// because every consumer that needs a character offset, the LSP and the
// formatter's edits included, converts at its own boundary. Storing two
// coordinate systems would let them disagree.
type Pos struct {
	Line   int
	Column int
}

// Span is a half-open range: End is exclusive.
type Span struct {
	File  string
	Start Pos
	End   Pos
}

// String renders file:line:column, the form a compiler prints.
func (s Span) String() string {
	return s.File + ":" + strconv.Itoa(s.Start.Line) + ":" + strconv.Itoa(s.Start.Column)
}
