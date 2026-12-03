package mcp

import (
	"fmt"
	"strings"
)

// unifiedDiff renders a whole-file unified diff. v0.1.0 uses one hunk covering
// the file, which is valid unified diff and enough for a preview.
func unifiedDiff(oldText, newText, path string) string {
	if oldText == newText {
		return ""
	}
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)
	var out strings.Builder
	fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n", path, path)
	fmt.Fprintf(&out, "@@ -1,%d +1,%d @@\n", len(oldLines), len(newLines))
	for _, line := range oldLines {
		out.WriteString("-" + line + "\n")
	}
	for _, line := range newLines {
		out.WriteString("+" + line + "\n")
	}
	return out.String()
}

// splitLines splits a document without inventing a trailing empty line.
func splitLines(text string) []string {
	trimmed := strings.TrimSuffix(text, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}
