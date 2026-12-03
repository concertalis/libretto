package descriptor_test

import (
	"bytes"
	"flag"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/descriptor"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

var update = flag.Bool("update", false, "rewrite descriptor/testdata/document.json")

// fixture parses and resolves the descriptor views. The logical file name uses
// forward slashes so the golden file is the same on every platform.
func fixture(t *testing.T) ([]*syntax.File, *check.Info) {
	t.Helper()
	var files []*syntax.File
	for _, name := range []string{"card.lbt", "landing.lbt"} {
		logical := path.Join("testdata", "views", name)
		content, err := os.ReadFile(filepath.Join("testdata", "views", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		file, diags := syntax.Parse(source.File{Name: logical, Content: content})
		if diags.HasErrors() {
			t.Fatalf("%s did not parse: %v", name, diags)
		}
		files = append(files, file)
	}
	info, diags := check.Resolve(files, check.Options{ModulePath: "example.com/descriptor"})
	if diags.HasErrors() {
		t.Fatalf("check: %v", diags)
	}
	return files, info
}

// TestBuildGolden pins the descriptor document and proves the output is
// byte-stable across two builds.
func TestBuildGolden(t *testing.T) {
	files, info := fixture(t)
	doc := descriptor.Build(files, info)
	if err := doc.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	first, err := descriptor.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	second, err := descriptor.Marshal(descriptor.Build(files, info))
	if err != nil {
		t.Fatalf("Marshal again: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("descriptor output is not byte-stable across two builds")
	}

	golden := filepath.Join("testdata", "document.json")
	if *update {
		if writeErr := os.WriteFile(golden, first, 0o600); writeErr != nil {
			t.Fatalf("write golden: %v", writeErr)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if !bytes.Equal(first, want) {
		t.Fatalf("descriptor output changed:\n%s", first)
	}
}

// TestBuildIsOrderIndependent proves the build sorts its inputs rather than
// trusting the caller's slice order.
func TestBuildIsOrderIndependent(t *testing.T) {
	files, info := fixture(t)
	forward, err := descriptor.Marshal(descriptor.Build(files, info))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	reversed := []*syntax.File{files[1], files[0]}
	backward, err := descriptor.Marshal(descriptor.Build(reversed, info))
	if err != nil {
		t.Fatalf("Marshal reversed: %v", err)
	}
	if !bytes.Equal(forward, backward) {
		t.Fatal("descriptor output depends on the caller's file order")
	}
}

// TestEveryNodeCarriesTheContract is the explicit criterion check: each node
// has a schema version, a qualified ID and a source span.
func TestEveryNodeCarriesTheContract(t *testing.T) {
	files, info := fixture(t)
	doc := descriptor.Build(files, info)
	if len(doc.Nodes) == 0 {
		t.Fatal("no nodes were emitted")
	}
	for _, node := range doc.Nodes {
		if node.SchemaVersion != descriptor.Version {
			t.Errorf("%s: schema_version %q", node.ID, node.SchemaVersion)
		}
		if node.ID == "" {
			t.Error("a node has no ID")
		}
		if node.Span.File == "" || node.Span.StartLine == 0 {
			t.Errorf("%s: no source span", node.ID)
		}
	}
}

// TestValidateRejectsAnInvalidNode guards the validation itself.
func TestValidateRejectsAnInvalidNode(t *testing.T) {
	doc := descriptor.Document{
		SchemaVersion: descriptor.Version,
		Nodes: []descriptor.Node{{
			SchemaVersion: descriptor.Version,
			ID:            "libretto/Card",
			Kind:          descriptor.NodeTemplate,
			Name:          "Card",
			Confidence:    descriptor.VerifiedStatic,
			Span:          descriptor.SourceSpan{File: "card.lbt", StartLine: 1},
		}},
	}
	if err := doc.Validate(); err == nil {
		t.Fatal("Validate accepted an uppercase qualified ID")
	}
}
