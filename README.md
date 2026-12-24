# Libretto

Typed compiled HTML template language (.lbt) with compiler, runtime, formatter, test engine, LSP and MCP.

> **Status: v0.2.0.** The compiler, context-aware code generator, formatter,
> test engine, `libretto` CLI, language server, MCP server, intelligence
> descriptors and conformance checks are implemented. The public API is
> described by [ADR 0001](docs/adr/0001-public-contract.md),
> which also says which changes need a new version.

## Module

```text
github.com/concertalis/libretto
```

## Place in the ecosystem

| | |
|---|---|
| Layer | web |
| Umbrella milestone | M3 |
| Ecosystem dependencies | none |
| Optional adapters | none |
| Used by | `mailer` |

Releases independently once its own gates pass. Production rendering compiles to Go; no runtime template evaluation.

## Command line

```sh
go run ./cmd/libretto check --format=json ./views
go run ./cmd/libretto compile ./views
go run ./cmd/libretto fmt ./views
go run ./cmd/libretto test ./views
go run ./cmd/libretto tokens --json ./views
go run ./cmd/libretto lsp
go run ./cmd/libretto mcp serve --root ./views
```

`check` reports diagnostics without writing; `compile` generates the render
functions; `fmt` formats `.lbt` files in place; `test` runs the provisional
`@test` blocks in `*_test.lbt` files; `tokens` dumps the lexer's stream for
editor clients. `lsp` serves the language server and `mcp serve` exposes the
template.* tools over stdio. Every command works offline.

## Library

`libretto.Compile` analyzes a template package and returns generated Go in
memory; `libretto.Check` returns the same analysis without generating. The
subpackages cover parsing (`syntax`), type resolution (`check`), generation
(`gen`), intelligence descriptors (`descriptor`), formatting (`format`), the
runtime writer (`markup`), tests (`tmpltest`) and the editor server (`lsp`).
Each has a runnable example in its `go doc`.

Generated files are reproducible across checkouts. Comments and source maps
name template paths from the module root with forward slashes, `//line`
directives use the template's base name, and the `source-sha256` header hashes
the module-relative path and template content. Generated files from earlier
versions embed an absolute checksum and count as stale once until `libretto
compile` regenerates them. Diagnostics and symbol spans keep the full source
path, so `libretto check` output from a nested directory still names a file an
editor can open. A malformed type expression is reported as a diagnostic rather
than crashing the compiler.

An adapter that vendors the module can run `conformance.All(t)` in its own
tests, or `conformance.Workspace(t, cfg)` for its own template package. Neither
needs the Concertalis framework.

## What v0.2.0 covers

v0.2.0 ships the typed `.lbt` language and its lossless parser, static name and
type resolution across every branch, framework-neutral Go generation with
context-aware HTML, attribute, URL, JavaScript and CSS escaping, the formatter,
the provisional `@test` runner, and the `check`, `compile`, `fmt`, `test`, `lsp`,
`mcp` and `completion` commands. It also publishes the intelligence descriptors
and the conformance checks above.

It does not evaluate templates at runtime: production rendering compiles to Go,
and there is no interpreter. It ships no database, broker, HTTP or framework
adapter, and no editor extension in the compiler module; editor clients attach
to the language server. Framework extensions from specification §10.4 (named
routes, form actions, CSRF, translation keys, asset manifests, permissions) are
not part of v0.2.0.

Every Concertalis component works without the framework distribution, an LLM,
MCP, a network connection or telemetry.

## License

BSD-3-Clause. See [LICENSE](LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
