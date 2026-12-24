// Package check resolves the names, props, slots and types a template uses.
//
// Resolution is static. The checker walks every branch of the template it is
// given, so a misspelled field in a branch that will never run at render time
// still fails the build. Go types enter through go/packages and go/types and
// leave through the small template type surface in this package.
package check

import (
	"go/types"
	"os"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/concertalis/libretto/diag"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// Options names the module whose types resolve identifiers in a template.
type Options struct {
	Helpers       map[string]Signature
	WorkspaceRoot string
	ModulePath    string
	GoVersion     string
}

// SymbolKind says what a symbol is.
type SymbolKind uint8

// The four symbol kinds.
const (
	TemplateSymbol SymbolKind = iota + 1
	ComponentSymbol
	SlotSymbol
	ParamSymbol
)

// String names the kind for diagnostics and tests.
func (k SymbolKind) String() string {
	switch k {
	case TemplateSymbol:
		return "template"
	case ComponentSymbol:
		return "component"
	case SlotSymbol:
		return "slot"
	case ParamSymbol:
		return "param"
	default:
		return "symbol"
	}
}

// Symbol is one declared name a tool can describe. Symbols holds the
// module-level names (templates and components) plus their members under a
// qualified key such as "Card.title"; loop bindings are lexical and live only
// in the checker's scopes.
type Symbol struct {
	Type Type
	Name string
	Doc  string
	Span source.Span
	Kind SymbolKind
}

// Info answers the questions a tool asks: what is the type of this expression,
// and what does this name mean.
type Info struct {
	Types   map[syntax.Node]Type
	Symbols map[string]Symbol
	// ModulePath is the Go module the files resolved against. The generator
	// needs it to turn a module-relative @import path into a Go import path.
	ModulePath string
	// WorkspaceRoot is the module root the files resolved against. The
	// generator uses it to make source paths portable in generated output,
	// while diagnostics and symbol spans keep the full source path.
	WorkspaceRoot string
}

// Resolve type-checks the given files as one template package. It never panics
// and never fails wholly: every problem is a diagnostic, and Info is non-nil so
// a caller can use the partial analysis.
func Resolve(files []*syntax.File, opts Options) (*Info, diag.List) {
	c := &checker{
		info:    &Info{Types: map[syntax.Node]Type{}, Symbols: map[string]Symbol{}, ModulePath: opts.ModulePath, WorkspaceRoot: opts.WorkspaceRoot},
		opts:    opts,
		files:   files,
		decls:   map[string]*decl{},
		imports: map[*syntax.File]map[string]imported{},
		loaded:  map[string]*types.Package{},
		tokens:  map[*syntax.File]map[source.Pos]syntax.Token{},
	}
	c.loadImports(files)
	c.collect(files)
	for _, f := range files {
		c.checkFile(f)
	}
	return c.info, c.diags
}

// checker holds one resolution run.
type checker struct {
	opts    Options
	info    *Info
	decls   map[string]*decl
	imports map[*syntax.File]map[string]imported
	loaded  map[string]*types.Package
	tokens  map[*syntax.File]map[source.Pos]syntax.Token
	file    *syntax.File
	diags   diag.List
	files   []*syntax.File
}

// imported is one symbol an @import brought into a file's scope.
type imported struct {
	typ  Type
	name string
}

// decl is one template or component declaration, with the types its header
// declares already resolved.
type decl struct {
	file   *syntax.File
	tmpl   *syntax.Template
	comp   *syntax.Component
	name   string
	doc    string
	params []*field
	slots  []*slotField
	span   source.Span
	kind   SymbolKind
}

// field is one resolved parameter or prop.
type field struct {
	name string
	typ  Type
	def  Type // nil when the parameter or prop has no default
	span source.Span
}

// slotField is one resolved slot declaration.
type slotField struct {
	name     string
	typ      Type
	span     source.Span
	required bool
}

// report appends one diagnostic.
func (c *checker) report(code diag.Code, span source.Span, msg string) {
	c.diags = append(c.diags, diag.Diagnostic{
		Message:  msg,
		Code:     code,
		Span:     span,
		Severity: diag.Error,
	})
}

// warn appends one warning.
func (c *checker) warn(code diag.Code, span source.Span, msg string) {
	c.diags = append(c.diags, diag.Diagnostic{
		Message:  msg,
		Code:     code,
		Span:     span,
		Severity: diag.Warning,
	})
}

// loadImports resolves every @import in every file into a Go type. Imports are
// file-local, so the result is keyed by file. A failure is a diagnostic at the
// import, never an environment error, because Resolve's contract has no error
// return.
func (c *checker) loadImports(files []*syntax.File) {
	byPath := map[string][]importRef{}
	for _, f := range files {
		c.imports[f] = map[string]imported{}
		if f == nil || f.Tree == nil {
			continue
		}
		for _, node := range f.Tree.Nodes {
			imp, ok := node.(*syntax.ImportDecl)
			if !ok || imp == nil || imp.Name == nil {
				continue
			}
			path := c.packagePath(imp.Path)
			byPath[path] = append(byPath[path], importRef{file: f, decl: imp})
		}
	}
	if len(byPath) == 0 {
		return
	}
	if c.opts.WorkspaceRoot == "" || c.opts.ModulePath == "" {
		for _, refs := range byPath {
			for _, ref := range refs {
				c.report("LB2014", ref.decl.Span(), "import "+ref.decl.Path+"."+ref.decl.Name.Name+" needs a workspace root and module path")
			}
		}
		return
	}

	patterns := make([]string, 0, len(byPath))
	for path := range byPath {
		patterns = append(patterns, path)
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedTypes | packages.NeedImports | packages.NeedDeps,
		Dir:  c.opts.WorkspaceRoot,
		Env:  append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off"),
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		for _, refs := range byPath {
			for _, ref := range refs {
				c.report("LB2014", ref.decl.Span(), "cannot load "+ref.decl.Path+": "+err.Error())
			}
		}
		return
	}
	loaded := map[string]*packages.Package{}
	for _, pkg := range pkgs {
		loaded[pkg.PkgPath] = pkg
	}
	for path, refs := range byPath {
		pkg := loaded[path]
		if pkg == nil || pkg.Types == nil {
			for _, ref := range refs {
				c.report("LB2014", ref.decl.Span(), "package "+path+" was not found in the workspace")
			}
			continue
		}
		if len(pkg.Errors) > 0 {
			for _, ref := range refs {
				c.report("LB2014", ref.decl.Span(), "package "+path+": "+pkg.Errors[0].Msg)
			}
			continue
		}
		c.loaded[path] = pkg.Types
		for _, ref := range refs {
			c.bindImport(ref)
		}
	}
}

// importRef ties one import declaration to its file.
type importRef struct {
	file *syntax.File
	decl *syntax.ImportDecl
}

// packagePath joins the module path and the dotted import path the parser kept.
func (c *checker) packagePath(path string) string {
	if path == "" {
		return c.opts.ModulePath
	}
	if c.opts.ModulePath == "" {
		return path
	}
	return strings.TrimSuffix(c.opts.ModulePath, "/") + "/" + path
}

// bindImport looks one symbol up in the loaded package and binds it to the
// file's scope. Only a type name is importable: a value or a function has no
// template meaning yet.
func (c *checker) bindImport(ref importRef) {
	pkg := c.loaded[c.packagePath(ref.decl.Path)]
	if pkg == nil {
		return
	}
	obj := pkg.Scope().Lookup(ref.decl.Name.Name)
	if obj == nil {
		c.report("LB2014", ref.decl.Span(), "package "+pkg.Path()+" has no symbol "+ref.decl.Name.Name)
		return
	}
	typeName, ok := obj.(*types.TypeName)
	if !ok {
		c.report("LB2014", ref.decl.Span(), pkg.Path()+"."+ref.decl.Name.Name+" is not a type")
		return
	}
	typ, ok := templateType(typeName.Type())
	if !ok {
		c.report("LB2014", ref.decl.Span(), pkg.Path()+"."+ref.decl.Name.Name+" is not a type a template can use")
		return
	}
	c.imports[ref.file][ref.decl.Name.Name] = imported{name: ref.decl.Name.Name, typ: typ}
}

// collect registers every template and component, resolves its header types and
// records the module-level symbol table.
func (c *checker) collect(files []*syntax.File) {
	for _, f := range files {
		switch {
		case f.Template != nil:
			c.collectTemplate(f)
		case f.Component != nil:
			c.collectComponent(f)
		}
	}
}

func (c *checker) collectTemplate(f *syntax.File) {
	t := f.Template
	if t == nil {
		return
	}
	name := identName(t.Name)
	if name == "" {
		return
	}
	if prev, ok := c.decls[name]; ok {
		c.report("LB2013", t.Name.Span(), "template "+name+" is already declared at "+prev.span.String())
		return
	}
	d := &decl{
		name: name,
		file: f,
		kind: TemplateSymbol,
		span: t.Span(),
		tmpl: t,
		doc:  docFor(f, t.Span()),
	}
	c.file = f
	d.params = c.resolveFields(t.Params, f)
	c.decls[name] = d
	c.info.Symbols[name] = Symbol{Name: name, Kind: TemplateSymbol, Type: signatureOf(d.params), Span: d.span, Doc: d.doc}
	c.recordMembers(d)
}

func (c *checker) collectComponent(f *syntax.File) {
	comp := f.Component
	if comp == nil {
		return
	}
	name := identName(comp.Name)
	if name == "" {
		return
	}
	if prev, ok := c.decls[name]; ok {
		c.report("LB2013", comp.Name.Span(), "component "+name+" is already declared at "+prev.span.String())
		return
	}
	d := &decl{
		name: name,
		file: f,
		kind: ComponentSymbol,
		span: comp.Span(),
		comp: comp,
		doc:  docFor(f, comp.Span()),
	}
	c.file = f
	d.params = c.resolveFields(comp.Props, f)
	for _, slot := range comp.Slots {
		c.resolveSlot(d, slot)
	}
	c.decls[name] = d
	c.info.Symbols[name] = Symbol{Name: name, Kind: ComponentSymbol, Type: signatureOf(d.params), Span: d.span, Doc: d.doc}
	c.recordMembers(d)
}

// recordMembers adds params and slots under their owner-qualified name, so two
// declarations with a same-named member do not collide in a name-keyed table.
func (c *checker) recordMembers(d *decl) {
	for _, p := range d.params {
		key := d.name + "." + p.name
		c.info.Symbols[key] = Symbol{Name: p.name, Kind: ParamSymbol, Type: p.typ, Span: p.span}
	}
	for _, s := range d.slots {
		key := d.name + "." + s.name
		c.info.Symbols[key] = Symbol{Name: s.name, Kind: SlotSymbol, Type: s.typ, Span: s.span}
	}
}

// resolveFields resolves a parameter or prop list in the declaration file's
// import scope.
func (c *checker) resolveFields(params []*syntax.Param, f *syntax.File) []*field {
	fields := make([]*field, 0, len(params))
	for _, p := range params {
		if p == nil {
			continue
		}
		name := identName(p.Name)
		typ := c.typeExpr(p.Type, f, p.Span())
		if p.Default != nil {
			def := c.valueExpr(p.Default, fileScope(c, f))
			if !c.assignableValue(def, typ, p.Default) {
				c.report("LB2002", exprSpan(p.Default, p.Span()), "default for "+name+" is "+def.String()+", want "+typ.String())
			}
			fields = append(fields, &field{name: name, typ: typ, def: def, span: p.Span()})
			continue
		}
		fields = append(fields, &field{name: name, typ: typ, span: p.Span()})
	}
	return fields
}

// resolveSlot resolves one slot declaration.
func (c *checker) resolveSlot(d *decl, s *syntax.Slot) {
	if s == nil {
		return
	}
	name := identName(s.Name)
	typ := c.typeExpr(s.Type, d.file, s.Span())
	if !assignable(typ, htmlType) {
		c.report("LB2002", exprSpan(s.Type, s.Span()), "slot "+d.name+"."+name+" must be HTML, not "+typ.String())
	}
	d.slots = append(d.slots, &slotField{name: name, typ: typ, span: s.Span(), required: s.Required})
}

// signatureOf renders a parameter list as a callable signature.
func signatureOf(fields []*field) Signature {
	sig := Signature{Params: make([]Type, len(fields))}
	for i, f := range fields {
		sig.Params[i] = f.typ
	}
	return sig
}

// checkFile checks one file's declaration body.
func (c *checker) checkFile(f *syntax.File) {
	c.file = f
	c.tokens[f] = tokenIndex(f)
	sc := fileScope(c, f)
	switch {
	case f.Template != nil:
		d := c.decls[identName(f.Template.Name)]
		if d == nil {
			return
		}
		c.body(f.Template.Body, paramsScope(sc, d))
	case f.Component != nil:
		d := c.decls[identName(f.Component.Name)]
		if d == nil {
			return
		}
		c.body(f.Component.Body, paramsScope(sc, d))
	}
}

// fileScope is a scope holding only the file's imported type names.
func fileScope(c *checker, f *syntax.File) *scope {
	sc := newScope(nil)
	for name, imp := range c.imports[f] {
		sc.declare(name, binding{typ: imp.typ, typeOnly: true})
	}
	return sc
}

// paramsScope extends a file scope with a declaration's params and slots.
func paramsScope(parent *scope, d *decl) *scope {
	sc := newScope(parent)
	for _, p := range d.params {
		sc.declare(p.name, binding{typ: p.typ})
	}
	for _, s := range d.slots {
		typ := s.typ
		if !s.required {
			if t, ok := typ.(Trusted); ok {
				typ = Optional{Elem: t}
			}
		}
		sc.declare(s.name, binding{typ: typ})
	}
	return sc
}

// tokenIndex maps a token's start position to the token, so a literal can ask
// the concrete syntax what kind of literal it is.
func tokenIndex(f *syntax.File) map[source.Pos]syntax.Token {
	if f.Tree == nil {
		return nil
	}
	idx := make(map[source.Pos]syntax.Token, len(f.Tree.Tokens))
	for _, tok := range f.Tree.Tokens {
		idx[tok.Span.Start] = tok
	}
	return idx
}

// identName reports an identifier's text, tolerating a missing name.
func identName(id *syntax.Ident) string {
	if id == nil {
		return ""
	}
	return id.Name
}

// docFor finds the comment immediately above a declaration. A blank line breaks
// the attachment, which matches RFC 0001 §2.4.
func docFor(f *syntax.File, span source.Span) string {
	if f.Tree == nil {
		return ""
	}
	var doc string
	for _, comment := range f.Tree.Comments {
		if comment.Span.End.Line == span.Start.Line-1 {
			doc = comment.Text
		}
	}
	if doc == "" {
		return ""
	}
	doc = strings.TrimPrefix(doc, "{{!--")
	doc = strings.TrimPrefix(doc, "{{!")
	doc = strings.TrimSuffix(doc, "--}}")
	doc = strings.TrimSuffix(doc, "}}")
	return strings.TrimSpace(doc)
}
