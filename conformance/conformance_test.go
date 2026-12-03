package conformance_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/conformance"
)

// TestAll runs every check against the fixture workspace conformance creates.
func TestAll(t *testing.T) {
	conformance.All(t)
}

// TestFrameworkFree checks this module and a module that names the distribution.
func TestFrameworkFree(t *testing.T) {
	if err := conformance.FrameworkFree(".."); err != nil {
		t.Fatalf("this module names the framework distribution: %v", err)
	}

	dir := t.TempDir()
	mod := "module example.com/bad\n\ngo 1.27\n\nrequire github.com/concertalis/concertalis v0.0.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := conformance.FrameworkFree(dir); err == nil {
		t.Fatal("FrameworkFree accepted a module that requires the distribution")
	}
}

// TestWorkspaceReportsAFailedCompile guards the reporter path: a missing entry
// must reach the caller instead of panicking or passing silently.
func TestWorkspaceReportsAFailedCompile(t *testing.T) {
	reporter := &recordingReporter{}
	conformance.Workspace(reporter, libretto.Config{
		Workspace: libretto.Workspace{Dir: t.TempDir()},
		Entry:     "missing",
	})
	if len(reporter.failures) == 0 {
		t.Fatal("Workspace reported a missing entry as success")
	}
	if !strings.Contains(reporter.failures[0], "missing") {
		t.Fatalf("failure does not name the entry: %v", reporter.failures)
	}
}

// recordingReporter collects failures without failing the enclosing test.
type recordingReporter struct {
	failures []string
}

func (r *recordingReporter) Helper() {}

func (r *recordingReporter) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}
