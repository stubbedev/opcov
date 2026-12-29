package codex

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (s *scanner) keptReferences(params ast.Nodes[ast.Param], records []paramRecord, body ast.Block) {
	for i, p := range params.All() {
		switch {
		case !p.ByRef():
		case p.Modifiers().Len() > 0:
			records[i].docFlags |= KeptByReference
		case !body.IsNil():
			keeper := referenceKeeper{src: s.src, params: params, aliases: append(s.referring[:0], referringName{name: ast.VariableName(s.src, p.Var())})}
			if native := records[i].native; native != 0 {
				keeper.typedAlike = func(property string) bool { return s.nativeProperty(property) == native }
			}
			keeper.follow(body)
			records[i].docFlags |= keeper.kept
			s.referring = keeper.aliases
		}
	}
}

func KeepsReference(c ast.Closure, p ast.Param, src string) bool {
	keeper := referenceKeeper{src: src, params: c.Params(), uses: c.Uses(), aliases: []referringName{{name: ast.VariableName(src, p.Var())}}}
	keeper.follow(c.Body())
	return keeper.kept&KeptByReference != 0
}

type referringName struct {
	name    string
	item    bool
	carries bool
}

type referenceKeeper struct {
	src        string
	params     ast.Nodes[ast.Param]
	uses       ast.Nodes[ast.ClosureUse]
	shared     []string
	typedAlike func(property string) bool
	aliases    []referringName
	kept       ParamDocFlags
}

func (r *referenceKeeper) follow(body ast.Block) {
	r.walk(body, r.share)
	for known := 0; known < len(r.aliases); {
		known = len(r.aliases)
		r.walk(body, r.alias)
	}
	r.walk(body, r.keep)
}

func (r *referenceKeeper) walk(body ast.Block, visit func(ast.Node)) {
	ast.WalkOwnCode(body.Node(), func(n ast.Node) bool {
		visit(n)
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		}
		return true
	})
}

func (r *referenceKeeper) share(n ast.Node) {
	switch n.Kind() {
	case ast.KindStaticVar:
		r.shared = append(r.shared, ast.VariableName(r.src, ast.Narrow[ast.StaticVar](n).Var()))
	case ast.KindGlobal:
		for _, declared := range ast.Narrow[ast.Global](n).Vars().All() {
			if v, ok := ast.As[ast.Variable](declared); ok {
				r.shared = append(r.shared, ast.VariableName(r.src, v))
			}
		}
	}
}

func (r *referenceKeeper) alias(n ast.Node) {
	var target, source ast.Expr
	stored := false
	switch n.Kind() {
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		target, source = as.Target(), as.Value()
		if array, within := arrayWritten(target); !as.ByRef() || within {
			target, stored = array, true
		}
		if stored && (as.ByRef() && !r.refersAny(source) || !as.ByRef() && r.left(source) == 0) {
			return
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
	name := ast.VariableName(r.src, v)
	if slices.ContainsFunc(r.aliases, func(known referringName) bool { return known.name == name }) {
		return
	}
	if stored {
		r.aliases = append(r.aliases, referringName{name: name, carries: true})
	} else if refers, whole := r.refers(source); refers {
		r.aliases = append(r.aliases, referringName{name: name, item: !whole || n.Kind() == ast.KindForeach})
	}
}

func arrayWritten(target ast.Expr) (array ast.Expr, within bool) {
	for target.Kind() == ast.KindArrayDimFetch {
		target, within = ast.Narrow[ast.ArrayDimFetch](target).Array(), true
	}
	return target, within
}

func (r *referenceKeeper) refersAny(e ast.Expr) bool {
	refers, _ := r.refers(e)
	return refers
}

func (r *referenceKeeper) keep(n ast.Node) {
	switch n.Kind() {
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		switch {
		case !r.outlives(as.Target()):
		case !as.ByRef():
			r.kept |= r.left(as.Value())
		case as.Target().Kind() != ast.KindVariable:
			refers, whole := r.refers(as.Value())
			r.kept |= keptAs(refers, whole && !r.typesAlike(as.Target()))
		}
	case ast.KindReturn:
		r.kept |= r.left(ast.Narrow[ast.Return](n).Value())
	case ast.KindArg:
		if value := ast.Narrow[ast.Arg](n).Value(); r.refersAny(value) || r.left(value) != 0 {
			r.kept |= HandedOn
		}
	case ast.KindYield, ast.KindYieldFrom:
		r.kept |= KeptByReference | KeptUntyped
	}
}

func (r *referenceKeeper) left(value ast.Expr) (kept ParamDocFlags) {
	switch value.Kind() {
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](value).Items().All() {
			if item.IsNil() {
				continue
			}
			if item.ByRef() {
				kept |= keptAs(r.refers(item.Value()))
			}
			kept |= r.left(item.Value())
		}
	case ast.KindVariable:
		name := ast.VariableName(r.src, ast.Narrow[ast.Variable](value))
		if slices.ContainsFunc(r.aliases, func(known referringName) bool { return known.carries && known.name == name }) {
			return KeptByReference | KeptUntyped
		}
	case ast.KindClosure:
		closure := ast.Narrow[ast.Closure](value)
		for _, use := range closure.Uses().All() {
			if refers, whole := r.names(use.Var()); use.ByRef() && refers {
				all, items := WritesReference(closure, ast.VariableName(r.src, use.Var()), r.src)
				kept |= keptAs(all || items, whole && all)
			}
		}
	}
	return kept
}

func WritesReference(c ast.Closure, name, src string) (whole, items bool) {
	writes := referenceWrites{src: src, name: name}
	ast.Walk(c.Body().Node(), writes.visit)
	return writes.whole, writes.items
}

// LeavesInReference gives the literal that a variable captured by reference holds after every
// call of a closure that returns: the last statements assign literals, one of them to the
// variable, which nothing else in the body names or may bind to another place.
func LeavesInReference(c ast.Closure, name, src string) (left ast.Expr, ok bool) {
	body := c.Body().Stmts()
	for at := body.Len() - 1; at >= 0 && left.IsNil(); at-- {
		st, isExpr := ast.As[ast.ExprStmt](body.At(at))
		if !isExpr {
			return ast.Expr{}, false
		}
		as, assigns := ast.As[ast.Assign](st.Expr())
		if !assigns || as.ByRef() || as.Op() != token.Equals || !IsLiteral(as.Value(), src) {
			return ast.Expr{}, false
		}
		v, isVariable := ast.As[ast.Variable](as.Target())
		if !isVariable {
			return ast.Expr{}, false
		}
		if ast.VariableName(src, v) == name {
			left = as.Value()
		}
	}
	return left, !left.IsNil() && !mayReturnWithout(c.Body().Node(), name, src)
}

// WritesByName tells whether a builtin function may write to any variable of the function
// that calls it: extract, and before PHP 8 parse_str without an array for the result.
func WritesByName(function string, args ast.ArgList) bool {
	return strings.EqualFold(function, token.TextExtract) ||
		args.Args().Len() == 1 && (strings.EqualFold(function, token.TextParseStr) || strings.EqualFold(function, token.TextMbParseStr))
}

// CallsByName tells so of a call by the name it is written with.
func CallsByName(c ast.Call, src string) bool {
	return WritesByName(calledAs(c, src), c.Args())
}

func calledAs(c ast.Call, src string) string {
	callee := c.Callee().Span().Text(src)
	return callee[strings.LastIndexByte(callee, token.CharBackslash)+1:]
}

// IsLiteral tells whether an expression is a literal, or one of the words for true, false and
// null.
func IsLiteral(e ast.Expr, src string) bool {
	switch e.Kind() {
	case ast.KindLiteral:
		return true
	case ast.KindConstFetch:
		word := e.Span().Text(src)
		return strings.EqualFold(word, token.TextTrue) || strings.EqualFold(word, token.TextFalse) || strings.EqualFold(word, token.TextNull)
	}
	return false
}

func mayReturnWithout(body ast.Node, name, src string) bool {
	named, may := 0, false
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindReturn, ast.KindYield, ast.KindYieldFrom, ast.KindGoto, ast.KindVariableVariable, ast.KindInclude, ast.KindEval:
			may = true
		case ast.KindCall:
			may = may || CallsByName(ast.Narrow[ast.Call](n), src)
		case ast.KindVariable:
			if ast.VariableName(src, ast.Narrow[ast.Variable](n)) == name {
				named++
			}
		}
		return !may
	})
	return may || named > 1
}

type referenceWrites struct {
	src   string
	name  string
	whole bool
	items bool
}

func (w *referenceWrites) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		w.written(as.Target())
		if as.ByRef() {
			w.written(as.Value())
		}
	case ast.KindPostfix:
		w.written(ast.Narrow[ast.Postfix](n).Operand())
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](n); u.Op() == token.Increment || u.Op() == token.Decrement {
			w.written(u.Operand())
		}
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		w.written(loop.Key())
		w.written(loop.Value())
		if loop.ByRef() {
			w.written(loop.Subject())
		}
	case ast.KindArg:
		w.written(ast.Narrow[ast.Arg](n).Value())
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			w.written(item.Value())
		}
	case ast.KindClosureUse:
		if use := ast.Narrow[ast.ClosureUse](n); use.ByRef() {
			w.written(use.Var().Expr())
		}
	}
	return true
}

func (w *referenceWrites) written(target ast.Expr) {
	if target.IsNil() {
		return
	}
	for _, item := range Destructured(target).All() {
		if !item.IsNil() {
			w.written(item.Value())
		}
	}
	array, within := arrayWritten(target)
	if v, ok := ast.As[ast.Variable](array); ok && ast.VariableName(w.src, v) == w.name {
		w.items = w.items || within
		w.whole = w.whole || !within
	}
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
	name := ast.VariableName(r.src, v)
	i := slices.IndexFunc(r.aliases, func(known referringName) bool { return known.name == name && !known.carries })
	return i >= 0, i >= 0 && !r.aliases[i].item
}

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
	target, _ = arrayWritten(target)
	switch target.Kind() {
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return true
	case ast.KindVariable:
		v := ast.Narrow[ast.Variable](target)
		if itself, _ := r.names(v); itself {
			return false
		}
		name := ast.VariableName(r.src, v)
		return name == token.TextGlobals || slices.Contains(r.shared, name) || r.refersOutside(name)
	}
	return false
}

func (r *referenceKeeper) refersOutside(name string) bool {
	for _, p := range r.params.All() {
		if p.ByRef() && ast.VariableName(r.src, p.Var()) == name {
			return true
		}
	}
	for _, use := range r.uses.All() {
		if use.ByRef() && ast.VariableName(r.src, use.Var()) == name {
			return true
		}
	}
	return false
}

func (r *referenceKeeper) typesAlike(target ast.Expr) bool {
	fetch, ok := ast.As[ast.PropertyFetch](target)
	if !ok || r.typedAlike == nil || !IsThis(fetch.Object(), r.src) {
		return false
	}
	name, ok := ast.As[ast.IdentifierExpr](fetch.Name())
	return ok && r.typedAlike(name.Span().Text(r.src))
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
