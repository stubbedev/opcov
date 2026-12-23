package outcomes

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var (
	emptiableKinds = map[types.Kind]bool{types.KindArray: true, types.KindList: true, types.KindShape: true, types.KindNull: true, types.KindFalse: true}
	mixedOnly      = map[types.Kind]bool{types.KindMixed: true}
)

type check uint8

const (
	unchecked check = iota
	notEmptyArray
	truthy
)

func (w *flow) test(name string, passed check) {
	if !w.s.referenced[name] && !w.now.dead {
		w.now.tested[name] = max(passed, w.now.tested[name])
	}
	w.observe()
}

func (w *flow) untest(name string) {
	delete(w.now.tested, name)
	w.observe()
}

func (w *flow) rewritten(n ast.Node) {
	switch n.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
	default:
		return
	}
	called := w.f.callees(n)
	for position, arg := range ast.ArgsOf(n).Args().All() {
		if v, found := base(arg.Value()); found && called.byRef(position, arg, w.f.source.Src) {
			w.untest(w.f.name(v))
		}
	}
}

type guard struct {
	name       string
	filledWhen bool
	passed     check
}

func (w *flow) filled(e ast.Expr) (guard, bool) {
	switch e.Kind() {
	case ast.KindVariable, ast.KindAssign:
		name, tests := w.root(e)
		return guard{name: name, filledWhen: true, passed: truthy}, tests
	case ast.KindCall:
		name, tests := w.measured(e)
		return guard{name: name, filledWhen: true, passed: truthy}, tests
	case ast.KindEmpty:
		name, tests := w.root(ast.Narrow[ast.Empty](e).Operand())
		return guard{name: name, passed: truthy}, tests
	case ast.KindIsset:
		vars := ast.Narrow[ast.Isset](e).Vars()
		if vars.Len() != 1 || vars.At(0).Kind() != ast.KindArrayDimFetch {
			return guard{}, false
		}
		name, tests := w.f.variableName(ast.Narrow[ast.ArrayDimFetch](vars.At(0)).Array())
		return guard{name: name, filledWhen: true, passed: truthy}, tests
	case ast.KindBinary:
		binary := ast.Narrow[ast.Binary](e)
		comparison, compares := comparisons[binary.Op()]
		if !compares {
			return guard{}, false
		}
		if w.f.noElements(binary.Right()) {
			name, tests := w.root(binary.Left())
			return guard{name: name, filledWhen: comparison == NotIdentical, passed: notEmptyArray}, tests && (comparison == NotIdentical || comparison == Identical)
		}
		if name, tests := w.measured(binary.Left()); tests {
			return w.sizeGuard(name, comparison, binary.Right())
		}
		if name, tests := w.measured(binary.Right()); tests {
			return w.sizeGuard(name, comparison.flip(), binary.Left())
		}
	}
	return guard{}, false
}

func (w *flow) measured(e ast.Expr) (string, bool) {
	if e.Kind() != ast.KindCall || !measures[w.f.calledFunction(e.Node())] {
		return "", false
	}
	args := ast.ArgsOf(e.Node()).Args()
	if args.Len() != 1 || args.At(0).Unpack() {
		return "", false
	}
	return w.root(args.At(0).Value())
}

func (w *flow) sizeGuard(name string, comparison Comparison, size ast.Expr) (guard, bool) {
	typed := w.f.result.TypeOf(size.ID())
	if !constant(size) || typed.IsNil() || typed.Kind() != types.KindIntLit {
		return guard{}, false
	}
	_, whenEmpty := holds(comparison, 0, typed.Range())
	return guard{name: name, filledWhen: !whenEmpty, passed: truthy}, true
}

func (w *flow) tests(e ast.Expr) (whenTrue, whenFalse held) {
	plain := w.now.clone()
	g, tests := w.filled(e)
	if !tests {
		return plain, w.now
	}
	w.test(g.name, g.passed)
	if g.filledWhen {
		return w.now, plain
	}
	return plain, w.now
}

func (f *file) testedArray(e ast.Expr) bool {
	v, isVariable := ast.As[ast.Variable](e)
	return isVariable && f.tested[v.ID()] != unchecked && !f.mayBeUndefined(v) && f.arraysOnly(f.scopes[v.ID()], f.name(v), f.tested[v.ID()])
}

func (f *file) arraysOnly(s *scope, name string, passed check) bool {
	if s == nil || s.arrow || s.poisoned || s.referenced[name] {
		return false
	}
	if s.captured[name] && len(s.defs[name])+len(s.writes[name]) == 0 {
		return f.arraysOnly(s.parent, name, passed)
	}
	param, isParam := s.params[name]
	if !isParam && len(s.defs[name])+len(s.writes[name]) == 0 {
		return false
	}
	if isParam && (param.Type().IsNil() || !f.nativeContainer(param.Type())) {
		return false
	}
	key := varKey{scope: s, name: name}
	if f.checking[key] {
		return true
	}
	f.checking[key] = true
	defer delete(f.checking, key)
	null := missedLookup
	if passed == truthy {
		null = 0
	}
	return !slices.ContainsFunc(s.defs[name], func(def definition) bool { return !f.definesArray(def, null) }) &&
		!slices.ContainsFunc(s.writes[name], func(written func() taint) bool { return written().self&missedLookup != 0 })
}

func (f *file) definesArray(def definition, null doubt) bool {
	var typed types.Type
	var hidden doubt
	switch def.kind {
	case assigned:
		typed, hidden = f.result.TypeOf(def.expr.ID()), f.hiddenNull(def.expr)
	case element:
		typed, hidden = entryType(f.result.TypeOf(def.expr.ID())), f.taint(def.expr).element().self
	default:
		return false
	}
	return kindsOnly(typed, mixedOnly) || kindsOnly(typed, emptiableKinds) && hidden&null == 0
}

func (f *file) hiddenNull(e ast.Expr) doubt {
	if binary, isBinary := ast.As[ast.Binary](e); isBinary && binary.Op() == token.Coalesce {
		return f.hiddenNull(binary.Right())
	}
	if f.callees(e.Node()).all(returnsArray) {
		return 0
	}
	return f.taint(e).self
}

func returnsArray(member codex.Member) bool { return kindsOnly(member.Native(), nonEmptyKinds) }
