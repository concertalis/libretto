package libretto_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/gen"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// FuzzCompile parses, checks and generates arbitrary template input. It must
// never panic, whatever tree a half-written buffer produces.
func FuzzCompile(f *testing.F) {
	paths, err := filepath.Glob("syntax/testdata/grammar/*.lbt")
	if err != nil {
		f.Fatalf("glob: %v", err)
	}
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			f.Fatalf("read %s: %v", path, err)
		}
		f.Add(src)
	}
	f.Add([]byte(""))
	f.Add([]byte(malformedTypeTemplate))
	f.Add([]byte("@template T()\n@if\n@end\n@for x in\n@end\n@render\n{{ }}\n"))

	f.Fuzz(func(t *testing.T, src []byte) {
		file, _ := syntax.Parse(source.File{Name: "fuzz.lbt", Content: src})
		if file == nil {
			t.Fatal("Parse returned no file")
		}
		info, _ := check.Resolve([]*syntax.File{file}, check.Options{ModulePath: "example.com/fuzz"})
		if info == nil {
			t.Fatal("Resolve returned no Info")
		}
		_, _, _ = gen.Generate([]*syntax.File{file}, info)
	})
}
