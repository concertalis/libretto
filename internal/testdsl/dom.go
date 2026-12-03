package testdsl

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
)

// Node is one element or text node in the rendered document. Tag is "#text" for
// a text node and "#document" for the synthetic root.
type Node struct {
	Attrs    map[string]string
	Tag      string
	Text     string
	Children []*Node
}

// Document is the tree the assertions query.
type Document struct {
	Root *Node
}

// voidElements are the HTML elements that never have a closing tag.
var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

// rawTextElements keep their body verbatim until the matching close tag.
var rawTextElements = map[string]bool{
	"script": true, "style": true, "textarea": true, "title": true,
}

// ParseHTML builds a small tree from rendered template output. It is deliberately
// forgiving: the assertions run on trusted compiler output, and a malformed
// close tag should fail a test, not panic the runner.
func ParseHTML(src []byte) (*Document, error) {
	root := &Node{Tag: "#document", Attrs: map[string]string{}}
	stack := []*Node{root}
	for i := 0; i < len(src); {
		if src[i] != '<' {
			next := bytes.IndexByte(src[i:], '<')
			var text []byte
			if next < 0 {
				text = src[i:]
				i = len(src)
			} else {
				text = src[i : i+next]
				i += next
			}
			appendText(stack[len(stack)-1], string(text))
			continue
		}
		switch {
		case bytes.HasPrefix(src[i:], []byte("<!--")):
			end := bytes.Index(src[i+4:], []byte("-->"))
			if end < 0 {
				return nil, errors.New("unterminated HTML comment")
			}
			i += 4 + end + 3
		case bytes.HasPrefix(src[i:], []byte("<!")):
			end := bytes.IndexByte(src[i:], '>')
			if end < 0 {
				return nil, errors.New("unterminated declaration")
			}
			i += end + 1
		case bytes.HasPrefix(src[i:], []byte("</")):
			end := bytes.IndexByte(src[i:], '>')
			if end < 0 {
				return nil, errors.New("unterminated close tag")
			}
			name := strings.ToLower(strings.TrimSpace(string(src[i+2 : i+end])))
			popTo(&stack, name)
			i += end + 1
		default:
			node, next, selfClosing, err := parseOpenTag(src, i)
			if err != nil {
				return nil, err
			}
			parent := stack[len(stack)-1]
			parent.Children = append(parent.Children, node)
			i = next
			if selfClosing || voidElements[node.Tag] {
				continue
			}
			if rawTextElements[node.Tag] {
				text, next, err := readRawText(src, i, node.Tag)
				if err != nil {
					return nil, err
				}
				appendText(node, text)
				i = next
				continue
			}
			stack = append(stack, node)
		}
	}
	return &Document{Root: root}, nil
}

// parseOpenTag reads one start tag and reports where its body begins.
func parseOpenTag(src []byte, start int) (*Node, int, bool, error) {
	i := start + 1
	if i >= len(src) {
		return nil, 0, false, errors.New("unterminated tag")
	}
	nameStart := i
	for i < len(src) && isTagNameByte(src[i]) {
		i++
	}
	if nameStart == i {
		return nil, 0, false, fmt.Errorf("empty tag at byte %d", start)
	}
	node := &Node{Tag: strings.ToLower(string(src[nameStart:i])), Attrs: map[string]string{}}
	for {
		for i < len(src) && isHTMLSpace(src[i]) {
			i++
		}
		if i >= len(src) {
			return nil, 0, false, fmt.Errorf("unterminated <%s> tag", node.Tag)
		}
		if src[i] == '>' {
			return node, i + 1, false, nil
		}
		if src[i] == '/' && i+1 < len(src) && src[i+1] == '>' {
			return node, i + 2, true, nil
		}
		attrStart := i
		for i < len(src) && !isHTMLSpace(src[i]) && src[i] != '=' && src[i] != '>' && src[i] != '/' {
			i++
		}
		name := strings.ToLower(string(src[attrStart:i]))
		for i < len(src) && isHTMLSpace(src[i]) {
			i++
		}
		value := ""
		if i < len(src) && src[i] == '=' {
			i++
			for i < len(src) && isHTMLSpace(src[i]) {
				i++
			}
			if i < len(src) && (src[i] == '"' || src[i] == '\'') {
				quote := src[i]
				i++
				valueStart := i
				for i < len(src) && src[i] != quote {
					i++
				}
				if i >= len(src) {
					return nil, 0, false, fmt.Errorf("unterminated attribute value on <%s>", node.Tag)
				}
				value = string(src[valueStart:i])
				i++
			} else {
				valueStart := i
				for i < len(src) && !isHTMLSpace(src[i]) && src[i] != '>' {
					i++
				}
				value = string(src[valueStart:i])
			}
		}
		if name != "" {
			node.Attrs[name] = html.UnescapeString(value)
		}
	}
}

// readRawText reads a script, style, textarea or title body up to its close tag.
func readRawText(src []byte, start int, tag string) (string, int, error) {
	closeTag := []byte("</" + tag)
	lower := bytes.ToLower(src[start:])
	end := bytes.Index(lower, closeTag)
	if end < 0 {
		return string(src[start:]), len(src), nil
	}
	body := string(src[start : start+end])
	closeStart := start + end
	closeEnd := bytes.IndexByte(src[closeStart:], '>')
	if closeEnd < 0 {
		return "", 0, fmt.Errorf("unterminated </%s>", tag)
	}
	return body, closeStart + closeEnd + 1, nil
}

// appendText appends a text node, dropping an empty run.
func appendText(parent *Node, text string) {
	if text == "" {
		return
	}
	parent.Children = append(parent.Children, &Node{Tag: "#text", Text: html.UnescapeString(text)})
}

// popTo closes the nearest matching element. An unmatched close tag is ignored,
// which mirrors a browser's recovery closely enough for assertions.
func popTo(stack *[]*Node, name string) {
	for i := len(*stack) - 1; i > 0; i-- {
		if (*stack)[i].Tag == name {
			*stack = (*stack)[:i]
			return
		}
	}
}

// Find returns every element matching a simple selector: a tag, an id, one or
// more classes, or a combination such as article.card#main.
func (d *Document) Find(selector string) []*Node {
	tag, id, classes := parseSelector(selector)
	var found []*Node
	var walk func(*Node)
	walk = func(node *Node) {
		if node.Tag != "#text" && node.Tag != "#document" && selectorMatches(node, tag, id, classes) {
			found = append(found, node)
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(d.Root)
	return found
}

// AllText concatenates the text of a node and its descendants and collapses
// whitespace, which is what a browser shows.
func (n *Node) AllText() string {
	var b strings.Builder
	var walk func(*Node)
	walk = func(node *Node) {
		if node.Tag == "#text" {
			b.WriteString(node.Text)
			return
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(n)
	return normalizeSpace(b.String())
}

// Attr returns an attribute value.
func (n *Node) Attr(name string) string { return n.Attrs[strings.ToLower(name)] }

// parseSelector splits a selector into tag, id and classes.
func parseSelector(selector string) (tag, id string, classes []string) {
	selector = strings.TrimSpace(selector)
	var current strings.Builder
	flush := func(kind byte) {
		value := current.String()
		current.Reset()
		if value == "" {
			return
		}
		switch kind {
		case '#':
			id = value
		case '.':
			classes = append(classes, value)
		default:
			tag = value
		}
	}
	kind := byte(0)
	for i := 0; i < len(selector); i++ {
		switch selector[i] {
		case '.', '#':
			flush(kind)
			kind = selector[i]
		default:
			current.WriteByte(selector[i])
		}
	}
	flush(kind)
	return strings.ToLower(tag), id, classes
}

// selectorMatches applies a parsed selector to one element.
func selectorMatches(node *Node, tag, id string, classes []string) bool {
	if tag != "" && node.Tag != tag {
		return false
	}
	if id != "" && node.Attr("id") != id {
		return false
	}
	if len(classes) > 0 {
		have := strings.Fields(node.Attr("class"))
		for _, want := range classes {
			if !slices.Contains(have, want) {
				return false
			}
		}
	}
	return true
}

// normalizeSpace collapses every whitespace run to one space and trims the ends.
func normalizeSpace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// isTagNameByte reports whether b continues a tag name.
func isTagNameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == ':' || b == '_'
}

// isHTMLSpace reports whether b is HTML whitespace.
func isHTMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}
