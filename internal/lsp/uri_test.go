package lsp

import (
	"path/filepath"
	"testing"
)

// TestURIRoundTrip proves a path survives the trip through the file URI the
// protocol uses. A Windows drive path has no leading slash, and the slash the
// URI adds back is where the drive used to be mangled.
func TestURIRoundTrip(t *testing.T) {
	for _, name := range []string{"card.lbt", "with space.lbt", "ünïcode.lbt"} {
		path := filepath.Join(t.TempDir(), name)
		uri := pathToURI(path)
		if got := uriToPath(uri); got != path {
			t.Errorf("%s: uri %q gave %q, want %q", name, uri, got, path)
		}
	}
}

// TestURIToPathRejectsOtherSchemes keeps a non-file URI from being read as a
// path.
func TestURIToPathRejectsOtherSchemes(t *testing.T) {
	if got := uriToPath("https://example.com/card.lbt"); got != "" {
		t.Fatalf("https URI became %q", got)
	}
}
