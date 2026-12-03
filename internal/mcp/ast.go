package mcp

import (
	"github.com/concertalis/libretto/syntax"
)

// astTree renders a parsed file as the generic tree template.ast returns.
func astTree(file *syntax.File) map[string]any {
	return map[string]any{
		"file":  file.Path,
		"nodes": nodesJSON(file.Tree.Nodes),
	}
}

// nodesJSON renders a node list.
func nodesJSON(nodes []syntax.Node) []map[string]any {
	out := make([]map[string]any, 0, len(nodes))
	for _, node := range nodes {
		out = append(out, nodeJSON(node))
	}
	return out
}

// nodeJSON renders one AST node with its span and children.
func nodeJSON(node syntax.Node) map[string]any {
	if node == nil {
		return nil
	}
	base := map[string]any{
		"kind":   node.Kind().String(),
		"line":   node.Span().Start.Line,
		"column": node.Span().Start.Column,
	}
	switch n := node.(type) {
	case *syntax.Template:
		base["name"] = identName(n.Name)
		base["params"] = paramsJSON(n.Params)
		base["body"] = nodesJSON(n.Body)
	case *syntax.Component:
		base["name"] = identName(n.Name)
		base["props"] = paramsJSON(n.Props)
		base["slots"] = slotsJSON(n.Slots)
		base["body"] = nodesJSON(n.Body)
	case *syntax.ImportDecl:
		base["name"] = identName(n.Name)
		base["path"] = n.Path
	case *syntax.Text:
		base["value"] = n.Value
	case *syntax.Element:
		base["name"] = n.Name
		attrs := make([]map[string]any, 0, len(n.Attrs))
		for _, attr := range n.Attrs {
			attrs = append(attrs, nodeJSON(attr))
		}
		base["attributes"] = attrs
		base["body"] = nodesJSON(n.Body)
	case *syntax.Attribute:
		base["name"] = n.Name
		base["value"] = exprJSON(n.Value)
	case *syntax.Interpolation:
		base["expression"] = exprJSON(n.Expr)
	case *syntax.If:
		base["condition"] = exprJSON(n.Cond)
		base["then"] = nodesJSON(n.Then)
		base["else"] = nodesJSON(n.Else)
	case *syntax.For:
		base["expression"] = exprJSON(n.Expr)
		base["bindings"] = identsJSON(n.Bindings)
		base["body"] = nodesJSON(n.Body)
		base["empty"] = nodesJSON(n.Empty)
	case *syntax.Render:
		base["target"] = exprJSON(n.Target)
		base["body"] = nodesJSON(n.Body)
	case *syntax.SlotFill:
		base["name"] = identName(n.Name)
		base["body"] = nodesJSON(n.Body)
	}
	return base
}

// exprJSON renders an expression.
func exprJSON(expr syntax.Expr) map[string]any {
	if expr == nil {
		return nil
	}
	base := map[string]any{
		"kind":   expr.Kind().String(),
		"line":   expr.Span().Start.Line,
		"column": expr.Span().Start.Column,
	}
	switch e := expr.(type) {
	case *syntax.Ident:
		base["name"] = e.Name
	case *syntax.Selector:
		base["name"] = e.Name
		base["receiver"] = exprJSON(e.Receiver)
	case *syntax.Literal:
		base["value"] = e.Value
	case *syntax.Call:
		base["fn"] = exprJSON(e.Fn)
		args := make([]map[string]any, 0, len(e.Args))
		for _, arg := range e.Args {
			item := map[string]any{"value": exprJSON(arg.Value)}
			if arg.Name != nil {
				item["name"] = arg.Name.Name
			}
			args = append(args, item)
		}
		base["args"] = args
	case *syntax.Concat:
		parts := make([]map[string]any, 0, len(e.Parts))
		for _, part := range e.Parts {
			parts = append(parts, exprJSON(part))
		}
		base["parts"] = parts
	case *syntax.Unary:
		base["op"] = e.Op
		base["x"] = exprJSON(e.X)
	case *syntax.Binary:
		base["op"] = e.Op
		base["x"] = exprJSON(e.X)
		base["y"] = exprJSON(e.Y)
	}
	return base
}

// paramsJSON renders a parameter list.
func paramsJSON(params []*syntax.Param) []map[string]any {
	out := make([]map[string]any, 0, len(params))
	for _, param := range params {
		item := map[string]any{
			"name": identName(param.Name),
			"type": exprJSON(param.Type),
		}
		if param.Default != nil {
			item["default"] = exprJSON(param.Default)
		}
		out = append(out, item)
	}
	return out
}

// slotsJSON renders a slot list.
func slotsJSON(slots []*syntax.Slot) []map[string]any {
	out := make([]map[string]any, 0, len(slots))
	for _, slot := range slots {
		out = append(out, map[string]any{
			"name":     identName(slot.Name),
			"type":     exprJSON(slot.Type),
			"required": slot.Required,
		})
	}
	return out
}

// identsJSON renders an identifier list.
func identsJSON(idents []*syntax.Ident) []string {
	out := make([]string, 0, len(idents))
	for _, ident := range idents {
		out = append(out, identName(ident))
	}
	return out
}

// identName reports an identifier's text.
func identName(ident *syntax.Ident) string {
	if ident == nil {
		return ""
	}
	return ident.Name
}
