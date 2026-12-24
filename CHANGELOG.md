# Changelog

All notable changes to Libretto are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.0] - 2026-12-24

### Fixed

- Generated Go no longer embeds the checkout folder. Comments and source maps
  use the template path from the module root with forward slashes, `//line`
  directives use the template's base name so `go build`, `go vet` and panic
  traces still name the real `.lbt` file and line, and generated lines carry
  line directives for the template expressions, control flow and renders they
  came from. The `source-sha256` header hashes the module-relative path and
  template content, so the same module produces byte-identical output in any
  folder, from any working directory, through a symlink, or with an explicit
  `Workspace.Dir`. Generated files from earlier versions embed an absolute-path
  checksum and count as stale once until recompiled.
- Diagnostics and symbol spans keep the full source path in text output, JSON
  and the `Compile` and `Check` Go API, so reports from a nested directory name
  a file that exists from there. Only generated files use portable
  module-relative paths. `check.Info` gained a `WorkspaceRoot` field so the
  generator can derive those paths from the same parsed files.
- A malformed type expression such as `title: string?`, and other incomplete
  parse trees, are reported as diagnostics instead of panicking in the checker
  or generator. The language server and MCP server survive the same template.
  Added `FuzzCompile`, which parses, checks and generates arbitrary input from
  the grammar fixtures, and ran it for one minute without a crash.
- The provisional test runner writes a test-relative fixture path into its
  generated test file's failure message instead of the developer's absolute
  path. ADR 0001 gained Amendment 9.

## [0.1.2] - 2026-12-22

### Fixed

- The language server rejects an LSP message whose `Content-Length` exceeds
  64 MiB, with an error naming the limit, before allocating the body, and
  refuses a negative length. A wrong header no longer crashes the server or
  exhausts memory.

## [0.1.1] - 2026-12-04

### Fixed

- Windows: the language server converts `file:///C:/...` and UNC URIs to paths
  and back without losing the drive letter, so diagnostics, rename and
  formatting act on the file the client named. A round-trip test covers drive
  letters, spaces and UNC hosts.
- Windows: the CLI test harness drains the child's stdout while it runs instead
  of waiting for exit first, which filled the 4 KiB pipe and timed out the
  suite.
- The protocol gate pins lspdev `0.2.1`, which gives every matrix cell its own
  SARIF run category, so code scanning accepts all runs. The workflow no longer
  rewrites the SARIF with a jq step.
- The documentation workflow deploys to GitHub Pages again, now that Pages is
  enabled for the repository with `build_type: workflow`.

### Changed

- CI no longer starts on a tag push: the tag points at a commit that already
  passed, and the release workflow checks it again before publishing.
- Go and documentation CI use `actions/setup-go@v7` and
  `astral-sh/setup-uv@v10.4.2`; the protocol workflow uploads SARIF with
  `github/codeql-action/upload-sarif@v4`.
- The protocol runner moves to lspdev `0.2.1`, and mcpdev is pinned at
  `0.2.1`.

## [0.1.0] - 2026-12-03

### Added

- Repository skeleton: README, LICENSE (BSD-3-Clause), AGENTS.md, SCAFFOLDING.md.
- Project foundation: Repertoire skill declarations and stubs, the Drun task
  suite, a Zensical site with the house identity and a glossary, golangci-lint
  and the security tools under pins, the `libretto` CLI entrypoint, and the CI
  and documentation workflows.
- ADR 0001, the public contract: compiler facade, syntax trees, diagnostics,
  type checking, code generation, formatter, trusted values, test helper, and
  the LSP and MCP surfaces, with the `lspdev` and `mcpdev` gates that must pass
  before v0.1.0 is releasable.
- The M3 probe: `internal/probe` compiles the facade, `source`, `diag`, `markup`
  and `lsp` shapes and exercises each signature, with placeholders for the
  `gen` and `check` types the facade names. ADR 0001 gained Amendment 1 for the
  `Check` error and the missing component field the probe found.
- RFC 0001, the grammar: lexer modes, file and directive grammar, attribute
  interpolation, expressions, whitespace rules, escaping contexts, error
  recovery, a parse of both specification examples and the §10.1 mapping. It
  records the additive ADR changes the parser wave will land.
- The `syntax` package: a mode-driven lexer that keeps every byte, a lossless
  token stream with `Tree.Print`, and a parser for templates, components, slots,
  imports, conditionals, loops, renders with named fills, HTML elements, quoted
  attributes with interpolation, and the expression grammar. Recovery reports
  LB1xxx diagnostics instead of failing, and `FuzzParse` holds the round-trip
  promise.
- The `check` package: static resolution of names, props, slots and types across
  every branch, with Go structs loaded through `go/packages` and read through
  `go/types`. Misspelled fields, unknown props, missing slots, truthiness,
  optional values used without `.exists`, invalid enum values, unexported fields
  and non-callable methods are LB2xxx diagnostics. A tiny `markup` package joins
  the root surface so a trusted `HTML` type is the same value the generator will
  write. ADR 0001 gained Amendment 3 for the helper registry, the symbol key and
  the LB2xxx table.
- The `gen` package: templates and components compile to concrete, framework
  neutral render functions with typed props structs, slot callbacks, literal
  defaults and `//line` declarations. Generation is pure, deterministic and all
  or nothing per package, and `Write` renames every file into place only after
  every temporary has been written. Interpolations are escaped for their HTML,
  attribute, URL, JavaScript or CSS context, a `markup.Value` is written only
  into the context it was trusted for, and an unsafe URL literal is `LB3001`.
  `internal/escape` holds the five escapers; `markup` gains the runtime writer,
  the escaping entry points and the render-depth bound. A security corpus under
  `testdata/security` runs in CI, and a generated-code test renders a hostile
  payload through every context. ADR 0001 gained Amendment 4.
- The root `libretto` facade: `Compile` and `Check` resolve a template package
  through its Go module, discover the module root from the entry when the caller
  does not name it, and return generated files in memory. Environment failures
  stay errors; program failures stay typed diagnostics. `Compile` never writes.
- The `format` package and `internal/format`: a conservative formatter that
  normalises line endings to LF outside attribute values, comments and the
  raw-text elements, trims tag whitespace, leaves exactly one trailing newline,
  preserves comments and rendered whitespace, and returns the input unchanged on
  a parse error. It is idempotent on every grammar fixture.
- The `libretto` CLI: `compile`, `check`, `fmt` and `test`, each with text and
  versioned JSON output (`libretto.*.v1`), stable exit codes 0/1/2, offline
  operation and `-h`. `check --format=json` reports diagnostics with their
  stable LBxxxx codes; `fmt --check` reports files that would change; `compile
  --dry-run` generates without writing.
- The provisional `@test` DSL in `internal/testdsl`: a line-oriented parser for
  `@test`/`render`/`expect`/`@end`, literal and JSON-fixture arguments, and DOM
  assertions for element existence, text, attribute, count and document
  containment. `tmpltest.Run` compiles the package, writes the render functions,
  generates a build-tagged test file and runs it through the local `go test`;
  `tmpltest.Check` and `tmpltest.Expectation` are the generated-code surface.
  ADR 0001 gained Amendment 5.
- The `lsp` package and `libretto lsp`: a UTF-16 language server over one
  workspace with completion, hover, definition, references, rename, pushed
  diagnostics, formatting and quick-fix code actions. The server honors the
  client's hover format, scopes a member's references and rename to its
  enclosing declaration, and converts positions at the boundary. It is gated by
  lspdev v0.1.0: `check` at 3.17 and 3.18, 36 declarative cases across the
  minimal and vscode clients (including a non-ASCII document), a committed
  interface baseline, and the same suites in process through `lspdevtest` under
  `-race`. ADR 0001 gained Amendment 6.
- The `mcp` package and `libretto mcp serve`: the specification §10.5
  template.* tools over stdio on the 2025-11-25 handshake (describe, ast,
  catalog, dependencies, references, render, preview, validate, test,
  accessibility, diff and the three mutations). Mutations require an expected
  revision, validate the proposed sources and return a preview diff before an
  explicit confirm. The render tool is a static preview for a no-prop template,
  because v0.1.0 has no interpreter. The surface is gated by mcpdev v0.2.0:
  inspect, 13 scenarios with `--fail-on-tool-error`, and a committed interface
  baseline.
- `lspdev` is a test-only module dependency for the in-process runner; `mcpdev`
  remains a released binary. `xdrun protocol` and
  `.github/workflows/protocol.yml` run the same check, test and diff gates, and
  CI uploads the lspdev SARIF.
- Standalone use: a runnable `Example` for every primary entry point (`Compile`,
  `Check`, `Parse`, `Resolve`, `Generate`, `Source`, `TrustHTML`, the
  generated-code writer, `New` and `Run`), backed by the fixture module in
  `testdata/example`. The importable `conformance` package checks an adapter's
  own package: it compiles, generation is byte-stable, generated files carry no
  compiler package, and the module names no framework distribution.
  `conformance.All` runs the same checks against a fixture plus the formatter
  and escaping contracts, through a two-method `Reporter` so an adapter imports
  no test framework. ADR 0001 gained Amendment 7.
- The `descriptor` package: a versioned descriptor document for the intelligence
  engine. `descriptor.Build` emits one node per template, component and slot
  with schema version `1.0.0`, a contracts-form qualified ID and source span,
  the module version and a source revision; `renders` edges connect a
  declaration to every component it renders, with `verified static` confidence
  and file:line evidence. The output is sorted and byte-stable, `Validate`
  enforces the identifier, span and vocabulary rules, and
  `descriptor/testdata/document.json` pins it. The node and edge kind strings
  are the intelligence vocabulary; the wire types are local, so the dependency
  budget still holds. ADR 0001 gained Amendment 8.
- `libretto tokens`: the lexer's token stream for a file or package, as text or
  as the versioned `libretto.tokens.v1` JSON document. Token kinds are the
  lexer's own constants, spans use the contracts five-field form, and
  `testdata/tokens/golden.json` pins the dump for the LSP fixture workspace,
  including a non-ASCII file. The golden sits outside `testdata/protocol` so
  the protocol runner does not read it as a scenario.
