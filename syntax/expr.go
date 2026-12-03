package syntax

import (
	"strconv"
	"strings"

	"github.com/concertalis/libretto/source"
)

// tokenStream reads a header or interpolation body, skipping trivia.
type tokenStream struct {
	toks []Token
	i    int
}

func newTokenStream(toks []Token) *tokenStream { return &tokenStream{toks: toks} }

func (s *tokenStream) skipTrivia() {
	for s.i < len(s.toks) {
		switch s.toks[s.i].Kind {
		case TokenSpace, TokenHeaderEnd:
			s.i++
		default:
			return
		}
	}
}

func (s *tokenStream) peek() Token {
	s.skipTrivia()
	if s.i >= len(s.toks) {
		return Token{Kind: TokenEOF}
	}
	return s.toks[s.i]
}

func (s *tokenStream) next() Token {
	tok := s.peek()
	if tok.Kind != TokenEOF {
		s.i++
	}
	return tok
}

func (s *tokenStream) done() bool { return s.peek().Kind == TokenEOF }

// parseExpr parses one expression from the stream.
func (p *parser) parseExpr(ts *tokenStream) Expr {
	return p.parseBinary(ts, 1)
}

func (p *parser) parseBinary(ts *tokenStream, minPrecedence int) Expr {
	left := p.parseUnary(ts)
	for {
		tok := ts.peek()
		precedence := binaryPrecedence(tok.Kind)
		if precedence == 0 || precedence < minPrecedence {
			return left
		}
		ts.next()
		right := p.parseBinary(ts, precedence+1)
		if left == nil || right == nil {
			left = nil
			continue
		}
		left = &Binary{
			span: joinSpans(left.Span(), right.Span()),
			Op:   tok.Text,
			X:    left,
			Y:    right,
		}
	}
}

func (p *parser) parseUnary(ts *tokenStream) Expr {
	tok := ts.peek()
	if tok.Kind != TokenNot && tok.Kind != TokenMinus {
		return p.parsePostfix(ts)
	}
	ts.next()
	x := p.parseUnary(ts)
	if x == nil {
		return nil
	}
	return &Unary{span: joinSpans(tok.Span, x.Span()), Op: tok.Text, X: x}
}

func (p *parser) parsePostfix(ts *tokenStream) Expr {
	x := p.parsePrimary(ts)
	for x != nil {
		switch ts.peek().Kind {
		case TokenDot:
			ts.next()
			name := ts.next()
			if name.Kind != TokenName {
				p.reportToken(name, "LB1006", "expected a field name after '.'")
				return x
			}
			x = &Selector{
				span:     joinSpans(x.Span(), name.Span),
				Receiver: x,
				Name:     name.Text,
			}
		case TokenLParen:
			ts.next()
			args := p.parseArgs(ts)
			closing := ts.next()
			if closing.Kind != TokenRParen {
				p.reportToken(closing, "LB1006", "expected ')' after the arguments")
			}
			span := x.Span()
			if closing.Kind == TokenRParen {
				span = joinSpans(span, closing.Span)
			}
			x = &Call{span: span, Fn: x, Args: args}
		default:
			return x
		}
	}
	return x
}

func (p *parser) parseArgs(ts *tokenStream) []*Argument {
	if ts.peek().Kind == TokenRParen {
		return nil
	}
	var args []*Argument
	for !ts.done() {
		var name *Ident
		if ts.peek().Kind == TokenName {
			probe := *ts
			first := probe.next()
			if probe.peek().Kind == TokenColon {
				*ts = probe
				ts.next() // colon
				name = &Ident{span: first.Span, Name: first.Text}
			}
		}
		value := p.parseExpr(ts)
		if value == nil {
			break
		}
		args = append(args, &Argument{span: value.Span(), Name: name, Value: value})
		if ts.peek().Kind != TokenComma {
			break
		}
		ts.next()
	}
	return args
}

func (p *parser) parsePrimary(ts *tokenStream) Expr {
	tok := ts.peek()
	switch tok.Kind {
	case TokenName:
		ts.next()
		if tok.Text == "true" || tok.Text == "false" {
			return &Literal{span: tok.Span, Value: tok.Text}
		}
		return &Ident{span: tok.Span, Name: tok.Text}
	case TokenInt, TokenDecimal:
		ts.next()
		return &Literal{span: tok.Span, Value: tok.Text}
	case TokenString:
		ts.next()
		return &Literal{span: tok.Span, Value: decodeString(tok.Text)}
	case TokenLParen:
		ts.next()
		expr := p.parseExpr(ts)
		closing := ts.next()
		if closing.Kind != TokenRParen {
			p.reportToken(closing, "LB1006", "expected ')'")
		}
		return expr
	case TokenEOF:
		p.reportToken(tok, "LB1006", "expected an expression")
		return nil
	default:
		ts.next()
		p.reportToken(tok, "LB1006", "unexpected token in an expression")
		return nil
	}
}

func binaryPrecedence(k TokenKind) int {
	switch k {
	case TokenOr:
		return 1
	case TokenAnd:
		return 2
	case TokenEq, TokenNe:
		return 3
	case TokenLt, TokenLe, TokenGt, TokenGe:
		return 4
	case TokenPlus, TokenMinus:
		return 5
	case TokenStar, TokenSlash, TokenPercent:
		return 6
	default:
		return 0
	}
}

// decodeString removes the quotes and decodes the escapes the RFC allows.
func decodeString(s string) string {
	if len(s) < 2 {
		return s
	}
	body := s[1 : len(s)-1]
	var b strings.Builder
	b.Grow(len(body))
	for i := 0; i < len(body); i++ {
		if body[i] != '\\' || i+1 >= len(body) {
			b.WriteByte(body[i])
			continue
		}
		i++
		switch body[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\', '"', '\'':
			b.WriteByte(body[i])
		case 'u':
			if i+1 < len(body) && body[i+1] == '{' {
				end := strings.IndexByte(body[i+2:], '}')
				if end >= 0 {
					if n, err := strconv.ParseInt(body[i+2:i+2+end], 16, 32); err == nil {
						b.WriteRune(rune(n))
						i += 2 + end
						continue
					}
				}
			}
			b.WriteString("\\u")
		default:
			b.WriteByte(body[i])
		}
	}
	return b.String()
}

func joinSpans(a, b source.Span) source.Span {
	return source.Span{File: a.File, Start: a.Start, End: b.End}
}
