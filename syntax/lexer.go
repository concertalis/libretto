package syntax

import (
	"strings"

	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
)

// lexer scans one source file. It is driven by the parser: the parser asks for
// the next token in the mode the grammar is in, and every token is appended to
// the lossless stream.
type lexer struct {
	name     string
	src      []byte
	toks     []Token
	comments []Comment
	diags    diag.List
	off      int
	line     int
	col      int
}

// lexerState is enough to undo a speculative scan.
type lexerState struct {
	off, line, col              int
	toks, comments, diagsLength int
}

func newLexer(file source.File) *lexer {
	return &lexer{name: file.Name, src: file.Content, line: 1, col: 1}
}

func (l *lexer) save() lexerState {
	return lexerState{
		off: l.off, line: l.line, col: l.col,
		toks: len(l.toks), comments: len(l.comments), diagsLength: len(l.diags),
	}
}

func (l *lexer) restore(s lexerState) {
	l.off, l.line, l.col = s.off, s.line, s.col
	l.toks = l.toks[:s.toks]
	l.comments = l.comments[:s.comments]
	l.diags = l.diags[:s.diagsLength]
}

func (l *lexer) eof() bool { return l.off >= len(l.src) }

func (l *lexer) peek() byte {
	if l.eof() {
		return 0
	}
	return l.src[l.off]
}

func (l *lexer) peekAt(n int) byte {
	if l.off+n >= len(l.src) {
		return 0
	}
	return l.src[l.off+n]
}

func (l *lexer) pos() source.Pos { return source.Pos{Line: l.line, Column: l.col} }

func (l *lexer) advance(n int) {
	for range n {
		if l.eof() {
			return
		}
		if l.src[l.off] == '\n' {
			l.line++
			l.col = 1
		} else {
			l.col++
		}
		l.off++
	}
}

func (l *lexer) span(start source.Pos) source.Span {
	return source.Span{File: l.name, Start: start, End: l.pos()}
}

func (l *lexer) emit(kind TokenKind, startOff int, start source.Pos) Token {
	tok := Token{Kind: kind, Text: string(l.src[startOff:l.off]), Span: l.span(start)}
	l.toks = append(l.toks, tok)
	return tok
}

func (l *lexer) emitEOF() Token {
	if n := len(l.toks); n > 0 && l.toks[n-1].Kind == TokenEOF {
		return l.toks[n-1]
	}
	start := l.pos()
	tok := Token{Kind: TokenEOF, Span: source.Span{File: l.name, Start: start, End: start}}
	l.toks = append(l.toks, tok)
	return tok
}

func (l *lexer) report(code diag.Code, span source.Span, message string) {
	l.diags = append(l.diags, diag.Diagnostic{
		Code: code, Severity: diag.Error, Span: span, Message: message,
	})
}

func (l *lexer) scanSpace() Token {
	startOff, start := l.off, l.pos()
	for !l.eof() && isSpace(l.peek()) {
		l.advance(1)
	}
	return l.emit(TokenSpace, startOff, start)
}

func (l *lexer) scanName() Token {
	startOff, start := l.off, l.pos()
	if !isNameStart(l.peek()) {
		return l.emit(TokenInvalid, startOff, start)
	}
	for !l.eof() && isNameCont(l.peek()) {
		l.advance(1)
	}
	return l.emit(TokenName, startOff, start)
}

// scanTagName reads an element or attribute name, which may contain '-' and ':'
// where an expression identifier may not.
func (l *lexer) scanTagName() Token {
	startOff, start := l.off, l.pos()
	if !isNameStart(l.peek()) {
		return l.emit(TokenInvalid, startOff, start)
	}
	for !l.eof() && isTagNameCont(l.peek()) {
		l.advance(1)
	}
	return l.emit(TokenName, startOff, start)
}

func (l *lexer) scanNumber() Token {
	startOff, start := l.off, l.pos()
	for isDigit(l.peek()) {
		l.advance(1)
	}
	kind := TokenInt
	if l.peek() == '.' && isDigit(l.peekAt(1)) {
		kind = TokenDecimal
		l.advance(1)
		for isDigit(l.peek()) {
			l.advance(1)
		}
	}
	return l.emit(kind, startOff, start)
}

func (l *lexer) scanString() Token {
	startOff, start := l.off, l.pos()
	quote := l.peek()
	l.advance(1)
	for !l.eof() {
		switch l.peek() {
		case '\\':
			l.advance(2)
		case quote:
			l.advance(1)
			return l.emit(TokenString, startOff, start)
		case '\n':
			l.report("LB1002", l.span(start), "unterminated string")
			return l.emit(TokenString, startOff, start)
		default:
			l.advance(1)
		}
	}
	l.report("LB1002", l.span(start), "unterminated string")
	return l.emit(TokenString, startOff, start)
}

func (l *lexer) scanComment(startOff int, start source.Pos) Token {
	l.advance(3) // "{{!"
	block := false
	if l.peek() == '-' && l.peekAt(1) == '-' {
		block = true
		l.advance(2)
	}
	for !l.eof() {
		if block && l.peek() == '-' && l.peekAt(1) == '-' && l.peekAt(2) == '}' && l.peekAt(3) == '}' {
			l.advance(4)
			tok := l.emit(TokenComment, startOff, start)
			l.comments = append(l.comments, Comment{Text: tok.Text, Span: tok.Span})
			return tok
		}
		if !block && l.peek() == '}' && l.peekAt(1) == '}' {
			l.advance(2)
			tok := l.emit(TokenComment, startOff, start)
			l.comments = append(l.comments, Comment{Text: tok.Text, Span: tok.Span})
			return tok
		}
		l.advance(1)
	}
	l.report("LB1003", l.span(start), "unterminated comment")
	tok := l.emit(TokenComment, startOff, start)
	l.comments = append(l.comments, Comment{Text: tok.Text, Span: tok.Span})
	return tok
}

func (l *lexer) scanInterpOpen(startOff int, start source.Pos) Token {
	l.advance(2) // "{{"
	if l.peek() == '-' {
		l.advance(1)
	}
	return l.emit(TokenInterpOpen, startOff, start)
}

func (l *lexer) scanInterpClose(startOff int, start source.Pos) Token {
	if l.peek() == '-' {
		l.advance(1)
	}
	l.advance(2) // "}}"
	return l.emit(TokenInterpClose, startOff, start)
}

// scanText reads one token in body text.
func (l *lexer) scanText() Token {
	if l.eof() {
		return l.emitEOF()
	}
	startOff, start := l.off, l.pos()
	if l.peek() == '<' && l.peekAt(1) == '!' && l.peekAt(2) == '-' && l.peekAt(3) == '-' {
		for !l.eof() {
			if l.peek() == '-' && l.peekAt(1) == '-' && l.peekAt(2) == '>' {
				l.advance(3)
				break
			}
			l.advance(1)
		}
		return l.emit(TokenText, startOff, start)
	}
	if l.peek() == '<' {
		if l.peekAt(1) == '/' {
			l.advance(2)
			return l.emit(TokenCloseTag, startOff, start)
		}
		l.advance(1)
		return l.emit(TokenOpenTag, startOff, start)
	}
	if l.peek() == '{' && l.peekAt(1) == '{' {
		if l.peekAt(2) == '!' {
			return l.scanComment(startOff, start)
		}
		return l.scanInterpOpen(startOff, start)
	}
	if l.peek() == '@' && isNameStart(l.peekAt(1)) {
		l.advance(1)
		return l.emit(TokenAt, startOff, start)
	}
	for !l.eof() {
		b := l.peek()
		if b == '<' {
			break
		}
		if b == '{' && l.peekAt(1) == '{' {
			break
		}
		if b == '@' && isNameStart(l.peekAt(1)) {
			break
		}
		l.advance(1)
	}
	if l.off == startOff {
		l.advance(1) // an "@" or "{" that is plain text
	}
	return l.emit(TokenText, startOff, start)
}

// scanTag reads one token inside an element tag.
func (l *lexer) scanTag() Token {
	if l.eof() {
		return l.emitEOF()
	}
	startOff, start := l.off, l.pos()
	switch b := l.peek(); {
	case b == '>':
		l.advance(1)
		return l.emit(TokenTagEnd, startOff, start)
	case b == '/' && l.peekAt(1) == '>':
		l.advance(2)
		return l.emit(TokenSelfClose, startOff, start)
	case b == '=':
		l.advance(1)
		return l.emit(TokenEquals, startOff, start)
	case b == '"' || b == '\'':
		l.advance(1)
		return l.emit(TokenAttrStart, startOff, start)
	case isSpace(b):
		return l.scanSpace()
	case isNameStart(b):
		return l.scanTagName()
	default:
		l.advance(1)
		tok := l.emit(TokenInvalid, startOff, start)
		l.report("LB1001", tok.Span, "unexpected character in a tag")
		return tok
	}
}

// scanAttrValue reads one token inside a quoted attribute value.
func (l *lexer) scanAttrValue(quote byte) Token {
	if l.eof() {
		return l.emitEOF()
	}
	startOff, start := l.off, l.pos()
	if l.peek() == quote {
		l.advance(1)
		return l.emit(TokenAttrEnd, startOff, start)
	}
	if l.peek() == '{' && l.peekAt(1) == '{' {
		return l.scanInterpOpen(startOff, start)
	}
	for !l.eof() && l.peek() != quote && (l.peek() != '{' || l.peekAt(1) != '{') {
		l.advance(1)
	}
	if l.off == startOff {
		l.advance(1)
	}
	return l.emit(TokenText, startOff, start)
}

// scanRawText reads one token inside script, style, pre or textarea. It stops at
// the matching closing tag, which it returns as a CloseTag token.
func (l *lexer) scanRawText(name string) Token {
	if l.eof() {
		return l.emitEOF()
	}
	startOff, start := l.off, l.pos()
	if l.closesRawText(name) {
		l.advance(2)
		return l.emit(TokenCloseTag, startOff, start)
	}
	if l.peek() == '{' && l.peekAt(1) == '{' {
		if l.peekAt(2) == '!' {
			return l.scanComment(startOff, start)
		}
		return l.scanInterpOpen(startOff, start)
	}
	if l.peek() == '@' && isNameStart(l.peekAt(1)) {
		l.advance(1)
		return l.emit(TokenAt, startOff, start)
	}
	for !l.eof() && !l.closesRawText(name) && (l.peek() != '{' || l.peekAt(1) != '{') &&
		(l.peek() != '@' || !isNameStart(l.peekAt(1))) {
		l.advance(1)
	}
	if l.off == startOff {
		l.advance(1)
	}
	return l.emit(TokenText, startOff, start)
}

func (l *lexer) closesRawText(name string) bool {
	if l.peek() != '<' || l.peekAt(1) != '/' {
		return false
	}
	rest := l.src[l.off+2:]
	if len(rest) < len(name) || !strings.EqualFold(string(rest[:len(name)]), name) {
		return false
	}
	after := byte(0)
	if len(rest) > len(name) {
		after = rest[len(name)]
	}
	return after == 0 || after == '>' || isSpace(after)
}

// scanExpr reads one token in expression or directive-header mode.
func (l *lexer) scanExpr() Token {
	if l.eof() {
		return l.emitEOF()
	}
	b := l.peek()
	if isSpace(b) {
		return l.scanSpace()
	}
	if b == '}' && l.peekAt(1) == '}' {
		startOff, start := l.off, l.pos()
		return l.scanInterpClose(startOff, start)
	}
	if b == '-' && l.peekAt(1) == '}' && l.peekAt(2) == '}' {
		startOff, start := l.off, l.pos()
		return l.scanInterpClose(startOff, start)
	}
	if isNameStart(b) {
		return l.scanName()
	}
	if isDigit(b) {
		return l.scanNumber()
	}
	if b == '"' || b == '\'' {
		return l.scanString()
	}
	startOff, start := l.off, l.pos()
	two := ""
	if l.off+1 < len(l.src) {
		two = string(l.src[l.off : l.off+2])
	}
	var kind TokenKind
	switch two {
	case "&&":
		kind = TokenAnd
	case "||":
		kind = TokenOr
	case "==":
		kind = TokenEq
	case "!=":
		kind = TokenNe
	case "<=":
		kind = TokenLe
	case ">=":
		kind = TokenGe
	}
	if kind != 0 {
		l.advance(2)
		return l.emit(kind, startOff, start)
	}
	switch b {
	case '(':
		kind = TokenLParen
	case ')':
		kind = TokenRParen
	case ',':
		kind = TokenComma
	case '.':
		kind = TokenDot
	case ':':
		kind = TokenColon
	case '!':
		kind = TokenNot
	case '<':
		kind = TokenLt
	case '>':
		kind = TokenGt
	case '+':
		kind = TokenPlus
	case '-':
		kind = TokenMinus
	case '*':
		kind = TokenStar
	case '/':
		kind = TokenSlash
	case '%':
		kind = TokenPercent
	case '=':
		kind = TokenEquals
	}
	if kind == 0 {
		l.advance(1)
		tok := l.emit(TokenInvalid, startOff, start)
		l.report("LB1001", tok.Span, "unexpected character in an expression")
		return tok
	}
	l.advance(1)
	return l.emit(kind, startOff, start)
}

// readHeader reads a directive header up to its end. The end is a newline
// (HeaderEnd), EOF, or zero when the header stops before a tag or the next
// directive, which start the body. Space tokens are included; the parser skips
// them when it parses the expression.
func (l *lexer) readHeader() ([]Token, TokenKind) {
	var tokens []Token
	for {
		if l.eof() {
			l.emitEOF()
			return tokens, TokenEOF
		}
		b := l.peek()
		if b == '\n' || (b == '\r' && l.peekAt(1) == '\n') {
			startOff, start := l.off, l.pos()
			if b == '\r' {
				l.advance(2)
			} else {
				l.advance(1)
			}
			l.emit(TokenHeaderEnd, startOff, start)
			return tokens, TokenHeaderEnd
		}
		if b == '@' && isNameStart(l.peekAt(1)) {
			return tokens, 0
		}
		if b == '<' && l.headerTagStart() {
			return tokens, 0
		}
		tok := l.scanExpr()
		tokens = append(tokens, tok)
	}
}

func (l *lexer) headerTagStart() bool {
	n := l.peekAt(1)
	return isNameStart(n) || n == '/' || n == '!' || n == '>'
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func isNameStart(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isNameCont(b byte) bool {
	return isNameStart(b) || isDigit(b)
}

func isTagNameCont(b byte) bool {
	return isNameCont(b) || b == '-' || b == ':'
}
