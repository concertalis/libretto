// Command libretto compiles, checks, formats and tests Libretto templates.
//
// Every subcommand works offline: compilation and checking read the local
// module, formatting is a pure rewrite, and the test runner uses the local Go
// toolchain without a network fetch.
package main

import (
	"fmt"
	"os"

	"github.com/concertalis/libretto"
)

// Exit codes are part of the CLI contract: 0 success, 1 a failed check or test,
// 2 a usage or environment failure.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

func main() {
	os.Exit(run(os.Args[1:]))
}

// run dispatches one command. It is separated from main so a test can call it
// without spawning a process.
func run(args []string) int {
	if len(args) == 0 {
		usage(os.Stderr)
		return exitUsage
	}
	switch args[0] {
	case "compile":
		return runCompile(args[1:])
	case "check":
		return runCheck(args[1:])
	case "fmt", "format":
		return runFmt(args[1:])
	case "test":
		return runTest(args[1:])
	case "tokens":
		return runTokens(args[1:])
	case "completion":
		return runCompletion(args[1:])
	case "lsp":
		return runLSP(args[1:])
	case "mcp":
		return runMCP(args[1:])
	case "version", "-v", "--version":
		_, _ = fmt.Fprintln(os.Stdout, "libretto", libretto.Version)
		return exitOK
	case "help", "-h", "--help":
		usage(os.Stdout)
		return exitOK
	default:
		fmt.Fprintf(os.Stderr, "libretto: unknown command %q\n\n", args[0])
		usage(os.Stderr)
		return exitUsage
	}
}

// usage prints offline help.
func usage(w *os.File) {
	_, _ = fmt.Fprint(w, `libretto <command> [flags] [entry]

Commands:
  compile   generate Go for a template package
  check     report diagnostics without generating
  fmt       format .lbt files (alias: format)
  test      run @test blocks in *_test.lbt files
  tokens    print the lexer's token stream as text or JSON
  lsp       serve the language server on stdio
  mcp serve serve the template.* tools on stdio
  completion <shell>  print bash, zsh, fish or powershell completion
  version   print the compiler version
  help      print this help

Each command accepts -h for its own flags.

Exit codes: 0 success, 1 failed diagnostics or tests, 2 usage or environment.
`)
}

// usageError prints a command's flag error and the exit code to use.
func usageError(command string, err error) int {
	fmt.Fprintf(os.Stderr, "libretto %s: %v\n", command, err)
	return exitUsage
}
