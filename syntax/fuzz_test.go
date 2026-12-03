package syntax_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// FuzzParse holds the lossless promise: whatever the input, parsing never
// panics and the token stream prints the input back byte for byte.
func FuzzParse(f *testing.F) {
	paths, err := filepath.Glob("testdata/grammar/*.lbt")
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
	f.Add([]byte("@template T()\n<p>{{ x }}</p>\n"))
	f.Add([]byte("<p class=\"a{{ b }}c\">x</p>"))
	f.Add([]byte("@if x\n@end</p>"))

	f.Fuzz(func(t *testing.T, src []byte) {
		file, _ := syntax.Parse(source.File{Name: "fuzz.lbt", Content: src})
		if file == nil || file.Tree == nil {
			t.Fatal("Parse returned no tree")
		}
		if got := file.Tree.Print(); !bytes.Equal(got, src) {
			t.Fatalf("Print() did not reproduce the input\n got: %q\nwant: %q", got, src)
		}
	})
}
