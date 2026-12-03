// Package escape implements the five output-context escapers the generator
// uses. It is internal because an application writes generated code against
// markup, not against this package; markup re-exports the same functions for a
// test that wants to assert a context directly.
//
// Every escaper is a pure function of its input. None of them trusts its caller:
// the generator decides which context a value belongs to, and the escaper only
// makes that context safe.
package escape

import (
	"fmt"
	"strings"
)

// HTML escapes s for an element body. It matches the table html/template uses
// for HTML text and a quoted attribute: the five XML metacharacters, plus, and
// NUL.
func HTML(s string) string {
	return replace(s, htmlTable)
}

// Attr escapes s for a quoted attribute value. A quoted value cannot leave the
// quotes, so the same table as HTML text is sufficient and keeps one behaviour
// to reason about.
func Attr(s string) string {
	return replace(s, htmlTable)
}

// URL normalises s as a URL and then escapes it for a quoted attribute. It
// rejects the script-bearing schemes a browser would execute, because the
// grammar cannot know a runtime value. The returned string is safe to write
// between quotes; the caller writes the quotes.
func URL(s string) (string, error) {
	trimmed := strings.TrimLeftFunc(s, isSpaceOrControl)
	if scheme, ok := urlScheme(trimmed); ok {
		switch strings.ToLower(scheme) {
		case "javascript", "vbscript", "data":
			return "", fmt.Errorf("escape: unsafe URL scheme %q", scheme)
		}
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b.WriteByte(c)
			continue
		}
		if isURLByte(c) {
			b.WriteByte(c)
			continue
		}
		const hex = "0123456789ABCDEF"
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0F])
	}
	return Attr(b.String()), nil
}

// JS escapes s for the body of a script element. It emits a JavaScript string
// body, not a quoted literal: the template author writes the quotes. Everything
// outside ASCII alphanumerics and the space becomes a \uXXXX escape, which
// keeps </script>, <!-- and a quote from ending the surrounding text.
func JS(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isJSSafe(r) {
			b.WriteRune(r)
			continue
		}
		if r <= 0xFFFF {
			fmt.Fprintf(&b, "\\u%04X", r)
			continue
		}
		r -= 0x10000
		fmt.Fprintf(&b, "\\u%04X\\u%04X", 0xD800+(r>>10), 0xDC00+(r&0x3FF))
	}
	return b.String()
}

// CSS escapes s for the body of a style element or a style attribute. Every
// rune outside the safe set becomes a six-digit CSS escape with the trailing
// space the grammar needs after a hex escape.
func CSS(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isCSSSafe(r) {
			b.WriteRune(r)
			continue
		}
		fmt.Fprintf(&b, "\\%06X ", r)
	}
	return b.String()
}

// htmlTable maps the characters HTML text escaping replaces. A NUL is replaced
// rather than removed because removing it can join two tokens.
var htmlTable = map[rune]string{
	0:    "\uFFFD",
	'"':  "&#34;",
	'&':  "&amp;",
	'\'': "&#39;",
	'+':  "&#43;",
	'<':  "&lt;",
	'>':  "&gt;",
}

func replace(s string, table map[rune]string) string {
	first := strings.IndexFunc(s, func(r rune) bool {
		_, ok := table[r]
		return ok
	})
	if first < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	b.WriteString(s[:first])
	for _, r := range s[first:] {
		if rep, ok := table[r]; ok {
			b.WriteString(rep)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// urlScheme returns the scheme of s when s starts with letters/digits/+/-/. and
// a colon. It does not look past a character a URL parser would not accept, so
// a control byte in the middle makes the value a relative URL rather than a
// scheme.
func urlScheme(s string) (string, bool) {
	if s == "" || !isAlpha(s[0]) {
		return "", false
	}
	i := 1
	for i < len(s) && isSchemeChar(s[i]) {
		i++
	}
	if i < len(s) && s[i] == ':' {
		return s[:i], true
	}
	return "", false
}

func isAlpha(c byte) bool {
	return 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z'
}

func isSchemeChar(c byte) bool {
	return isAlpha(c) || '0' <= c && c <= '9' || c == '+' || c == '-' || c == '.'
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'A' <= c && c <= 'F' || 'a' <= c && c <= 'f'
}

func isURLByte(c byte) bool {
	switch {
	case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		return true
	}
	return strings.IndexByte("-._~:/?#[]@!$&'()*+,;=", c) >= 0
}

func isSpaceOrControl(r rune) bool {
	return r <= 0x20 || r == 0x7F
}

func isJSSafe(r rune) bool {
	return r == ' ' || 'A' <= r && r <= 'Z' || 'a' <= r && r <= 'z' || '0' <= r && r <= '9'
}

func isCSSSafe(r rune) bool {
	return 'A' <= r && r <= 'Z' || 'a' <= r && r <= 'z' || '0' <= r && r <= '9' || r == '-' || r == '_' || r == ' '
}
