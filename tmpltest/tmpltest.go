// Package tmpltest is the stable Go test surface for Libretto.
//
// The @test syntax is provisional through v0.1.x; Run and the assertion types it
// exposes are the stable part. A future syntax still runs through Run, and the
// generated test code still calls Check.
package tmpltest

import (
	"testing"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/internal/testdsl"
)

// Expectation is one DOM assertion. It is an alias so generated test code and
// the library share one shape without copying it.
type Expectation = testdsl.Expectation

// ExpectKind names one assertion form.
type ExpectKind = testdsl.ExpectKind

// The assertion forms generated code uses.
const (
	ElementExists    = testdsl.ElementExists
	ElementText      = testdsl.ElementText
	ElementWithText  = testdsl.ElementWithText
	ElementAttr      = testdsl.ElementAttr
	ElementCount     = testdsl.ElementCount
	DocumentContains = testdsl.DocumentContains
)

// Check runs the expectations against rendered HTML and reports each failure at
// the test line that produced it.
func Check(t testing.TB, html []byte, expectations []Expectation) {
	t.Helper()
	for _, failure := range testdsl.Check(html, expectations) {
		if failure.Line > 0 {
			t.Errorf("line %d: %s", failure.Line, failure.Message)
			continue
		}
		t.Error(failure.Message)
	}
}

// Run compiles the package selected by cfg and runs every @test block in its
// *_test.lbt files as a Go subtest. A compile error fails the current test with
// the diagnostics rather than panicking.
func Run(t testing.TB, cfg libretto.Config) {
	t.Helper()
	results, err := testdsl.Run(cfg)
	if err != nil {
		t.Fatalf("libretto: %v", err)
	}
	if len(results) == 0 {
		t.Log("libretto: no @test blocks")
		return
	}
	if runner, ok := t.(interface {
		Run(string, func(*testing.T)) bool
	}); ok {
		for _, result := range results {
			runner.Run(result.Name, func(t *testing.T) {
				t.Helper()
				if result.Status != "pass" {
					t.Error(result.Output)
				}
			})
		}
		return
	}
	for _, result := range results {
		if result.Status != "pass" {
			t.Errorf("%s: %s", result.Name, result.Output)
		}
	}
}
