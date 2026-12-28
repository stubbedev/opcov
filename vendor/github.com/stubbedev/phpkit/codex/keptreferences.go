package codex

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// keptReferences marks the parameters by reference that the body ties to what
// outlives the call: a property, or what it returns. One is kept untyped if a
// later write through that may give it another type than it was declared with.
func (s *scanner) keptReferences(params ast.Nodes[ast.Param], records []paramRecord, body ast.Block) {
	for i, p := range params.All() {
		switch {
		case !p.ByRef():
		case p.Modifiers().Len() > 0:
			records[i].docFlags |= KeptByReference
		case !body.IsNil():
			keeper := referenceKeeper{s: s, params: params, native: records[i].native, aliases: append(s.referring[:0], referringName{name: ast.VariableName(s.src, p.Var())})}
			keeper.follow(body)
			records[i].docFlags |= keeper.kept
			s.referring = keeper.aliases
		}
	}
}

// referringName is a variable that refers to the parameter, or to an item of it.
type referringName struct {
	name string
	item bool
}

type referenceKeeper struct {
	s       *scanner
	params  ast.Nodes[ast.Param]
	native  types.ID
	aliases []referringName
	kept    ParamDocFlags
}

func (r *referenceKeeper) follow(body ast.Block) {
	for known := 0; known < len(r.aliases); {
		known = len(r.aliases)
		r.walk(body, r.alias)
	}
	r.walk(body, r.keep)
}

func (r *referenceKeeper) walk(body ast.Block, visit func(ast.Node)) {
	WalkOwnCode(body.Node(), func(n ast.Node) bool {
		visit(n)
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		}
		return true
	})
}

func (r *referenceKeeper) alias(n ast.Node) {
	var target, source ast.Expr
	switch n.Kind() {
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](n); as.ByRef() {
			target, source = as.Target(), as.Value()
		}
	case ast.KindForeach:
		if loop := ast.Narrow[ast.Foreach](n); loop.ByRef() {
			target, source = loop.Value(), loop.Subject()
		}
	}
	v, ok := ast.As[ast.Variable](target)
	if !ok {
		return
	}
	if known, _ := r.names(v); known {
		return
	}
	if refers, whole := r.refers(source); refers {
		r.aliases = append(r.aliases, referringName{name: ast.VariableName(r.s.src, v), item: !whole || n.Kind() == ast.KindForeach})
	}
}

func (r *referenceKeeper) keep(n ast.Node) {
	switch n.Kind() {
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		switch {
		case !r.outlives(as.Target()):
		case !as.ByRef():
			r.held(as.Value())
		case as.Target().Kind() != ast.KindVariable:
			refers, whole := r.refers(as.Value())
			r.kept |= keptAs(refers, whole && !r.typedAlike(as.Target()))
		}
	case ast.KindReturn:
		r.held(ast.Narrow[ast.Return](n).Value())
	}
}

// held marks a parameter that an array in the value refers to, or a closure that
// assigns it. What a closure writes to its items or adds to it is not followed.
func (r *referenceKeeper) held(value ast.Expr) {
	switch value.Kind() {
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](value).Items().All() {
			if item.IsNil() {
				continue
			}
			if item.ByRef() {
				r.kept |= keptAs(r.refers(item.Value()))
			}
			r.held(item.Value())
		}
	case ast.KindClosure:
		closure := ast.Narrow[ast.Closure](value)
		for _, use := range closure.Uses().All() {
			if use.ByRef() && r.assigns(closure.Body(), ast.VariableName(r.s.src, use.Var())) {
				r.kept |= keptAs(r.names(use.Var()))
			}
		}
	}
}

func (r *referenceKeeper) assigns(body ast.Block, name string) bool {
	found := false
	WalkOwnCode(body.Node(), func(n ast.Node) bool {
		if as, ok := ast.As[ast.Assign](n); ok && as.Op() == token.Equals {
			v, variable := ast.As[ast.Variable](as.Target())
			found = found || variable && ast.VariableName(r.s.src, v) == name
		}
		return !found
	})
	return found
}

func keptAs(refers, untyped bool) ParamDocFlags {
	switch {
	case !refers:
		return 0
	case untyped:
		return KeptByReference | KeptUntyped
	}
	return KeptByReference
}

func (r *referenceKeeper) names(v ast.Variable) (refers, whole bool) {
	name := ast.VariableName(r.s.src, v)
	i := slices.IndexFunc(r.aliases, func(known referringName) bool { return known.name == name })
	return i >= 0, i >= 0 && !r.aliases[i].item
}

// refers tells whether the expression is the parameter or an item of it, and
// whether it is the whole.
func (r *referenceKeeper) refers(e ast.Expr) (refers, whole bool) {
	whole = true
	for e.Kind() == ast.KindArrayDimFetch {
		e, whole = ast.Narrow[ast.ArrayDimFetch](e).Array(), false
	}
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return false, false
	}
	refers, all := r.names(v)
	return refers, whole && all
}

func (r *referenceKeeper) outlives(target ast.Expr) bool {
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	switch target.Kind() {
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return true
	case ast.KindVariable:
		v := ast.Narrow[ast.Variable](target)
		name := ast.VariableName(r.s.src, v)
		if name == token.TextGlobals {
			return true
		}
		if itself, _ := r.names(v); itself {
			return false
		}
		for _, p := range r.params.All() {
			if p.ByRef() && ast.VariableName(r.s.src, p.Var()) == name {
				return true
			}
		}
	}
	return false
}

// typedAlike tells whether PHP keeps what the property refers to at the type that
// the parameter has.
func (r *referenceKeeper) typedAlike(target ast.Expr) bool {
	fetch, ok := ast.As[ast.PropertyFetch](target)
	if !ok || r.native == 0 || !IsThis(fetch.Object(), r.s.src) {
		return false
	}
	name, ok := ast.As[ast.IdentifierExpr](fetch.Name())
	return ok && r.s.nativeProperty(name.Span().Text(r.s.src)) == r.native
}

func (s *scanner) nativeProperty(name string) types.ID {
	for _, m := range s.scope.members.All() {
		p, ok := ast.As[ast.Property](m)
		if !ok {
			continue
		}
		for _, item := range p.Items().All() {
			if ast.VariableName(s.src, item.Var()) == name {
				return s.native(p.Type())
			}
		}
	}
	return 0
}
