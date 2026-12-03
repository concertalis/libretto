# Libretto

This site documents the `libretto` command-line application.

## Run the CLI

```bash
go run ./cmd/libretto
```

## Development

Use Drun as the project entrypoint:

```bash
xdrun --list
xdrun ci
```

The CI task checks formatting, static analysis, linting, tests, builds,
security, vulnerabilities, and this documentation site.
