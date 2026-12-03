// Package check holds the analysis result the facade names in section 2 of
// docs/adr/0001-public-contract.md.
//
// The placeholder carries no fields. Info's maps are keyed by syntax nodes and
// by symbol names, and the syntax package belongs to the grammar wave; the
// analysis wave replaces this file with the section 6 contract and decides the
// scope question recorded in the ADR's amendment.
package check

// Info is the analysis result: the type of each expression and the meaning of
// each name.
type Info struct{}
