package syntax

import (
	"strconv"

	"github.com/concertalis/libretto/source"
)

// TokenKind is the lexical class of one token.
type TokenKind uint8

// The token kinds of RFC 0001 §2.3, plus the trivia and delimiter tokens the
// lossless stream needs.
const (
	TokenEOF TokenKind = iota
	TokenInvalid
	TokenSpace
	TokenText
	TokenName
	TokenString
	TokenInt
	TokenDecimal
	TokenAt
	TokenOpenTag
	TokenCloseTag
	TokenTagEnd
	TokenSelfClose
	TokenEquals
	TokenAttrStart
	TokenAttrEnd
	TokenInterpOpen
	TokenInterpClose
	TokenComment
	TokenHeaderEnd
	TokenLParen
	TokenRParen
	TokenComma
	TokenDot
	TokenColon
	TokenNot
	TokenAnd
	TokenOr
	TokenEq
	TokenNe
	TokenLt
	TokenLe
	TokenGt
	TokenGe
	TokenPlus
	TokenMinus
	TokenStar
	TokenSlash
	TokenPercent
)

// String names the token kind for diagnostics and tests.
func (k TokenKind) String() string {
	switch k {
	case TokenEOF:
		return "EOF"
	case TokenInvalid:
		return "Invalid"
	case TokenSpace:
		return "Space"
	case TokenText:
		return "Text"
	case TokenName:
		return "Name"
	case TokenString:
		return "String"
	case TokenInt:
		return "Int"
	case TokenDecimal:
		return "Decimal"
	case TokenAt:
		return "At"
	case TokenOpenTag:
		return "OpenTag"
	case TokenCloseTag:
		return "CloseTag"
	case TokenTagEnd:
		return "TagEnd"
	case TokenSelfClose:
		return "SelfClose"
	case TokenEquals:
		return "Equals"
	case TokenAttrStart:
		return "AttrStart"
	case TokenAttrEnd:
		return "AttrEnd"
	case TokenInterpOpen:
		return "InterpOpen"
	case TokenInterpClose:
		return "InterpClose"
	case TokenComment:
		return "Comment"
	case TokenHeaderEnd:
		return "HeaderEnd"
	case TokenLParen:
		return "LParen"
	case TokenRParen:
		return "RParen"
	case TokenComma:
		return "Comma"
	case TokenDot:
		return "Dot"
	case TokenColon:
		return "Colon"
	case TokenNot:
		return "Not"
	case TokenAnd:
		return "And"
	case TokenOr:
		return "Or"
	case TokenEq:
		return "Eq"
	case TokenNe:
		return "Ne"
	case TokenLt:
		return "Lt"
	case TokenLe:
		return "Le"
	case TokenGt:
		return "Gt"
	case TokenGe:
		return "Ge"
	case TokenPlus:
		return "Plus"
	case TokenMinus:
		return "Minus"
	case TokenStar:
		return "Star"
	case TokenSlash:
		return "Slash"
	case TokenPercent:
		return "Percent"
	default:
		return "TokenKind(" + strconv.Itoa(int(k)) + ")"
	}
}

// Token is one lexical token. Text is the exact source bytes, so the token
// stream is lossless.
type Token struct {
	Text string
	Span source.Span
	Kind TokenKind
}
