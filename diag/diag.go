// Package diag carries the structured diagnostics Libretto returns instead of
// error strings.
package diag

import (
	"strconv"

	"github.com/concertalis/libretto/source"
)

// Severity orders diagnostics by how much they should cost the build.
type Severity uint8

// The three severities.
const (
	Error Severity = iota + 1
	Warning
	Info
)

// Code is a stable diagnostic identifier, grouped by stage: LB1xxx lexing and
// parsing, LB2xxx name and type resolution, LB3xxx HTML context and escaping,
// LB4xxx generation and source mapping, LB5xxx testing and tooling.
type Code string

// Related is another source location that explains a diagnostic.
type Related struct {
	Message string
	Span    source.Span
}

// Edit is one mechanical source change.
type Edit struct {
	New  string
	Span source.Span
}

// Fix is the set of edits that resolves a diagnostic.
type Fix struct {
	Message string
	Edits   []Edit
}

// Diagnostic describes one problem in the program. It is a value, not a string
// and not a panic.
type Diagnostic struct {
	// Field order follows the repository's fieldalignment setting rather than
	// the ADR's presentation order; Go layout is not part of the contract.
	Message  string
	Code     Code
	Related  []Related
	Fixes    []Fix
	Span     source.Span
	Severity Severity
}

// List is the diagnostics one stage produced, in source order.
type List []Diagnostic

// Error renders file:line:column and the message.
func (d Diagnostic) Error() string {
	return d.Span.String() + ": " + d.Message
}

// Error renders the first diagnostic and the size of the list, which is what
// makes a List usable as the error a stage returns.
func (l List) Error() string {
	if len(l) == 0 {
		return "libretto: no diagnostics"
	}
	return l[0].Error() + " (" + strconv.Itoa(len(l)) + " diagnostics)"
}

// HasErrors reports whether any diagnostic is an error.
func (l List) HasErrors() bool {
	for _, d := range l {
		if d.Severity == Error {
			return true
		}
	}
	return false
}
