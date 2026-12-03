# RFC 0001: The Libretto grammar

- **Status:** Accepted
- **Date:** 2026-12-03
- **Author:** Phillarmonic Software
- **Scope:** lexing, the file and directive grammar, HTML embedding, attribute
  interpolation, expressions and whitespace for Libretto v0.1.0
- **Sources:** specification §10.1–§10.5, libretto ADR 0001, governance ADR 0005

## 1. Summary

Libretto is an HTML-first template language. One lexer with explicit modes feeds
one lossless concrete syntax tree; one parser lowers that tree to the semantic
AST named in ADR 0001. This RFC fixes what the lexer must recognise, what a file
may contain, how a directive ends, what an expression may be, and where
whitespace survives.

Three decisions shape everything below.

1. **Blocks end with `@end`, never with indentation.** Indentation is data, not
   grouping. A formatter may change it without changing the parse.
2. **The CST is the token stream.** Every byte is in a token, so printing the CST
   reproduces the source. The AST is a projection that drops trivia.
3. **An attribute value is a sequence of text and interpolations lowered to a
   `Concat` expression.** `class="card card-{{ variant }}"` is one string
   expression, not a special attribute form.

## 2. Lexical structure

### 2.1 Source and positions

A source file is UTF-8. Every token records a `source.Span` whose `Pos.Column`
counts bytes, per ADR 0001 §3. A tab is one byte. Multi-byte characters are
several byte columns; only the LSP converts to UTF-16.

The lexer never returns an error. An unrecognised byte becomes an `Invalid`
token carrying an `LB1001` diagnostic, and lexing continues.

### 2.2 Modes

The lexer has five modes. Mode switches are driven by tokens already emitted, so
there is no second pass.

| Mode | Entered by | Exits on |
| --- | --- | --- |
| `Text` | start of a body, end of an element tag | `<`, `{{`, `@` followed by a name |
| `Tag` | `<` in text | `>` or `/>` |
| `AttrValue` | `=` then a quote in a tag | the matching quote |
| `Expression` | `{{` in text or an attribute value, or a directive header | the matching `}}`, newline, or `)` for a header |
| `RawText` | an open `script`, `style`, `pre` or `textarea` | the matching closing tag |

`RawText` still recognises `{{` and `@` so interpolation and directives work
inside a `<pre>`. It does not parse elements.

### 2.3 Tokens

The CST uses these token kinds. HTML names are compared case-insensitively and
stored lower-case.

```text
At          @
Name        a letter or underscore, then letters, digits, underscores
String      "..." or '...'
Int         0 | [1-9][0-9]*
Decimal     Int "." [0-9]+
Text        a run of bytes with no special meaning in the current mode
OpenTag     <
CloseTag    </
TagEnd      >
SelfClose   />
Equals      =
Slash       /
LParen RParen LBrace RBrace LBracket RBracket
Comma Colon Dot
Not         !
And         &&
Or          ||
Eq          ==
Ne          !=
Lt          <
Le          <=
Gt          >
Ge          >=
Plus Minus Star Percent
Comment     {{! ... }} or {{!-- ... --}}
EOF
```

In `Text` mode `<` starts a tag; inside `{{ ... }}` the lexer is in `Expression`
mode, so the same byte is the comparison operator. The mode decides, and the
mode is fixed by the delimiter already seen.

### 2.4 Comments

- `{{! ... }}` is a comment and ends at the first `}}`.
- `{{!-- ... --}}` is a comment and may contain `}}`.
- Comments are tokens, preserved in `Tree.Comments` and in the token stream. They
  produce no output.
- An HTML comment `<!-- ... -->` is **text**: it is written to the output.
- A comment immediately before `@template`, `@component` or `@slot`, with no
  blank line between, is that declaration's documentation. The parser
  records the attachment; the checker and the LSP read it.

### 2.5 Strings and literals

Strings use double or single quotes and these escapes only: `\\`, `\"`, `\'`,
`\n`, `\t`, `\r`, `\u{XXXX}`. An unknown escape is `LB1002`. Strings may contain
`}}`; the lexer stays in string mode.

Numbers are decimal integers and decimals. There are no hex, octal, binary,
exponent or underscore forms in v0.1.0. `true` and `false` are the only boolean
literals; there is no `nil`.

## 3. File structure

```text
file        = { import } declaration EOF
import      = "@import" dotted-name newline
declaration = template | component
template    = "@template" Name "(" [ params ] ")" body EOF
component   = "@component" Name "(" [ params ] ")" { slot-decl } body EOF
params      = param { "," param }
param       = Name ":" expr [ "=" expr ]
slot-decl   = "@slot" Name ":" expr ( "required" | "optional" ) newline
dotted-name = Name "." Name { "." Name }
```

- A file declares exactly one template or one component. A missing declaration is
  `LB1012`; a second declaration, or a body before the declaration, is `LB1013`.
- Imports come first, one symbol per line. `@import app.viewmodels.UserView`
  means the package path `app/viewmodels` and the symbol `UserView`, resolved
  against `Workspace.ModulePath`. The last dotted segment is always the symbol;
  the preceding segments are joined with `/`.
- The declaration body runs to EOF. There is no `@end` after a template or
  component.
- `@slot` declarations appear immediately after the component header, before any
  body node. A `@slot` later in a component body is a fill only inside a
  `@render`, and `LB1009` everywhere else.

The `required` or `optional` keyword is mandatory on a slot declaration. A slot
is `required` by default only if it is written; there is no implicit default.

## 4. Directives

A directive starts with `@` followed immediately by a keyword or name. `@`
followed by whitespace or punctuation is text; a literal `@` is written
`{{ "@" }}`.

### 4.1 Conditionals

```text
if      = "@if" expr body
          { "@else" "if" expr body }
          [ "@else" body ]
          "@end"
```

`@else if` is sugar for an `If` node in `Else`. `@end` closes the innermost open
block, so nesting is explicit. `@else` and `@else if` bind to the nearest `@if`
that has no `@else` yet.

The condition must be `bool`. There is no truthiness and no optional coercion;
`@if footer` where `footer` is optional is `LB2xxx`, and `@if footer.exists` is
the written form.

### 4.2 Loops

```text
for     = "@for" Name [ "," Name ] "in" expr body
          [ "@empty" body ]
          "@end"
```

- One binding iterates a list's values, or a map's values.
- Two bindings iterate a list's index and value, or a map's key and value.
- Map iteration is in sorted key order so generated output is deterministic.
  Keys must be strings, integers or decimals. This is a language rule, not a
  code-generation detail.
- `@empty` runs when the sequence has no elements.
- `in` is contextual to `@for`; it may not be used as a binding name.

Bindings are immutable and scoped to the loop body. The `@empty` branch is
outside that scope and does not see them.

### 4.3 Rendering and slot fills

```text
render       = "@render" expr [ fills "@end" ]
fills        = { "@slot" Name body "@end" }
```

`@render body` renders a slot of the current component. `@render Card(…)`
renders a component or template. The target is an expression; the checker
decides whether it names a component, a template or a slot.

A `@render` takes fills only when the token after its target is `@slot`. That is
the only lookahead in the grammar. Without a following `@slot` the render is
childless and has no `@end`, which is why the specification's `@render body`
inside an `@if` stays a single line.

The unnamed slot is spelled `default`. There is no anonymous fill: children
written directly inside a `@render` block are not legal, and the parser reports
`LB1014` with a fix that moves them under `@slot default`.

```text
@render Card(title: "Hello")
    @slot default
        <p>Direct content lives here.</p>
    @end
    @slot footer
        <small>Named content.</small>
    @end
@end
```

`SlotFill` is a new node kind (see §12). A fill carries a name and a body, never
a type or a requirement.

### 4.4 Slots in a component

A slot declaration is `@slot name: Type required|optional`. Slots are render
closures: `HTML` is the trusted HTML type, and an optional slot has type
`optional(HTML)` in expressions.

`@if slot.exists` narrows `slot` to `HTML` inside the then-branch, so
`@render slot` there is well typed. Outside the branch, rendering an optional
slot is `LB2xxx`. Narrowing is a checker rule; the grammar only supplies the
selector.

## 5. HTML

### 5.1 Elements and attributes

```text
element     = "<" Name { attribute } ( "/>" | ">" body "</" Name ">" )
attribute   = Name [ "=" quoted-value ]
quoted-value = '"' { value-part } '"'
value-part   = text | interpolation
```

- Attributes require quotes. An unquoted value is `LB1005` with a fix that adds
  quotes; `class=card-{{ v }}` has no single parse, and HTML's optional quoting
  is not worth the ambiguity.
- A boolean attribute (`disabled`) has no `=`.
- Void elements (`area`, `base`, `br`, `col`, `embed`, `hr`, `img`, `input`,
  `link`, `meta`, `param`, `source`, `track`, `wbr`) never take a body and may
  be written `<br>` or `<br/>`.
- Tag and attribute names are case-insensitive and stored lower-case. Custom
  element names must contain a dash and are passed through.
- Duplicate attributes are `LB1005`.
- A mismatched closing tag is `LB1007`, with the opening tag as a related span.
- A doctype, processing instruction or CDATA section is not part of a template;
  it is `LB1008`. Templates are fragments.
- Dynamic tag and attribute names (`<{{ tag }}>`, `{{ name }}="x"`) are
  `LB1015`. They have no static type and cannot be escaped safely.
- Inline event handlers (`on*`) are `LB1016`. A trusted JS value injected through
  an attribute is still an inline handler; v0.1.0 does not allow one.

### 5.2 Interpolation in quoted attributes

Inside a quoted value the lexer is in `AttrValue` mode:

- `{{` enters expression mode; the attribute's quote character is not a
  delimiter inside the interpolation, so `class='{{ "it's" }}'` parses.
- `}}` in expression mode ends the interpolation, but not inside a string.
- Everything else is text. `>` and `<` are text inside a value.
- A value with no interpolation is a `Literal`. A value with exactly one
  interpolation is that expression. A value with several parts lowers to
  `Concat` over its parts, in order. `class="card card-{{ variant }}"` becomes
  `Concat(Literal("card card-"), Ident(variant))`.
- An empty interpolation `{{}}` is `LB1004`.
- An unterminated value or interpolation is `LB1005` or `LB1004`, recovered at
  the end of the line.

### 5.3 Raw text and whitespace-sensitive elements

`script` and `style` bodies are raw text: no element parsing, interpolation and
directives still work, and the closing tag ends the body. `pre` and `textarea`
are raw text for the purposes of §7: their whitespace is always output.

## 6. Expressions

### 6.1 Grammar

```text
expr        = or
or          = and { "||" and }
and         = equality { "&&" equality }
equality    = relational { ( "==" | "!=" ) relational }
relational  = additive { ( "<=" | "<" | ">=" | ">" ) additive }
additive    = multiplicative { ( "+" | "-" ) multiplicative }
multiplicative = unary { ( "*" | "/" | "%" ) unary }
unary       = ( "!" | "-" ) unary | postfix
postfix     = primary { "." Name | "(" [ args ] ")" }
primary     = Int | Decimal | String | "true" | "false" | Name | "(" expr ")"
args        = arg { "," arg }
arg         = [ Name ":" ] expr
```

A component render uses named arguments (`Card(title: "x")`); a helper call may
use positional ones. The checker decides which form a callee accepts.

Precedence is Go's, from `||` weakest to postfix strongest. All binary operators
are left-associative. Evaluation order is left to right and is a language rule,
because a pure helper may still be observable through its arguments.

### 6.2 What an expression is not

There is no indexing, slicing, ternary, assignment, address-of, channel, type
assertion, composite literal, conversion or `nil`. `items[0]` is `LB1006`; a
helper reads an element instead. There are no methods: `user.Name` is a field
selector, and a call target must resolve to a registered pure function. Go
methods are not implicitly callable (§10.2).

A call in a type position is allowed and resolved in the type namespace:
`list(Item)`, `map(string, int)`, `optional(HTML)` and `enum("a", "b")` are
`Call` nodes the checker gives type meaning.

### 6.3 Literals and names

String, integer, decimal and boolean literals are the only literals. A name is a
parameter, a loop binding, an imported symbol, a component or template name, or
a registered helper. `exists` is a property of an optional, not a global name.

## 7. Whitespace

The default mode is `html`. It has two rules and two local overrides.

1. **Text is preserved.** Every byte of a text node is output, including
   indentation and newlines, except as below.
2. **A directive line produces nothing.** A physical line whose only
   non-whitespace content is one directive marker is dropped whole, including
   its leading indentation and its terminating newline. A marker is one of
   `@import`, `@template`, `@component`, `@slot` (declaration or fill), `@if`,
   `@else`, `@else if`, `@for`, `@empty`, `@render` (the target line; fills are
   their own `@slot` markers), or `@end`.
   A line that also contains an element, text or an interpolation is not
   dropped.
3. **Local preserve override.** Inside `pre` and `textarea`, rule 2 is suspended:
   the indentation and newline of a directive line are text. The directive
   itself still produces no output.
4. **Local trim override.** `{{-` removes the whitespace run immediately before
   the interpolation in the enclosing text, and `-}}` removes the run after it.
   Only whitespace is removed, across newlines if present. The marker is part of
   the delimiter, not an operator; a leading `-` expression is written
   `{{ (-x) }}`.

Attribute values are not subject to rule 2. Their text is literal, and trim
markers apply inside the value only.

The formatter normalises line endings to LF and guarantees at most one trailing
newline, but it must preserve the semantic output of whitespace and must not
change text inside `pre` or `textarea`. The CST always holds the original bytes,
so formatting is a rewrite of the CST, never a re-render.

## 8. Escaping contexts

The grammar classifies an attribute's context; the escape package enforces it.

| Position | Context |
| --- | --- |
| Element body text | HTML |
| `href`, `src`, `action`, `formaction`, `poster`, `cite`, `data`, `srcset`, `xlink:href` | URL |
| `style` | CSS |
| `on*` | rejected (`LB1016`) |
| Every other attribute | Attr |
| `script` body | JS |
| `style` body | CSS |

A `markup.Value` carries its own kind and is written as-is; a plain string is
escaped for the position's context. A `javascript:` or `data:` URL from a plain
string is rejected at generation (`LB3xxx`), because the grammar cannot see the
runtime value.

## 9. Errors and recovery

Parsing never fails. `Parse` returns the recovered tree, the AST it could build,
and a `diag.List`.

| Code | Meaning |
| --- | --- |
| `LB1001` | invalid character |
| `LB1002` | unterminated or invalid string |
| `LB1003` | unterminated comment |
| `LB1004` | unterminated or empty interpolation |
| `LB1005` | unterminated or invalid attribute |
| `LB1006` | unexpected token or operator |
| `LB1007` | mismatched closing tag |
| `LB1008` | unknown directive, doctype or declaration |
| `LB1009` | misplaced `@else`, `@empty`, `@end` or `@slot` |
| `LB1010` | unterminated element |
| `LB1011` | invalid import or parameter list |
| `LB1012` | missing declaration |
| `LB1013` | duplicate declaration or declaration after body |
| `LB1014` | content directly inside a `@render` |
| `LB1015` | dynamic tag or attribute name |
| `LB1016` | inline event handler |

Recovery points:

- a directive error skips to the end of its line, or to the matching `@end` for a
  block header, whichever comes first;
- a mismatched closing tag closes the open element and continues after the tag;
- an unterminated attribute or interpolation ends at the line's newline;
- an unterminated element closes at EOF;
- a missing `@end` is reported at EOF with the opener as a related span.

Each recovery emits at most one diagnostic, so an editor buffer with one mistake
does not produce a cascade.

## 10. The two specification examples, parsed

Both examples from specification §10.2 have exactly one parse under this
grammar. `File` holds one declaration; `@end` binds to the nearest open block;
`@render` is childless unless followed by `@slot`.

### 10.1 Template example

```html
@import app.viewmodels.UserView
@template UserProfile(user: UserView, canAdminister: bool)
<h1>{{ user.Name }}</h1>
@if canAdminister
    <a href="{{ route("admin_dashboard") }}">Administration</a>
@end
```

```text
File
└── TemplateDecl UserProfile
    ├── Param user: Ident(UserView)
    ├── Param canAdminister: Ident(bool)
    └── Body
        ├── Element h1
        │   └── Interpolation Selector(Ident(user), Name)
        └── If Ident(canAdminister)
            ├── Then
            │   └── Element a
            │       ├── Attribute href = Call(Ident(route), Literal("admin_dashboard"))
            │       └── Text "Administration"
            └── Else empty
```

The `@if` and `@end` lines are directive lines and produce no output. The `<a>`
line's indentation is text. The attribute value contains one interpolation, so
its expression is the call, not a `Concat`.

### 10.2 Component example

```html
@component Card(title: string, variant: enum("default", "danger") = "default")
@slot body: HTML required
@slot footer: HTML optional
<article class="card card-{{ variant }}">
    <h2>{{ title }}</h2>
    @render body
    @if footer.exists
        <footer>@render footer</footer>
    @end
</article>
```

```text
File
└── ComponentDecl Card
    ├── Param title: Ident(string)
    ├── Param variant: Call(Ident(enum), "default", "danger") default Literal("default")
    ├── Slot body: Ident(HTML) required
    ├── Slot footer: Ident(HTML) optional
    └── Body
        └── Element article
            ├── Attribute class = Concat(Literal("card card-"), Ident(variant))
            ├── Element h2 → Interpolation Ident(title)
            ├── Render Ident(body)
            └── If Selector(Ident(footer), exists)
                └── Then Element footer → Render Ident(footer)
```

`@render body` has no fills and no `@end`; the next token is `@if`, not `@slot`.
Inside the branch, `footer` narrows from `optional(HTML)` to `HTML`, so the
`@render footer` is well typed.

## 11. Specification §10.1 mapping

Every evidence row maps to a rule in this RFC or to a later wave. No row is
unowned.

| Evidence | Requirement | Owner |
| --- | --- | --- |
| T1, T2, T3 | required typed contracts; misspelled field and wrong prop fail in an unexecuted branch | Grammar: parameters, props and slots carry type expressions. Checker (`types`) resolves them. |
| T4 | typed documentation attached to symbols | Lexer: `Comment` tokens with spans. Parser: attach a comment immediately before a declaration. Checker and LSP consume it. |
| J1 | precise ranges, related call sites, component stack | Every token and node carries a span; parser emits related spans for mismatched tags. The call stack is a generator and LSP concern (`codegen`, `lsp-mcp`). |
| J2, J3 | whitespace modes and explicit overrides; formatter preserves output | §7 of this RFC. Formatter (`format`) rewrites the CST. |
| J2 | lexical scope and immutable bindings; shadowing diagnosed | `@for` binds inside its body (§4.2); the checker enforces immutability and shadowing (`types`). |
| B1, B2 | completion, diagnostics, formatter; embedded HTML/CSS/JS regions | Grammar preserves raw-text spans and exact positions (§5.3). LSP (`lsp-mcp`). |
| B3 | one symbol index; a route rename updates references | Imports and selectors resolve to symbols (§3, §6). Descriptors and index (`descriptors`, `lsp-mcp`). |
| S1, S2 | no host execution; typed escaping; unsafe contexts rejected | Grammar forbids dynamic names and arbitrary Go expressions (§5, §6). Context table (§8). Escape and generator (`codegen`). |

## 12. Amendments this RFC makes to ADR 0001

ADR 0001 is a sketch, and three of its shapes cannot express this grammar. Each
is additive, so the parser wave records it as Amendment 2 when it lands.

1. **`Tree` gains `Tokens []Token`.** `Tree{Nodes, Comments}` cannot round-trip
   whitespace inside a tag (`<div  class = "x">`), and the parser task requires
   byte-identical printing. The token stream is the lossless layer; nodes index
   token ranges.
2. **Two new kinds, `SlotFill` and `Concat`.** `Render.Body` needs a named fill
   that is not a slot declaration, and a mixed attribute value needs one string
   expression.
3. **Structs for every kind.** `Text` and `ImportDecl` had a kind but no shape;
   `SlotFill` and `Concat` are new. `Attribute.Value` stays `Expr`, holding a
   `Literal`, an interpolation expression or a `Concat`.

`File.Component` is already covered by Amendment 1.

### 12.1 Erratum: kind constant names

The ADR's kind constants (`Ident`, `Element`, `If`, `For`, `Render`, `Text`,
`Attribute`, `Interpolation`, `Selector`, `Literal`, `Call`) share their names
with the exported node structs, so §4 cannot compile as written. The parser wave
suffixes every constant with `Kind` (`IdentKind`, `ElementKind`, …) and keeps the
struct names. This is a naming change only; the kinds are unchanged.

## 13. Compatibility and deferred work

- Adding a directive, a token kind or a node kind is a minor version. Removing
  one, or changing what an existing form means, is a major version.
- The `@test` DSL is not part of this grammar. `_test.lbt` files parse with a
  provisional grammar defined in the tooling wave, and `tmpltest.Run` is the
  stable surface.
- Fragments and layouts need no new syntax in v0.1.0: a fragment is a `@template`
  with a typed contract, and a layout is a `@component` with a slot.
- Indexing, slicing, conversions and quoted import paths are deferred. Each
  needs a grammar change rather than a checker change, so each is a minor
  version.
- A `@preserve` block for non-`pre` regions is deferred. `pre`, `textarea` and
  `{{- -}}` cover the documented cases; a block directive needs a node kind and
  should wait for a use case.

### 13.1 Provisional `@test` subset

The tooling wave defines the provisional subset `_test.lbt` files use. It is not
produced by this grammar's parser and does not add a token or node kind.

```text
@test "administrator sees administration link"
    render UserProfile(user: fixture("users.alice"), canAdminister: true)
    expect element("h1").text == "Alice"
    expect element("a").withText("Administration").exists
@end
```

- `@test "name"` ... `@end` opens and closes one block.
- `render Template(field: value, ...)` names the template and its literal
  arguments: string, integer, decimal, `true`/`false`, `nil`, or
  `fixture("path")` for a JSON fixture.
- `expect` accepts `element("selector").exists`, `.text == "value"`,
  `.withText("value").exists`, `.attr("name") == "value"`, `.count == N`, and
  `contains "value"`. A selector is a tag, `#id`, `.class`, or a combination.
- A component render is rejected until the DSL can describe slot fills.

## 14. Validation

```console
$ go vet ./...
$ go test -race ./...
$ xdrun ci
```

The parser wave adds the executable proof: a round-trip test over every fixture,
a fuzz target, and a test that each example in §10 has one parse. This RFC is
the reference those tests cite.

## 15. Errata from the parser wave

The implementation in `syntax` found six details this RFC left implicit. None
changes a language rule.

1. **More token kinds.** The CST also uses `Space`, `HeaderEnd`, `AttrStart`,
   `AttrEnd`, `InterpOpen`, `InterpClose` and `Invalid`, because the token stream
   must print every byte and the parser must know where a header ends.
2. **A directive header ends at a newline, at the next `@name`, or at a tag.**
   In a header, `<` starts a tag when it is followed by a letter, `/`, `!`, `>`
   or `?`; otherwise it is the comparison operator. `x < 1`, `x<1` and `n<1` all
   parse; `x <y>` starts a tag, so write `x < y` when the right side is a name.
3. **`@end`, `@else` and `@empty` have no header.** The newline after them is
   consumed as trivia, not as body text.
4. **Calls take named arguments.** `Argument` and `Call.Args []*Argument` hold
   both forms.
5. **Operators are AST nodes.** `Unary` and `Binary` carry the operator text;
   parentheses stay in the CST and are not a node.
6. **Field order is not the contract.** The implementation follows the
   repository's fieldalignment setting, so a struct's fields may be ordered for
   layout rather than as the sketches above present them.
