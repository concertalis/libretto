package check

// scope is one lexical scope. Each nested block gets its own, and a name
// resolves through the parents, so a loop binding cannot escape its loop.
type scope struct {
	parent *scope
	names  map[string]binding
}

// binding is one name in a scope. A typeOnly binding is an imported symbol that
// may appear in a type expression but not as a value.
type binding struct {
	typ      Type
	typeOnly bool
}

func newScope(parent *scope) *scope {
	return &scope{parent: parent, names: map[string]binding{}}
}

// declare adds a name to this scope. A name that already exists here is
// replaced; the caller decides whether that is legal.
func (s *scope) declare(name string, b binding) {
	if name == "" {
		return
	}
	s.names[name] = b
}

// lookup resolves a name through the enclosing scopes.
func (s *scope) lookup(name string) (binding, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if b, ok := cur.names[name]; ok {
			return b, true
		}
	}
	return binding{}, false
}
