package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

type propertyKey struct{ class, name string }

var generatorMethods = map[string]handling{
	methodRewind:  rewinds,
	methodNext:    advances,
	methodSend:    advances,
	methodThrow:   advances,
	methodCurrent: 0,
	methodKey:     0,
	methodValid:   0,
}

func (a *Analyzer) keptIn(key string) handling {
	object, name, ok := splitPropertyPath(key)
	if !ok || object != token.TextThis || !a.fn.inClass {
		return handlesAnyhow
	}
	return a.propertyHandling(a.fn.class, name)
}

func (a *Analyzer) propertyHandling(k codex.Class, name string) handling {
	key := propertyKey{class: k.Name(), name: name}
	if does, ok := a.kept[key]; ok {
		return does
	}
	does := a.readProperty(k, name)
	a.kept[key] = does
	return does
}

func (a *Analyzer) readProperty(k codex.Class, name string) handling {
	look, ok := k.Property(name)
	if !ok || look.Visibility() != symbols.Private || look.Declaring() != k.Decl() || !a.traitsFollowed(k) || !a.readable(k.Decl().File()) {
		return handlesAnyhow
	}
	if _, depth := a.handleable(a.memberType(look)); depth > 0 {
		return handlesAnyhow
	}
	does := a.propertyReadIn(k, k.Decl(), name)
	for trait := range k.Decl().Traits() {
		if t, ok := a.classNamed(trait); ok {
			does |= a.propertyReadIn(k, t.Decl(), name)
		}
	}
	return does
}

func (a *Analyzer) propertyReadIn(k codex.Class, in codex.ClassLike, name string) handling {
	defer a.enterFile(in.File())()
	r := propertyReads{a: a, class: k, name: name}
	for _, m := range classDeclAt(a.tree, in.Span()).Members.All() {
		ast.Walk(m.Node(), r.visit)
	}
	if r.escapes || r.reads != r.followed {
		return handlesAnyhow
	}
	return r.does
}

type propertyReads struct {
	a               *Analyzer
	class           codex.Class
	name            string
	reads, followed int
	escapes         bool
	does            handling
}

func (r *propertyReads) names(e ast.Expr) bool {
	fetch, ok := ast.As[ast.PropertyFetch](e)
	if !ok {
		return false
	}
	name, _ := codex.PropertyName(fetch, r.a.src.Text)
	return name == r.name
}

func (r *propertyReads) follow(e ast.Expr, does handling) {
	if r.names(e) {
		r.followed++
		r.does |= does
	}
}

func (r *propertyReads) visit(n ast.Node) bool {
	src := r.a.src.Text
	switch n.Kind() {
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](n)
		if _, literal := codex.PropertyName(fetch, src); !literal {
			r.escapes = true
		}
		if r.names(fetch.Expr()) {
			r.reads++
		}
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](n); as.Op() == token.Equals && !as.ByRef() {
			r.follow(as.Target(), 0)
		}
	case ast.KindCall:
		r.call(ast.Narrow[ast.Call](n))
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		method, literal := codex.MemberName(call.Name(), src)
		if does, known := generatorMethods[strings.ToLower(method)]; literal && known {
			r.follow(call.Object(), does)
		}
		if literal && codex.IsThis(call.Object(), src) {
			r.ownCall(method, call.Args())
		}
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](n)
		if method, literal := codex.MemberName(call.Name(), src); literal && r.namesClass(call.Class()) {
			r.ownCall(method, call.Args())
		}
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](n)
		r.escapes = r.escapes || codex.IsThis(f.Subject(), src)
		r.follow(f.Subject(), traverses)
	case ast.KindCast:
		r.escapes = r.escapes || codex.IsThis(ast.Narrow[ast.Cast](n).Operand(), src)
	case ast.KindInstanceOf:
		r.follow(ast.Narrow[ast.InstanceOf](n).Operand(), 0)
	case ast.KindIf:
		r.follow(ast.Narrow[ast.If](n).Cond(), 0)
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](n); u.Op() == token.Bang {
			r.follow(u.Operand(), 0)
		}
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](n); comparesOnly(b.Op()) {
			r.follow(b.Left(), 0)
			r.follow(b.Right(), 0)
		}
	case ast.KindIsset:
		for _, v := range ast.Narrow[ast.Isset](n).Vars().All() {
			r.follow(v, 0)
		}
	case ast.KindUnset:
		for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
			r.follow(v, 0)
		}
	}
	return true
}

func (r *propertyReads) call(c ast.Call) {
	name, args, ok := r.a.calledFunction(c.Expr())
	if !ok {
		return
	}
	fn, _ := r.a.cb.Function(name)
	if !r.a.cb.Builtin(fn.File()) {
		r.handed(declared{member: fn, name: name, kind: FunctionCall, ok: true}, args)
		return
	}
	callback := false
	for i, arg := range args.Args().All() {
		if codex.IsThis(arg.Value(), r.a.src.Text) {
			r.escapes = r.escapes || strings.EqualFold(name, functionGetObjectVars)
		}
		p, ok := memberParam(fn, i, arg.Name().Span().Text(r.a.src.Text))
		callback = callback || !ok || r.a.anyOf(r.a.arena.Import(p.Type()), isCallable)
	}
	if returned, _ := r.a.handleable(r.a.arena.Import(fn.Type())); callback || returned != 0 {
		return
	}
	for i, arg := range args.Args().All() {
		p, _ := memberParam(fn, i, arg.Name().Span().Text(r.a.src.Text))
		if p.Flags()&symbols.ByRef == 0 && !arg.Unpack() {
			r.follow(arg.Value(), r.a.builtinHandling(declared{member: fn, name: name, kind: FunctionCall, ok: true}, nil, i, p, nil))
		}
	}
}

func (r *propertyReads) namesClass(e ast.Expr) bool {
	src := r.a.src
	src.In = codex.Enclosing{Self: r.class.Name()}
	ref, ok := codex.ClassOf(e, src)
	return ok && strings.EqualFold(ref.Name, r.class.Name())
}

func (r *propertyReads) ownCall(method string, args ast.ArgList) {
	look, ok := r.class.Method(method)
	if !ok || look.Visibility() != symbols.Private && look.Member().Flags()&symbols.Final == 0 && !r.a.cb.Final(r.class.Name()) {
		return
	}
	r.handed(declared{member: look.Member(), look: look, class: r.class, name: method, kind: MethodCall, ok: true}, args)
}

func (r *propertyReads) handed(d declared, args ast.ArgList) {
	var given *givenValues
	for i, arg := range args.Args().All() {
		if !r.names(arg.Value()) || arg.Unpack() {
			continue
		}
		p, ok := memberParam(d.member, i, arg.Name().Span().Text(r.a.src.Text))
		if !ok || p.Flags()&symbols.ByRef != 0 {
			return
		}
		if given == nil {
			if given = r.a.givenHandling(d); given == nil {
				return
			}
		}
		r.follow(arg.Value(), given.handled(p.Name()))
	}
}

func comparesOnly(op token.Kind) bool {
	switch op {
	case token.IsIdentical, token.IsNotIdentical, token.IsEqual, token.IsNotEqual, token.BooleanAnd, token.BooleanOr:
		return true
	}
	return false
}
