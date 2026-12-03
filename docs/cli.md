# Command-line reference

`libretto` compiles, checks, formats and tests Libretto templates, serves the
language server and MCP tools, and dumps the lexer's token stream. Every command
works offline.

Exit codes are part of the contract:

| Code | Meaning |
|---|---|
| `0` | Success. |
| `1` | A check, test or write failed. |
| `2` | A usage or environment failure. |

Every command accepts `-h`.

## Commands

| Command | Purpose |
|---|---|
| `compile` | Generate Go for a template package. |
| `check` | Report diagnostics without generating. |
| `fmt` | Format `.lbt` files in place. Alias: `format`. |
| `test` | Run `@test` blocks in `*_test.lbt` files. |
| `tokens` | Print the lexer's token stream as text or JSON. |
| `lsp` | Serve the language server on stdio. |
| `mcp serve` | Expose the `template.*` tools on stdio. |
| `completion` | Print a bash, zsh, fish or PowerShell completion script. |
| `version` | Print the compiler version. |

## `libretto tokens`

```sh
libretto tokens [--json] [entry]
```

`entry` is a `.lbt` file or a directory and defaults to `.`. A directory is
walked recursively; dot directories, `node_modules` and `vendor` are skipped.
Production files and `*_test.lbt` files are both included, because an editor
highlights them both. Files are emitted in sorted path order.

Lexical errors do not stop the dump. The lexer recovers, and the token stream
still concatenates to the input bytes, so an editor buffer that is mid-edit
still produces a usable stream.

### JSON document

```json
{
  "schema": "libretto.tokens.v1",
  "version": "0.1.0",
  "files": [
    {
      "file": "views/card.lbt",
      "tokens": [
        {
          "kind": "At",
          "text": "@",
          "span": {
            "file": "views/card.lbt",
            "start_line": 1,
            "start_column": 1,
            "end_line": 1,
            "end_column": 2
          }
        }
      ]
    }
  ]
}
```

The stable keys are `schema`, `version` and `files` at the top level, `file` and
`tokens` for each file, and `kind`, `span` and `text` for each token. The stream
ends with the `EOF` token, which has empty text.

### Fields

- `kind` is the name the lexer's `TokenKind.String()` method reports. It is not
  a second vocabulary: the command reads the lexer's own constants, and a client
  maps those names to editor scopes instead of re-lexing the source.
- `span` uses the same shape and semantics as the descriptor export: a 1-based
  line, a byte-counting column, and a half-open end. The end column is exclusive.
  Because columns count bytes, a client that needs UTF-16 offsets, as the
  language server does, converts at its own boundary.
- `text` is the exact source bytes the token covers, including whitespace and
  newlines. Concatenating every `text` reproduces the file.

### Golden dump

`testdata/tokens/golden.json` pins the dump for the LSP fixture workspace,
including `unicode.lbt`, which carries multi-byte text. The test fails when the
lexer's output changes, so refresh the golden in the same commit as the lexer
change:

```sh
go test ./cmd/libretto -run TestTokensGolden -update-tokens
```

### Editor clients

The VS Code extension and the IntelliJ plugin consume this document. They map
`kind` to their own scope or folding rule and never carry a second tokenizer.
