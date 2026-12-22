package outcomes

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var emptiableKinds = map[types.Kind]bool{types.KindArray: true, types.KindList: true, types.KindShape: true, types.KindNull: true, types.KindFalse: true}

func (w *flow) test(name string) {
	if !w.s.referenced[name] && !w.now.dead {
		w.now.tested[name] = true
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

func (w *flow) filled(e ast.Expr) (name string, filledWhen, tests bool) {
	switch e.Kind() {
	case ast.KindVariable, ast.KindAssign:
		name, tests = w.root(e)
		return name, true, tests
	case ast.KindEmpty:
		name, tests = w.root(ast.Narrow[ast.Empty](e).Operand())
		return name, false, tests
	case ast.KindIsset:
		vars := ast.Narrow[ast.Isset](e).Vars()
		if vars.Len() != 1 || vars.At(0).Kind() != ast.KindArrayDimFetch {
			return "", false, false
		}
		name, tests = w.f.variableName(ast.Narrow[ast.ArrayDimFetch](vars.At(0)).Array())
		return name, true, tests
	case ast.KindBinary:
		binary := ast.Narrow[ast.Binary](e)
		if !w.f.noElements(binary.Right()) {
			return "", false, false
		}
		name, tests = w.root(binary.Left())
		return name, binary.Op() == token.IsNotIdentical, tests && (binary.Op() == token.IsNotIdentical || binary.Op() == token.IsIdentical)
	}
	return "", false, false
}

func (w *flow) tests(e ast.Expr) (whenTrue, whenFalse held) {
	plain := w.now.clone()
	name, filledWhen, tests := w.filled(e)
	if !tests {
		return plain, w.now
	}
	w.test(name)
	if filledWhen {
		return w.now, plain
	}
	return plain, w.now
}

func (f *file) testedArray(e ast.Expr) bool {
	v, isVariable := ast.As[ast.Variable](e)
	return isVariable && f.tested[v.ID()] && f.arraysOnly(f.scopes[v.ID()], f.name(v))
}

func (f *file) arraysOnly(s *scope, name string) bool {
	if s == nil || s.arrow {
		return false
	}
	if s.captured[name] && len(s.defs[name])+len(s.writes[name]) == 0 {
		return f.arraysOnly(s.parent, name)
	}
	if f.shared(s, name, anywhere).self&missedLookup != 0 {
		return false
	}
	if param, isParam := s.params[name]; isParam && (param.Type().IsNil() || !f.nativeContainer(param.Type())) {
		return false
	}
	return !slices.ContainsFunc(s.defs[name], func(def definition) bool {
		return def.kind != assigned || !kindsOnly(f.result.TypeOf(def.expr.ID()), emptiableKinds)
	})
}
