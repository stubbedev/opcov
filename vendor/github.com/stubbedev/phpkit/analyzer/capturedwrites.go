package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// capturedWrite is a write to a property of an object that a closure captured, or a method that
// it calls on the object. One without either writes or calls what is not known.
type capturedWrite struct {
	variable string
	property string
	method   string
	within   bool
}

func (c capturedWrite) reaches(rest string) bool {
	name, _, ok := splitMember(rest)
	return ok && (c.property == token.TextNone || c.property == name)
}

func (a *Analyzer) capturedWritten(s *scope) {
	a.capturedReplaced(s)
	writes := a.capturedWrites()
	if len(writes) == 0 || !s.vars.any(anyVariable, showsProperties) && !s.references.anyNarrower() && !s.holdsStatics() {
		return
	}
	for _, write := range writes {
		a.lambdaWrote(write, s)
	}
}

// lambdaWrote forgets what a lambda writes on an object of its own code that a variable here
// holds as well.
func (a *Analyzer) lambdaWrote(write capturedWrite, s *scope) {
	if write.method != token.TextNone {
		a.methodRan(write, s)
		return
	}
	var written valued
	if write.within {
		written = certain(a.arena.MixedArray(types.MaybeEmpty))
	}
	s.writeObject(write.variable, token.TextNone, write.reaches, written)
}

// lambdaGiven forgets what a lambda writes on the objects that it is called with.
func (a *Analyzer) lambdaGiven(lambda ast.Expr, args []argument, s *scope) {
	body, params, ok := lambdaParts(lambda)
	if !ok {
		return
	}
	for i, arg := range args {
		key, named := a.stateKey(arg.value)
		if !named || i >= params.Len() || !arg.typ.IsNil() && cannotHoldObject(arg.typ) {
			continue
		}
		param := ast.VariableName(a.src.Text, params.At(i).Var())
		for _, write := range a.writesWithin(body, func(variable string) bool { return variable == param }, nil) {
			write.variable = key
			a.lambdaWrote(write, s)
		}
	}
}

func lambdaParts(lambda ast.Expr) (body ast.Node, params ast.Nodes[ast.Param], ok bool) {
	switch lambda.Kind() {
	case ast.KindClosure:
		c := ast.Narrow[ast.Closure](lambda)
		return c.Body().Node(), c.Params(), true
	case ast.KindArrowFunction:
		f := ast.Narrow[ast.ArrowFunction](lambda)
		return f.Body().Node(), f.Params(), true
	}
	return body, params, false
}

// methodRan forgets what the method that a closure calls writes on the object it captured, and
// all that is known of the object where it may be one whose method is not known.
func (a *Analyzer) methodRan(call capturedWrite, s *scope) {
	held, _ := s.get(call.variable)
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(held.typ, a.typeBuf)
	unknown := len(a.typeBuf) == mark
	for _, atom := range a.typeBuf[mark:] {
		if cannotHoldObject(atom) {
			continue
		}
		runs := a.methodDeclared(MethodCall, atom, call.method, ast.Span{})
		if !runs.ok {
			runs = a.methodDeclared(MethodCall, atom, token.TextCall, ast.Span{})
		}
		if runs.ok {
			a.fluentWritten(call.variable, runs, s)
			if !a.forgetsAliases() && s.holdsStatics() {
				a.staticsForgotten(a.staticsWritten(runs), s)
			}
		} else {
			unknown = true
		}
	}
	if unknown && !a.trustsDeclaredWrites() {
		a.stateWritten(call.variable, s)
	}
}

func showsProperties(v *variable) bool {
	return v.path && readsMember(v.name) || holdsCastShape(v.valued)
}

func (a *Analyzer) capturedWrites() []capturedWrite {
	if a.fn.capturedKnown {
		return a.fn.captured
	}
	a.fn.capturedKnown = true
	ast.WalkOwnCode(a.functionRoot(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindFunctionDecl:
			return false
		case ast.KindClosure:
			c := ast.Narrow[ast.Closure](n)
			for _, use := range c.Uses().All() {
				if name := ast.VariableName(a.src.Text, use.Var()); use.ByRef() && !slices.Contains(a.fn.capturedByReference, name) {
					a.fn.capturedByReference = append(a.fn.capturedByReference, name)
				}
			}
			a.fn.captured = a.writesWithin(c.Body().Node(), func(variable string) bool { return captures(c, variable, a.src.Text) }, a.fn.captured)
			return false
		case ast.KindArrowFunction:
			f := ast.Narrow[ast.ArrowFunction](n)
			a.fn.captured = a.writesWithin(f.Body().Node(), func(variable string) bool { return !takes(f.Params(), variable, a.src.Text) }, a.fn.captured)
			return false
		}
		return true
	})
	return a.fn.captured
}

func captures(c ast.Closure, variable, src string) bool {
	for _, use := range c.Uses().All() {
		if ast.VariableName(src, use.Var()) == variable {
			return true
		}
	}
	return false
}

func takes(params ast.Nodes[ast.Param], variable, src string) bool {
	for _, p := range params.All() {
		if ast.VariableName(src, p.Var()) == variable {
			return true
		}
	}
	return false
}

func (a *Analyzer) writesWithin(body ast.Node, reached func(variable string) bool, writes []capturedWrite) []capturedWrite {
	note := func(write capturedWrite, ok bool) {
		if ok && reached(write.variable) && !slices.Contains(writes, write) {
			writes = append(writes, write)
		}
	}
	ast.Walk(body, func(n ast.Node) bool {
		codex.WriteTargets(n, func(target ast.Expr) { note(a.propertyWritten(target)) })
		if call, ok := ast.As[ast.MethodCall](n); ok {
			note(a.methodCalledOn(call))
		}
		return true
	})
	return writes
}

func (a *Analyzer) methodCalledOn(call ast.MethodCall) (write capturedWrite, ok bool) {
	object, variable := ast.As[ast.Variable](call.Object())
	if !variable {
		return capturedWrite{}, false
	}
	write.variable = ast.VariableName(a.src.Text, object)
	write.method, _ = codex.MemberName(call.Name(), a.src.Text)
	return write, write.variable != token.TextThis
}

func (a *Analyzer) propertyWritten(target ast.Expr) (write capturedWrite, ok bool) {
	for {
		switch target.Kind() {
		case ast.KindArrayDimFetch:
			target, write.within = ast.Narrow[ast.ArrayDimFetch](target).Array(), true
		case ast.KindPropertyFetch:
			fetch := ast.Narrow[ast.PropertyFetch](target)
			write.property, _ = codex.PropertyName(fetch, a.src.Text)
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

func (s *scope) outdateProperty(key, property string, written valued) {
	if i := s.find(key); i >= 0 && holdsCastShape(s.vars.at(i).valued) {
		s.outdate(key, func(rest string) bool { return rest == pathSeparator+property }, written)
	}
}

func (s *scope) outdate(key string, names func(rest string) bool, written valued) {
	i := s.find(key)
	if i < 0 {
		return
	}
	if !holdsCastShape(s.vars.at(i).valued) {
		return
	}
	s.unlink(key)
	s.vars.relink(i, noLinks)
	held := s.vars.edit(i)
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
