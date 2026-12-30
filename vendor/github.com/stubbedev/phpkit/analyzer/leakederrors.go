package analyzer

import (
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) leaks(c codex.Code, at ast.Span) {
	if !a.reports(codes(UncaughtError)) {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for _, name := range a.leakedBy(c) {
		a.typeBuf = append(a.typeBuf, a.arena.Named(name, types.Exact))
	}
	if len(a.typeBuf) > mark {
		a.provenCaught(a.arena.Union(a.typeBuf[mark:]...), at)
	}
}

func (a *Analyzer) overrideThrows(o *overriding) {
	if a.reports(codes(UncaughtError)) && !constructor(o.look.Member()) {
		a.throwsInstead(a.inheritedThrows(o.look), a.inheritedThrows(o.prototype.look), o.head, subject{class: o.k.Name(), name: o.look.Name()}, subject{class: o.owner.Name(), name: o.prototype.look.Name()})
	}
}

func (a *Analyzer) overrideHookThrows(k codex.Class, head ast.Span) {
	if !a.reports(codes(UncaughtError)) {
		return
	}
	for look := range a.unchecked(k, hookedInheritance) {
		m := look.Member()
		if m.Kind() != symbols.Property || m.Stated()&codex.HookedProperty == 0 {
			continue
		}
		at := head
		if look.Declaring() == k.Decl() {
			at = memberHead(m)
		}
		for inherited := range a.prototypes(k, m) {
			if inherited.Member() == m {
				continue
			}
			for _, hook := range [...]hookKind{getHook, setHook} {
				a.throwsInstead(hook.of(m), hook.of(inherited.Member()), at, subject{name: memberSubject(k.Name(), m)}, subject{name: memberSubject(inherited.Declaring().Name(), inherited.Member())})
			}
		}
	}
}

func (a *Analyzer) throwsInstead(own, inherited codex.Code, at ast.Span, by, instead subject) {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for t := range inherited.Throws() {
		a.typeBuf = append(a.typeBuf, a.expand(a.arena.Import(t)))
	}
	promised := a.typeBuf[mark:]
	for t := range own.Throws() {
		for atom := range a.expand(a.arena.Import(t)).Atoms() {
			if atom.Kind() != types.KindVoid && !a.declares(promised, atom) {
				a.breach(UncaughtError, at, msgThrowsInstead, by, atom, instead)
			}
		}
	}
}

func (a *Analyzer) leakedBy(c codex.Code) []string {
	s := leakSearch{a: a, failure: a.arena.Named(token.TextError, types.Exact), restsOn: restsOnNone}
	return s.visit(c)
}

const msgThrowsInstead = "%s can throw %s, which %s does not declare"

// leakSearch follows the calls that code makes. Open is the code that is followed and is not
// done: that which calls each other is done together, with the first of it that was met. RestsOn
// is the outermost of it, by its place in there, that was met again.
type leakSearch struct {
	a       *Analyzer
	failure types.Type
	open    []codex.Code
	restsOn int
}

func (s *leakSearch) visit(c codex.Code) []string {
	if s.a.cb.Builtin(c.File()) {
		return nil
	}
	if tagged(c) {
		w := leakWalk{leakSearch: s, of: c}
		for t := range c.Throws() {
			w.errors(s.a.expand(s.a.arena.Import(t)))
		}
		return w.leaked
	}
	if !s.a.readable(c.File()) {
		return nil
	}
	if known, ok := s.a.leakedOf(c); ok {
		if at := slices.Index(s.open, c); at >= 0 {
			s.restsOn = min(s.restsOn, at)
		}
		return known
	}
	at, outer := len(s.open), s.restsOn
	s.open, s.restsOn = append(s.open, c), restsOnNone
	s.a.leaked[c] = nil
	s.a.leaked[c] = s.leaving(c)
	restsOn := s.restsOn
	s.restsOn = outer
	if restsOn < at {
		s.restsOn = min(outer, restsOn)
		return s.a.leaked[c]
	}
	together := s.open[at:]
	if restsOn == at {
		s.settle(together)
	}
	s.open, s.restsOn = s.open[:at], outer
	s.a.keepLeaked(together)
	return s.a.leaked[c]
}

// settle repeats what code that calls each other leaks until it is all that any of it does.
// The names are sorted where the order would be that in which the code was met.
func (s *leakSearch) settle(together []codex.Code) {
	for grows := true; grows; {
		grows = false
		for _, c := range together {
			if leaked := s.leaving(c); len(leaked) != len(s.a.leaked[c]) {
				s.a.leaked[c], grows = leaked, true
			}
		}
	}
	if len(together) == 1 {
		return
	}
	for _, c := range together {
		slices.Sort(s.a.leaked[c])
	}
}

// leaving reads the body of some code. What that asks for is noted for the file that it is in,
// on whose bodies those rest that ask what it leaks.
func (s *leakSearch) leaving(c codex.Code) []string {
	defer s.a.enterFile(c.File())()
	w := leakWalk{leakSearch: s, of: c, typesRestOn: restsOnNone}
	in := s.a.fileInput(c.File())
	defer s.a.notingIn(in.Asks)()
	w.body, w.src = bodyOf(in, c), codex.Source{Path: in.Scan.Path(), Text: in.Src, Names: in.Names}
	if w.body.IsNil() {
		return nil
	}
	if k, ok := s.a.enclosingClass(c.Member); ok {
		w.src.In = k.Decl().Enclosing()
	}
	s.a.searches(w.body)
	w.walk(w.body)
	return w.leaked
}

func (a *Analyzer) enclosingClass(m codex.Member) (codex.Class, bool) {
	var around codex.ClassLike
	found := false
	for c := range m.File().Classes() {
		if c.Span().Start <= m.Span().Start && m.Span().End <= c.Span().End && (!found || c.Span().Start > around.Span().Start) {
			around, found = c, true
		}
	}
	if !found {
		return codex.Class{}, false
	}
	return a.cb.Declared(around), true
}

func bodyOf(in Input, c codex.Code) ast.Node {
	if c.Accessor == codex.NoAccessor {
		return declaredBody(in.Tree, c.Member).Node()
	}
	var body ast.Node
	ast.Walk(in.Tree.Program(), func(n ast.Node) bool {
		if h, ok := ast.As[ast.PropertyHook](n); ok && c.Span().Start <= n.Span().Start && n.Span().End <= c.Span().End &&
			codex.IsHook(h, token.TextHookSet, in.Src) == (c.Accessor == codex.Setter) {
			body = h.Body()
		}
		return body.IsNil() && n.Span().Start <= c.Span().End && c.Span().Start <= n.Span().End
	})
	return body
}

func declaredBody(tree *ast.File, m codex.Member) ast.Block {
	if method := declarationAt[ast.Method](tree, m.Span()); !method.IsNil() {
		return method.Body()
	}
	return declarationAt[ast.FunctionDecl](tree, m.Span()).Body()
}

type leakWalk struct {
	*leakSearch
	of        codex.Code
	body      ast.Node
	src       codex.Source
	leaked    []string
	caught    []caughtError
	assigned  map[string][]ast.Expr
	mentioned map[string]int
	resolving []string
	// typed are the types of the calls and the properties read, and heldBy those of variables,
	// but for those that depend on a variable which was being resolved: typesRestOn is the
	// outermost of these in resolving that was met.
	typed       map[ast.NodeID]types.Type
	heldBy      map[string]types.Type
	typesRestOn int
}

const restsOnNone = math.MaxInt

type caughtError struct {
	name   string
	errors []string
}

func (w *leakWalk) walk(n ast.Node) {
	if n.IsNil() {
		return
	}
	ast.WalkOwnCode(n, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		case ast.KindTry:
			w.try(ast.Narrow[ast.Try](n))
			return false
		case ast.KindThrow:
			w.thrown(ast.Narrow[ast.Throw](n).Operand())
		case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
			w.raised(ast.Narrow[ast.Expr](n))
			w.eachCalled(ast.Narrow[ast.Expr](n), func(c called) { w.add(w.visit(c.throws)...) })
		case ast.KindPropertyFetch:
			w.eachProperty(ast.Narrow[ast.PropertyFetch](n), func(look codex.Lookup) {
				if look.Member().Stated()&codex.GetHook != 0 {
					w.add(w.visit(getHook.of(look.Member()))...)
				}
			})
		case ast.KindAssign:
			if target, ok := ast.As[ast.PropertyFetch](ast.Narrow[ast.Assign](n).Target()); ok {
				w.eachProperty(target, func(look codex.Lookup) {
					if look.Member().Stated()&codex.SetHook != 0 {
						w.add(w.visit(setHook.of(look.Member()))...)
					}
				})
			}
		}
		return true
	})
}

func (w *leakWalk) try(t ast.Try) {
	if last := t.Finally(); last.IsNil() || !ast.HasReturn(last) {
		outer, mark := w.leaked, len(w.caught)
		w.leaked = nil
		w.walk(t.Body().Node())
		left := w.leaked
		w.leaked = outer
		for _, c := range t.Catches().All() {
			var caught caughtError
			caught, left = w.catch(c, left)
			w.caught = append(w.caught, caught)
			w.walk(c.Body().Node())
			w.caught = w.caught[:mark]
		}
		w.add(left...)
	}
	w.walk(t.Finally().Node())
}

func (w *leakWalk) catch(c ast.Catch, thrown []string) (caughtError, []string) {
	caught := caughtError{name: ast.VariableName(w.src.Text, c.Var())}
	var left []string
	taken := make([]bool, len(thrown))
	for _, name := range c.Types().All() {
		r, ok := codex.ClassNamed(name, w.src)
		if !ok {
			continue
		}
		t := w.a.referred(r)
		if name, ok := w.errorNamed(t); ok {
			caught.errors = append(caught.errors, name)
		}
		for i, e := range thrown {
			taken[i] = taken[i] || w.a.check.Contains(t, w.a.arena.Named(e, types.Exact))
		}
	}
	for i, e := range thrown {
		if taken[i] {
			caught.errors = append(caught.errors, e)
		} else {
			left = append(left, e)
		}
	}
	return caught, left
}

func (w *leakWalk) add(names ...string) {
	for _, name := range names {
		if !slices.Contains(w.leaked, name) {
			w.leaked = append(w.leaked, name)
		}
	}
}

func (w *leakWalk) thrown(operand ast.Expr) {
	if v, ok := ast.As[ast.Variable](operand); ok {
		name := ast.VariableName(w.src.Text, v)
		for _, c := range slices.Backward(w.caught) {
			if c.name == name {
				w.add(c.errors...)
				return
			}
		}
	}
	w.errors(w.typeOf(operand))
}

func (w *leakWalk) errors(t types.Type) {
	if t.IsNil() {
		return
	}
	for atom := range t.Atoms() {
		if name, ok := w.errorNamed(atom); ok {
			w.add(name)
		} else if atom.Kind() == types.KindNamed && strings.EqualFold(atom.Class(), token.TextThrowable) {
			w.add(token.TextError)
		}
	}
}

func (w *leakWalk) raised(e ast.Expr) {
	switch e.Kind() {
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		if fn, ok := w.functionOf(call); ok {
			w.raisedBy(subject{name: fn.Name()}, fn, call.Args(), func(c thrownCall) types.Type {
				thrown, _, _ := w.a.thrownByBuiltin(fn, c)
				return thrown
			})
		}
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		w.eachReceived(w.typeOf(m.Object()), m.Name(), func(look codex.Lookup) { w.raisedByMethod(look, m.Args()) })
	case ast.KindStaticCall:
		m := ast.Narrow[ast.StaticCall](e)
		w.eachReceived(w.referred(m.Class()), m.Name(), func(look codex.Lookup) { w.raisedByMethod(look, m.Args()) })
	case ast.KindNew:
		if look, _, ok := w.constructor(e); ok {
			w.raisedByMethod(look, ast.Narrow[ast.New](e).Args())
		}
	}
}

func (w *leakWalk) raisedByMethod(look codex.Lookup, given ast.ArgList) {
	w.raisedBy(calledMethod(look), look.Member(), given, func(c thrownCall) types.Type {
		thrown, _, _ := w.a.thrownByMethod(look, c)
		return thrown
	})
}

func (w *leakWalk) raisedBy(by subject, m codex.Member, given ast.ArgList, thrown func(c thrownCall) types.Type) {
	if !w.a.cb.Builtin(m.File()) {
		return
	}
	args, known := w.arguments(given)
	if !known {
		return
	}
	if args, _, known = w.a.inParameterOrder(m, args); !known {
		return
	}
	c := thrownCall{from: w.a, args: args}
	w.a.eachRaised(by, c, w.errors)
	w.errors(thrown(c))
}

func (w *leakWalk) arguments(list ast.ArgList) ([]argument, bool) {
	args := make([]argument, 0, list.Args().Len())
	for _, arg := range list.Args().All() {
		t := w.unchecked(arg.Value())
		if t.IsNil() || arg.Unpack() {
			return nil, false
		}
		g := argument{valued: documented(t)}
		if !arg.Name().IsNil() {
			g.name = arg.Name().Span().Text(w.src.Text)
		}
		if arg.Value().Kind() == ast.KindLiteral {
			g.value = arg.Value()
		}
		args = append(args, g)
	}
	return args, !list.RestPlaceholder()
}

func (w *leakWalk) unchecked(e ast.Expr) types.Type {
	switch e.Kind() {
	case ast.KindLiteral:
		return codex.LiteralType(w.a.arena, ast.Narrow[ast.Literal](e), w.src.Text)
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](e); u.Op() == token.Minus && u.Operand().Kind() == ast.KindLiteral {
			return w.a.arithmetic(token.Minus, w.a.arena.IntLit(0), w.unchecked(u.Operand()))
		}
	case ast.KindVariable:
		if name := ast.VariableName(w.src.Text, ast.Narrow[ast.Variable](e)); w.mentions()[name] == 1 && w.awaits(name) {
			return w.held(name)
		}
	}
	return types.Type{}
}

func (w *leakWalk) awaits(name string) bool {
	for p := range w.of.Params() {
		if p.Name() == name {
			return p.Flags()&(symbols.Optional|symbols.Variadic) == 0
		}
	}
	return false
}

func (w *leakWalk) mentions() map[string]int {
	if w.mentioned == nil {
		w.mentioned = map[string]int{}
		ast.Walk(w.body, func(n ast.Node) bool {
			if v, ok := ast.As[ast.Variable](n); ok {
				w.mentioned[ast.VariableName(w.src.Text, v)]++
			}
			return true
		})
	}
	return w.mentioned
}

func (w *leakWalk) errorNamed(atom types.Type) (string, bool) {
	if atom.Kind() != types.KindNamed || !w.a.check.Contains(w.failure, atom) {
		return token.TextNone, false
	}
	k, ok := w.a.classNamed(atom.Class())
	return k.Name(), ok
}

type called struct {
	throws  codex.Code
	returns types.Type
}

func (w *leakWalk) eachCalled(e ast.Expr, visit func(called)) {
	switch e.Kind() {
	case ast.KindCall:
		if fn, ok := w.functionOf(ast.Narrow[ast.Call](e)); ok {
			visit(called{throws: fn.Code(), returns: w.a.functionReturnType(fn)})
		}
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](e)
		w.eachMethod(w.typeOf(m.Object()), m.Name(), visit)
	case ast.KindStaticCall:
		m := ast.Narrow[ast.StaticCall](e)
		w.eachMethod(w.referred(m.Class()), m.Name(), visit)
	case ast.KindNew:
		if look, object, ok := w.constructor(e); ok {
			visit(called{throws: w.a.inheritedThrows(look), returns: object})
		}
	}
}

func (w *leakWalk) functionOf(call ast.Call) (codex.Member, bool) {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return codex.Member{}, false
	}
	fn, _, found := w.a.functionIn(w.src, fetch.Name())
	return fn, found
}

func (w *leakWalk) constructor(e ast.Expr) (look codex.Lookup, object types.Type, ok bool) {
	object = w.typeOf(e)
	if object.IsNil() {
		return codex.Lookup{}, object, false
	}
	k, ok := w.a.classNamed(object.Class())
	if !ok {
		return codex.Lookup{}, object, false
	}
	look, ok = k.Method(token.TextConstructor)
	return look, object, ok
}

func (w *leakWalk) eachMethod(object types.Type, name ast.Expr, visit func(called)) {
	w.eachReceived(object, name, func(look codex.Lookup) {
		visit(called{throws: w.a.inheritedThrows(look), returns: w.a.memberType(look)})
	})
}

func (w *leakWalk) eachReceived(object types.Type, name ast.Expr, visit func(codex.Lookup)) {
	if method, named := codex.MemberName(name, w.src.Text); named {
		w.a.eachReceived(object, method, func(_ codex.Class, look codex.Lookup) { visit(look) })
	}
}

func (w *leakWalk) eachProperty(p ast.PropertyFetch, visit func(codex.Lookup)) {
	name, named := codex.PropertyName(p, w.src.Text)
	if !named {
		return
	}
	object := w.typeOf(p.Object())
	if object.IsNil() {
		return
	}
	for atom := range object.Atoms() {
		if atom.Kind() != types.KindNamed {
			continue
		}
		if k, ok := w.a.classNamed(atom.Class()); ok {
			if look, ok := k.Property(name); ok {
				visit(look)
			}
		}
	}
}

func (w *leakWalk) referred(class ast.Expr) types.Type {
	if r, ok := codex.ClassOf(class, w.src); ok {
		return w.a.arena.Named(r.Name, types.Exact)
	}
	return w.typeOf(class)
}

func (w *leakWalk) typeOf(e ast.Expr) types.Type {
	switch e.Kind() {
	case ast.KindVariable:
		return w.held(ast.VariableName(w.src.Text, ast.Narrow[ast.Variable](e)))
	case ast.KindNew:
		if n := ast.Narrow[ast.New](e); n.Anonymous().IsNil() {
			if r, ok := codex.ClassOf(n.Class(), w.src); ok {
				return w.a.arena.Named(r.Name, types.Exact)
			}
		}
	case ast.KindAssign:
		return w.typeOf(ast.Narrow[ast.Assign](e).Value())
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		if t.Then().IsNil() {
			return w.either(t.Cond(), t.Else())
		}
		return w.either(t.Then(), t.Else())
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](e); b.Op() == token.Coalesce {
			return w.either(b.Left(), b.Right())
		}
	case ast.KindPropertyFetch, ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return w.typeOnce(e)
	}
	return types.Type{}
}

// typeOnce gives the type of a call or a property, for which each one in a chain asks that of the
// one before.
func (w *leakWalk) typeOnce(e ast.Expr) types.Type {
	t, known := w.typed[e.ID()]
	if known {
		return t
	}
	t, restsOn := w.resting(func() types.Type { return w.typeFound(e) })
	if restsOn != restsOnNone {
		w.typesRestOn = min(w.typesRestOn, restsOn)
		return t
	}
	if w.typed == nil {
		w.typed = map[ast.NodeID]types.Type{}
	}
	w.typed[e.ID()] = t
	return t
}

func (w *leakWalk) typeFound(e ast.Expr) types.Type {
	var found []types.Type
	if p, ok := ast.As[ast.PropertyFetch](e); ok {
		w.eachProperty(p, func(look codex.Lookup) { found = append(found, w.a.memberType(look)) })
	} else {
		w.eachCalled(e, func(c called) { found = append(found, c.returns) })
	}
	return w.together(found)
}

func (w *leakWalk) either(of ...ast.Expr) types.Type {
	found := make([]types.Type, 0, len(of))
	for _, e := range of {
		found = append(found, w.typeOf(e))
	}
	return w.together(found)
}

func (w *leakWalk) together(found []types.Type) types.Type {
	found = slices.DeleteFunc(found, types.Type.IsNil)
	if len(found) == 0 {
		return types.Type{}
	}
	return w.a.arena.Union(found...)
}

func (w *leakWalk) held(name string) types.Type {
	switch {
	case name == token.TextThis && w.src.In.Self != token.TextNone:
		return w.a.arena.Named(w.src.In.Self, types.Exact)
	}
	if t, known := w.heldBy[name]; known {
		return t
	}
	if at := slices.Index(w.resolving, name); at >= 0 {
		w.typesRestOn = min(w.typesRestOn, at)
		return types.Type{}
	}
	at := len(w.resolving)
	w.resolving = append(w.resolving, name)
	t, restsOn := w.resting(func() types.Type { return w.given(name) })
	w.resolving = w.resolving[:at]
	if restsOn < at {
		w.typesRestOn = min(w.typesRestOn, restsOn)
		return t
	}
	if w.heldBy == nil {
		w.heldBy = map[string]types.Type{}
	}
	w.heldBy[name] = t
	return t
}

// resting tells what a type rests on beside the type itself.
func (w *leakWalk) resting(find func() types.Type) (types.Type, int) {
	outer := w.typesRestOn
	w.typesRestOn = restsOnNone
	t := find()
	restsOn := w.typesRestOn
	w.typesRestOn = outer
	return t, restsOn
}

// given gives the type of all that a variable is assigned or passed.
func (w *leakWalk) given(name string) types.Type {
	values := w.assignments()[name]
	for _, value := range values {
		w.a.searches(value.Node())
	}
	assigned := w.either(values...)
	for p := range w.of.Params() {
		if p.Name() == name {
			return w.together([]types.Type{assigned, w.a.described(w.a.arena.Import(p.Native()), w.a.arena.Import(p.DocType()))})
		}
	}
	return assigned
}

func (w *leakWalk) assignments() map[string][]ast.Expr {
	if w.assigned != nil {
		return w.assigned
	}
	w.assigned = map[string][]ast.Expr{}
	ast.WalkOwnCode(w.body, func(n ast.Node) bool {
		if as, ok := ast.As[ast.Assign](n); ok {
			if v, ok := ast.As[ast.Variable](as.Target()); ok {
				name := ast.VariableName(w.src.Text, v)
				w.assigned[name] = append(w.assigned[name], as.Value())
			}
		}
		return n.Kind() != ast.KindClosure && n.Kind() != ast.KindFunctionDecl
	})
	return w.assigned
}

// leakedErrors are what some code leaks, for an analyzer that is so strict.
type leakedErrors struct {
	names []string
	from  *codex.File
}

type leakedKey struct {
	code   codex.Code
	strict Strictness
}

// sharesFindings tells whether what is found of a body is the same for the other files, as their
// bodies are at hand too and no class of the file stands for another.
func (a *Analyzer) sharesFindings() bool { return a.load != nil && !a.twin.analysed() }

func (a *Analyzer) leakedOf(c codex.Code) ([]string, bool) {
	names, known := a.leaked[c]
	if known || !a.sharesFindings() {
		return names, known
	}
	if names, known = a.inferences().leakedOf(leakedKey{c, a.strict}); known {
		a.leaked[c] = names
	}
	return names, known
}

func (a *Analyzer) keepLeaked(by []codex.Code) {
	if !a.sharesFindings() {
		return
	}
	i := a.inferences()
	i.lock.Lock()
	defer i.lock.Unlock()
	for _, c := range by {
		i.leaked[leakedKey{c, a.strict}] = leakedErrors{names: a.leaked[c], from: c.File()}
	}
}

func (i *Inferences) leakedOf(key leakedKey) ([]string, bool) {
	i.lock.Lock()
	defer i.lock.Unlock()
	found, ok := i.leaked[key]
	return found.names, ok
}
