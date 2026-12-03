package testdsl

import (
	"fmt"
	"strings"
)

// Failure is one assertion that did not hold. Line points back at the test file.
type Failure struct {
	Message string
	Line    int
}

// Check runs every expectation against rendered HTML and returns the failures in
// source order.
func Check(html []byte, expectations []Expectation) []Failure {
	document, err := ParseHTML(html)
	if err != nil {
		return []Failure{{Message: "parse rendered HTML: " + err.Error()}}
	}
	var failures []Failure
	add := func(expect Expectation, format string, args ...any) {
		failures = append(failures, Failure{Line: expect.Line, Message: fmt.Sprintf(format, args...)})
	}
	for _, expect := range expectations {
		switch expect.Kind {
		case ElementExists:
			if len(document.Find(expect.Selector)) == 0 {
				add(expect, "element %q not found", expect.Selector)
			}
		case ElementText:
			nodes := document.Find(expect.Selector)
			if len(nodes) == 0 {
				add(expect, "element %q not found", expect.Selector)
				continue
			}
			if got, want := nodes[0].AllText(), normalizeSpace(expect.Text); got != want {
				add(expect, "element %q text = %q, want %q", expect.Selector, got, want)
			}
		case ElementWithText:
			want := normalizeSpace(expect.Text)
			found := false
			for _, node := range document.Find(expect.Selector) {
				if strings.Contains(node.AllText(), want) {
					found = true
					break
				}
			}
			if !found {
				add(expect, "element %q with text %q not found", expect.Selector, want)
			}
		case ElementAttr:
			found := false
			for _, node := range document.Find(expect.Selector) {
				if node.Attr(expect.Attr) == expect.Value {
					found = true
					break
				}
			}
			if !found {
				add(expect, "element %q has no %s=%q", expect.Selector, expect.Attr, expect.Value)
			}
		case ElementCount:
			if got := len(document.Find(expect.Selector)); got != expect.Count {
				add(expect, "element %q count = %d, want %d", expect.Selector, got, expect.Count)
			}
		case DocumentContains:
			if want := normalizeSpace(expect.Text); !strings.Contains(document.Root.AllText(), want) {
				add(expect, "document does not contain %q", want)
			}
		default:
			add(expect, "unknown expectation kind %q", expect.Kind)
		}
	}
	return failures
}
