// Package format rewrites a Libretto file without changing what a browser
// renders.
//
// Formatting is deliberately conservative in v0.1.0. The formatter normalises
// line endings to LF outside the regions where a newline is data (attribute
// values, comments and the raw-text elements pre, textarea, script and style),
// trims trailing horizontal whitespace from tag and directive whitespace, and
// leaves the file with exactly one trailing newline. It never re-indents body
// text, because indentation is part of the text and a formatter that changes it
// can change the rendered page.
package format

import (
	"strings"

	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// FileName is the name diagnostics use for source that has no path.
const FileName = "<format>"

// Source formats one template. It preserves comments, text and the semantic
// output of whitespace. On a parse error it returns the input unchanged and the
// diagnostics, so an editor never loses a buffer it is still typing.
func Source(src []byte) ([]byte, diag.List) {
	return Format(source.File{Name: FileName, Content: src})
}

// Format formats one named file. Source is the common entry point; Format
// exists so a caller that already has a source.File keeps its file name in the
// diagnostics.
func Format(file source.File) ([]byte, diag.List) {
	parsed, diags := syntax.Parse(file)
	if parsed == nil || parsed.Tree == nil || diags.HasErrors() {
		return file.Content, diags
	}
	protected := protectedSpans(parsed)
	out := normalise(parsed.Tree.Tokens, protected)
	return []byte(out), diags
}

// protectedSpans collects the source ranges whose bytes a formatter must copy
// verbatim. Attribute values and comments carry data; the raw-text elements
// carry text the browser does not collapse.
func protectedSpans(file *syntax.File) []source.Span {
	var spans []source.Span
	for _, comment := range file.Tree.Comments {
		spans = append(spans, comment.Span)
	}
	walkNodes(file.Tree.Nodes, func(node syntax.Node) {
		element, ok := node.(*syntax.Element)
		if !ok {
			return
		}
		if isRawText(element.Name) {
			spans = append(spans, element.Span())
		}
		for _, attr := range element.Attrs {
			if attr.Value != nil {
				spans = append(spans, attr.Value.Span())
			}
		}
	})
	return spans
}

// walkNodes visits every body node, descending through the containers the AST
// defines. Expressions cannot contain elements, so they need no visit.
func walkNodes(nodes []syntax.Node, visit func(syntax.Node)) {
	for _, node := range nodes {
		if node == nil {
			continue
		}
		visit(node)
		switch node := node.(type) {
		case *syntax.Template:
			walkNodes(node.Body, visit)
		case *syntax.Component:
			walkNodes(node.Body, visit)
		case *syntax.SlotFill:
			walkNodes(node.Body, visit)
		case *syntax.Element:
			walkNodes(node.Body, visit)
		case *syntax.If:
			walkNodes(node.Then, visit)
			walkNodes(node.Else, visit)
		case *syntax.For:
			walkNodes(node.Body, visit)
			walkNodes(node.Empty, visit)
		case *syntax.Render:
			walkNodes(node.Body, visit)
		}
	}
}

// isRawText reports whether an element's body is stored verbatim.
func isRawText(name string) bool {
	switch strings.ToLower(name) {
	case "pre", "textarea", "script", "style":
		return true
	default:
		return false
	}
}

// normalise concatenates the token stream, rewriting only the bytes outside a
// protected range.
func normalise(tokens []syntax.Token, protected []source.Span) string {
	var b strings.Builder
	for _, token := range tokens {
		if token.Kind == syntax.TokenEOF {
			continue
		}
		text := token.Text
		if !overlapsAny(protected, token.Span) {
			text = normaliseLineEndings(text)
			if token.Kind == syntax.TokenSpace {
				text = trimTrailingHorizontal(text)
			}
		}
		b.WriteString(text)
	}
	out := strings.TrimRight(b.String(), " \t\r\n")
	if out == "" {
		return ""
	}
	return out + "\n"
}

// normaliseLineEndings converts CRLF and a bare CR to LF.
func normaliseLineEndings(text string) string {
	if !strings.ContainsRune(text, '\r') {
		return text
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// trimTrailingHorizontal removes spaces and tabs that sit immediately before a
// newline. It is only used on whitespace in tags and directive headers, where
// the bytes are not rendered.
func trimTrailingHorizontal(text string) string {
	if !strings.ContainsAny(text, " \t") {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); i++ {
		if text[i] != '\n' {
			b.WriteByte(text[i])
			continue
		}
		trimmed := strings.TrimRight(b.String(), " \t")
		b.Reset()
		b.WriteString(trimmed)
		b.WriteByte('\n')
	}
	return b.String()
}

// overlapsAny reports whether span shares any source range with one of the
// protected spans. A token that only partly overlaps a protected range is
// treated as protected, because changing half of a data run is worse than
// leaving a line ending alone.
func overlapsAny(protected []source.Span, span source.Span) bool {
	for _, p := range protected {
		if spansOverlap(p, span) {
			return true
		}
	}
	return false
}

// spansOverlap reports whether two half-open spans in the same file intersect.
func spansOverlap(a, b source.Span) bool {
	if a.File != b.File {
		return false
	}
	return posLess(a.Start, b.End) && posLess(b.Start, a.End)
}

// posLess orders two positions in the same file.
func posLess(a, b source.Pos) bool {
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Column < b.Column
}
