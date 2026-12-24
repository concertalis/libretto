# ADR 0001: The Libretto public contract

- **Status:** Accepted
- **Date:** 2026-12-03
- **Deciders:** Phillarmonic Software
- **Scope:** the v0.1.0 public API of `github.com/concertalis/libretto`
- **Sources:** ecosystem specification §10, §10.1–§10.5, §2; governance
  ADR 0002; lspdev v0.1.0 documentation

## Context

Specification §10 makes Libretto a standalone compiled HTML DSL: `.lbt` files, a
compiler, a runtime, a formatter, a test engine and first-party language and
agent tooling. Rendering is compiled to Go functions, so production needs no
template evaluation and no compiler. Framework integrations are optional
compiler extensions, not required imports.

Section §2 gives Libretto no required ecosystem dependency at all, which is
unusual in this ecosystem and worth keeping: a template language that drags a
container, a config loader or a router into a binary is no longer standalone.
The compiler does need Go type information, but only while compiling, and that
asymmetry — analysis may load `go/packages`, generated code may not — is the
central constraint of this contract.

The M3 plan delivers grammar, types, code generation, formatter, test runner,
LSP and MCP. This ADR fixes what a consumer may import at v0.1.0: the compiler
facade, the tree a tool reads, the diagnostics it reports, the generated file it
writes, the trusted-value types the generated code needs, the test helper and
the language server. The `.lbt` grammar is fixed by the grammar RFC in the same
milestone; the `libretto` command is fixed by the tooling wave. Neither is a Go
API, so neither appears here.

The API is deliberately small. Adding an export is a minor version, so a
surface that starts narrow can grow; a surface that starts wide cannot shrink.

## Decision

### 1. Package names

The root package is `libretto`. The subpackages are `source`, `syntax`, `diag`,
`check`, `gen`, `format`, `markup`, `tmpltest` and `lsp`.

None of the ten is the declared name of an importable standard-library package,
per governance ADR 0002. `template` was the tempting name for the syntax package
and is rejected: it collides with `html/template` in exactly the file most likely
to import both, the generated-code writer. `parse` and `gen` were checked the
same way; only `gen` survives, and it is short for code generation, which is what
the package does.

### 2. The compiler facade

```go
package libretto

// Version is the module's semantic version.
const Version = "0.1.0"

// Workspace identifies the Go module a template package belongs to. Template
// compilation resolves Go types through this module, never through the caller's
// build list.
type Workspace struct {
	Dir        string // module root
	ModulePath string
}

// Config selects one template package.
type Config struct {
	Workspace Workspace
	Entry     string // a .lbt file or a directory of them, relative to Workspace.Dir
	Strict    bool   // report warnings as errors
}

// Program is the result of a successful analysis: generated files in memory,
// the type information behind them, and every diagnostic the compiler produced.
type Program struct {
	Packages []Package
	Diags    diag.List
}

// Package is one template package, which is one directory.
type Package struct {
	Dir        string
	Files      []gen.File
	SourceMaps []gen.SourceMap
	Types      *check.Info
}

// Compile analyzes and generates; it never writes. The caller decides where
// generated files go, which keeps the compiler usable from a test, a watch
// process and the CLI without a temporary directory.
func Compile(ctx context.Context, cfg Config) (*Program, error)

// Check analyzes without generating. An editor wants diagnostics and types;
// it does not want the output. The error is the environment failure section 12
// keeps out of the diagnostics, and Info is non-nil in every case.
func Check(ctx context.Context, cfg Config) (*check.Info, diag.List, error)
```

`Compile` returns an error that is a `diag.List` when the program has error
diagnostics, so `if err != nil` behaves as a Go programmer expects and
`errors.As` still recovers the structured list. Environment failures — a missing
`go.mod`, an unreadable entry, a `go/packages` failure, a cancelled context —
come back as their own errors and are not diagnostics. `Program` is non-nil in
both cases, holding whatever analysis completed, which is what the LSP needs for
an incomplete buffer. `Check` carries the same error because an editor hits the
same environment failures and has nowhere else to report them; its `Info` is
likewise non-nil in every case.

### 3. Source positions

```go
package source

type File struct {
	Name    string
	Content []byte
}

// Pos is 1-based. Column counts bytes, not runes, because every consumer that
// needs a character offset (the LSP, the formatter's edits) converts at its own
// boundary; storing two coordinate systems invites them to disagree.
type Pos struct {
	Line   int
	Column int
}

type Span struct {
	File  string
	Start Pos
	End   Pos // exclusive
}

// String renders file:line:column, the form a compiler prints.
func (s Span) String() string
```

The LSP surface converts byte columns to UTF-16 code units and back, and the
`lspdev` suites assert the conversion with documents that contain non-ASCII
text, which is the only way the difference shows up.

### 4. Syntax trees

One parse produces one lossless tree. The CST keeps every comment and every
whitespace run, so the formatter and the node-editing tools can round-trip a
file; the AST is the semantic view over the same nodes, so the two cannot drift
apart the way two parsers do.

```go
package syntax

type Kind uint8

const (
	FileKind Kind = iota + 1
	TemplateDecl
	ComponentDecl
	SlotDecl
	ImportDecl
	Text
	Element
	Attribute
	Interpolation
	If
	For
	Render
	Ident
	Selector
	Literal
	Call
)

func (k Kind) String() string

type Node interface {
	Kind() Kind
	Span() source.Span
}

// Tree is the concrete syntax: every node, plus the comments the AST drops.
type Tree struct {
	Nodes    []Node
	Comments []Comment
}

type Comment struct {
	Text string
	Span source.Span
}

// File pairs the lossless tree with the template or component it declares.
// Exactly one of Template and Component is set when the file parses; both are
// nil when it declares neither, which is a diagnostic, not a parse failure.
type File struct {
	Path      string
	Tree      *Tree
	Template  *Template
	Component *Component
}

// Parse never returns an empty result for a non-empty buffer: on a syntax error
// it returns the nodes it recovered and the diagnostics that explain the gap.
func Parse(file source.File) (*File, diag.List)

type Template struct {
	Name   *Ident
	Params []*Param
	Body   []Node
}

type Component struct {
	Name  *Ident
	Props []*Param
	Slots []*Slot
	Body  []Node
}

type Param struct {
	Name    *Ident
	Type    Expr
	Default Expr // nil when the parameter is required
}

type Slot struct {
	Name     *Ident
	Type     Expr
	Required bool
}

type Element struct {
	Name  string
	Attrs []*Attribute
	Body  []Node
}

type Attribute struct {
	Name  string
	Value Expr
}

type Interpolation struct {
	Expr Expr
}

type If struct {
	Cond Expr
	Then []Node
	Else []Node
}

type For struct {
	Bindings []*Ident
	Expr     Expr
	Body     []Node
	Empty    []Node
}

type Render struct {
	Target Expr
	Body   []Node // slot fills, in source order
}

type Expr interface {
	Node
	expr()
}

type Ident struct {
	Name string
	Span source.Span
}

type Selector struct {
	Receiver Expr
	Name     string
	Span     source.Span
}

type Literal struct {
	Value string
	Span  source.Span
}

type Call struct {
	Fn   Expr
	Args []Expr
	Span source.Span
}
```

Concrete nodes carry their span in an embedded `node` value in the
implementation; the sketch shows the field on the small types so the contract is
readable. Adding a node kind or an AST field is a minor version. Removing one,
or changing what an existing field means, is a major version.

### 5. Diagnostics

```go
package diag

type Severity uint8

const (
	Error Severity = iota + 1
	Warning
	Info
)

type Code string

type Related struct {
	Span    source.Span
	Message string
}

type Edit struct {
	Span source.Span
	New  string
}

type Fix struct {
	Message string
	Edits   []Edit
}

type Diagnostic struct {
	Code     Code
	Severity Severity
	Span     source.Span
	Message  string
	Related  []Related
	Fixes    []Fix
}

type List []Diagnostic

func (d Diagnostic) Error() string
func (l List) Error() string
func (l List) HasErrors() bool
```

A diagnostic is a value, not a string and not a panic. It carries a stable code,
a span, related locations and, where the fix is mechanical, the edits that
resolve it — which is what makes `libretto check --fix` and an editor code action
the same operation rather than two implementations.

Codes are grouped by stage: `LB1xxx` lexing and parsing, `LB2xxx` name and type
resolution, `LB3xxx` HTML context and escaping, `LB4xxx` generation and source
mapping, `LB5xxx` testing and tooling. A code's meaning never changes and a
retired code is never reused; adding a code is a minor version. The full list
lives beside the checks that emit it, with a test that rejects a duplicate.

### 6. Type checking

```go
package check

// Options names the module whose types resolve identifiers in a template.
type Options struct {
	WorkspaceRoot string
	ModulePath    string
	GoVersion     string // "" means the module's go directive
}

type Symbol struct {
	Name string
	Kind SymbolKind
	Type Type
	Span source.Span
	Doc  string
}

type SymbolKind uint8

const (
	TemplateSymbol SymbolKind = iota + 1
	ComponentSymbol
	SlotSymbol
	ParamSymbol
)

func (k SymbolKind) String() string

// Info answers the questions a tool asks: what is the type of this expression,
// and what does this name mean here.
type Info struct {
	Types   map[syntax.Node]Type
	Symbols map[string]Symbol
}

// Type is the template-level type. It is not go/types.Type: a template type has
// to survive into generated code and documentation, and reflect.Type cannot.
type Type interface {
	String() string
	Underlying() Type
}

type Basic struct{ Name string }        // string, bool, int, decimal
type List struct{ Elem Type }
type Map struct{ Key, Elem Type }
type Optional struct{ Elem Type }
type Enum struct{ Values []string }
type Trusted struct{ Kind markup.Kind }
type Signature struct{ Params, Results []Type }

func Resolve(files []*syntax.File, opts Options) (*Info, diag.List)
```

Go types enter through `go/packages` and `go/types` and leave through this
seven-type surface. A Go struct field that is exported becomes a template field;
an unexported one does not, and the diagnostic says so rather than reporting a
missing name. Arbitrary Go methods are not callable: a helper must be registered
as a pure function, and registration is what gives it a template signature.

### 7. Code generation

```go
package gen

type File struct {
	Path    string // relative to the template package
	Content []byte // header, package clause, imports and bodies, already formatted
}

type Mapping struct {
	Generated source.Pos
	Original  source.Span
}

type SourceMap struct {
	File    string
	Entries []Mapping
}

// Generate turns analyzed files into Go source. It is pure: no file is written
// and no previous output is touched.
func Generate(files []*syntax.File, info *check.Info) ([]File, []SourceMap, diag.List)

// Write replaces a package's generated files atomically: every file is written
// to a temporary sibling and renamed into place, so a failure leaves the
// previous generation intact rather than a half-written package.
func Write(dir string, files []File) error
```

Each generated file starts with a header naming the compiler version and a hash
of the template sources it came from, so a stale generated file is detectable
without running the compiler. Generation is deterministic: the same sources,
compiler, imports and Go type fingerprints produce byte-identical output, which
is what lets CI reject a stale generation by rebuilding and diffing.

Generated code uses `//line` directives for top-level declarations and a
`SourceMap` for everything inside a body, because `//line` alone cannot map an
expression the compiler split across lines.

### 8. Formatting

```go
package format

// Source formats a template. It preserves comments, text and the semantic output
// of whitespace: a formatter that changes what the browser renders is a bug, not
// a style choice. On a parse error it returns the input unchanged and the
// diagnostics, so an editor never loses a buffer it is still typing.
func Source(src []byte) ([]byte, diag.List)
```

Formatting is idempotent: `Source(Source(x)) == Source(x)` for every input that
parses. That property is a test, not a hope.

### 9. Trusted values

```go
package markup

type Kind uint8

const (
	HTML Kind = iota + 1
	Attr
	URL
	JS
	CSS
)

// Value is a string that has already been escaped for one context. A plain
// string cannot be passed where a Value is required, which is the point: the
// type system, not a code review, keeps an unescaped string out of a sink.
type Value struct {
	kind Kind
	text string
}

func (v Value) Kind() Kind
func (v Value) String() string // the escaped text, for the generated writer only

// The five constructors are the only way to make a Value. Each one asserts that
// the caller escaped the input for that context; v0.1.0 has no sanitiser and
// does not pretend otherwise.
func TrustHTML(s string) Value
func TrustAttr(s string) Value
func TrustURL(s string) Value
func TrustJS(s string) Value
func TrustCSS(s string) Value
```

`markup` may import nothing outside the standard library, and in particular must
not import `check`, `gen`, `syntax` or `golang.org/x/tools`. Generated code
imports `markup`; if `markup` ever pulled in the compiler, every application
binary would carry a Go type checker it never uses.

### 10. Tests

```go
package tmpltest

// Run compiles the package selected by cfg and runs every @test block in its
// *_test.lbt files as a Go subtest. A compile error fails the current test with
// the diagnostics rather than panicking.
func Run(t testing.TB, cfg libretto.Config)
```

The `@test` syntax is provisional through v0.1.x, as the specification says. The
Go signature above is the stable part: a future syntax still runs through
`Run`.

### 11. The protocol surfaces

The editor and agent surfaces are the part of Libretto a user meets before the
library. Both are gated by a protocol client that knows the specification, so
"it worked in my editor" is not the acceptance test. This is the ecosystem rule
in governance ADR 0004, applied here for the first time; the decisions below are
the component-specific details, not a local exception.

### 11.1 The language server

```go
package lsp

type Server struct{ /* ... */ }

// New builds a server over one workspace. Each connection gets its own Server;
// compiled metadata is immutable and may be shared once the compiler caches.
func New(workspace libretto.Workspace) *Server

// Serve speaks LSP over the streams and returns when the client disconnects or
// ctx is done. It is the same server `libretto lsp` runs on stdio.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error
```

`Serve` exists so the server can be tested in process. That is not a testing
convenience bolted onto an untested binary: it is the shape that lets
`lspdevtest.InProcess` drive a fresh server per case with the race detector on
and a debugger able to stop inside the handler.

**The LSP surface is gated by lspdev v0.1.0, pinned.** v0.1.0 of Libretto is not
releasable unless all of the following pass, locally and in CI:

```console
$ lspdev check --profile libretto --workspace testdata/protocol/lsp/workspace \
    --no-commands --spec all --format sarif > lsp.sarif   # exit 20 on a violation
$ lspdev test --profile libretto testdata/protocol/lsp/suites      # exit 30 on a failed case
$ lspdev diff --profile libretto testdata/protocol/lsp/baseline.json  # exit 40 on interface change
```

- `check` is the zero-authoring battery over `testdata/protocol/lsp/workspace`: it opens
  the files, probes only the capabilities the server advertises, and validates
  every message in both directions against the LSP metaModel. `--no-commands`
  keeps `workspace/executeCommand` off the workspace, and `--spec all` runs both
  3.17 and 3.18. Its SARIF goes to code scanning.
- `test` runs the declarative suites: hover, completion, definition, references,
  rename, diagnostics, formatting and code actions, each across the client
  profiles and LSP versions the suite names.
- `diff` compares the advertised interface against a committed snapshot. Its
  `--fail-on` defaults to `additive`, so any interface change fails until the
  baseline is refreshed in the same commit as the change that caused it. That is
  deliberate: an interface a client can suddenly see is a contract change, not a
  detail.
- Exit 2 (invalid config or suite), 10 (the server could not start), 20
  (protocol), 30 (assertion), 40 (interface) and 60 (indeterminate, for example a
  timeout) all fail the gate. Only 0 passes. A hung server is not a passing
  server, and 70 is an lspdev bug to report rather than to work around.
- The same suites run under `go test` through `lspdevtest.Run` and
  `lspdevtest.Check` with `InProcess`, so a contributor runs them without
  installing the CLI, and `-race` sees the server's own goroutines.
- Documents in `testdata/protocol/lsp` contain non-ASCII text, so a byte-column position
  that was not converted to UTF-16 fails a test instead of shipping.

The configuration lives in `lspdev.toml` as the `libretto` profile, so the
command line in the workflow, the task suite and the documentation is one string
rather than three copies:

```toml
version = 1
default_profile = "libretto"

[profiles.libretto]
command = ["bin/libretto", "lsp"]   # argv, never a shell line
root = "testdata/protocol/lsp/workspace"
client_profile = "vscode"
spec = "3.18"
timeout = "45s"
```

`root` is what `initialize` receives; `check` still names its own `--workspace`,
which is why both appear above. The workspace fixture is a tiny Go module with
one `.lbt` package, so analysis has real Go types to resolve.

### 11.2 The MCP server

`libretto mcp serve` speaks MCP on stdio and exposes the specification §10.5
tools under stable symbol IDs and revision-scoped node IDs. Read, describe,
validate, render, preview, test and accessibility tools ship in the tooling
wave. The mutating tools — `template.replace_node`, `template.extract_component`
and `template.rename_slot` — require an expected revision, return a preview diff
and validate before applying. In the gate they run only against the fixture
workspace, never against the repository.

**The MCP surface is gated by mcpdev v0.2.0, pinned.**

```console
$ mcpdev --profile libretto inspect                                    # inventory
$ mcpdev --profile libretto test testdata/protocol/mcp                 # exit 30
$ mcpdev --profile libretto diff testdata/protocol/mcp/baseline.json   # exit 40
```

- `inspect` proves the inventory is complete. A stopped page walk, or a
  discovery that had to fail, is exit 60 and fails the gate; it is never
  reported as an empty success.
- `test` runs the scenarios: the tool list, every input schema, the structured
  result, and the revision rule on each mutation. `--fail-on-tool-error` turns a
  tool that returns `isError` into exit 30, because a tool that fails must fail
  the suite rather than pass as an RPC that answered.
- `diff` snapshots the catalog and input schemas. `--fail-on` defaults to
  `additive`, so a new tool or a widened schema is a reviewed interface change.
- Exit 2 (bad config or scenario), 10 (the server did not handshake), 20
  (protocol mismatch), 30 (assertion), 40 (interface) and 60 (incomplete) all
  fail. Only 0 passes.

```toml
# mcpdev.toml
protocol = "auto"
timeout = "10s"

[profiles.libretto]
command = ["bin/libretto", "mcp", "serve"]
```

Unlike `lspdev`, `mcpdev` is not a Go module dependency: it exposes no in-process
runner to import, so `go test` does not cover the MCP surface and CI installs the
released binary with `phillarmonic/setup-mcpdev@v1` pinned to `v0.2.0`. The
workflow and the local task suite run the same profile, so `xdrun protocol`
gives a contributor exactly what CI runs.

### 12. Error model

- **Diagnostics describe the program. Errors describe the environment.** A user
  who mistyped a field gets a diagnostic with a span and a code; a missing
  `go.mod` gets an error with a cause. Mixing them makes both untestable.
- **Parsing never fails.** `syntax.Parse` returns a recovered tree and
  diagnostics. An editor's buffer is invalid most of the time; a parser that
  refuses is a parser the editor cannot use.
- **Generation is all or nothing per package.** `gen.Generate` returns no files
  when any error diagnostic exists, and `gen.Write` renames every file into
  place only after every temporary has been written. A crash mid-write leaves
  the previous generation, not a broken import.
- **No panics on input.** Every path that reads a template returns diagnostics.
  A panic is a compiler bug; the CLI recovers it and reports an internal error
  with a request to file an issue, rather than a stack trace with no file name.
- **Cancellation is an error, not a diagnostic.** `Compile` returns `ctx.Err()`.
- **Strict mode turns warnings into errors** at the facade boundary, so a
  deprecation fails CI before it becomes a removal.
- **Generated Go may fail to build.** If the Go package changes between analysis
  and build, the compiler cannot promise the output compiles. The CLI maps the
  Go error back through the source map and reports it at the template span; it
  does not claim success.

### 13. Dependency budget

The specification §2 row for Libretto is `none required`, and v0.1.0 keeps it:
`go.mod` has no `github.com/concertalis/...` require line, and the compiler's
only external dependency is `golang.org/x/tools/go/packages`, used by `check`.

| Dependency | Scope | Why |
| --- | --- | --- |
| `golang.org/x/tools/go/packages` | library, `check` only | loading module-aware Go type information; the standard library has no equivalent |
| `github.com/phillarmonic/lspdev` | tests only, Go module | in-process conformance, scenarios and interface snapshot for the LSP |
| `github.com/phillarmonic/mcpdev` | CI and local tasks, binary | MCP inventory, scenarios and interface snapshot; no importable Go API |

`lspdev` appears in `go.mod` because Go records test dependencies of the main
module, but no non-test file may import it, and `go list -deps ./...` must not
name it. `mcpdev` never appears in `go.mod`; it is a released binary that CI
installs and a contributor installs with `go install`. Generated code imports the
standard library and `libretto/markup` only: `markup` imports nothing outside the
standard library, so an application binary never contains the compiler,
`go/packages` or a type checker.

### 14. Descriptor node kinds exported to the intelligence graph

Libretto exports the existing vocabulary rather than inventing names:
`template` (`intelligence.NodeTemplate`), `component` (`NodeComponent`) and
`slot` (`NodeSlot`). The descriptor's edges are `includes` for an import,
`accepts` for a declared prop, `renders` for a template rendering a component or
fragment, and `references` for a helper, route, asset or translation key named
in a template.

No new node or edge kind is defined here. v0.1.0 emits no graph; the descriptors
task in the release wave writes the file, and it must validate against the
intelligence vocabulary rather than extend it.

### 15. Milestone and compatibility

v0.1.0 is M3: grammar and syntax trees, resolution and types, context-aware
generation, formatter, test runner, CLI, LSP and MCP. Adding an export, a
diagnostic code, a node kind or an AST field is a minor version. Removing or
renaming an export, changing a field's meaning, changing a diagnostic's
severity class, or changing the meaning of an LSP capability is a major version,
because a consumer has already built on it.

The compatibility manifest in `documentation` pins the version; this repository
never pins itself.

## Non-goals

- **An interpreter.** Specification §10.3 allows one only if it passes the same
  conformance corpus as the compiler. v0.1.0 has no runtime evaluation, and the
  `markup` package is the whole runtime dependency of generated code.
- **Framework extensions.** Named routes, form actions, CSRF, translation keys,
  asset manifests and permissions are §10.4 extensions, each with its own ADR
  and its own typed signatures. v0.1.0 compiles none of them and reserves no
  syntax for them.
- **An embeddable MCP server.** `libretto mcp serve` ships in the tooling wave
  and is gated by `mcpdev` (§11.2) exactly as the LSP is gated by `lspdev`. The
  Go package arrives when a second embedder exists; MCP mutations need the
  revision and preview rules the specification describes, and a command is the
  right place to enforce them first.
- **Sandboxing untrusted templates.** §10.4 requires a separately threat-modelled
  restricted mode. Nothing here claims static analysis is a sandbox.
- **A stable `@test` syntax.** The DSL is provisional; `tmpltest.Run` is not.
- **Claiming WCAG compliance from static checks.** Accessibility checks catch
  missing labels and invalid component references; browser tests are what
  assess interaction.

## Consequences

A consumer compiles a template package with one call and gets generated Go, the
types behind it and structured diagnostics, without the compiler writing a file
behind their back. An editor gets the same analysis through the same `lsp`
server that the command runs, and the server cannot ship with a protocol
violation because `lspdev` fails the build.

The cost is real: seven template types rather than a `reflect.Type` alias means
the checker owns conversions and overloads that `go/types` would have handled,
and ten packages mean ten import paths to keep coherent. Both are cheaper than
changing an export after a release, which is the alternative.

The `lspdev` gate also means M3 is not finished when the server answers a hover;
it is finished when the server answers every probed capability without a
conformance violation, at both LSP versions, with positions that survive
non-ASCII text. The `mcpdev` gate makes the same claim for the agent surface: a
tool catalog is complete, every scenario passes, and the interface matches the
committed snapshot, or the release does not happen.

Both gates are cheap to run and hard to fake. They cost two pinned tools and a
fixture workspace; they buy an editor and an agent surface that a client can
trust before a user finds the gap.

## Validation

```console
$ go vet ./...
$ go test -race ./...
$ xdrun ci
$ go run ./cmd/libretto check ./testdata/protocol/lsp/workspace
$ test -s docs/adr/0001-public-contract.md
```

The Go 1.27 probe in this wave compiles the facade, `source`, `diag`, `markup`
and `lsp` types and exercises each signature, so the sketch is known to be valid
Go before any wave builds on it. Each later wave adds its own package to the
probe; an export named here must not change shape without superseding this ADR.

Section 4 is the pre-implementation sketch. Amendment 2 records the shapes the
parser needed, and `syntax` is the reference implementation.

Any specification example that does not compile is recorded as an amendment at
the end of this file rather than silently adjusted in the specification.

## Amendment 1: findings from the M3 probe

The Go 1.27 probe in `internal/probe` compiles sections 2, 3, 5, 9 and 11.1 and
exercises every signature they name. Two sketches did not survive the
translation. Both are corrected in place above and recorded here, so the change
is reviewed rather than absorbed.

1. **`Check` had no environment error.** Section 12 says a missing `go.mod`, an
   unreadable entry, a `go/packages` failure or a cancelled context come back as
   their own errors, never as diagnostics. `Compile` could say so; `Check`
   returned only `(*check.Info, diag.List)`, so an editor would have had to read
   an environment failure as a diagnostic or drop it. It now returns
   `(*check.Info, diag.List, error)`. A caller that wants only diagnostics
   ignores the third value; a caller that cannot proceed gets an error it can
   report. `Info` is non-nil in every case, as `Program` is.
2. **`syntax.File` had nowhere to put a component.** The type comment said a
   file pairs its tree with "the template or component it declares", but the
   struct had only `Template *Template`, and `Component` was declared and never
   referenced. A `@component` file would have parsed into a tree with no
   declaration attached. `File` now carries `Component *Component`, and exactly
   one of the two is set.

The probe also exposed a limitation that is not an amendment, because section 6
belongs to the analysis wave: `Info.Symbols` is keyed by name alone, while
section 10.2 requires lexical scope and immutable bindings. A loop binding and a
template parameter can share a name. The analysis wave decides whether `Symbols`
is the module-level table with locals reached through `Info.Types`, or the map
gains a scope key. This ADR does not freeze a shape the M3 probe has not
compiled.

Sections 4, 6, 7, 8 and 10 are not compiled by this wave: the grammar, analysis
and tooling waves compile them as they implement them, and an export named here
must not change shape without a later amendment.

## Amendment 2: the syntax package after the parser wave

Section 4 could not compile as written, and four of its shapes could not express
the grammar RFC 0001 defines. The `syntax` package is the reference
implementation. This amendment records the public shapes; field order in the
implementation follows the repository's fieldalignment setting, which is layout
rather than contract.

```go
type Kind uint8

const (
	FileKind Kind = iota + 1
	TemplateDeclKind
	ComponentDeclKind
	SlotDeclKind
	ImportDeclKind
	TextKind
	ElementKind
	AttributeKind
	InterpolationKind
	IfKind
	ForKind
	RenderKind
	IdentKind
	SelectorKind
	LiteralKind
	CallKind
	SlotFillKind
	ConcatKind
	UnaryKind
	BinaryKind
)

type Node interface {
	Kind() Kind
	Span() source.Span
}

type Expr interface {
	Node
	expr()
}

type Tree struct {
	Tokens   []Token
	Nodes    []Node
	Comments []Comment
}

func (t *Tree) Print() []byte

type Token struct {
	Text string
	Span source.Span
	Kind TokenKind
}

type Comment struct {
	Text string
	Span source.Span
}

func Parse(file source.File) (*File, diag.List)

type File struct {
	Path      string
	Tree      *Tree
	Template  *Template
	Component *Component
}

type Template struct {
	Name   *Ident
	Params []*Param
	Body   []Node
}

type Component struct {
	Name  *Ident
	Props []*Param
	Slots []*Slot
	Body  []Node
}

type Param struct {
	Name    *Ident
	Type    Expr
	Default Expr
}

type Slot struct {
	Name     *Ident
	Type     Expr
	Required bool
}

type SlotFill struct {
	Name *Ident
	Body []Node
}

type ImportDecl struct {
	Path string
	Name *Ident
}

type Text struct{ Value string }

type Element struct {
	Name  string
	Attrs []*Attribute
	Body  []Node
}

type Attribute struct {
	Name  string
	Value Expr
}

type Interpolation struct {
	Expr      Expr
	TrimLeft  bool
	TrimRight bool
}

type If struct {
	Cond Expr
	Then []Node
	Else []Node
}

type For struct {
	Bindings []*Ident
	Expr     Expr
	Body     []Node
	Empty    []Node
}

type Render struct {
	Target Expr
	Body   []Node
}

type Ident struct{ Name string }

type Selector struct {
	Receiver Expr
	Name     string
}

type Literal struct{ Value string }

type Call struct {
	Fn   Expr
	Args []*Argument
}

type Argument struct {
	Name  *Ident
	Value Expr
}

type Unary struct {
	Op string
	X  Expr
}

type Binary struct {
	Op string
	X  Expr
	Y  Expr
}

type Concat struct{ Parts []Expr }
```

The reasons, in the order they broke:

1. **Kind constants carry a `Kind` suffix.** `const Ident` and `type Ident`
   cannot share a package. The types keep their names.
2. **`Tree` carries the token stream.** `Tree{Nodes, Comments}` loses whitespace
   inside a tag, so it cannot print the source back. `Print` concatenates token
   text, and the parser task's round-trip test is the proof.
3. **The AST has operator and argument nodes.** `Unary` and `Binary` represent
   `!`, `-`, `&&`, `||`, comparisons and arithmetic; parentheses survive in the
   CST and are not an AST node. `Call.Args` is `[]*Argument` because a component
   render uses named arguments (`title: "x"`), which `[]Expr` cannot hold.
4. **`SlotFill` and `Concat` close the last gaps.** `Render.Body` needs a named
   fill that is not a slot declaration, and a quoted attribute that mixes text
   and interpolation needs one string expression. A value with exactly one
   interpolation is that expression; a value with several parts is a `Concat`.
5. **`Interpolation` records its trim markers.** `{{-` and `-}}` are lexical, and
   the emitter needs to know which side to trim.

`Parse` builds the token stream and the semantic nodes in one pass. There is no
separate AST package: §4's "one parse produces one lossless tree" is the rule,
and a second lowering pass would be the second parser this contract avoids.

## Amendment 3: the analysis wave

Section 6 now has an implementation. Two details the sketch left open are fixed
here, and neither changes a public type.

1. **Helpers are registered, not discovered.** `Options` gains
   `Helpers map[string]Signature`. A call resolves to a component, a template or
   a registered helper; an arbitrary Go function is not callable merely because
   it exists in the workspace. The specification's `route("admin_dashboard")`
   example is a registered helper, not a lookup of a Go function by name.
2. **`Info.Symbols` is the module-level table.** Templates and components appear
   under their own name; a declaration's params and slots appear under a
   qualified key such as `Card.title`. Loop bindings and narrowing are lexical,
   live only inside the checker, and are reached through `Info.Types` on their
   identifier nodes. A name-keyed table can then describe members without two
   components colliding on `title`.

A Go named struct enters the seven-type surface as an opaque nominal type: its
`String` and `Underlying` report the Go name, and field selection consults
`go/types` for the exported fields. The wrapper is unexported, so the surface
still has exactly the seven exported shapes section 6 names.

### 3.1 Name and type diagnostics

| Code | Meaning |
| --- | --- |
| `LB2001` | unknown name, or a name used where it has no value meaning |
| `LB2002` | type mismatch |
| `LB2003` | condition is not `bool` (Libretto has no truthiness) |
| `LB2004` | unknown, unexported or non-field member |
| `LB2005` | unknown prop passed to a component or template |
| `LB2006` | missing required prop |
| `LB2007` | unknown, duplicate or misplaced slot fill |
| `LB2008` | missing required slot |
| `LB2009` | optional value used without narrowing through `.exists` |
| `LB2010` | unknown type or malformed type constructor |
| `LB2011` | invalid call, argument list or callee |
| `LB2012` | Go type or method with no template meaning |
| `LB2013` | duplicate declaration or shadowed binding |
| `LB2014` | import, symbol or workspace failure |
| `LB2015` | enum value outside the declared set |

## Amendment 4: code generation and escaping

Sections 7 and 9 now have an implementation. The public shapes did not change;
the details the sketch left open are fixed here.

1. **The checker carries the module path.** `Info` gains `ModulePath string`,
   set by `Resolve` from `Options.ModulePath`. A generated props struct must name
   an imported Go type, and the module-relative `@import` path cannot become a
   Go import path without it. `Generate` keeps the section 7 signature.
2. **Generated code is concrete and framework-neutral.** Each template becomes
   `Render<Name>(ctx context.Context, w io.Writer, props <Name>Props) error`,
   with a `<Name>Props` struct in declaration order and a `New<Name>Props`
   constructor that applies declared literal defaults. A component also becomes
   `<Name>Slots`, one `func(context.Context, io.Writer) error` per slot, and its
   render takes that struct as a fourth argument. `decimal` lowers to `float64`,
   `enum` to `string`, `list(T)` to `[]T`, `map(K,V)` to `map[K]V`,
   `optional(T)` to `*T`, and `HTML` to `markup.Value`. A named Go struct keeps
   its qualified name and imports its package. Defaults are literals in v0.1.0;
   a non-literal default is `LB4001`.
3. **`markup` is the runtime surface for escaping.** `markup` gains
   `EscapeHTML`, `EscapeAttr`, `EscapeURL`, `EscapeJS`, `EscapeCSS`, a small
   error-latching `Writer`, and `Enter`, the render-depth bound. Generated code
   writes through `markup.Writer`, so a URL error stops the render without a
   half-written attribute. `markup` imports `internal/escape`, which imports the
   standard library only; the compiler, `go/packages` and the type checker still
   never reach an application binary. The section 9 sentence that markup imports
   nothing outside the standard library is corrected to allow the stdlib-only
   `internal/escape`.

`Mapping` field order follows the repository's fieldalignment setting, as
`diag.Diagnostic` does; the field names, not their order, are the contract.

### 4.1 Output-context diagnostics

| Code | Meaning |
| --- | --- |
| `LB1016` | inline event handler (`on*`), rejected by the parser |
| `LB3001` | a literal URL uses an unsafe scheme |
| `LB3002` | a trusted value is written into a different context |
| `LB3003` | an unsupported construction, such as a trusted URL concatenated with other URL parts or a component render in a script |
| `LB4001` | a template construct cannot be generated (unsupported node or type, non-literal default) |

`//line` points a generated function at its template declaration, and every
interpolation, condition and loop expression has a `SourceMap` entry from its
generated position to the template span. A `javascript:` or `data:` URL from a
plain string fails the render through `markup.Writer.URL`, because the value is
not known until runtime; a URL literal is rejected at generation with `LB3001`.

## Amendment 5: the tooling wave

Sections 2, 8 and 10 now have an implementation. The command surface is fixed
here because section 2 deliberately leaves it to this wave.

1. **The facade is implemented as section 2 sketches.** `Compile` and `Check`
   share one analysis: parse every non-test `.lbt` file in the entry directory,
   resolve it through the module, and return `Program.Packages` for that one
   package. `Workspace.Dir` may be empty; the entry is then walked up to the
   nearest `go.mod`. `Strict` turns warnings into errors. A `diag.List` is the
   error for program failures, and environment failures keep their own error.
2. **`format.Source` is conservative in v0.1.0.** It normalises CRLF and CR to
   LF outside attribute values, comments and `pre`/`textarea`/`script`/`style`,
   trims trailing horizontal whitespace in tag and directive whitespace, and
   leaves exactly one trailing newline. It does not re-indent body text, because
   that changes what a browser renders. On a parse error it returns the input
   unchanged and the diagnostics. `Source(Source(x)) == Source(x)` is a test.
3. **`tmpltest` is the stable test surface.** `Run(t, cfg)` compiles the package,
   writes the generated render functions, generates a build-tagged
   `zz_libretto_generated_test.go` in the package, and runs it with the local
   `go test`; the temporary file is removed afterwards. `Check` and
   `Expectation` are exported because generated test code calls them.
4. **The `@test` DSL is provisional.** v0.1.0 accepts `@test "name"` ... `@end`
   blocks, `render Template(field: literal)` with string, integer, decimal,
   boolean, `nil` and `fixture("path")` arguments, and `expect` assertions for
   element existence, text, `withText`, attribute, count and document
   containment. A component render is `LB5001` because slot fills are not in the
   provisional grammar. The DSL is not part of RFC 0001 and may change in a
   minor release; `tmpltest.Run` and `Check` are the stable part.
5. **The CLI is `libretto compile|check|fmt|test`.** Diagnostics go to stderr
   and results to stdout; `--format=json` emits a versioned document
   (`libretto.check.v1`, `libretto.compile.v1`, `libretto.fmt.v1`,
   `libretto.test.v1`) on stdout. Exit codes are 0 success, 1 failed diagnostics
   or tests, 2 usage or environment failure. `fmt` skips `_test.lbt`, because
   those files use the provisional grammar. The checker sets `GOPROXY=off`, so a
   command never fetches a module: an import that is not already in the module
   cache is a diagnostic.

## Amendment 6: the protocol gates

Sections 11.1 and 11.2 now have an implementation, and both gates pass.

1. **LSP.** `lsp.Server` wraps `internal/lsp`. The advertised capabilities are
   completion, hover, definition, references, rename, document formatting,
   code actions (quickfix with resolve) and full-text synchronization with push
   diagnostics. Positions are UTF-16 at the boundary and byte columns inside
   `source.Pos`; a non-ASCII suite document and the `check` battery cover the
   conversion. Hover falls back to plaintext when the client does not advertise
   Markdown. A member's references and rename are scoped to the enclosing
   declaration, so a shared prop name in another template is not edited. The
   `lspdev` suites use inline workspaces; `check` uses
   `testdata/protocol/lsp/workspace`.
2. **MCP.** `mcp.Server` speaks the 2025-11-25 stdio handshake and answers
   `server/discover` with `supportedVersions: ["2025-11-25"]`, so the auto probe
   falls back to `initialize`. The fourteen §10.5 tools are registered with
   closed input schemas. `template.render` is a static preview in v0.1.0: a
   no-prop template of text and elements renders; an interpolation or control
   flow is `RENDER_UNSUPPORTED`, because production rendering is compiled Go
   and v0.1.0 has no interpreter. The three mutating tools require
   `expected_revision`, validate the proposed sources and return a diff with
   `applied: false` unless `confirm` is true.
3. **Baselines.** The interface snapshots live at
   `testdata/protocol/baseline/lsp.json` and `.../mcp.json`, beside the suite
   directories rather than inside them, because `lspdev test <dir>` treats every
   JSON file in the directory as a suite. The lspdev snapshot remains the
   committed interface contract.
4. **Dependencies.** `github.com/phillarmonic/lspdev` is a test-only module
   dependency for `lspdevtest.Run` and `Check`; no non-test file imports it.
   `github.com/phillarmonic/mcpdev` is a released binary installed by CI and by
   a contributor, never a module dependency.
5. **Gates.** `xdrun protocol` and `.github/workflows/protocol.yml` run lspdev
   check (both specs, no commands), the suites, the interface diff, mcpdev
   inspect, the scenarios with `--fail-on-tool-error`, and the MCP interface
   diff. The workflow uploads the lspdev SARIF. Any non-zero exit, including
   lspdev 60 and mcpdev 60, fails the job.

## Amendment 7: standalone examples and conformance

The module is now demonstrably usable without the framework distribution.

1. **Examples.** Every primary entry point has a runnable `Example`: `Compile`
   and `Check` at the root, `syntax.Parse`, `check.Resolve`, `gen.Generate`,
   `format.Source`, `markup.TrustHTML` and the generated-code writer, and
   `lsp.New`. `tmpltest.Run` takes a `testing.TB`, so its example is compiled
   and the real call is covered by `tmpltest/run_test.go`. The compiler examples
   use the committed fixture module at `testdata/example`, so they run offline
   and never need a warm module cache.
2. **Conformance.** `conformance` is an additive eleventh package, not a
   replacement for the ten packages in §1 and not a library an application
   imports. `conformance.Workspace` checks an adapter's own template package:
   it compiles, two generations are byte-identical, every generated file
   imports no compiler package (or `golang.org/x/tools`), and `go.mod` names no
   `github.com/concertalis/concertalis` path. `conformance.All` runs the same
   checks against a temporary fixture plus the formatter-idempotence and
   escaping contracts. `conformance.FrameworkFree` is the module check on its
   own.
3. **Reporter.** The checks report through a two-method `Reporter`
   (`Helper`/`Errorf`), so an adapter passes `*testing.T` unchanged and the
   package imports no test framework. A failure is reported, never panicked.
4. **Dependency budget.** Nothing in this amendment changes §13: the examples
   and conformance package import only this module and the standard library.

## Amendment 8: the descriptor export

Section 14's descriptors now exist.

1. **Document.** `descriptor.Build(files, info)` returns a `Document` with
   schema version `1.0.0`, a node for every template, component and slot, and a
   `renders` edge for every component a declaration renders. Nodes are ordered
   by kind then ID and edges by from, to and evidence; the revision is a
   SHA-256 of the paths and lossless trees, so two builds marshal to the same
   bytes.
2. **Wire form.** IDs use the contracts canonical `namespace/name` form with the
   `libretto` namespace and a lowercased declaration name; the descriptor's
   `name` keeps the source spelling. Spans use the contracts five-field form,
   and the schema version is independent of the module version `0.1.0`.
3. **Vocabulary.** Node kinds are `template`, `component` and `slot`; edge kinds
   are `includes`, `accepts`, `renders` and `references`, the literal strings
   from the intelligence vocabulary. Every node and edge carries the
   `verified static` confidence category, because a descriptor is static
   analysis. v0.1.0 emits `renders`, whose two endpoints are both nodes in the
   document; the other three name endpoints another producer supplies and stay
   reserved for the extractor.
4. **No import.** The dependency budget in §13 still holds: `descriptor`
   defines the small wire types locally rather than importing
   `github.com/concertalis/contracts` or `github.com/concertalis/intelligence`.
   `Document.Validate` enforces the identifier, span and vocabulary rules, and
   `descriptor/testdata/document.json` pins the output.


## Amendment 9: portable generated paths (Accepted)

- **Status:** Accepted on 2026-12-24

Section 7's determinism promise now holds across folders, not only across two
runs of the same checkout.

1. **Full diagnostic and symbol paths.** `libretto.Compile` and
   `libretto.Check` parse a template with its full source path, so diagnostics
   and symbol spans keep that full path in text output, JSON and the Go API.
   When `Workspace.Dir` is empty, a relative `Config.Entry` is resolved against
   the working directory before the module root is discovered; an explicit
   `Workspace.Dir` keeps resolving a relative entry against itself. A symlink
   on either side still resolves to the same generated path. `check.Info`
   gained a `WorkspaceRoot` string field, set from `check.Options.WorkspaceRoot`,
   so the generator can derive portable paths from the same parsed files.
2. **Generated files.** `gen.Generate` normalizes each source path relative to
   `check.Info.WorkspaceRoot` with `/` separators and writes it in a render
   comment, in `SourceMap.Mapping.Original.File`, and in the `source-sha256`
   fingerprint alongside the lossless template content. A `//line` directive
   names only the template's base name, because Go resolves a relative
   directive against the generated file's directory, which is the template
   package directory. Generated expression, control-flow and render lines also
   carry `//line` directives for their template line, so `go build`, `go vet`
   and panic traces name the real `.lbt` file and line, including under
   `-trimpath`. A caller that hands `gen.Generate` an absolute source path with
   no usable workspace root, or outside the root, keeps only its base name in
   generated output.
3. **Staleness.** The fingerprint changes for every file generated before this
   amendment because it used the absolute path. Such files count as stale once
   and are refreshed by one `libretto compile`. Committed generated files in
   this repository: none.
4. **Test runner.** The provisional test runner's generated test file names a
   fixture relative to the test file in its failure message instead of the
   developer's absolute path.
5. **Incomplete trees.** A malformed type expression such as `title: string?`
   and other incomplete parse trees are reported as diagnostics instead of
   panicking in the checker or generator, and the language server and MCP
   server survive the same template. No exported function signature changes;
   the only public API addition is the `check.Info.WorkspaceRoot` field.
