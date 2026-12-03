// Package descriptor emits the versioned descriptor document the intelligence
// engine ingests without running a constructor or a render function.
//
// The document is a snapshot of one template package: a node for every
// template, component and slot, and a renders edge for every component a
// declaration renders. Node kinds and edge kinds are the literal strings from
// the intelligence vocabulary (template, component, slot, renders); IDs and
// source spans use the shared contracts wire form (namespace/name and the
// five-field span). Nothing here imports `contracts` or `intelligence`: the
// dependency budget keeps those out of the module, and a golden file pins the
// wire form instead.
package descriptor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/concertalis/libretto"
	"github.com/concertalis/libretto/check"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// Version is the descriptor schema version, in the contracts major.minor.patch
// form. It is independent of the module version.
const Version = "1.0.0"

// NodeKind is one intelligence node kind. The values are the literal strings
// the intelligence graph defines, not new names.
type NodeKind string

// The three node kinds Libretto emits.
const (
	NodeTemplate  NodeKind = "template"
	NodeComponent NodeKind = "component"
	NodeSlot      NodeKind = "slot"
)

// EdgeKind is one intelligence edge kind.
type EdgeKind string

// The descriptor edge vocabulary from ADR 0001 section 14. v0.1.0 emits
// renders only, because its two endpoints are both nodes in this document; the
// other three name endpoints another producer supplies.
const (
	EdgeIncludes   EdgeKind = "includes"
	EdgeAccepts    EdgeKind = "accepts"
	EdgeRenders    EdgeKind = "renders"
	EdgeReferences EdgeKind = "references"
)

// Confidence is the intelligence evidence category. A descriptor is static
// analysis, so every value this package emits is VerifiedStatic.
type Confidence string

// The five confidence categories from the intelligence vocabulary.
const (
	VerifiedStatic  Confidence = "verified static"
	Declared        Confidence = "declared"
	ObservedRuntime Confidence = "observed runtime"
	Inferred        Confidence = "inferred"
	Unknown         Confidence = "unknown"
)

// SourceSpan is the contracts source-span wire form. Lines and columns are
// one-based and count bytes, matching source.Pos.
type SourceSpan struct {
	File        string `json:"file"`
	StartLine   uint32 `json:"start_line"`
	StartColumn uint32 `json:"start_column"`
	EndLine     uint32 `json:"end_line"`
	EndColumn   uint32 `json:"end_column"`
}

// Node is one template, component or slot descriptor.
type Node struct {
	SchemaVersion string     `json:"schema_version"`
	ID            string     `json:"id"`
	Kind          NodeKind   `json:"kind"`
	Name          string     `json:"name"`
	Module        string     `json:"module,omitempty"`
	ModuleVersion string     `json:"module_version"`
	Revision      string     `json:"revision"`
	Confidence    Confidence `json:"confidence"`
	Span          SourceSpan `json:"span"`
}

// Edge is one static relationship between two nodes in the document. Evidence
// is the file and line that produced it.
type Edge struct {
	From       string     `json:"from"`
	Kind       EdgeKind   `json:"kind"`
	To         string     `json:"to"`
	Confidence Confidence `json:"confidence"`
	Evidence   string     `json:"evidence"`
}

// Document is one package's descriptors. Nodes are ordered by kind then ID and
// edges by from, to and evidence, so two builds of the same sources marshal to
// the same bytes.
type Document struct {
	SchemaVersion string `json:"schema_version"`
	Nodes         []Node `json:"nodes"`
	Edges         []Edge `json:"edges"`
}

// Build turns parsed and resolved files into a descriptor document. It is pure
// and deterministic: it sorts its inputs, hashes the parsed trees for the
// revision, and never renders or executes a template. A nil info still builds
// nodes; it only leaves the module path empty.
func Build(files []*syntax.File, info *check.Info) Document {
	sorted := sortedFiles(files)
	doc := Document{SchemaVersion: Version}
	revision := sourceRevision(sorted)
	module := ""
	moduleVersion := libretto.Version
	if info != nil {
		module = info.ModulePath
	}

	ids := make(map[string]string, len(sorted))
	kinds := make(map[string]NodeKind, len(sorted))
	for _, file := range sorted {
		if file == nil {
			continue
		}
		switch {
		case file.Template != nil:
			name := file.Template.Name.Name
			id := nodeID(name)
			ids[name], kinds[name] = id, NodeTemplate
			doc.Nodes = append(doc.Nodes, newNode(id, NodeTemplate, name, file.Template.Span(), module, moduleVersion, revision))
		case file.Component != nil:
			name := file.Component.Name.Name
			id := nodeID(name)
			ids[name], kinds[name] = id, NodeComponent
			doc.Nodes = append(doc.Nodes, newNode(id, NodeComponent, name, file.Component.Span(), module, moduleVersion, revision))
			for _, slot := range file.Component.Slots {
				slotName := slot.Name.Name
				doc.Nodes = append(doc.Nodes, newNode(id+"."+strings.ToLower(slotName), NodeSlot, slotName, slot.Span(), module, moduleVersion, revision))
			}
		}
	}
	sort.SliceStable(doc.Nodes, func(i, j int) bool {
		if doc.Nodes[i].Kind != doc.Nodes[j].Kind {
			return doc.Nodes[i].Kind < doc.Nodes[j].Kind
		}
		return doc.Nodes[i].ID < doc.Nodes[j].ID
	})

	for _, file := range sorted {
		if file == nil {
			continue
		}
		var from string
		var body []syntax.Node
		switch {
		case file.Template != nil:
			from = ids[file.Template.Name.Name]
			body = file.Template.Body
		case file.Component != nil:
			from = ids[file.Component.Name.Name]
			body = file.Component.Body
		default:
			continue
		}
		walk(body, func(node syntax.Node) {
			render, ok := node.(*syntax.Render)
			if !ok {
				return
			}
			target, ok := targetName(render.Target)
			if !ok || kinds[target] != NodeComponent {
				return
			}
			doc.Edges = append(doc.Edges, Edge{
				From:       from,
				Kind:       EdgeRenders,
				To:         ids[target],
				Confidence: VerifiedStatic,
				Evidence:   fmt.Sprintf("%s:%d", file.Path, render.Span().Start.Line),
			})
		})
	}
	sort.SliceStable(doc.Edges, func(i, j int) bool {
		a, b := doc.Edges[i], doc.Edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Evidence < b.Evidence
	})
	doc.Edges = dedupeEdges(doc.Edges)
	return doc
}

// Marshal renders the document as indented JSON with one trailing newline. The
// output depends only on the document, so a golden file can pin it.
func Marshal(doc Document) ([]byte, error) {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("descriptor: marshal: %w", err)
	}
	return append(data, '\n'), nil
}

// Validate rejects a document that would not survive the intelligence
// vocabulary or the contracts identifier and span rules.
func (d Document) Validate() error {
	if d.SchemaVersion != Version {
		return fmt.Errorf("descriptor: schema_version %q, want %q", d.SchemaVersion, Version)
	}
	seen := make(map[string]struct{}, len(d.Nodes))
	for i, node := range d.Nodes {
		if err := node.validate(); err != nil {
			return fmt.Errorf("descriptor: node %d: %w", i, err)
		}
		if _, ok := seen[node.ID]; ok {
			return fmt.Errorf("descriptor: node %d: duplicate id %q", i, node.ID)
		}
		seen[node.ID] = struct{}{}
	}
	for i, edge := range d.Edges {
		if _, ok := seen[edge.From]; !ok {
			return fmt.Errorf("descriptor: edge %d: from %q is not a node", i, edge.From)
		}
		if _, ok := seen[edge.To]; !ok {
			return fmt.Errorf("descriptor: edge %d: to %q is not a node", i, edge.To)
		}
		if !edge.Kind.valid() {
			return fmt.Errorf("descriptor: edge %d: unknown kind %q", i, edge.Kind)
		}
		if !edge.Confidence.valid() {
			return fmt.Errorf("descriptor: edge %d: unknown confidence %q", i, edge.Confidence)
		}
		if strings.TrimSpace(edge.Evidence) == "" {
			return fmt.Errorf("descriptor: edge %d: empty evidence", i)
		}
	}
	return nil
}

// newNode is the one place a node field set is chosen.
func newNode(id string, kind NodeKind, name string, span source.Span, module, moduleVersion, revision string) Node {
	return Node{
		SchemaVersion: Version,
		ID:            id,
		Kind:          kind,
		Name:          name,
		Module:        module,
		ModuleVersion: moduleVersion,
		Revision:      revision,
		Confidence:    VerifiedStatic,
		Span:          sourceSpan(span),
	}
}

// nodeID is the contracts canonical form with the module namespace. Source
// names are case-sensitive, but a contracts name is lowercase, so the ID folds
// case while the descriptor's Name keeps the spelling.
func nodeID(name string) string {
	return "libretto/" + strings.ToLower(name)
}

// sourceSpan converts a byte-column source span to the contracts wire form.
func sourceSpan(span source.Span) SourceSpan {
	return SourceSpan{
		File:        span.File,
		StartLine:   uint32Pos(span.Start.Line),
		StartColumn: uint32Pos(span.Start.Column),
		EndLine:     uint32Pos(span.End.Line),
		EndColumn:   uint32Pos(span.End.Column),
	}
}

// uint32Pos clamps a source position to the contracts wire range.
func uint32Pos(v int) uint32 {
	if v <= 0 {
		return 0
	}
	if uint64(v) > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(v)
}

// sortedFiles copies and orders the inputs by path.
func sortedFiles(files []*syntax.File) []*syntax.File {
	sorted := make([]*syntax.File, len(files))
	copy(sorted, files)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i] == nil {
			return sorted[j] != nil
		}
		if sorted[j] == nil {
			return false
		}
		return sorted[i].Path < sorted[j].Path
	})
	return sorted
}

// sourceRevision hashes the file paths and their lossless trees.
func sourceRevision(files []*syntax.File) string {
	h := sha256.New()
	for _, file := range files {
		if file == nil {
			continue
		}
		h.Write([]byte(file.Path))
		h.Write([]byte{0})
		if file.Tree != nil {
			h.Write(file.Tree.Print())
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// targetName reads the declaration name from a render target when the target is
// a bare identifier call, which is how a component render parses.
func targetName(expr syntax.Expr) (string, bool) {
	call, ok := expr.(*syntax.Call)
	if !ok {
		return "", false
	}
	ident, ok := call.Fn.(*syntax.Ident)
	if !ok || ident.Name == "" {
		return "", false
	}
	return ident.Name, true
}

// walk visits every container node below body in source order.
func walk(body []syntax.Node, visit func(syntax.Node)) {
	for _, node := range body {
		if node == nil {
			continue
		}
		visit(node)
		switch n := node.(type) {
		case *syntax.Element:
			walk(n.Body, visit)
		case *syntax.If:
			walk(n.Then, visit)
			walk(n.Else, visit)
		case *syntax.For:
			walk(n.Body, visit)
			walk(n.Empty, visit)
		case *syntax.Render:
			walk(n.Body, visit)
		case *syntax.SlotFill:
			walk(n.Body, visit)
		}
	}
}

// dedupeEdges removes an adjacent duplicate left by two identical visits.
func dedupeEdges(edges []Edge) []Edge {
	out := edges[:0]
	for i, edge := range edges {
		if i > 0 && edge == edges[i-1] {
			continue
		}
		out = append(out, edge)
	}
	return out
}

// validate applies the contracts identifier, span and vocabulary rules.
func (n Node) validate() error {
	if n.SchemaVersion != Version {
		return fmt.Errorf("schema_version %q, want %q", n.SchemaVersion, Version)
	}
	if !validQualifiedID(n.ID) {
		return fmt.Errorf("id %q, want lowercase namespace/name", n.ID)
	}
	if !n.Kind.valid() {
		return fmt.Errorf("kind %q, want template, component or slot", n.Kind)
	}
	if strings.TrimSpace(n.Name) == "" {
		return fmt.Errorf("id %q has an empty name", n.ID)
	}
	if !n.Confidence.valid() {
		return fmt.Errorf("confidence %q is not a category", n.Confidence)
	}
	if n.Span.File == "" || n.Span.StartLine == 0 {
		return fmt.Errorf("id %q has no source span", n.ID)
	}
	if n.Span.EndLine != 0 && n.Span.EndLine < n.Span.StartLine {
		return fmt.Errorf("id %q span ends before it starts", n.ID)
	}
	return nil
}

// validQualifiedID matches the contracts canonical form.
func validQualifiedID(id string) bool {
	namespace, name, ok := strings.Cut(id, "/")
	return ok && validIDPart(namespace) && validIDPart(name)
}

// validIDPart matches [a-z0-9]([a-z0-9._-]*[a-z0-9])?, at most 128 bytes.
func validIDPart(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '.' || c == '-' || c == '_':
			if i == 0 || i == len(s)-1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// valid reports a node kind this package defines.
func (k NodeKind) valid() bool {
	return k == NodeTemplate || k == NodeComponent || k == NodeSlot
}

// valid reports an edge kind in the descriptor vocabulary.
func (k EdgeKind) valid() bool {
	return k == EdgeIncludes || k == EdgeAccepts || k == EdgeRenders || k == EdgeReferences
}

// valid reports one intelligence confidence category.
func (c Confidence) valid() bool {
	switch c {
	case VerifiedStatic, Declared, ObservedRuntime, Inferred, Unknown:
		return true
	default:
		return false
	}
}
