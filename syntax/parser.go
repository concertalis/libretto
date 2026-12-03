package syntax

import (
	"strings"

	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
)

// Parse lexes and parses one file. It never fails: on a syntax error it returns
// the nodes it recovered and the diagnostics that explain the gap, so an editor
// buffer that is mid-edit still produces a tree.
func Parse(file source.File) (*File, diag.List) {
	l := newLexer(file)
	p := &parser{lex: l}
	f := p.parseFile()
	// The parser consumes everything it understands; anything left is still
	// source bytes, and the token stream must be able to print them.
	for !l.eof() {
		l.scanText()
	}
	l.emitEOF()
	f.Path = file.Name
	f.Tree = &Tree{Tokens: l.toks, Nodes: p.top, Comments: l.comments}
	return f, l.diags
}

type parser struct {
	lex *lexer
	top []Node
}

func (p *parser) parseFile() *File {
	f := &File{}
	p.skipLeadingTrivia()
	for p.atDirective("import") {
		if n := p.parseImport(); n != nil {
			p.top = append(p.top, n)
		}
		p.skipLeadingTrivia()
	}
	switch {
	case p.atDirective("template"):
		t := p.parseTemplate()
		f.Template = t
		p.top = append(p.top, t)
	case p.atDirective("component"):
		c := p.parseComponent()
		f.Component = c
		p.top = append(p.top, c)
	default:
		tok, _ := p.peekBody()
		p.reportToken(tok, "LB1012", "a file must declare one @template or @component")
	}
	p.finishFile()
	return f
}

func (p *parser) skipLeadingTrivia() {
	for {
		tok, _ := p.peekBody()
		switch {
		case tok.Kind == TokenComment:
			p.lex.scanText()
		case tok.Kind == TokenText && strings.TrimSpace(tok.Text) == "":
			p.lex.scanText()
		default:
			return
		}
	}
}

// peekBody reports the next body token and, for a directive, its name.
func (p *parser) peekBody() (Token, string) {
	s := p.lex.save()
	defer p.lex.restore(s)
	tok := p.lex.scanText()
	if tok.Kind == TokenAt {
		return tok, p.lex.scanName().Text
	}
	return tok, ""
}

// peekDirective skips whitespace before a directive, which is how a fill or a
// slot declaration on the next line is found.
func (p *parser) peekDirective() (string, bool) {
	s := p.lex.save()
	defer p.lex.restore(s)
	for {
		tok := p.lex.scanText()
		switch tok.Kind {
		case TokenText:
			if strings.TrimSpace(tok.Text) != "" {
				return "", false
			}
		case TokenComment:
			continue
		case TokenAt:
			name := p.lex.scanName()
			if name.Kind == TokenName {
				return name.Text, true
			}
			return "", false
		default:
			return "", false
		}
	}
}

func (p *parser) atDirective(name string) bool {
	got, ok := p.peekDirective()
	return ok && strings.EqualFold(got, name)
}

// consumeDirective consumes whitespace before an @name and returns the At token.
func (p *parser) consumeDirective() Token {
	for {
		tok := p.lex.scanText()
		if tok.Kind == TokenText && strings.TrimSpace(tok.Text) == "" {
			continue
		}
		if tok.Kind == TokenAt {
			p.lex.scanName()
		}
		return tok
	}
}

func (p *parser) parseBody(stop func(string) bool) []Node {
	var nodes []Node
	for {
		tok, name := p.peekBody()
		switch tok.Kind {
		case TokenEOF, TokenCloseTag:
			return nodes
		case TokenAt:
			if stop != nil && stop(name) {
				return nodes
			}
			if n := p.parseDirective(name); n != nil {
				nodes = append(nodes, n)
			}
		case TokenOpenTag:
			if n := p.parseElement(); n != nil {
				nodes = append(nodes, n)
			}
		case TokenInterpOpen:
			open := p.lex.scanText()
			nodes = append(nodes, p.parseInterpolation(open))
		case TokenComment:
			p.lex.scanText()
		case TokenText:
			text := p.lex.scanText()
			nodes = append(nodes, &Text{span: text.Span, Value: text.Text})
		case TokenInvalid:
			p.lex.scanText()
		default:
			bad := p.lex.scanText()
			p.reportToken(bad, "LB1006", "unexpected token in a body")
		}
	}
}

func (p *parser) parseDirective(name string) Node {
	at := p.consumeDirective()
	return p.parseDirectiveAt(at, name)
}

func (p *parser) parseDirectiveAt(at Token, name string) Node {
	switch strings.ToLower(name) {
	case "if":
		return p.parseIf(at.Span.Start)
	case "for":
		return p.parseFor(at.Span.Start)
	case "render":
		return p.parseRender(at.Span.Start)
	case "slot":
		p.reportToken(at, "LB1009", "a slot fill is only valid inside a render")
		p.lex.readHeader()
		return nil
	case "end", "else", "empty":
		p.reportToken(at, "LB1009", "unexpected @"+name)
		p.lex.readHeader()
		return nil
	default:
		p.reportToken(at, "LB1008", "unknown directive @"+name)
		p.lex.readHeader()
		return nil
	}
}

func stopIf(name string) bool {
	return strings.EqualFold(name, "else") || strings.EqualFold(name, "end")
}

func stopEnd(name string) bool { return strings.EqualFold(name, "end") }

func stopFor(name string) bool {
	return strings.EqualFold(name, "empty") || strings.EqualFold(name, "end")
}

func (p *parser) parseIf(start source.Pos) *If {
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	cond := p.parseExpr(ts)
	if !ts.done() {
		p.reportToken(ts.next(), "LB1006", "unexpected token after the condition")
	}
	then := p.parseBody(stopIf)
	var els []Node
	if p.atDirective("else") {
		elseAt := p.consumeDirective()
		els = p.parseElse(elseAt.Span.Start)
	}
	if p.atDirective("end") {
		p.consumeDirective()
		p.consumeLineEnd()
	} else {
		p.reportSpan(source.Span{File: p.lex.name, Start: start, End: p.lex.pos()}, "LB1006", "missing @end for @if")
	}
	return &If{span: p.spanFrom(start), Cond: cond, Then: then, Else: els}
}

func (p *parser) parseElse(start source.Pos) []Node {
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	first := ts.peek()
	if first.Kind == TokenName && strings.EqualFold(first.Text, "if") {
		ts.next()
		cond := p.parseExpr(ts)
		if !ts.done() {
			p.reportToken(ts.next(), "LB1006", "unexpected token after the condition")
		}
		then := p.parseBody(stopIf)
		var els []Node
		if p.atDirective("else") {
			elseAt := p.consumeDirective()
			els = p.parseElse(elseAt.Span.Start)
		}
		return []Node{&If{span: p.spanFrom(start), Cond: cond, Then: then, Else: els}}
	}
	if !ts.done() {
		p.reportToken(ts.next(), "LB1006", "unexpected token after @else")
	}
	return p.parseBody(stopEnd)
}

func (p *parser) parseFor(start source.Pos) *For {
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	var bindings []*Ident
	first := ts.next()
	if first.Kind != TokenName {
		p.reportToken(first, "LB1006", "expected a loop binding")
		return nil
	}
	bindings = append(bindings, identFrom(first))
	if ts.peek().Kind == TokenComma {
		ts.next()
		second := ts.next()
		if second.Kind != TokenName {
			p.reportToken(second, "LB1006", "expected a second loop binding")
		} else {
			bindings = append(bindings, identFrom(second))
		}
	}
	in := ts.next()
	if in.Kind != TokenName || !strings.EqualFold(in.Text, "in") {
		p.reportToken(in, "LB1006", "expected 'in' after the loop binding")
	}
	seq := p.parseExpr(ts)
	if !ts.done() {
		p.reportToken(ts.next(), "LB1006", "unexpected token after the loop expression")
	}
	body := p.parseBody(stopFor)
	var empty []Node
	if p.atDirective("empty") {
		p.consumeDirective()
		empty = p.parseBody(stopEnd)
	}
	if p.atDirective("end") {
		p.consumeDirective()
		p.consumeLineEnd()
	} else {
		p.reportSpan(source.Span{File: p.lex.name, Start: start, End: p.lex.pos()}, "LB1006", "missing @end for @for")
	}
	return &For{span: p.spanFrom(start), Bindings: bindings, Expr: seq, Body: body, Empty: empty}
}

func (p *parser) parseRender(start source.Pos) *Render {
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	target := p.parseExpr(ts)
	if !ts.done() {
		p.reportToken(ts.next(), "LB1006", "unexpected token after the render target")
	}
	var body []Node
	if p.atDirective("slot") {
		for p.atDirective("slot") {
			body = append(body, p.parseSlotFill())
		}
		if p.atDirective("end") {
			p.consumeDirective()
			p.consumeLineEnd()
		} else {
			p.reportSpan(source.Span{File: p.lex.name, Start: start, End: p.lex.pos()}, "LB1006", "missing @end for @render")
		}
	}
	return &Render{span: p.spanFrom(start), Target: target, Body: body}
}

func (p *parser) parseSlotFill() *SlotFill {
	at := p.consumeDirective()
	start := at.Span.Start
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	nameTok := ts.next()
	if nameTok.Kind != TokenName {
		p.reportToken(nameTok, "LB1006", "expected a slot name")
	}
	if !ts.done() {
		p.reportToken(ts.next(), "LB1006", "unexpected token after the slot name")
	}
	fillBody := p.parseBody(stopEnd)
	if p.atDirective("end") {
		p.consumeDirective()
		p.consumeLineEnd()
	} else {
		p.reportSpan(source.Span{File: p.lex.name, Start: start, End: p.lex.pos()}, "LB1006", "missing @end for the slot fill")
	}
	return &SlotFill{span: p.spanFrom(start), Name: identFrom(nameTok), Body: fillBody}
}

func (p *parser) parseTemplate() *Template {
	at := p.consumeDirective()
	start := at.Span.Start
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	name := p.expectName(ts, "template name")
	params := p.parseParams(ts)
	if !ts.done() {
		p.reportToken(ts.next(), "LB1011", "unexpected token in the @template header")
	}
	body := p.parseBody(nil)
	return &Template{span: p.spanFrom(start), Name: name, Params: params, Body: body}
}

func (p *parser) parseComponent() *Component {
	at := p.consumeDirective()
	start := at.Span.Start
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	name := p.expectName(ts, "component name")
	props := p.parseParams(ts)
	if !ts.done() {
		p.reportToken(ts.next(), "LB1011", "unexpected token in the @component header")
	}
	var slots []*Slot
	for p.atDirective("slot") {
		if slot := p.parseSlotDecl(); slot != nil {
			slots = append(slots, slot)
		}
	}
	body := p.parseBody(nil)
	return &Component{span: p.spanFrom(start), Name: name, Props: props, Slots: slots, Body: body}
}

func (p *parser) parseSlotDecl() *Slot {
	at := p.consumeDirective()
	start := at.Span.Start
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	name := p.expectName(ts, "slot name")
	if colon := ts.next(); colon.Kind != TokenColon {
		p.reportToken(colon, "LB1011", "expected ':' after the slot name")
	}
	typ := p.parseExpr(ts)
	required := true
	marker := ts.next()
	switch {
	case marker.Kind == TokenName && strings.EqualFold(marker.Text, "optional"):
		required = false
	case marker.Kind == TokenName && strings.EqualFold(marker.Text, "required"):
	default:
		p.reportToken(marker, "LB1011", "expected required or optional")
	}
	if !ts.done() {
		p.reportToken(ts.next(), "LB1011", "unexpected token in the @slot header")
	}
	return &Slot{span: p.spanFrom(start), Name: name, Type: typ, Required: required}
}

func (p *parser) parseImport() *ImportDecl {
	at := p.consumeDirective()
	start := at.Span.Start
	toks, _ := p.lex.readHeader()
	ts := newTokenStream(toks)
	var names []string
	expectName := true
	valid := true
	for !ts.done() {
		tok := ts.next()
		switch {
		case expectName && tok.Kind == TokenName:
			names = append(names, tok.Text)
			expectName = false
		case !expectName && tok.Kind == TokenDot:
			expectName = true
		default:
			valid = false
			p.reportToken(tok, "LB1011", "expected a dotted import name")
		}
	}
	if len(names) < 2 || expectName {
		valid = false
	}
	if !valid {
		p.reportSpan(at.Span, "LB1011", "an import is path.Symbol")
	}
	if len(names) == 0 {
		return nil
	}
	symbol := names[len(names)-1]
	path := strings.Join(names[:len(names)-1], "/")
	return &ImportDecl{
		span: p.spanFrom(start),
		Path: path,
		Name: &Ident{span: p.spanFrom(start), Name: symbol},
	}
}

func (p *parser) parseParams(ts *tokenStream) []*Param {
	open := ts.next()
	if open.Kind != TokenLParen {
		p.reportToken(open, "LB1011", "expected '(' after the name")
		return nil
	}
	var params []*Param
	for !ts.done() && ts.peek().Kind != TokenRParen {
		nameTok := ts.next()
		if nameTok.Kind != TokenName {
			p.reportToken(nameTok, "LB1011", "expected a parameter name")
			break
		}
		if colon := ts.next(); colon.Kind != TokenColon {
			p.reportToken(colon, "LB1011", "expected ':' after the parameter name")
		}
		typ := p.parseExpr(ts)
		var def Expr
		if ts.peek().Kind == TokenEquals {
			ts.next()
			def = p.parseExpr(ts)
		}
		params = append(params, &Param{
			span: nameTok.Span, Name: identFrom(nameTok), Type: typ, Default: def,
		})
		if ts.peek().Kind == TokenComma {
			ts.next()
			continue
		}
		break
	}
	if closing := ts.next(); closing.Kind != TokenRParen {
		p.reportToken(closing, "LB1011", "expected ')' after the parameters")
	}
	return params
}

func (p *parser) parseElement() *Element {
	open := p.lex.scanText() // OpenTag
	start := open.Span.Start
	nameTok := p.scanTagSkippingSpace()
	if nameTok.Kind != TokenName {
		p.reportToken(nameTok, "LB1006", "expected an element name")
		return nil
	}
	name := strings.ToLower(nameTok.Text)
	el := &Element{span: open.Span, Name: name}
	selfClosing := false
	endOfTag := false
	for !endOfTag {
		tok := p.lex.scanTag()
		switch tok.Kind {
		case TokenSpace:
		case TokenSelfClose:
			selfClosing = true
			endOfTag = true
		case TokenTagEnd:
			endOfTag = true
		case TokenEOF:
			p.reportSpan(source.Span{File: p.lex.name, Start: start, End: p.lex.pos()}, "LB1010", "unterminated element <"+name+">")
			endOfTag = true
		case TokenName:
			if strings.HasPrefix(strings.ToLower(tok.Text), "on") && len(tok.Text) > 2 {
				p.reportToken(tok, "LB1016", "inline event handler "+tok.Text+" is not allowed")
			}
			el.Attrs = append(el.Attrs, p.parseAttribute(tok))
		default:
			p.reportToken(tok, "LB1005", "unexpected token in a tag")
		}
	}
	if selfClosing || isVoid(name) {
		el.span = p.spanFrom(start)
		return el
	}
	if isRawText(name) {
		el.Body = p.parseRawBody(name, start)
		el.span = p.spanFrom(start)
		return el
	}
	el.Body = p.parseBody(nil)
	if tok, _ := p.peekBody(); tok.Kind == TokenCloseTag {
		p.lex.scanText()
		p.closeElement(name, start)
	} else {
		p.reportSpan(source.Span{File: p.lex.name, Start: start, End: p.lex.pos()}, "LB1010", "unterminated element <"+name+">")
	}
	el.span = p.spanFrom(start)
	return el
}

func (p *parser) parseRawBody(name string, start source.Pos) []Node {
	var nodes []Node
	for {
		tok := p.lex.scanRawText(name)
		switch tok.Kind {
		case TokenText:
			nodes = append(nodes, &Text{span: tok.Span, Value: tok.Text})
		case TokenInterpOpen:
			nodes = append(nodes, p.parseInterpolation(tok))
		case TokenComment:
		case TokenAt:
			nodes = append(nodes, p.parseDirectiveAt(tok, p.lex.scanName().Text))
		case TokenCloseTag:
			p.closeElement(name, start)
			return nodes
		case TokenEOF:
			p.reportSpan(source.Span{File: p.lex.name, Start: start, End: p.lex.pos()}, "LB1010", "unterminated <"+name+">")
			return nodes
		default:
			p.reportToken(tok, "LB1006", "unexpected token in a raw body")
			return nodes
		}
	}
}

func (p *parser) closeElement(name string, start source.Pos) {
	nameTok := p.scanTagSkippingSpace()
	if nameTok.Kind != TokenName {
		p.reportSpan(source.Span{File: p.lex.name, Start: start, End: p.lex.pos()}, "LB1007", "expected </"+name+">")
		return
	}
	if !strings.EqualFold(nameTok.Text, name) {
		p.reportToken(nameTok, "LB1007", "closing tag </"+nameTok.Text+"> does not match <"+name+">")
	}
	if end := p.scanTagSkippingSpace(); end.Kind != TokenTagEnd {
		p.reportToken(end, "LB1007", "expected '>' to close the tag")
	}
}

func (p *parser) parseAttribute(nameTok Token) *Attribute {
	name := strings.ToLower(nameTok.Text)
	start := nameTok.Span.Start
	s := p.lex.save()
	next := p.lex.scanTag()
	for next.Kind == TokenSpace {
		next = p.lex.scanTag()
	}
	if next.Kind != TokenEquals {
		p.lex.restore(s)
		return &Attribute{span: nameTok.Span, Name: name}
	}
	quoteTok := p.scanTagSkippingSpace()
	if quoteTok.Kind != TokenAttrStart {
		p.reportToken(quoteTok, "LB1005", "expected a quoted attribute value")
		return &Attribute{span: p.spanFrom(start), Name: name}
	}
	quote := quoteTok.Text[0]
	var parts []Expr
	done := false
	for !done {
		valueTok := p.lex.scanAttrValue(quote)
		switch valueTok.Kind {
		case TokenText:
			if valueTok.Text != "" {
				parts = append(parts, &Literal{span: valueTok.Span, Value: valueTok.Text})
			}
		case TokenInterpOpen:
			if expr := p.parseInterpolationExpr(valueTok); expr != nil {
				parts = append(parts, expr)
			}
		case TokenAttrEnd:
			done = true
		case TokenEOF:
			p.reportSpan(quoteTok.Span, "LB1005", "unterminated attribute value")
			done = true
		default:
			p.reportToken(valueTok, "LB1005", "unexpected token in an attribute value")
		}
	}
	var value Expr
	switch len(parts) {
	case 0:
		value = &Literal{span: quoteTok.Span, Value: ""}
	case 1:
		value = parts[0]
	default:
		value = &Concat{span: p.spanFrom(start), Parts: parts}
	}
	return &Attribute{span: p.spanFrom(start), Name: name, Value: value}
}

func (p *parser) parseInterpolation(open Token) *Interpolation {
	expr, closing := p.scanInterpolationBody(open)
	return &Interpolation{
		span:      joinSpans(open.Span, closing.Span),
		Expr:      expr,
		TrimLeft:  strings.HasSuffix(open.Text, "-"),
		TrimRight: strings.HasPrefix(closing.Text, "-"),
	}
}

func (p *parser) parseInterpolationExpr(open Token) Expr {
	expr, _ := p.scanInterpolationBody(open)
	return expr
}

func (p *parser) scanInterpolationBody(open Token) (Expr, Token) {
	var toks []Token
	closeTok := Token{Kind: TokenEOF, Span: source.Span{File: p.lex.name, Start: p.lex.pos(), End: p.lex.pos()}}
	for {
		tok := p.lex.scanExpr()
		if tok.Kind == TokenInterpClose {
			closeTok = tok
			break
		}
		if tok.Kind == TokenEOF {
			p.reportSpan(open.Span, "LB1004", "unterminated interpolation")
			break
		}
		toks = append(toks, tok)
	}
	ts := newTokenStream(toks)
	expr := p.parseExpr(ts)
	if !ts.done() {
		p.reportToken(ts.next(), "LB1006", "unexpected token in an interpolation")
	}
	return expr, closeTok
}

func (p *parser) consumeLineEnd() {
	s := p.lex.save()
	startOff, start := p.lex.off, p.lex.pos()
	for !p.lex.eof() && (p.lex.peek() == ' ' || p.lex.peek() == '\t' || p.lex.peek() == '\r') {
		p.lex.advance(1)
	}
	if p.lex.peek() == '\n' {
		p.lex.advance(1)
		p.lex.emit(TokenText, startOff, start)
		return
	}
	p.lex.restore(s)
}

// finishFile consumes whatever remains after the declaration, reporting a stray
// closing tag instead of leaving its bytes out of the token stream.
func (p *parser) finishFile() {
	for {
		tok, _ := p.peekBody()
		switch tok.Kind {
		case TokenEOF:
			return
		case TokenCloseTag:
			p.reportToken(tok, "LB1007", "unexpected closing tag")
			p.lex.scanText()
			p.scanTagSkippingSpace()
			p.scanTagSkippingSpace()
		default:
			p.parseBody(nil)
		}
	}
}

func (p *parser) scanTagSkippingSpace() Token {
	for {
		tok := p.lex.scanTag()
		if tok.Kind != TokenSpace {
			return tok
		}
	}
}

func (p *parser) expectName(ts *tokenStream, what string) *Ident {
	tok := ts.next()
	if tok.Kind != TokenName {
		p.reportToken(tok, "LB1011", "expected a "+what)
		return nil
	}
	return identFrom(tok)
}

func (p *parser) reportToken(tok Token, code diag.Code, message string) {
	span := tok.Span
	if tok.Kind == TokenEOF && span.Start.Line == 0 {
		span = source.Span{File: p.lex.name, Start: p.lex.pos(), End: p.lex.pos()}
	}
	p.lex.report(code, span, message)
}

func (p *parser) reportSpan(span source.Span, code diag.Code, message string) {
	p.lex.report(code, span, message)
}

func (p *parser) spanFrom(start source.Pos) source.Span {
	end := start
	if n := len(p.lex.toks); n > 0 {
		end = p.lex.toks[n-1].Span.End
	}
	return source.Span{File: p.lex.name, Start: start, End: end}
}

func identFrom(tok Token) *Ident {
	if tok.Kind != TokenName {
		return nil
	}
	return &Ident{span: tok.Span, Name: tok.Text}
}

func isVoid(name string) bool {
	switch name {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	default:
		return false
	}
}

func isRawText(name string) bool {
	switch name {
	case "script", "style", "pre", "textarea":
		return true
	default:
		return false
	}
}
