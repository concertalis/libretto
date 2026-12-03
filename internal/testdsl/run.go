package testdsl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/gen"
)

// generatedTestFile is the temporary test file the runner adds and removes.
const generatedTestFile = "zz_libretto_generated_test.go"

// Result is one @test block's outcome.
type Result struct {
	Name   string
	Status string // "pass" or "fail"
	Output string
}

// ParseDir parses every *_test.lbt file in a package directory.
func ParseDir(dir string) ([]*Test, diag.List) {
	paths, err := filepath.Glob(filepath.Join(dir, "*_test.lbt"))
	if err != nil {
		return nil, diag.List{testError(dir, 1, err.Error())}
	}
	sort.Strings(paths)
	var tests []*Test
	var diags diag.List
	for _, path := range paths {
		// #nosec G304 -- test files live in the package directory the caller selected.
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, diag.List{testError(path, 1, readErr.Error())}
		}
		suite, fileDiags := ParseFile(path, content)
		diags = append(diags, fileDiags...)
		tests = append(tests, suite.Tests...)
	}
	return tests, diags
}

// Run compiles the package selected by cfg, generates a temporary Go test from
// its @test blocks, and runs it with the local go command.
func Run(cfg libretto.Config) ([]Result, error) {
	program, err := libretto.Compile(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	if program == nil || len(program.Packages) == 0 {
		return nil, nil
	}
	pkg := program.Packages[0]
	if writeErr := gen.Write(pkg.Dir, pkg.Files); writeErr != nil {
		return nil, writeErr
	}
	tests, diags := ParseDir(pkg.Dir)
	if diags.HasErrors() {
		return nil, diags
	}
	if len(tests) == 0 {
		return nil, nil
	}
	info, err := InspectPackage(pkg.Dir)
	if err != nil {
		return nil, err
	}
	source, genDiags := Generate(GenInput{Package: info, Types: pkg.Types, Tests: tests})
	if genDiags.HasErrors() {
		return nil, genDiags
	}
	path := filepath.Join(pkg.Dir, generatedTestFile)
	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("refusing to overwrite %s", path)
	}
	if err := os.WriteFile(path, source, 0o600); err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(path) }()
	return runChild(pkg.Dir, tests)
}

// goTestEvent is the part of `go test -json` the runner reads.
type goTestEvent struct {
	Action string `json:"Action"`
	Test   string `json:"Test"`
	Output string `json:"Output"`
}

// runChild executes the generated test in a child go test.
func runChild(dir string, tests []*Test) ([]Result, error) {
	command := exec.Command("go", "test", "-tags", "libretto_test", "-run", "^TestLibrettoGenerated$", "-json", ".")
	command.Dir = dir
	command.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	runErr := command.Run()

	results, hadResults := parseEvents(stdout.Bytes(), tests)
	message := strings.TrimSpace(stderr.String())
	if message == "" {
		message = strings.TrimSpace(stdout.String())
	}
	if hadResults {
		if runErr != nil && allPassed(results) {
			return nil, fmt.Errorf("go test failed after every @test passed: %s", message)
		}
		return results, nil
	}
	if runErr != nil {
		return nil, fmt.Errorf("go test: %w: %s", runErr, message)
	}
	return nil, fmt.Errorf("go test produced no results: %s", message)
}

// allPassed reports whether every result passed.
func allPassed(results []Result) bool {
	for _, result := range results {
		if result.Status != "pass" {
			return false
		}
	}
	return true
}

// parseEvents turns the child's JSON stream into one result per @test block.
func parseEvents(data []byte, tests []*Test) ([]Result, bool) {
	const prefix = "TestLibrettoGenerated/"
	status := map[int]string{}
	outputs := map[int]*strings.Builder{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		var event goTestEvent
		if err := decoder.Decode(&event); err != nil {
			break
		}
		if !strings.HasPrefix(event.Test, prefix) {
			continue
		}
		indexText := strings.TrimPrefix(event.Test, prefix)
		if i := strings.IndexByte(indexText, '/'); i >= 0 {
			indexText = indexText[:i]
		}
		index, err := strconv.Atoi(indexText)
		if err != nil {
			continue
		}
		if outputs[index] == nil {
			outputs[index] = &strings.Builder{}
		}
		_, _ = outputs[index].WriteString(event.Output)
		switch event.Action {
		case "pass", "fail":
			status[index] = event.Action
		}
	}
	if len(status) == 0 {
		return nil, false
	}
	results := make([]Result, 0, len(tests))
	for index, test := range tests {
		state := status[index]
		if state == "" {
			state = "fail"
		}
		output := ""
		if builder := outputs[index]; builder != nil {
			output = strings.TrimSpace(builder.String())
		}
		if state == "fail" && output == "" {
			output = "test did not run"
		}
		results = append(results, Result{Name: test.Name, Status: state, Output: output})
	}
	return results, true
}
