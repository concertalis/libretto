package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// replaceTool previews or applies a first-occurrence replacement.
func replaceTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	file, err := decoded.string("file", true)
	if err != nil {
		return nil, err
	}
	oldText, err := decoded.string("old", true)
	if err != nil {
		return nil, err
	}
	newText, err := decoded.string("new", true)
	if err != nil {
		return nil, err
	}
	w, current, err := prepareMutation(s, decoded, "template.replace_node")
	if err != nil {
		return nil, err
	}
	confirm := decoded.boolean("confirm")
	abs, text, err := w.read(file)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(text, oldText) {
		return nil, &toolError{Code: "NOT_FOUND", Message: "old text was not found in " + file}
	}
	updated := strings.Replace(text, oldText, newText, 1)
	if err := validateText(abs, updated); err != nil {
		return nil, err
	}
	diff := unifiedDiff(text, updated, filepath.ToSlash(file))
	if confirm {
		if err := writeText(abs, updated); err != nil {
			return nil, err
		}
	}
	revision := current
	if confirm {
		revision = w.revision()
	}
	return &toolResult{
		Text: fmt.Sprintf("replace_node applied=%t", confirm),
		Structured: map[string]any{
			"revision": revision,
			"file":     filepath.ToSlash(file),
			"applied":  confirm,
			"diff":     diff,
		},
	}, nil
}

// extractTool previews or applies extracting text into a new component.
func extractTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	file, err := decoded.string("file", true)
	if err != nil {
		return nil, err
	}
	oldText, err := decoded.string("old", true)
	if err != nil {
		return nil, err
	}
	name, err := decoded.string("name", true)
	if err != nil {
		return nil, err
	}
	if !isIdent(name) {
		return nil, &toolError{Code: "INVALID_ARGUMENT", Message: "name must be a valid identifier"}
	}
	w, current, err := prepareMutation(s, decoded, "template.extract_component")
	if err != nil {
		return nil, err
	}
	confirm := decoded.boolean("confirm")
	abs, text, err := w.read(file)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(text, oldText) {
		return nil, &toolError{Code: "NOT_FOUND", Message: "old text was not found in " + file}
	}
	componentAbs := filepath.Join(filepath.Dir(abs), name+".lbt")
	if _, statErr := os.Stat(componentAbs); statErr == nil {
		return nil, &toolError{Code: "FILE_EXISTS", Message: relPath(w.root, componentAbs) + " already exists"}
	}
	componentText := "@component " + name + "()\n" + oldText + "\n"
	updated := strings.Replace(text, oldText, "@render "+name, 1)
	if err := validateText(abs, updated); err != nil {
		return nil, err
	}
	if err := validateText(componentAbs, componentText); err != nil {
		return nil, err
	}
	diff := unifiedDiff(text, updated, filepath.ToSlash(file)) +
		unifiedDiff("", componentText, relPath(w.root, componentAbs))
	files := []map[string]any{
		{"file": filepath.ToSlash(file), "action": "modify"},
		{"file": relPath(w.root, componentAbs), "action": "create"},
	}
	if confirm {
		if err := writeText(abs, updated); err != nil {
			return nil, err
		}
		if err := writeText(componentAbs, componentText); err != nil {
			return nil, err
		}
	}
	revision := current
	if confirm {
		revision = w.revision()
	}
	return &toolResult{
		Text: fmt.Sprintf("extract_component applied=%t", confirm),
		Structured: map[string]any{
			"revision": revision,
			"applied":  confirm,
			"files":    files,
			"diff":     diff,
		},
	}, nil
}

// renameSlotTool previews or applies renaming a slot and its renders.
func renameSlotTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	file, err := decoded.string("file", true)
	if err != nil {
		return nil, err
	}
	oldName, err := decoded.string("old", true)
	if err != nil {
		return nil, err
	}
	newName, err := decoded.string("new", true)
	if err != nil {
		return nil, err
	}
	if !isIdent(newName) {
		return nil, &toolError{Code: "INVALID_ARGUMENT", Message: "new must be a valid identifier"}
	}
	w, current, err := prepareMutation(s, decoded, "template.rename_slot")
	if err != nil {
		return nil, err
	}
	confirm := decoded.boolean("confirm")
	abs, text, err := w.read(file)
	if err != nil {
		return nil, err
	}
	updated := strings.ReplaceAll(text, "@slot "+oldName, "@slot "+newName)
	updated = strings.ReplaceAll(updated, "@render "+oldName, "@render "+newName)
	if updated == text {
		return nil, &toolError{Code: "NOT_FOUND", Message: "slot " + oldName + " was not found in " + file}
	}
	if err := validateText(abs, updated); err != nil {
		return nil, err
	}
	diff := unifiedDiff(text, updated, filepath.ToSlash(file))
	if confirm {
		if err := writeText(abs, updated); err != nil {
			return nil, err
		}
	}
	revision := current
	if confirm {
		revision = w.revision()
	}
	return &toolResult{
		Text: fmt.Sprintf("rename_slot applied=%t", confirm),
		Structured: map[string]any{
			"revision": revision,
			"file":     filepath.ToSlash(file),
			"applied":  confirm,
			"diff":     diff,
		},
	}, nil
}

// prepareMutation checks the expected revision and returns the loaded snapshot
// and its current revision.
func prepareMutation(s *Server, decoded arguments, toolName string) (*workspace, string, error) {
	expected, err := decoded.string("expected_revision", false)
	if err != nil {
		return nil, "", err
	}
	if expected == "" {
		return nil, "", &toolError{Code: "EXPECTED_REVISION_REQUIRED", Message: "expected_revision is required for " + toolName}
	}
	w, err := s.load()
	if err != nil {
		return nil, "", err
	}
	current := w.revision()
	if expected != current {
		return nil, "", &toolError{
			Code:    "REVISION_MISMATCH",
			Message: "expected revision " + expected + ", current " + current,
		}
	}
	return w, current, nil
}

// validateText parses proposed text and refuses a syntax error.
func validateText(path, text string) error {
	_, diags := syntax.Parse(source.File{Name: path, Content: []byte(text)})
	if diags.HasErrors() {
		return &toolError{Code: "INVALID_ARGUMENT", Message: diags.Error()}
	}
	return nil
}

// writeText writes a workspace file.
func writeText(path, text string) error {
	// #nosec G304 -- path is a workspace file checked by the caller.
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return &toolError{Code: "WRITE_FAILED", Message: err.Error()}
	}
	return nil
}

// isIdent reports whether text is a Go-style identifier.
func isIdent(text string) bool {
	if text == "" {
		return false
	}
	for i, r := range text {
		switch {
		case r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}
