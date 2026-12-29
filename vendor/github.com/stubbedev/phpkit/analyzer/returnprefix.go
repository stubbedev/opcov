package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type followedKey struct {
	class  string
	member codex.Member
}

func (a *Analyzer) prefixedReturn(call ast.Expr, d declared, returned types.Type) types.Type {
	if a.rec == nil && !slices.Contains(a.followedCalls, call.ID()) || !a.anyOf(returned, stringLike) {
		return returned
	}
	followed := a.followed(d)
	if followed.IsNil() {
		return returned
	}
	return a.arena.Prefixed(returned, a.returnedPrefix(followed, returned))
}

func (a *Analyzer) returnedPrefix(actual, declared types.Type) string {
	var texts types.Type
	for i := range actual.NumAtoms() {
		switch atom := actual.Atom(i); {
		case stringLike(atom):
			texts = a.arena.Union(texts, atom)
		case !a.check.Contains(declared, atom):
			return token.TextNone
		}
	}
	prefix, _ := texts.Prefix()
	return prefix
}

func followedKeyOf(d declared) followedKey {
	if d.kind == FunctionCall {
		return followedKey{member: d.member}
	}
	return followedKey{class: d.class.Name(), member: d.member}
}

func (a *Analyzer) followed(d declared) types.Type {
	key := followedKeyOf(d)
	if t, ok := a.followedReturns[key]; ok {
		return t
	}
	a.followedReturns[key] = types.Type{}
	t := a.follow(d)
	a.followedReturns[key] = t
	return t
}

func (a *Analyzer) follow(d declared) types.Type {
	file := d.member.File()
	if !a.readable(file) {
		return types.Type{}
	}
	defer a.enterFile(file)()
	defer a.leaveFollowed(a.enterFollowed())
	f, body, s, ok := a.followedEntry(d)
	if !ok {
		return types.Type{}
	}
	defer a.leaveBody(s)
	sources := prefixSources{a: a, body: body.Node()}
	if !sources.everyReturn() {
		return types.Type{}
	}
	a.followedCalls, f.followed = sources.calls, true
	a.body(f, body, s)
	return a.flow.result.typ
}

type followedFrom struct {
	in           codex.Enclosing
	declaring    codex.Class
	walking      walking
	assigning    pendingAssignment
	branchTarget ast.Expr
	calls        []ast.NodeID
	rec          *recorder
	outs         []written
	overwritten  []overwritten
	rereads      rereads
	forLambda    forLambda
}

func (a *Analyzer) enterFollowed() followedFrom {
	from := followedFrom{a.src.In, a.declaring, a.walking, a.assigning, a.branchTarget, a.followedCalls, a.rec, a.outs, a.overwritten, a.rereads, a.forLambda}
	a.src.In, a.declaring, a.walking, a.assigning, a.branchTarget = codex.Enclosing{}, codex.Class{}, walking{}, pendingAssignment{}, ast.Expr{}
	a.rec, a.outs, a.overwritten, a.rereads, a.forLambda = nil, nil, nil, rereads{}, forLambda{}
	a.quiet++
	return from
}

func (a *Analyzer) leaveFollowed(from followedFrom) {
	a.quiet--
	a.src.In, a.declaring, a.walking, a.assigning, a.branchTarget = from.in, from.declaring, from.walking, from.assigning, from.branchTarget
	a.followedCalls, a.rec, a.outs, a.overwritten, a.rereads, a.forLambda = from.calls, from.rec, from.outs, from.overwritten, from.rereads, from.forLambda
}

func (a *Analyzer) followedEntry(d declared) (function, ast.Block, *scope, bool) {
	if d.kind == FunctionCall {
		fd := declarationAt[ast.FunctionDecl](a.tree, d.member.Span())
		if fd.Body().IsNil() {
			return function{}, ast.Block{}, nil, false
		}
		f, s := a.functionEntry(d.member, fd)
		return f, fd.Body(), s, true
	}
	m := declarationAt[ast.Method](a.tree, d.member.Span())
	if m.Body().IsNil() {
		return function{}, ast.Block{}, nil, false
	}
	k, trait := d.class, codex.Class{}
	declaring, ok := a.cb.Class(d.look.Declaring().Name())
	switch {
	case !ok:
		return function{}, ast.Block{}, nil, false
	case declaring.Decl().Kind() == symbols.Trait:
		trait = declaring
	default:
		k = declaring
	}
	a.src.In, a.declaring = k.Decl().Enclosing(), k
	f, s, ok := a.methodEntry(k, trait, m)
	return f, m.Body(), s, ok
}

type prefixSources struct {
	a       *Analyzer
	body    ast.Node
	calls   []ast.NodeID
	visited []string
}

func (p *prefixSources) everyReturn() bool {
	known, returns := true, false
	p.ownCode(func(n ast.Node) {
		if r, ok := ast.As[ast.Return](n); ok {
			returns = true
			known = p.known(r.Value()) && known
		}
	})
	return known && returns
}

func (p *prefixSources) ownCode(visit func(ast.Node)) {
	ast.WalkOwnCode(p.body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		}
		visit(n)
		return true
	})
}

func (p *prefixSources) known(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral:
		text, ok := lexer.Unquote(e.Span().Text(p.a.src.Text))
		return ok && text != token.TextNone
	case ast.KindMagicConst, ast.KindConstFetch, ast.KindClassConstFetch, ast.KindStringPart:
		return true
	case ast.KindInterpolatedString:
		parts := ast.Narrow[ast.InterpolatedString](e).Parts()
		return parts.Len() > 0 && p.known(parts.At(0))
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		then := t.Then()
		if then.IsNil() {
			then = t.Cond()
		}
		return p.known(then) && p.known(t.Else())
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		switch b.Op() {
		case token.Dot:
			return p.known(b.Left())
		case token.Coalesce:
			return p.known(b.Left()) && p.known(b.Right())
		}
	case ast.KindVariable:
		return p.assigned(ast.VariableName(p.a.src.Text, ast.Narrow[ast.Variable](e)))
	case ast.KindStaticCall:
		p.calls = append(p.calls, e.ID())
		return true
	case ast.KindCall:
		return p.called(ast.Narrow[ast.Call](e))
	}
	return false
}

func (p *prefixSources) assigned(variable string) bool {
	if slices.Contains(p.visited, variable) {
		return true
	}
	p.visited = append(p.visited, variable)
	known, assigns := true, false
	p.ownCode(func(n ast.Node) {
		as, ok := ast.As[ast.Assign](n)
		if !ok || as.Op() != token.Equals {
			return
		}
		if v, ok := ast.As[ast.Variable](as.Target()); ok && ast.VariableName(p.a.src.Text, v) == variable {
			assigns = true
			known = p.known(as.Value()) && known
		}
	})
	return known && assigns
}

func (p *prefixSources) called(c ast.Call) bool {
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return false
	}
	fn, _, ok := p.a.function(fetch.Name())
	switch {
	case !ok:
		return false
	case !p.a.cb.Builtin(fn.File()):
		p.calls = append(p.calls, c.Expr().ID())
		return true
	case fn.Name() != token.TextSprintf:
		return false
	}
	args := c.Args().Args()
	for _, arg := range args.All() {
		p.known(arg.Value())
	}
	return args.Len() > 0 && p.known(args.At(0).Value())
}
