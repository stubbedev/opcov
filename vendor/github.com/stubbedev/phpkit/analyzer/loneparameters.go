package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// bodyVariable is a variable of one of the bodies of a class.
type bodyVariable struct {
	body int32
	name string
}

// loneParameters tells of the parameters by reference of the private methods of a class which
// of them no other code can write to while the method runs: each caller is known and hands over
// a variable of its own that nothing else refers to.
type loneParameters struct {
	// bodies has the methods with such parameters, by their names in lower case.
	bodies  map[string]int32
	numbers map[bodyVariable]int32
	reached []reachedBy
	unknown bool
}

// reachedBy tells what other code may do to a variable: its body leaves a reference to it
// behind, or it is itself a reference to what other code reaches.
type reachedBy uint8

const (
	reachedByLeft reachedBy = 1 << iota
	reachedByCaller
)

// lending is a variable that is handed to a parameter by reference.
type lending struct{ from, to int32 }

// lentAlone tells whether a variable of the function is a parameter by reference that no code
// but the function and its caller can write to.
func (a *Analyzer) lentAlone(name string) bool {
	if !a.fn.inClass || a.fn.closure || a.fn.class.Decl().Kind() == symbols.Trait || a.fn.member.Visibility() != symbols.Private {
		return false
	}
	lone := a.loneParametersOf(a.fn.class)
	body, ok := lone.bodies[strings.ToLower(a.fn.member.Name())]
	if !ok || lone.unknown {
		return false
	}
	number, ok := lone.numbers[bodyVariable{body: body, name: name}]
	return ok && lone.reached[number] == 0 && !a.cb.MovedCodeReaches(a.fn.class.Name(), a.fn.member.Name())
}

func (a *Analyzer) loneParametersOf(k codex.Class) loneParameters {
	a.readsTwin(k.Decl().File())
	if found, ok := a.lone[k.Name()]; ok {
		return found
	}
	w := lendWalk{a: a, class: k}
	w.walkClass()
	a.lone[k.Name()] = w.found
	return w.found
}

// lendWalk reads the bodies of a class for what refers to their variables.
type lendWalk struct {
	a        *Analyzer
	class    codex.Class
	site     bodySite
	found    loneParameters
	lendings []lending
	bodies   int32
}

func (w *lendWalk) walkClass() {
	k := w.class
	for look := range k.OwnMembers() {
		w.declare(look)
	}
	if len(w.found.bodies) == 0 {
		return
	}
	if !w.a.traitsFollowed(k) || !w.walkCode(k) {
		w.found.unknown = true
		return
	}
	for name := range k.Decl().Traits() {
		if trait, ok := w.a.cb.Class(name); !ok || !w.walkCode(trait) {
			w.found.unknown = true
			return
		}
	}
	w.settle()
}

// declare notes the parameters by reference of a method that only code of the class can call.
func (w *lendWalk) declare(look codex.Lookup) {
	m := look.Member()
	if m.Kind() != symbols.Method || !takesInferred(look) || !handsReference(m) {
		return
	}
	if w.found.bodies == nil {
		w.found.bodies, w.found.numbers = map[string]int32{}, map[bodyVariable]int32{}
	}
	body := w.body()
	w.found.bodies[strings.ToLower(m.Name())] = body
	for p := range m.Params() {
		if p.Flags()&symbols.ByRef != 0 {
			w.number(body, p.Name())
		}
	}
}

func handsReference(m codex.Member) bool {
	for p := range m.Params() {
		if p.Flags()&symbols.ByRef != 0 {
			return true
		}
	}
	return false
}

func (w *lendWalk) body() int32 {
	w.bodies++
	return w.bodies
}

func (w *lendWalk) number(body int32, name string) int32 {
	at := bodyVariable{body: body, name: name}
	number, ok := w.found.numbers[at]
	if !ok {
		number = int32(len(w.found.reached))
		w.found.numbers[at] = number
		w.found.reached = append(w.found.reached, 0)
	}
	return number
}

// walkCode reads what the class or one of its traits declares.
func (w *lendWalk) walkCode(declaring codex.Class) bool {
	site, tree, ok := w.a.siteIn(w.class, declaring)
	if !ok {
		return false
	}
	for _, member := range classDeclAt(tree, declaring.Decl().Span()).Members.All() {
		w.site = site
		if m, ok := ast.As[ast.Method](member); ok {
			w.method(m)
			continue
		}
		w.site.body = member.Node()
		w.walk(member.Node(), lendFrame{body: w.body()})
	}
	return !w.found.unknown
}

// lendFrame is the body that is read, and whether it returns by reference.
type lendFrame struct {
	body  int32
	byRef bool
}

func (w *lendWalk) method(m ast.Method) {
	look, ok := w.class.Method(m.Name().Span().Text(w.site.src.Text))
	if !ok || look.Member().Span() != m.Span() || m.Body().IsNil() {
		return
	}
	body, private := w.found.bodies[strings.ToLower(look.Name())]
	if !private {
		body = w.body()
	}
	w.site.member, w.site.body = look.Member(), m.Body().Node()
	in := lendFrame{body: body, byRef: m.ByRef()}
	for _, p := range m.Params().All() {
		if p.ByRef() && (!private || p.Variadic()) {
			w.leaves(p.Var().Expr(), in)
		}
	}
	w.walk(m.Node(), in)
}

func (w *lendWalk) walk(root ast.Node, in lendFrame) {
	ast.Walk(root, func(n ast.Node) bool {
		if n.ID() == root.ID() {
			w.enter(n, in)
			return true
		}
		switch n.Kind() {
		case ast.KindClosure:
			c := ast.Narrow[ast.Closure](n)
			inner := lendFrame{body: w.body(), byRef: c.ByRef()}
			for _, use := range c.Uses().All() {
				if use.ByRef() {
					w.leaves(use.Var().Expr(), in)
					w.leaves(use.Var().Expr(), inner)
				}
			}
			w.lambda(c.Params(), c.Body().Node(), inner)
			return false
		case ast.KindArrowFunction:
			f := ast.Narrow[ast.ArrowFunction](n)
			inner := lendFrame{body: w.body(), byRef: f.ByRef()}
			if f.ByRef() {
				w.leaves(f.Body(), inner)
			}
			w.lambda(f.Params(), f.Body().Node(), inner)
			return false
		}
		w.enter(n, in)
		return !w.found.unknown
	})
}

func (w *lendWalk) lambda(params ast.Nodes[ast.Param], body ast.Node, in lendFrame) {
	outer := w.site
	defer func() { w.site = outer }()
	w.site.member, w.site.body = codex.Member{}, body
	for _, p := range params.All() {
		if p.ByRef() {
			w.leaves(p.Var().Expr(), in)
		}
		if !p.Default().IsNil() {
			w.walk(p.Default().Node(), in)
		}
	}
	w.walk(body, in)
}

func (w *lendWalk) enter(n ast.Node, in lendFrame) {
	src := w.site.src.Text
	switch n.Kind() {
	case ast.KindInclude, ast.KindEval, ast.KindVariableVariable:
		w.found.unknown = true
	case ast.KindLiteral:
		if text, ok := ast.StringValue(ast.Narrow[ast.Expr](n), src); ok {
			w.named(text)
		}
	case ast.KindGlobal, ast.KindStaticVar:
		ast.Children(n, func(c ast.Node) { w.leaves(ast.Narrow[ast.Expr](c), in) })
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](n); as.ByRef() {
			w.leaves(as.Target(), in)
			w.leaves(as.Value(), in)
		} else if codex.AssignTargets(as.Target(), func(ast.Expr) {}) {
			w.leaves(as.Value(), in)
			codex.AssignTargets(as.Target(), func(target ast.Expr) { w.leaves(target, in) })
		}
	case ast.KindForeach:
		if f := ast.Narrow[ast.Foreach](n); codex.AssignTargets(f.Value(), func(ast.Expr) {}) || f.ByRef() {
			w.leaves(f.Subject(), in)
			codex.AssignTargets(f.Value(), func(target ast.Expr) { w.leaves(target, in) })
		}
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			w.leaves(item.Value(), in)
		}
	case ast.KindArray:
		w.found.unknown = w.found.unknown || pairsUntold(ast.Narrow[ast.Array](n), w.ownObject)
	case ast.KindReturn:
		if in.byRef {
			w.leaves(ast.Narrow[ast.Return](n).Value(), in)
		}
	case ast.KindYield:
		if in.byRef {
			w.leaves(ast.Narrow[ast.Yield](n).Value(), in)
		}
	case ast.KindCall:
		w.found.unknown = w.found.unknown || codex.CallsByName(ast.Narrow[ast.Call](n), src)
		w.lends(n, in)
	case ast.KindNew:
		w.lends(n, in)
	case ast.KindMethodCall:
		c := ast.Narrow[ast.MethodCall](n)
		w.calls(n, c.Name(), c.Args(), codex.IsThis(c.Object(), src), in)
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](n)
		k, ok := w.a.siteClass(w.site, c.Class())
		w.calls(n, c.Name(), c.Args(), ok && k.Name() == w.class.Name() && !codex.ParentNamed(c.Class(), w.site.src), in)
	}
}

func (w *lendWalk) ownObject(e ast.Expr) bool {
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok {
		return codex.IsThis(e, w.site.src.Text)
	}
	k, known := w.a.siteClass(w.site, fetch.Class())
	return !known || k.Extends(w.class.Name())
}

// named notes a method that a string may be the name of.
func (w *lendWalk) named(text string) {
	if body, ok := w.found.bodies[strings.ToLower(methodIn(text))]; ok {
		w.anyone(body)
	}
}

// anyone notes that a method may be called with anything.
func (w *lendWalk) anyone(body int32) {
	for at, number := range w.found.numbers {
		if at.body == body {
			w.found.reached[number] |= reachedByCaller
		}
	}
}

// calls follows a call of a method, which is one of the class itself where own tells so.
func (w *lendWalk) calls(n ast.Node, name ast.Expr, args ast.ArgList, own bool, in lendFrame) {
	method, named := codex.MemberName(name, w.site.src.Text)
	if !named {
		w.found.unknown = true
		return
	}
	if body, ok := w.found.bodies[strings.ToLower(method)]; ok {
		w.handsTo(body, method, args, in)
		if own {
			return
		}
	}
	w.lends(n, in)
}

// handsTo notes what a private method is given by reference.
func (w *lendWalk) handsTo(body int32, method string, args ast.ArgList, in lendFrame) {
	look, _ := w.class.Method(method)
	if args.RestPlaceholder() {
		w.anyone(body)
		return
	}
	for i, arg := range args.Args().All() {
		if arg.Unpack() {
			w.anyone(body)
			w.leaves(arg.Value(), in)
			continue
		}
		p, ok := memberParam(look.Member(), i, argumentName(arg, w.site.src.Text))
		if !ok || p.Flags()&symbols.ByRef == 0 {
			continue
		}
		to := w.number(body, p.Name())
		if v, ok := ast.As[ast.Variable](arg.Value()); ok && !codex.IsThis(v.Expr(), w.site.src.Text) {
			w.lendings = append(w.lendings, lending{from: w.number(in.body, ast.VariableName(w.site.src.Text, v)), to: to})
			continue
		}
		w.found.reached[to] |= reachedByCaller
		w.leaves(arg.Value(), in)
	}
}

// lends notes the variables of which a call may keep a reference. Those that are known to keep
// none are the functions of PHP, but for a few. What get_defined_vars() gives still refers to
// the variables that something else refers to.
func (w *lendWalk) lends(n ast.Node, in lendFrame) {
	src := w.site.src.Text
	var few [fewTargets]declared
	targets, resolved := w.a.siteTargets(w.site, n, few[:0])
	if resolved && len(targets) == 1 && targets[0].kind == FunctionCall && w.a.cb.Builtin(targets[0].member.File()) {
		name := targets[0].builtinName()
		w.found.unknown = w.found.unknown || name == token.TextGetDefinedVars
		if !bindsVariables[name] && !onlyWalks[name] {
			return
		}
	}
	for i, arg := range handedArgs(n).All() {
		if !resolved || arg.Unpack() || takesByRef(targets, i, arg, src) {
			w.leaves(arg.Value(), in)
		}
	}
}

// onlyWalks are the functions of PHP that hand their callback the items of an array by
// reference.
var onlyWalks = map[string]bool{functionArrayWalk: true, functionArrayWalkRecursive: true}

// leaves notes that something may go on to refer to a variable or to an item in it.
func (w *lendWalk) leaves(e ast.Expr, in lendFrame) {
	if e.IsNil() {
		return
	}
	if v, ok := dimRoot(e); ok {
		w.found.reached[w.number(in.body, ast.VariableName(w.site.src.Text, v))] |= reachedByLeft
	}
}

// settle hands on what is known of the variables along the calls: what a method leaves a
// reference to its caller's variable is left as well, and what others reach of a variable they
// reach of the parameter it is handed to.
func (w *lendWalk) settle() {
	reached := w.found.reached
	for changed := true; changed; {
		changed = false
		for _, l := range w.lendings {
			if reached[l.to]&reachedByLeft != 0 && reached[l.from]&reachedByLeft == 0 {
				reached[l.from] |= reachedByLeft
				changed = true
			}
			if reached[l.from] != 0 && reached[l.to]&reachedByCaller == 0 {
				reached[l.to] |= reachedByCaller
				changed = true
			}
		}
	}
}
