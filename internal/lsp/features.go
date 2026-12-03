package lsp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/format"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// positionParams is the common textDocument/position shape.
type positionParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
}

// atPosition loads the document and analysis for a position request.
func (s *Server) atPosition(params json.RawMessage) (*document, *analysis, Position, error) {
	var decoded positionParams
	if err := json.Unmarshal(params, &decoded); err != nil {
		return nil, nil, Position{}, err
	}
	doc, err := s.document(decoded.TextDocument.URI)
	if err != nil {
		return nil, nil, Position{}, err
	}
	a, err := s.analyze(doc)
	if err != nil {
		return nil, nil, Position{}, err
	}
	return doc, a, decoded.Position, nil
}

// completion answers textDocument/completion.
func (s *Server) completion(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	doc, a, pos, err := s.atPosition(params)
	if err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	return writeResponse(w, id, completions(a, doc, pos))
}

// hover answers textDocument/hover.
func (s *Server) hover(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	doc, a, pos, err := s.atPosition(params)
	if err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	return writeResponse(w, id, hoverAt(a, doc, pos, s.markdownHover))
}

// definition answers textDocument/definition.
func (s *Server) definition(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	doc, a, pos, err := s.atPosition(params)
	if err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	return writeResponse(w, id, definitionAt(a, doc, pos))
}

// references answers textDocument/references.
func (s *Server) references(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	var decoded struct {
		positionParams
		Context struct {
			IncludeDeclaration bool `json:"includeDeclaration"`
		} `json:"context"`
	}
	if err := json.Unmarshal(params, &decoded); err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	doc, a, pos, err := s.atPosition(params)
	if err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	return writeResponse(w, id, referencesAt(a, doc, pos, decoded.Context.IncludeDeclaration))
}

// rename answers textDocument/rename.
func (s *Server) rename(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	var decoded struct {
		NewName string `json:"newName"`
		positionParams
	}
	if err := json.Unmarshal(params, &decoded); err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	doc, a, pos, err := s.atPosition(params)
	if err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	return writeResponse(w, id, renameAt(a, doc, pos, decoded.NewName))
}

// formatting answers textDocument/formatting.
func (s *Server) formatting(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	var decoded struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(params, &decoded); err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	doc, err := s.document(decoded.TextDocument.URI)
	if err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	return writeResponse(w, id, formatDocument(doc))
}

// codeAction answers textDocument/codeAction.
func (s *Server) codeAction(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	var decoded struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Range Range `json:"range"`
	}
	if err := json.Unmarshal(params, &decoded); err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	doc, err := s.document(decoded.TextDocument.URI)
	if err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	a, err := s.analyze(doc)
	if err != nil {
		return writeError(w, id, -32603, err.Error())
	}
	return writeResponse(w, id, codeActionsAt(a, doc, decoded.Range))
}

// completions collects top-level names, the enclosing declaration's params and
// the small keyword set.
func completions(a *analysis, doc *document, pos Position) []CompletionItem {
	file := a.fileFor(doc.Path)
	if file == nil {
		return []CompletionItem{}
	}
	offset := positionToByte(doc.Text, pos)
	declName, _ := enclosingDecl(file, doc.Text, offset)
	seen := map[string]bool{}
	items := make([]CompletionItem, 0, len(a.info.Symbols)+5)
	add := func(label, detail string, kind int) {
		if label == "" || seen[label] {
			return
		}
		seen[label] = true
		items = append(items, CompletionItem{Label: label, Detail: detail, Kind: kind})
	}
	for key, sym := range a.info.Symbols {
		if strings.Contains(key, ".") {
			continue
		}
		kind := 3
		if sym.Kind == check.ComponentSymbol {
			kind = 7
		}
		detail := ""
		if sym.Type != nil {
			detail = sym.Type.String()
		}
		add(sym.Name, detail, kind)
	}
	if declName != "" {
		prefix := declName + "."
		for key, sym := range a.info.Symbols {
			if len(key) > len(prefix) && key[:len(prefix)] == prefix && sym.Kind != check.SlotSymbol {
				detail := ""
				if sym.Type != nil {
					detail = sym.Type.String()
				}
				add(sym.Name, detail, 6)
			}
		}
	}
	for _, keyword := range []string{"if", "for", "render", "true", "false"} {
		add(keyword, "keyword", 14)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
	return items
}

// hoverAt answers hover for the identifier under the position.
func hoverAt(a *analysis, doc *document, pos Position, markdown bool) *Hover {
	file := a.fileFor(doc.Path)
	if file == nil {
		return nil
	}
	token, ok := identifierAt(file, doc.Text, pos)
	if !ok {
		return nil
	}
	declName, _ := enclosingDecl(file, doc.Text, positionToByte(doc.Text, pos))
	sym, ok := lookupSymbol(a, token.Text, declName)
	if !ok {
		return nil
	}
	detail := describeSymbol(sym)
	kind := "plaintext"
	value := detail
	if markdown {
		kind = "markdown"
		value = "```libretto\n" + detail + "\n```"
	}
	if sym.Doc != "" {
		value += "\n\n" + sym.Doc
	}
	rng, ok := spanRange(doc.Text, token.Span, doc.Path)
	hover := &Hover{Contents: MarkupContent{Kind: kind, Value: value}}
	if ok {
		hover.Range = &rng
	}
	return hover
}

// definitionAt points at the declaration of the identifier.
func definitionAt(a *analysis, doc *document, pos Position) any {
	file := a.fileFor(doc.Path)
	if file == nil {
		return nil
	}
	token, ok := identifierAt(file, doc.Text, pos)
	if !ok {
		return nil
	}
	declName, _ := enclosingDecl(file, doc.Text, positionToByte(doc.Text, pos))
	path, span, ok := declarationSpan(a, token.Text, declName)
	if !ok {
		return nil
	}
	rng, ok := rangeForSpan(doc, path, span)
	if !ok {
		return nil
	}
	return []Location{{URI: pathToURI(path), Range: rng}}
}

// referencesAt returns every token with the same name.
func referencesAt(a *analysis, doc *document, pos Position, includeDeclaration bool) any {
	file := a.fileFor(doc.Path)
	if file == nil {
		return []Location{}
	}
	offset := positionToByte(doc.Text, pos)
	token, ok := identifierAt(file, doc.Text, pos)
	if !ok {
		return []Location{}
	}
	declName, _ := enclosingDecl(file, doc.Text, offset)
	declPath, declSpan, hasDecl := declarationSpan(a, token.Text, declName)
	scopePath, scopeSpan, scoped := declScope(file, doc.Text, offset, token.Text)
	locations := make([]Location, 0)
	for _, parsed := range a.files {
		if scoped && parsed.Path != scopePath {
			continue
		}
		text, ok := textFor(doc, parsed.Path)
		if !ok {
			continue
		}
		for _, candidate := range parsed.Tree.Tokens {
			if candidate.Kind != syntax.TokenName || candidate.Text != token.Text {
				continue
			}
			if scoped && !spanContains(scopeSpan, candidate.Span) {
				continue
			}
			if !includeDeclaration && hasDecl && parsed.Path == declPath && sameSpan(candidate.Span, declSpan) {
				continue
			}
			rng, ok := spanRange(text, candidate.Span, parsed.Path)
			if !ok {
				continue
			}
			locations = append(locations, Location{URI: pathToURI(parsed.Path), Range: rng})
		}
	}
	return locations
}

// renameAt returns a workspace edit that renames every matching token.
func renameAt(a *analysis, doc *document, pos Position, newName string) any {
	file := a.fileFor(doc.Path)
	if file == nil || newName == "" {
		return nil
	}
	offset := positionToByte(doc.Text, pos)
	token, ok := identifierAt(file, doc.Text, pos)
	if !ok {
		return nil
	}
	scopePath, scopeSpan, scoped := declScope(file, doc.Text, offset, token.Text)
	changes := map[string][]TextEdit{}
	for _, parsed := range a.files {
		if scoped && parsed.Path != scopePath {
			continue
		}
		text, ok := textFor(doc, parsed.Path)
		if !ok {
			continue
		}
		for _, candidate := range parsed.Tree.Tokens {
			if candidate.Kind != syntax.TokenName || candidate.Text != token.Text {
				continue
			}
			if scoped && !spanContains(scopeSpan, candidate.Span) {
				continue
			}
			rng, ok := spanRange(text, candidate.Span, parsed.Path)
			if !ok {
				continue
			}
			uri := pathToURI(parsed.Path)
			changes[uri] = append(changes[uri], TextEdit{Range: rng, NewText: newName})
		}
	}
	if len(changes) == 0 {
		return nil
	}
	return WorkspaceEdit{Changes: changes}
}

// formatDocument returns one full-document edit when formatting changes
// anything.
func formatDocument(doc *document) []TextEdit {
	formatted, diags := format.Source([]byte(doc.Text))
	if diags.HasErrors() || bytes.Equal(formatted, []byte(doc.Text)) {
		return []TextEdit{}
	}
	return []TextEdit{{
		Range:   Range{Start: Position{}, End: endPosition(doc.Text)},
		NewText: string(formatted),
	}}
}

// codeActionsAt offers a quick fix for each unknown-name diagnostic overlapping
// the requested range.
func codeActionsAt(a *analysis, doc *document, requested Range) []CodeAction {
	actions := make([]CodeAction, 0)
	file := a.fileFor(doc.Path)
	for _, d := range diagnosticsFor(doc, a) {
		if !rangesOverlap(d.Range, requested) {
			continue
		}
		name := unknownName(d.Message)
		if name == "" {
			continue
		}
		replacement := "true"
		if file != nil {
			offset := positionToByte(doc.Text, d.Range.Start)
			_, firstParam := enclosingDecl(file, doc.Text, offset)
			if firstParam != "" {
				replacement = firstParam
			}
		}
		actions = append(actions, CodeAction{
			Title:       "Replace \"" + name + "\" with \"" + replacement + "\"",
			Kind:        "quickfix",
			Diagnostics: []Diagnostic{d},
			Edit: &WorkspaceEdit{Changes: map[string][]TextEdit{
				doc.URI: {{Range: d.Range, NewText: replacement}},
			}},
			IsPreferred: true,
		})
	}
	return actions
}

// resolveCodeAction echoes a code action; the quick fix is complete when it is
// offered, so a resolve round trip changes nothing.
func (s *Server) resolveCodeAction(id json.RawMessage, params json.RawMessage, w io.Writer) error {
	var action CodeAction
	if err := json.Unmarshal(params, &action); err != nil {
		return writeError(w, id, -32602, err.Error())
	}
	return writeResponse(w, id, action)
}

// identifierAt finds the name token under a position.
func identifierAt(file *syntax.File, text string, pos Position) (syntax.Token, bool) {
	offset := positionToByte(text, pos)
	for _, token := range file.Tree.Tokens {
		if token.Kind != syntax.TokenName {
			continue
		}
		start, end := spanByteOffsets(text, token.Span)
		if offset >= start && offset <= end {
			return token, true
		}
	}
	return syntax.Token{}, false
}

// enclosingDecl returns the declaration containing offset and its first param.
func enclosingDecl(file *syntax.File, text string, offset int) (name, firstParam string) {
	for _, node := range file.Tree.Nodes {
		switch decl := node.(type) {
		case *syntax.Template:
			start, end := spanByteOffsets(text, decl.Span())
			if offset >= start && offset <= end {
				name = identName(decl.Name)
				if len(decl.Params) > 0 {
					firstParam = identName(decl.Params[0].Name)
				}
				return name, firstParam
			}
		case *syntax.Component:
			start, end := spanByteOffsets(text, decl.Span())
			if offset >= start && offset <= end {
				name = identName(decl.Name)
				if len(decl.Props) > 0 {
					firstParam = identName(decl.Props[0].Name)
				}
				return name, firstParam
			}
		}
	}
	return "", ""
}

// lookupSymbol finds a top-level symbol or a member of the enclosing
// declaration.
func lookupSymbol(a *analysis, name, declName string) (check.Symbol, bool) {
	if declName != "" {
		if sym, ok := a.info.Symbols[declName+"."+name]; ok {
			return sym, true
		}
	}
	if sym, ok := a.info.Symbols[name]; ok {
		return sym, true
	}
	for _, key := range sortedSymbolKeys(a) {
		if sym := a.info.Symbols[key]; sym.Name == name {
			return sym, true
		}
	}
	return check.Symbol{}, false
}

// declarationSpan returns the name span of a top-level declaration or a member.
func declarationSpan(a *analysis, name, declName string) (string, source.Span, bool) {
	for _, file := range a.files {
		for _, node := range file.Tree.Nodes {
			switch decl := node.(type) {
			case *syntax.Template:
				if identName(decl.Name) == name {
					return file.Path, decl.Name.Span(), true
				}
				if identName(decl.Name) == declName {
					if param := findParam(decl.Params, name); param != nil {
						return file.Path, param.Name.Span(), true
					}
				}
			case *syntax.Component:
				if identName(decl.Name) == name {
					return file.Path, decl.Name.Span(), true
				}
				if identName(decl.Name) == declName {
					if param := findParam(decl.Props, name); param != nil {
						return file.Path, param.Name.Span(), true
					}
					for _, slot := range decl.Slots {
						if identName(slot.Name) == name {
							return file.Path, slot.Name.Span(), true
						}
					}
				}
			}
		}
	}
	return "", source.Span{}, false
}

// findParam finds a named parameter in a list.
func findParam(params []*syntax.Param, name string) *syntax.Param {
	for _, param := range params {
		if identName(param.Name) == name {
			return param
		}
	}
	return nil
}

// describeSymbol renders a hover body for one symbol.
func describeSymbol(sym check.Symbol) string {
	if sym.Type == nil {
		return sym.Name
	}
	switch sym.Kind {
	case check.TemplateSymbol:
		return "template " + sym.Name + sym.Type.String()
	case check.ComponentSymbol:
		return "component " + sym.Name + sym.Type.String()
	case check.SlotSymbol:
		return "slot " + sym.Name + ": " + sym.Type.String()
	default:
		return sym.Name + ": " + sym.Type.String()
	}
}

// rangeForSpan converts a span from any file to an LSP range.
func rangeForSpan(doc *document, path string, span source.Span) (Range, bool) {
	text, ok := textFor(doc, path)
	if !ok {
		return Range{}, false
	}
	return spanRange(text, span, path)
}

// textFor returns the buffer text for the open document or reads the file.
func textFor(doc *document, path string) (string, bool) {
	if path == doc.Path {
		return doc.Text, true
	}
	// #nosec G304 -- path is a template in the package the editor opened.
	content, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(content), true
}

// spanByteOffsets converts a source span to byte offsets in text.
func spanByteOffsets(text string, span source.Span) (int, int) {
	return byteColumnOffset(text, span.Start.Line, span.Start.Column),
		byteColumnOffset(text, span.End.Line, span.End.Column)
}

// sameSpan reports whether two spans are byte-identical.
func sameSpan(a, b source.Span) bool {
	return a.File == b.File && a.Start == b.Start && a.End == b.End
}

// declScope restricts a member rename or reference search to the declaration
// that owns it, so a common prop name in another template is left alone. A
// top-level declaration name is not scoped.
func declScope(file *syntax.File, text string, offset int, tokenText string) (string, source.Span, bool) {
	for _, node := range file.Tree.Nodes {
		switch decl := node.(type) {
		case *syntax.Template:
			start, end := spanByteOffsets(text, decl.Span())
			if offset >= start && offset <= end {
				return file.Path, decl.Span(), tokenText != identName(decl.Name)
			}
		case *syntax.Component:
			start, end := spanByteOffsets(text, decl.Span())
			if offset >= start && offset <= end {
				return file.Path, decl.Span(), tokenText != identName(decl.Name)
			}
		}
	}
	return "", source.Span{}, false
}

// spanContains reports whether inner is inside outer.
func spanContains(outer, inner source.Span) bool {
	return !sourcePosLess(inner.Start, outer.Start) && !sourcePosLess(outer.End, inner.End)
}

// sourcePosLess orders two source positions.
func sourcePosLess(a, b source.Pos) bool {
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Column < b.Column
}

// rangesOverlap reports whether two LSP ranges share a position.
func rangesOverlap(a, b Range) bool {
	return positionLess(a.Start, b.End) && positionLess(b.Start, a.End)
}

// positionLess orders two LSP positions.
func positionLess(a, b Position) bool {
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Character < b.Character
}

// unknownName extracts the name from an unknown-name diagnostic.
func unknownName(message string) string {
	for _, prefix := range []string{"unknown name ", "unknown type ", "unknown function "} {
		if rest, ok := strings.CutPrefix(message, prefix); ok {
			return rest
		}
	}
	return ""
}

// identName reports an identifier's text.
func identName(ident *syntax.Ident) string {
	if ident == nil {
		return ""
	}
	return ident.Name
}

// sortedSymbolKeys makes symbol iteration deterministic.
func sortedSymbolKeys(a *analysis) []string {
	keys := make([]string, 0, len(a.info.Symbols))
	for key := range a.info.Symbols {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
