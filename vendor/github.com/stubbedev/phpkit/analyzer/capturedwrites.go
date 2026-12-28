package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// capturedWrite is a property of a captured variable that a closure writes. One
// without a name is written through a name that is not known. One that is written
// within stays an array.
type capturedWrite struct {
	variable string
	property string
	within   bool
}

func (c capturedWrite) reaches(rest string) bool {
	name, _, ok := splitMember(rest)
	return ok && (c.property == token.TextNone || c.property == name)
}

// capturedWritten forgets what the closures of the function write of the objects
// they capture, since a callback that runs may be any of them.
func (a *Analyzer) capturedWritten(s *scope) {
	a.capturedReplaced(s)
	if !slices.ContainsFunc(s.vars, showsProperties) {
		return
	}
	for _, write := range a.capturedWrites() {
		var written valued
		if write.within {
			written = certain(a.arena.MixedArray(types.MaybeEmpty))
		}
		s.writeObject(write.variable, write.reaches, written)
	}
}

// showsProperties tells whether a variable holds what a property is known to be.
func showsProperties(v variable) bool {
	return v.path && readsMember(v.name) || holdsCastShape(v.valued)
}

func (a *Analyzer) capturedWrites() []capturedWrite {
	if a.fn.capturedKnown {
		return a.fn.captured
	}
	a.fn.capturedKnown = true
	codex.WalkOwnCode(a.functionRoot(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindFunctionDecl:
			return false
		case ast.KindClosure:
			c := ast.Narrow[ast.Closure](n)
			for _, use := range c.Uses().All() {
				if use.ByRef() {
					a.fn.capturedByReference = append(a.fn.capturedByReference, ast.VariableName(a.src.Text, use.Var()))
				}
			}
			a.writesWithin(c.Body().Node(), func(variable string) bool { return a.capturedBy(c, variable) })
			return false
		case ast.KindArrowFunction:
			f := ast.Narrow[ast.ArrowFunction](n)
			a.writesWithin(f.Body().Node(), func(variable string) bool { return !a.takes(f.Params(), variable) })
			return false
		}
		return true
	})
	return a.fn.captured
}

func (a *Analyzer) capturedBy(c ast.Closure, variable string) bool {
	for _, use := range c.Uses().All() {
		if ast.VariableName(a.src.Text, use.Var()) == variable {
			return true
		}
	}
	return false
}

func (a *Analyzer) takes(params ast.Nodes[ast.Param], variable string) bool {
	for _, p := range params.All() {
		if ast.VariableName(a.src.Text, p.Var()) == variable {
			return true
		}
	}
	return false
}

func (a *Analyzer) writesWithin(body ast.Node, captured func(variable string) bool) {
	ast.Walk(body, func(n ast.Node) bool {
		codex.WriteTargets(n, func(target ast.Expr) {
			write, ok := a.propertyWritten(target)
			if ok && captured(write.variable) && !slices.Contains(a.fn.captured, write) {
				a.fn.captured = append(a.fn.captured, write)
			}
		})
		return true
	})
}

func (a *Analyzer) propertyWritten(target ast.Expr) (write capturedWrite, ok bool) {
	for {
		switch target.Kind() {
		case ast.KindArrayDimFetch:
			target, write.within = ast.Narrow[ast.ArrayDimFetch](target).Array(), true
		case ast.KindPropertyFetch:
			fetch := ast.Narrow[ast.PropertyFetch](target)
			write.property, _ = codex.MemberName(fetch.Name(), a.src.Text)
			write.within = write.within && !ok
			target, ok = fetch.Object(), true
		case ast.KindVariable:
			write.variable = ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](target))
			return write, ok && write.variable != token.TextThis
		default:
			return capturedWrite{}, false
		}
	}
}

// outdateProperty adds what is written to what an (object) cast shows of the
// property that is written.
func (s *scope) outdateProperty(key, property string, written valued) {
	if i := s.find(key); i >= 0 && holdsCastShape(s.vars[i].valued) {
		s.outdate(key, func(rest string) bool { return rest == pathSeparator+property }, written)
	}
}

// outdate adds what is written to what an (object) cast shows of the properties
// that are written.
func (s *scope) outdate(key string, names func(rest string) bool, written valued) {
	i := s.find(key)
	if i < 0 {
		return
	}
	held := &s.vars[i]
	if !holdsCastShape(held.valued) {
		return
	}
	s.unlink(key)
	held.links = noLinks
	if held.certain() && written.certain() {
		held.valued = certain(s.outdated(held.typ, names, written.typ))
		return
	}
	held.valued = normalized(s.outdated(held.typ, names, written.typ), s.outdated(held.native, names, written.native))
}

func (s *scope) outdated(t types.Type, names func(rest string) bool, written types.Type) types.Type {
	if written.IsNil() {
		written = s.arena.Mixed(types.MixedAny)
	}
	outdated := func(part types.Type) (types.Type, bool) {
		if part.Kind() != types.KindObjectShape {
			return types.Type{}, false
		}
		return s.arena.MapProperties(part, func(name string, held types.Type) types.Type {
			if !names(s.arena.Text(pathSeparator, name)) {
				return held
			}
			return s.arena.Union(held, written)
		}), true
	}
	return s.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !castShape(atom) {
			return atom, true
		}
		return s.arena.Map(atom, outdated), true
	})
}

func holdsCastShape(held valued) bool {
	return slices.ContainsFunc([]types.Type{held.typ, held.native}, func(t types.Type) bool {
		for i := range t.NumAtoms() {
			if castShape(t.Atom(i)) {
				return true
			}
		}
		return false
	})
}

func castShape(t types.Type) bool {
	return isIntersection(t) && anyPart(t, func(part types.Type) bool { return part.Kind() == types.KindObjectShape }) &&
		anyPart(t, func(part types.Type) bool {
			return part.Kind() == types.KindNamed && part.Class() == token.TextStdClass
		})
}
