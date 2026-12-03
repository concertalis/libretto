package syntax

import (
	"strings"

	"github.com/concertalis/libretto/source"
)

// Tree is the concrete syntax of one file: every token, including whitespace
// and comments, and the top-level nodes.
type Tree struct {
	Tokens   []Token
	Nodes    []Node
	Comments []Comment
}

// Comment is one template comment, preserved for the formatter and for doc
// attachment.
type Comment struct {
	Text string
	Span source.Span
}

// Print reproduces the source exactly by concatenating the token text. It is
// the round-trip guarantee: Parse followed by Print returns the input bytes.
func (t *Tree) Print() []byte {
	var b strings.Builder
	size := 0
	for _, tok := range t.Tokens {
		size += len(tok.Text)
	}
	b.Grow(size)
	for _, tok := range t.Tokens {
		b.WriteString(tok.Text)
	}
	return []byte(b.String())
}
