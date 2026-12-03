// Package testdsl parses the provisional @test language and checks the HTML a
// template renders. The DSL is provisional through v0.1.x; tmpltest.Run is the
// stable Go surface.
package testdsl

import (
	"strconv"
	"strings"

	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
)

// Suite is one parsed *_test.lbt file.
type Suite struct {
	File  string
	Tests []*Test
}

// Test is one @test block.
type Test struct {
	Name    string
	File    string
	Expects []Expectation
	Render  Render
	Line    int
}

// Render is the call that produces the HTML under test.
type Render struct {
	Template string
	Args     []Arg
	Line     int
}

// Arg is one named render argument.
type Arg struct {
	Name  string
	Value Value
	Line  int
}

// ValueKind names the literal an argument carries.
type ValueKind uint8

// The literal kinds the provisional parser understands.
const (
	StringValue ValueKind = iota + 1
	IntValue
	DecimalValue
	BoolValue
	FixtureValue
	NilValue
)

// Value is one literal argument.
type Value struct {
	Text string
	Kind ValueKind
	Bool bool
}

// ExpectKind names one assertion form.
type ExpectKind string

// The assertion forms the provisional parser understands.
const (
	ElementExists    ExpectKind = "element-exists"
	ElementText      ExpectKind = "element-text"
	ElementWithText  ExpectKind = "element-with-text"
	ElementAttr      ExpectKind = "element-attr"
	ElementCount     ExpectKind = "element-count"
	DocumentContains ExpectKind = "document-contains"
)

// Expectation is one DOM assertion.
type Expectation struct {
	Kind     ExpectKind
	Selector string
	Text     string
	Attr     string
	Value    string
	Count    int
	Line     int
}

// ParseFile parses one test file. It never panics; every problem is a
// diagnostic that points at the line it came from.
func ParseFile(name string, content []byte) (*Suite, diag.List) {
	suite := &Suite{File: name}
	var diags diag.List
	var current *Test
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	for index, raw := range strings.Split(text, "\n") {
		line := index + 1
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "{{!") {
			continue
		}
		switch {
		case isDirective(trimmed, "@test"):
			if current != nil {
				diags = append(diags, testError(name, line, "nested @test before @end"))
			}
			testName, ok := unquote(strings.TrimSpace(strings.TrimPrefix(trimmed, "@test")))
			if !ok || testName == "" {
				diags = append(diags, testError(name, line, "@test needs a quoted name"))
				current = &Test{Name: "test", File: name, Line: line}
				continue
			}
			current = &Test{Name: testName, File: name, Line: line}
		case isDirective(trimmed, "@end") || trimmed == "end":
			if current == nil {
				diags = append(diags, testError(name, line, "@end without @test"))
				continue
			}
			if current.Render.Template == "" {
				diags = append(diags, testError(name, line, "@test has no render"))
			}
			suite.Tests = append(suite.Tests, current)
			current = nil
		case isDirective(trimmed, "render") || isDirective(trimmed, "@render"):
			if current == nil {
				diags = append(diags, testError(name, line, "render outside @test"))
				continue
			}
			render, renderDiags := parseRender(name, line, stripDirective(trimmed))
			diags = append(diags, renderDiags...)
			if render.Template != "" {
				current.Render = render
			}
		case isDirective(trimmed, "expect") || isDirective(trimmed, "@expect"):
			if current == nil {
				diags = append(diags, testError(name, line, "expect outside @test"))
				continue
			}
			expect, expectDiags := parseExpect(name, line, stripDirective(trimmed))
			diags = append(diags, expectDiags...)
			if expect.Kind != "" {
				current.Expects = append(current.Expects, expect)
			}
		default:
			diags = append(diags, testError(name, line, "unknown test directive "+strconv.Quote(trimmed)))
		}
	}
	if current != nil {
		diags = append(diags, testError(name, current.Line, "@test has no @end"))
	}
	return suite, diags
}

// isDirective reports whether a trimmed line names a directive, allowing the
// optional leading @ the spec's example omits.
func isDirective(line, name string) bool {
	if !strings.HasPrefix(line, name) {
		return false
	}
	rest := line[len(name):]
	return rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '('
}

// stripDirective removes a leading @ and the directive keyword.
func stripDirective(line string) string {
	line = strings.TrimPrefix(strings.TrimSpace(line), "@")
	if i := strings.IndexAny(line, " \t"); i >= 0 {
		return strings.TrimSpace(line[i:])
	}
	return ""
}

// parseRender parses "Template(field: value, ...)".
func parseRender(file string, line int, text string) (Render, diag.List) {
	render := Render{Line: line}
	var diags diag.List
	open := strings.Index(text, "(")
	if open < 0 {
		render.Template = strings.TrimSpace(text)
		if !isIdent(render.Template) {
			diags = append(diags, testError(file, line, "render needs a template name"))
			render.Template = ""
		}
		return render, diags
	}
	render.Template = strings.TrimSpace(text[:open])
	if !isIdent(render.Template) {
		diags = append(diags, testError(file, line, "render needs a template name"))
		return render, diags
	}
	closeIndex := strings.LastIndex(text, ")")
	if closeIndex < open {
		diags = append(diags, testError(file, line, "render has no closing )"))
		return render, diags
	}
	for _, part := range splitArguments(text[open+1 : closeIndex]) {
		name, value, ok := strings.Cut(part, ":")
		if !ok {
			diags = append(diags, testError(file, line, "argument "+strconv.Quote(strings.TrimSpace(part))+" has no value"))
			continue
		}
		argName := strings.TrimSpace(name)
		if !isIdent(argName) {
			diags = append(diags, testError(file, line, "argument "+strconv.Quote(argName)+" is not a name"))
			continue
		}
		argValue, valueDiags := parseValue(file, line, strings.TrimSpace(value))
		diags = append(diags, valueDiags...)
		if argValue.Kind != 0 {
			render.Args = append(render.Args, Arg{Name: argName, Value: argValue, Line: line})
		}
	}
	return render, diags
}

// parseValue parses one literal argument.
func parseValue(file string, line int, text string) (Value, diag.List) {
	var diags diag.List
	switch {
	case text == "":
		diags = append(diags, testError(file, line, "empty argument value"))
		return Value{}, diags
	case text[0] == '"':
		value, ok := unquote(text)
		if !ok {
			diags = append(diags, testError(file, line, "unterminated string "+text))
			return Value{}, diags
		}
		return Value{Kind: StringValue, Text: value}, diags
	case strings.HasPrefix(text, "fixture(") && strings.HasSuffix(text, ")"):
		path, ok := unquote(strings.TrimSpace(text[len("fixture(") : len(text)-1]))
		if !ok || path == "" {
			diags = append(diags, testError(file, line, "fixture needs a quoted path"))
			return Value{}, diags
		}
		return Value{Kind: FixtureValue, Text: path}, diags
	case text == "true" || text == "false":
		return Value{Kind: BoolValue, Bool: text == "true"}, diags
	case text == "nil":
		return Value{Kind: NilValue}, diags
	}
	if value, err := strconv.Atoi(text); err == nil {
		return Value{Kind: IntValue, Text: strconv.Itoa(value)}, diags
	}
	if value, err := strconv.ParseFloat(text, 64); err == nil {
		return Value{Kind: DecimalValue, Text: strconv.FormatFloat(value, 'g', -1, 64)}, diags
	}
	diags = append(diags, testError(file, line, "unsupported argument value "+strconv.Quote(text)))
	return Value{}, diags
}

// parseExpect parses one assertion line.
func parseExpect(file string, line int, text string) (Expectation, diag.List) {
	var diags diag.List
	expect := Expectation{Line: line}
	switch {
	case isDirective(text, "contains"):
		value, ok := unquote(strings.TrimSpace(strings.TrimPrefix(text, "contains")))
		if !ok {
			return expect, append(diags, testError(file, line, "contains needs a quoted string"))
		}
		expect.Kind = DocumentContains
		expect.Text = value
		return expect, diags
	case strings.HasPrefix(text, "element("):
	default:
		return expect, append(diags, testError(file, line, "unsupported expectation "+strconv.Quote(text)))
	}

	open := strings.Index(text, "(")
	closeIndex := strings.Index(text, ")")
	if open < 0 || closeIndex < open {
		return expect, append(diags, testError(file, line, "element() needs a selector"))
	}
	selector, ok := unquote(strings.TrimSpace(text[open+1 : closeIndex]))
	if !ok || selector == "" {
		return expect, append(diags, testError(file, line, "element() needs a quoted selector"))
	}
	expect.Selector = selector
	tail := strings.TrimSpace(text[closeIndex+1:])
	switch {
	case tail == ".exists":
		expect.Kind = ElementExists
	case strings.HasPrefix(tail, ".text"):
		value, ok := comparisonValue(strings.TrimSpace(strings.TrimPrefix(tail, ".text")))
		if !ok {
			return expect, append(diags, testError(file, line, ".text needs == and a quoted string"))
		}
		expect.Kind = ElementText
		expect.Text = value
	case strings.HasPrefix(tail, ".withText("):
		end := strings.Index(tail, ")")
		if end < 0 {
			return expect, append(diags, testError(file, line, ".withText() needs a quoted string"))
		}
		value, ok := unquote(strings.TrimSpace(tail[len(".withText("):end]))
		if !ok {
			return expect, append(diags, testError(file, line, ".withText() needs a quoted string"))
		}
		expect.Kind = ElementWithText
		expect.Text = value
	case strings.HasPrefix(tail, ".attr("):
		end := strings.Index(tail, ")")
		if end < 0 {
			return expect, append(diags, testError(file, line, ".attr() needs a quoted name"))
		}
		name, ok := unquote(strings.TrimSpace(tail[len(".attr("):end]))
		if !ok {
			return expect, append(diags, testError(file, line, ".attr() needs a quoted name"))
		}
		value, ok := comparisonValue(strings.TrimSpace(tail[end+1:]))
		if !ok {
			return expect, append(diags, testError(file, line, ".attr() needs == and a quoted string"))
		}
		expect.Kind = ElementAttr
		expect.Attr = name
		expect.Value = value
	case strings.HasPrefix(tail, ".count"):
		value := strings.TrimSpace(strings.TrimPrefix(tail, ".count"))
		value = strings.TrimSpace(strings.TrimPrefix(value, "=="))
		count, err := strconv.Atoi(value)
		if err != nil {
			return expect, append(diags, testError(file, line, ".count needs == and an integer"))
		}
		expect.Kind = ElementCount
		expect.Count = count
	default:
		return expect, append(diags, testError(file, line, "unsupported element expectation "+strconv.Quote(tail)))
	}
	return expect, diags
}

// comparisonValue parses the "== \"text\"" tail of an assertion.
func comparisonValue(text string) (string, bool) {
	text = strings.TrimSpace(text)
	text = strings.TrimSpace(strings.TrimPrefix(text, "=="))
	return unquote(text)
}

// splitArguments splits a comma-separated argument list while respecting quoted
// strings and nested parentheses.
func splitArguments(text string) []string {
	var parts []string
	var current strings.Builder
	depth := 0
	quote := byte(0)
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0:
			current.WriteByte(c)
			if c == '\\' && i+1 < len(text) {
				i++
				current.WriteByte(text[i])
				continue
			}
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
			current.WriteByte(c)
		case c == '(':
			depth++
			current.WriteByte(c)
		case c == ')':
			depth--
			current.WriteByte(c)
		case c == ',' && depth == 0:
			parts = append(parts, strings.TrimSpace(current.String()))
			current.Reset()
		default:
			current.WriteByte(c)
		}
	}
	if strings.TrimSpace(current.String()) != "" {
		parts = append(parts, strings.TrimSpace(current.String()))
	}
	return parts
}

// unquote reads a double-quoted string, accepting a bare word as a fallback so a
// test can name a fixture without ceremony.
func unquote(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	if text[0] != '"' {
		return text, true
	}
	value, err := strconv.Unquote(text)
	if err != nil {
		return "", false
	}
	return value, true
}

// isIdent reports whether text is a Go-style identifier.
func isIdent(text string) bool {
	if text == "" {
		return false
	}
	for i, r := range text {
		switch {
		case r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

// testError builds a diagnostic at one line.
func testError(file string, line int, message string) diag.Diagnostic {
	return diag.Diagnostic{
		Code:     "LB5001",
		Severity: diag.Error,
		Message:  message,
		Span: source.Span{
			File:  file,
			Start: source.Pos{Line: line, Column: 1},
			End:   source.Pos{Line: line, Column: 1},
		},
	}
}
