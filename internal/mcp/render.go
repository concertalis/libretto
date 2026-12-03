package mcp

import (
	"strings"

	"github.com/concertalis/libretto/syntax"
)

// voidElements never have a closing tag.
var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

// renderStatic renders a template whose body is static text and elements. It is
// a preview for the MCP render tool in v0.1.0: interpolations and control flow
// are refused rather than interpreted, because production rendering is
// compiled Go, not a runtime evaluator.
func renderStatic(file *syntax.File) (string, error) {
	if file.Template == nil {
		return "", &toolError{Code: "RENDER_UNSUPPORTED", Message: "render needs a @template, not a component"}
	}
	if len(file.Template.Params) > 0 {
		return "", &toolError{Code: "RENDER_UNSUPPORTED", Message: "v0.1.0 renders only a template with no props"}
	}
	var out strings.Builder
	if err := renderNodes(file.Template.Body, &out); err != nil {
		return "", err
	}
	return out.String(), nil
}

// renderNodes renders text and elements; anything dynamic is refused.
func renderNodes(nodes []syntax.Node, out *strings.Builder) error {
	for _, node := range nodes {
		switch n := node.(type) {
		case *syntax.Text:
			out.WriteString(n.Value)
		case *syntax.Element:
			if err := renderElement(n, out); err != nil {
				return err
			}
		case *syntax.ImportDecl:
			// imports produce no output
		default:
			return &toolError{Code: "RENDER_UNSUPPORTED", Message: "v0.1.0 renders static text only; found " + node.Kind().String()}
		}
	}
	return nil
}

// renderElement renders one HTML element.
func renderElement(element *syntax.Element, out *strings.Builder) error {
	out.WriteString("<" + element.Name)
	for _, attr := range element.Attrs {
		out.WriteString(" " + attr.Name)
		if attr.Value == nil {
			continue
		}
		literal, ok := attr.Value.(*syntax.Literal)
		if !ok {
			return &toolError{Code: "RENDER_UNSUPPORTED", Message: "attribute " + attr.Name + " is dynamic"}
		}
		out.WriteString("=\"" + literal.Value + "\"")
	}
	if voidElements[element.Name] {
		out.WriteString("/>")
		return nil
	}
	out.WriteString(">")
	if err := renderNodes(element.Body, out); err != nil {
		return err
	}
	out.WriteString("</" + element.Name + ">")
	return nil
}
