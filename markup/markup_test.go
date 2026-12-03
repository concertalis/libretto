package markup

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWriterEscapesByContext(t *testing.T) {
	var b strings.Builder
	w := NewWriter(&b)
	w.String("<p>")
	w.HTML("<b>")
	w.String("</p>")
	if err := w.Err; err != nil {
		t.Fatal(err)
	}
	if got, want := b.String(), "<p>&lt;b&gt;</p>"; got != want {
		t.Fatalf("Writer = %q, want %q", got, want)
	}
}

func TestWriterURLRejectsScriptScheme(t *testing.T) {
	var b strings.Builder
	w := NewWriter(&b)
	w.URL("javascript:alert(1)")
	w.String("after")
	if w.Err == nil {
		t.Fatal("unsafe URL should set Err")
	}
	if b.String() != "" {
		t.Fatalf("nothing should be written after an unsafe URL, got %q", b.String())
	}
}

func TestEnterBoundsRecursion(t *testing.T) {
	ctx := context.Background()
	for range MaxDepth {
		var err error
		ctx, err = Enter(ctx)
		if err != nil {
			t.Fatalf("Enter before the bound: %v", err)
		}
	}
	if _, err := Enter(ctx); !errors.Is(err, ErrMaxDepth) {
		t.Fatalf("Enter past the bound = %v, want ErrMaxDepth", err)
	}
}
