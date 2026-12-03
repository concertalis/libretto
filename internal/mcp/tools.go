package mcp

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/internal/testdsl"
	"github.com/concertalis/libretto/syntax"
)

// tool is one MCP tool.
type tool struct {
	inputSchema map[string]any
	handler     func(s *Server, args json.RawMessage) (*toolResult, error)
	name        string
	description string
}

// toolDefinitions returns the tools/list payload.
func toolDefinitions() []map[string]any {
	tools := tools()
	defs := make([]map[string]any, 0, len(tools))
	for _, item := range tools {
		defs = append(defs, map[string]any{
			"name":        item.name,
			"description": item.description,
			"inputSchema": item.inputSchema,
		})
	}
	return defs
}

// tools returns the specification §10.5 surface.
func tools() []tool {
	file := stringProp("Workspace-relative .lbt file")
	revision := stringProp("Revision returned by template.catalog or template.validate")
	confirm := boolProp("Apply the change after validation")
	return []tool{
		{name: "template.describe", description: "Describe one template or component, its props and slots.", inputSchema: object(map[string]any{"template": stringProp("Template or component name")}, "template"), handler: describeTool},
		{name: "template.ast", description: "Return the parsed AST of one template file.", inputSchema: object(map[string]any{"file": file}, "file"), handler: astTool},
		{name: "template.catalog", description: "List every template and component with its props, slots and revision.", inputSchema: object(map[string]any{}), handler: catalogTool},
		{name: "template.dependencies", description: "List the imports of one template file.", inputSchema: object(map[string]any{"file": file}, "file"), handler: dependenciesTool},
		{name: "template.references", description: "Find every source occurrence of a symbol name.", inputSchema: object(map[string]any{"symbol": stringProp("Symbol name")}, "symbol"), handler: referencesTool},
		{name: "template.render", description: "Render a static template with no props to HTML.", inputSchema: object(map[string]any{"template": stringProp("Template name"), "props": objectProp("Reserved for a future props map")}, "template"), handler: renderTool},
		{name: "template.preview", description: "Preview replacing a file with proposed text and return a diff.", inputSchema: object(map[string]any{"file": file, "text": stringProp("Proposed full file text")}, "file", "text"), handler: previewTool},
		{name: "template.validate", description: "Validate the workspace or one file and return diagnostics.", inputSchema: object(map[string]any{"file": stringProp("Optional workspace-relative file")}), handler: validateTool},
		{name: "template.test", description: "Run the provisional @test blocks in the workspace.", inputSchema: object(map[string]any{}), handler: testTool},
		{name: "template.accessibility", description: "Run static accessibility checks over the workspace or one file.", inputSchema: object(map[string]any{"file": stringProp("Optional workspace-relative file")}), handler: accessibilityTool},
		{name: "template.diff", description: "Return a unified diff between a file and proposed text.", inputSchema: object(map[string]any{"file": file, "text": stringProp("Proposed full file text")}, "file", "text"), handler: diffTool},
		{name: "template.replace_node", description: "Preview or apply replacing the first exact text in a file.", inputSchema: object(map[string]any{"file": file, "old": stringProp("Exact text to replace"), "new": stringProp("Replacement text"), "expected_revision": revision, "confirm": confirm}, "file", "old", "new"), handler: replaceTool},
		{name: "template.extract_component", description: "Preview or apply extracting text into a new component.", inputSchema: object(map[string]any{"file": file, "old": stringProp("Exact text to extract"), "name": stringProp("New component name"), "expected_revision": revision, "confirm": confirm}, "file", "old", "name"), handler: extractTool},
		{name: "template.rename_slot", description: "Preview or apply renaming a slot and its renders.", inputSchema: object(map[string]any{"file": file, "old": stringProp("Current slot name"), "new": stringProp("New slot name"), "expected_revision": revision, "confirm": confirm}, "file", "old", "new"), handler: renameSlotTool},
	}
}

// invoke runs one named tool.
func (s *Server) invoke(name string, args json.RawMessage) (*toolResult, error) {
	for _, item := range tools() {
		if item.name == name {
			return item.handler(s, args)
		}
	}
	return nil, &unknownToolError{Name: name}
}

// arguments is a decoded tools/call arguments object.
type arguments map[string]any

// decodeArguments decodes an arguments object.
func decodeArguments(raw json.RawMessage) (arguments, error) {
	if len(raw) == 0 {
		return arguments{}, nil
	}
	var decoded arguments
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, &toolError{Code: "INVALID_ARGUMENT", Message: err.Error()}
	}
	if decoded == nil {
		decoded = arguments{}
	}
	return decoded, nil
}

// string reads a string argument, optionally required.
func (a arguments) string(name string, required bool) (string, error) {
	value, ok := a[name]
	if !ok || value == nil {
		if required {
			return "", &toolError{Code: "INVALID_ARGUMENT", Message: "missing required argument " + name}
		}
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", &toolError{Code: "INVALID_ARGUMENT", Message: "argument " + name + " must be a string"}
	}
	return text, nil
}

// boolean reads a boolean argument.
func (a arguments) boolean(name string) bool {
	value, _ := a[name].(bool)
	return value
}

// catalogTool lists the templates.
func catalogTool(s *Server, args json.RawMessage) (*toolResult, error) {
	if _, err := decodeArguments(args); err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	entries := w.catalog()
	revision := w.revision()
	return &toolResult{
		Text: fmt.Sprintf("%d templates at revision %s", len(entries), revision),
		Structured: map[string]any{
			"revision":  revision,
			"templates": entries,
		},
	}, nil
}

// describeTool describes one declaration.
func describeTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	name, err := decoded.string("template", true)
	if err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	entry, ok := w.findEntry(name)
	if !ok {
		return nil, &toolError{Code: "NOT_FOUND", Message: "unknown template " + name}
	}
	return &toolResult{
		Text:       entry.Name + " " + entry.Signature,
		Structured: entryStructured(entry, w.revision()),
	}, nil
}

// validateTool reports diagnostics.
func validateTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	file, err := decoded.string("file", false)
	if err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	diags, err := w.diagnosticsFor(file)
	if err != nil {
		return nil, err
	}
	return &toolResult{
		Text: fmt.Sprintf("%d diagnostics", len(diags)),
		Structured: map[string]any{
			"revision":    w.revision(),
			"diagnostics": diags,
		},
	}, nil
}

// astTool returns the parsed tree.
func astTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	file, err := decoded.string("file", true)
	if err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	_, parsed, err := w.parseFile(file)
	if err != nil {
		return nil, err
	}
	return &toolResult{
		Text: "AST for " + file,
		Structured: map[string]any{
			"revision": w.revision(),
			"ast":      astTree(parsed),
		},
	}, nil
}

// dependenciesTool lists imports.
func dependenciesTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	file, err := decoded.string("file", true)
	if err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	_, parsed, err := w.parseFile(file)
	if err != nil {
		return nil, err
	}
	imports := make([]map[string]any, 0)
	for _, node := range parsed.Tree.Nodes {
		if declaration, ok := node.(*syntax.ImportDecl); ok {
			imports = append(imports, map[string]any{
				"name": identName(declaration.Name),
				"path": declaration.Path,
			})
		}
	}
	return &toolResult{
		Text: fmt.Sprintf("%d imports", len(imports)),
		Structured: map[string]any{
			"revision": w.revision(),
			"file":     filepath.ToSlash(file),
			"imports":  imports,
		},
	}, nil
}

// referencesTool finds symbol occurrences.
func referencesTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	symbol, err := decoded.string("symbol", true)
	if err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	refs := w.references(symbol)
	return &toolResult{
		Text: fmt.Sprintf("%d references to %s", len(refs), symbol),
		Structured: map[string]any{
			"revision":   w.revision(),
			"symbol":     symbol,
			"references": refs,
		},
	}, nil
}

// renderTool previews a static template.
func renderTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	name, err := decoded.string("template", true)
	if err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	file, template := findTemplateNode(w, name)
	if template == nil {
		if _, ok := w.findEntry(name); ok {
			return nil, &toolError{Code: "RENDER_UNSUPPORTED", Message: "component " + name + " needs slot fills"}
		}
		return nil, &toolError{Code: "NOT_FOUND", Message: "unknown template " + name}
	}
	html, err := renderStatic(file)
	if err != nil {
		return nil, err
	}
	return &toolResult{
		Text: "rendered " + name,
		Structured: map[string]any{
			"revision": w.revision(),
			"template": name,
			"html":     html,
		},
	}, nil
}

// previewTool previews replacing a whole file.
func previewTool(s *Server, args json.RawMessage) (*toolResult, error) {
	return diffAgainst(s, args, "preview")
}

// diffTool returns a diff against proposed text.
func diffTool(s *Server, args json.RawMessage) (*toolResult, error) {
	return diffAgainst(s, args, "diff")
}

// diffAgainst implements preview and diff.
func diffAgainst(s *Server, args json.RawMessage, _ string) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	file, err := decoded.string("file", true)
	if err != nil {
		return nil, err
	}
	proposed, err := decoded.string("text", true)
	if err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	_, current, err := w.read(file)
	if err != nil {
		return nil, err
	}
	diff := unifiedDiff(current, proposed, filepath.ToSlash(file))
	return &toolResult{
		Text: "diff for " + file,
		Structured: map[string]any{
			"revision": w.revision(),
			"file":     filepath.ToSlash(file),
			"applied":  false,
			"diff":     diff,
		},
	}, nil
}

// testTool runs the provisional @test blocks.
func testTool(s *Server, args json.RawMessage) (*toolResult, error) {
	if _, err := decodeArguments(args); err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	if len(findTestFiles(w.root)) == 0 {
		return &toolResult{
			Text: "no @test blocks",
			Structured: map[string]any{
				"revision": w.revision(),
				"tests":    []any{},
				"note":     "no @test blocks",
			},
		}, nil
	}
	results, runErr := testdsl.Run(libretto.Config{
		Workspace: libretto.Workspace{Dir: w.root, ModulePath: w.module},
		Entry:     ".",
	})
	if runErr != nil {
		return nil, &toolError{Code: "TEST_FAILED", Message: runErr.Error()}
	}
	tests := make([]map[string]any, 0, len(results))
	for _, result := range results {
		tests = append(tests, map[string]any{
			"name":   result.Name,
			"status": result.Status,
			"output": result.Output,
		})
	}
	return &toolResult{
		Text: fmt.Sprintf("%d @test blocks", len(tests)),
		Structured: map[string]any{
			"revision": w.revision(),
			"tests":    tests,
		},
	}, nil
}

// accessibilityTool runs the static checks.
func accessibilityTool(s *Server, args json.RawMessage) (*toolResult, error) {
	decoded, err := decodeArguments(args)
	if err != nil {
		return nil, err
	}
	file, err := decoded.string("file", false)
	if err != nil {
		return nil, err
	}
	w, err := s.load()
	if err != nil {
		return nil, err
	}
	var only string
	if file != "" {
		abs, pathErr := w.path(file)
		if pathErr != nil {
			return nil, pathErr
		}
		only = abs
	}
	findings := make([]map[string]any, 0)
	for _, parsed := range w.files {
		if only != "" && parsed.Path != only {
			continue
		}
		findings = append(findings, auditFile(parsed, w.root)...)
	}
	return &toolResult{
		Text: fmt.Sprintf("%d accessibility findings", len(findings)),
		Structured: map[string]any{
			"revision": w.revision(),
			"findings": findings,
		},
	}, nil
}

// entryStructured flattens one catalog entry and adds the revision.
func entryStructured(entry catalogEntry, revision string) map[string]any {
	return map[string]any{
		"revision":  revision,
		"name":      entry.Name,
		"kind":      entry.Kind,
		"signature": entry.Signature,
		"doc":       entry.Doc,
		"file":      entry.File,
		"line":      entry.Line,
		"props":     entry.Props,
		"slots":     entry.Slots,
	}
}

// findTemplateNode finds a template declaration by name.
func findTemplateNode(w *workspace, name string) (*syntax.File, *syntax.Template) {
	for _, file := range w.files {
		if file.Template != nil && identName(file.Template.Name) == name {
			return file, file.Template
		}
	}
	return nil, nil
}

// findTestFiles lists *_test.lbt under the root.
func findTestFiles(root string) []string {
	var paths []string
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // skip an entry the walk could not read
		}
		if entry.IsDir() {
			if path == root {
				return nil
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "bin" || name == "dist" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(entry.Name(), "_test.lbt") {
			paths = append(paths, path)
		}
		return nil
	})
	sort.Strings(paths)
	return paths
}

// auditFile runs the static accessibility checks over one parsed file.
func auditFile(file *syntax.File, root string) []map[string]any {
	findings := make([]map[string]any, 0)
	add := func(node syntax.Node, code, message string) {
		findings = append(findings, map[string]any{
			"code":    code,
			"message": message,
			"file":    relPath(root, file.Path),
			"line":    node.Span().Start.Line,
		})
	}
	var walk func([]syntax.Node)
	walk = func(nodes []syntax.Node) {
		for _, node := range nodes {
			switch n := node.(type) {
			case *syntax.Element:
				switch n.Name {
				case "img":
					if literalAttr(n, "alt") == "" {
						add(n, "IMG_ALT", "img needs an alt attribute")
					}
				case "input":
					if strings.ToLower(literalAttr(n, "type")) != "hidden" &&
						literalAttr(n, "aria-label") == "" && literalAttr(n, "aria-labelledby") == "" {
						add(n, "INPUT_LABEL", "input needs an accessible name")
					}
				case "button":
					if strings.TrimSpace(elementText(n)) == "" {
						add(n, "BUTTON_LABEL", "button needs text")
					}
				case "a":
					if strings.TrimSpace(elementText(n)) == "" && literalAttr(n, "aria-label") == "" {
						add(n, "LINK_TEXT", "a needs text or an aria-label")
					}
				}
				walk(n.Body)
			case *syntax.If:
				walk(n.Then)
				walk(n.Else)
			case *syntax.For:
				walk(n.Body)
				walk(n.Empty)
			case *syntax.Render:
				walk(n.Body)
			case *syntax.SlotFill:
				walk(n.Body)
			}
		}
	}
	walk(file.Tree.Nodes)
	return findings
}

// literalAttr returns a static attribute value, or an empty string.
func literalAttr(element *syntax.Element, name string) string {
	for _, attr := range element.Attrs {
		if attr.Name != name {
			continue
		}
		if literal, ok := attr.Value.(*syntax.Literal); ok {
			return literal.Value
		}
	}
	return ""
}

// elementText concatenates the static text under an element.
func elementText(element *syntax.Element) string {
	var out strings.Builder
	var walk func([]syntax.Node)
	walk = func(nodes []syntax.Node) {
		for _, node := range nodes {
			switch n := node.(type) {
			case *syntax.Text:
				out.WriteString(n.Value)
			case *syntax.Element:
				walk(n.Body)
			case *syntax.If:
				walk(n.Then)
				walk(n.Else)
			case *syntax.For:
				walk(n.Body)
				walk(n.Empty)
			}
		}
	}
	walk(element.Body)
	return out.String()
}

// object builds an object input schema.
func object(properties map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{}
	}
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}

// stringProp builds a string property.
func stringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// boolProp builds a boolean property.
func boolProp(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

// objectProp builds an object property.
func objectProp(description string) map[string]any {
	return map[string]any{"type": "object", "description": description}
}
