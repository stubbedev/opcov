package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// propertyLosses names the properties that the code of a class may make null or unset, those
// that it may take items out of, and those that it may store an object in, or an array with
// one. What none of it does no other code can do to a property that only the class can write.
type propertyLosses struct {
	nulled  []string
	emptied []string
	filled  []string
	unknown bool
}

func (l *propertyLosses) add(property string, loses loss) {
	if loses&losesValue != 0 {
		l.nulled = addName(l.nulled, property)
	}
	if loses&losesItems != 0 {
		l.emptied = addName(l.emptied, property)
	}
	if loses&takesObject != 0 {
		l.filled = addName(l.filled, property)
	}
}

func (l *propertyLosses) join(other propertyLosses) {
	l.nulled, l.emptied = addNames(l.nulled, slices.Values(other.nulled)), addNames(l.emptied, slices.Values(other.emptied))
	l.filled = addNames(l.filled, slices.Values(other.filled))
	l.unknown = l.unknown || other.unknown
}

func (l *propertyLosses) keepsValue(property string) bool {
	return !l.unknown && !slices.Contains(l.nulled, property)
}

func (l *propertyLosses) keepsItems(property string) bool {
	return l.keepsValue(property) && !slices.Contains(l.emptied, property)
}

// holdsNoObject tells whether a property never held an object, nor an array with one.
func (l *propertyLosses) holdsNoObject(property string) bool {
	return !l.unknown && !slices.Contains(l.filled, property)
}

// loss is what a write may do to what is known of a property.
type loss uint8

const (
	losesValue loss = 1 << iota
	losesItems
	takesObject
)

const (
	losesHeld = losesValue | losesItems
	losesAny  = losesHeld | takesObject
)

// lossesOf gives what the code of a class may take from its properties.
func (a *Analyzer) lossesOf(k codex.Class) *propertyLosses {
	a.readsTwin(k.Decl().File())
	if found, ok := a.losses[k.Name()]; ok {
		return found
	}
	w := lossWalk{a: a, class: k}
	w.walkClass()
	if w.remakes {
		w.found.join(w.making)
	}
	a.losses[k.Name()] = &w.found
	return &w.found
}

// lossWalk reads the code of a class. What the methods write on their object that PHP calls as
// it makes or destroys one goes to making: it counts only where the class calls one of them by
// its name.
type lossWalk struct {
	a       *Analyzer
	class   codex.Class
	site    bodySite
	found   propertyLosses
	making  propertyLosses
	remakes bool
	// asked are the variables that are being asked what they hold.
	asked []string
}

var lifeMethods = [...]string{token.TextConstructor, token.TextCloneMethod, token.TextWakeup, token.TextUnserializeMethod, token.TextDestructor}

func beginsOrEnds(method string) bool {
	return slices.ContainsFunc(lifeMethods[:], func(name string) bool { return strings.EqualFold(name, method) })
}

func (w *lossWalk) walkClass() {
	if !w.a.traitsFollowed(w.class) {
		w.found.unknown = true
		return
	}
	for look := range w.class.OwnMembers() {
		m := look.Member()
		if m.Stated()&codex.HookedProperty != 0 {
			w.found.unknown = true
		}
		if m.Kind() == symbols.Property && m.Flags()&symbols.Promoted != 0 {
			w.found.add(look.Name(), takesObject)
		}
		if m.Kind() != symbols.Method || m.Origin() != codex.Declared || m.Flags()&symbols.Abstract != 0 {
			continue
		}
		site, ok := w.a.methodSite(w.class, look)
		if !ok {
			w.found.unknown = true
		}
		if w.found.unknown {
			return
		}
		w.site = site
		w.walk(site.body, lossFrame{making: beginsOrEnds(m.Name()), byRef: m.Flags()&symbols.ByRef != 0})
	}
}

// lossFrame is the function whose code is walked: one that PHP calls as it makes or destroys
// the object, and one that returns by reference.
type lossFrame struct {
	making bool
	byRef  bool
}

func (w *lossWalk) walk(root ast.Node, in lossFrame) {
	ast.Walk(root, func(n ast.Node) bool {
		if n.ID() == root.ID() {
			w.enter(n, in)
			return true
		}
		switch n.Kind() {
		case ast.KindClosure:
			c := ast.Narrow[ast.Closure](n)
			w.walk(c.Body().Node(), lossFrame{byRef: c.ByRef()})
			return false
		case ast.KindArrowFunction:
			f := ast.Narrow[ast.ArrowFunction](n)
			if f.ByRef() {
				w.lost(f.Body(), losesAny, in)
			}
			w.walk(f.Body().Node(), lossFrame{byRef: f.ByRef()})
			return false
		}
		w.enter(n, in)
		return true
	})
}

func (w *lossWalk) enter(n ast.Node, in lossFrame) {
	switch n.Kind() {
	case ast.KindInclude, ast.KindEval:
		w.found.unknown = true
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](n); !as.ByRef() && codex.Destructured(as.Target()).Len() == 0 {
			w.lost(as.Target(), w.assigned(as), in)
			return
		}
	case ast.KindPostfix, ast.KindUnary:
		return
	case ast.KindForeach:
		if f := ast.Narrow[ast.Foreach](n); f.ByRef() {
			w.iterated(f)
			w.lost(f.Subject(), takesObject, in)
			w.lost(f.Value(), losesAny, in)
			return
		}
	case ast.KindUnset:
		for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
			w.taken(v, in)
		}
		return
	case ast.KindReturn:
		if in.byRef {
			w.lost(ast.Narrow[ast.Return](n).Value(), losesAny, in)
		}
	case ast.KindYield:
		if in.byRef {
			w.lost(ast.Narrow[ast.Yield](n).Value(), losesAny, in)
		}
	case ast.KindMethodCall:
		w.called(ast.Narrow[ast.MethodCall](n).Name())
	case ast.KindStaticCall:
		if c := ast.Narrow[ast.StaticCall](n); !codex.ParentNamed(c.Class(), w.site.src) {
			w.called(c.Name())
		}
	}
	w.lent(n, in)
	codex.WriteTargets(n, func(target ast.Expr) { w.lost(target, losesAny, in) })
}

func (w *lossWalk) called(name ast.Expr) {
	method, named := codex.MemberName(name, w.site.src.Text)
	w.remakes = w.remakes || !named || beginsOrEnds(method)
}

// assigned tells what a property loses, or takes, that is assigned as a whole.
func (w *lossWalk) assigned(as ast.Assign) loss {
	loses := losesItems
	switch as.Op() {
	case token.PlusEqual:
		loses = 0
	case token.Equals:
		if !w.a.neverNullValue(w.site, as.Value()) {
			loses = losesHeld
		}
	case token.CoalesceEqual:
		loses = 0
		if !w.a.neverNullValue(w.site, as.Value()) {
			loses = losesValue
		}
	}
	if !w.givesNoObject(as.Value(), itemRoot(as.Target())) {
		loses |= takesObject
	}
	return loses
}

// iterated follows a loop by reference, which leads to the properties of an object.
func (w *lossWalk) iterated(f ast.Foreach) {
	subject := f.Subject()
	if isProperty(itemRoot(subject)) || subject.Kind() == ast.KindArray {
		return
	}
	if v, ok := ast.As[ast.Variable](subject); ok {
		if p, ok := parameterNamed(w.site.member, ast.VariableName(w.site.src.Text, v)); ok && !p.Native().IsNil() && w.a.allOf(w.a.arena.Import(p.Native()), isArray) {
			return
		}
	}
	w.found.unknown = true
}

// taken follows unset(), which takes away a property or one of its items.
func (w *lossWalk) taken(v ast.Expr, in lossFrame) {
	d, ok := ast.As[ast.ArrayDimFetch](v)
	if !ok {
		w.lost(v, losesHeld, in)
		return
	}
	if isProperty(d.Array()) {
		w.lost(d.Array(), losesItems, in)
	}
}

// lent follows what a call may be given by reference.
func (w *lossWalk) lent(n ast.Node, in lossFrame) {
	w.a.eachLent(w.site, n, isWithinProperty, func(e ast.Expr) { w.lost(e, losesAny, in) })
}

func isWithinProperty(e ast.Expr) bool { return isProperty(itemRoot(e)) }

// lost notes what a property loses, or takes, that is written. A write to an item takes none
// away.
func (w *lossWalk) lost(target ast.Expr, loses loss, in lossFrame) {
	if target.IsNil() {
		return
	}
	if target.Kind() == ast.KindArrayDimFetch {
		target, loses = itemRoot(target), loses&takesObject
	}
	if loses == 0 || !isProperty(target) {
		return
	}
	src, into := w.site.src.Text, &w.found
	if p, ok := ast.As[ast.StaticPropertyFetch](target); ok {
		if p.Name().Kind() != ast.KindVariable {
			into.unknown = true
			return
		}
		into.add(ast.VariableName(src, ast.Narrow[ast.Variable](p.Name())), loses)
		return
	}
	p := ast.Narrow[ast.PropertyFetch](target)
	own := codex.IsThis(p.Object(), src)
	if !own && w.elsewhere(p.Object()) {
		return
	}
	name, named := codex.PropertyName(p, src)
	if own && in.making {
		into = &w.making
		if named {
			w.found.add(name, loses&takesObject)
		} else {
			w.found.unknown = true
		}
	}
	if !named {
		into.unknown = true
		return
	}
	into.add(name, loses)
}

// elsewhere tells whether an object is surely none that other code runs on: one that the body
// just made, or one of a class that shares no object with this one.
func (w *lossWalk) elsewhere(object ast.Expr) bool {
	if v, ok := ast.As[ast.Variable](object); ok {
		values, all := w.a.valuesAssigned(w.site, ast.VariableName(w.site.src.Text, v))
		made := func(e ast.Expr) bool { return e.Kind() == ast.KindClone || e.Kind() == ast.KindNew }
		_, given := parameterNamed(w.site.member, ast.VariableName(w.site.src.Text, v))
		if all && !given && len(values) > 0 && !slices.ContainsFunc(values, func(e ast.Expr) bool { return !made(e) }) {
			return true
		}
	}
	classes, ok := w.a.siteReceivers(w.site, object)
	own := w.a.arena.Named(w.class.Name(), types.Exact)
	return ok && !slices.ContainsFunc(classes, func(k codex.Class) bool {
		return !w.a.check.Disjoint(own, w.a.arena.Named(k.Name(), types.Exact))
	})
}

// givesNoObject tells whether an expression is written so that it gives no object and no array
// with one, if the property that it is stored in holds none.
func (w *lossWalk) givesNoObject(e, into ast.Expr) bool {
	each := func(of ...ast.Expr) bool {
		return !slices.ContainsFunc(of, func(e ast.Expr) bool { return !w.givesNoObject(e, into) })
	}
	switch e.Kind() {
	case ast.KindMagicConst, ast.KindInterpolatedString, ast.KindIsset, ast.KindEmpty, ast.KindInstanceOf:
		return true
	case ast.KindLiteral, ast.KindConstFetch:
		return codex.IsLiteral(e, w.site.src.Text)
	case ast.KindCast:
		c := ast.Narrow[ast.Cast](e)
		return c.Token() != token.ObjectCast && (c.Token() != token.ArrayCast || each(c.Operand()))
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](e)
		return u.Op() != token.At || each(u.Operand())
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return b.Op() != token.Pipe && (b.Op() != token.Coalesce && b.Op() != token.Plus || each(b.Left(), b.Right()))
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		return each(t.Else()) && (t.Then().IsNil() && each(t.Cond()) || !t.Then().IsNil() && each(t.Then()))
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			if !each(arm.Body()) {
				return false
			}
		}
		return true
	case ast.KindAssign:
		return each(ast.Narrow[ast.Assign](e).Value())
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if !item.IsNil() && (item.ByRef() || !each(item.Value())) {
				return false
			}
		}
		return true
	case ast.KindArrayDimFetch:
		return each(itemRoot(e))
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return w.sameProperty(e, into)
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return w.callGivesNoObject(e, into)
	case ast.KindVariable:
		return w.variableHoldsNoObject(ast.VariableName(w.site.src.Text, ast.Narrow[ast.Variable](e)), into)
	}
	return false
}

// sameProperty tells whether an expression reads the property that is written, of an object
// that runs the code or of the class.
func (w *lossWalk) sameProperty(e, into ast.Expr) bool {
	if p, ok := ast.As[ast.PropertyFetch](e); ok && !isThis(p.Object(), w.site.src.Text) {
		return false
	}
	return e.Kind() == into.Kind() && e.Span().Text(w.site.src.Text) == into.Span().Text(w.site.src.Text)
}

func (w *lossWalk) callGivesNoObject(e, into ast.Expr) bool {
	var few [fewTargets]declared
	targets, resolved := w.a.siteTargets(w.site, e.Node(), few[:0])
	if !resolved || len(targets) == 0 {
		return false
	}
	for _, d := range targets {
		if !w.targetGivesNoObject(d, e, into) {
			return false
		}
	}
	return true
}

func (w *lossWalk) targetGivesNoObject(d declared, call, into ast.Expr) bool {
	if d.kind != FunctionCall {
		return w.a.namesNoObject(w.a.memberType(d.look))
	}
	given := w.a.functionReturnType(d.member)
	return w.a.namesNoObject(given) || w.a.allOf(given, isPlainOrArray) && passesOn[d.builtinName()] && w.argumentsHoldNoObject(call, into)
}

// passesOn are the functions of PHP whose array has nothing in it but plain values and what they
// are given.
var passesOn = map[string]bool{
	functionArraySlice: true, functionArrayMerge: true, functionArrayFilter: true, functionArrayUnique: true, functionArrayReverse: true, functionArrayValues: true,
	functionUnpack: true,
}

func isPlainOrArray(atom types.Type) bool { return isScalar(atom) || isNull(atom) || isArray(atom) }

func (w *lossWalk) argumentsHoldNoObject(e, into ast.Expr) bool {
	for _, arg := range handedArgs(e.Node()).All() {
		if !w.givesNoObject(arg.Value(), into) {
			return false
		}
	}
	return true
}

// namesNoObject tells whether a type leaves no room for an object, also not in an array.
func (a *Analyzer) namesNoObject(t types.Type) bool {
	return !t.IsNil() && a.allOf(t, isPlainOrArray) && !a.holdsUnnamed(t, 0) && !a.carriesObject(t, 0)
}

// variableHoldsNoObject tells whether everything that a variable is given, as a whole or as an
// item, is written so that it gives no object. What it is given of itself adds nothing.
func (w *lossWalk) variableHoldsNoObject(name string, into ast.Expr) bool {
	if slices.Contains(w.asked, name) {
		return true
	}
	if name == token.TextThis {
		return false
	}
	w.asked = append(w.asked, name)
	defer func() { w.asked = w.asked[:len(w.asked)-1] }()
	p, given := parameterNamed(w.site.member, name)
	if given && (p.Flags()&symbols.ByRef != 0 || !w.a.namesNoObject(w.a.arena.Import(p.Native()))) {
		return false
	}
	values, all := w.a.valuesStored(w.site, func(e ast.Expr) bool { return w.a.rootedIn(w.site, e, name) })
	return all && (given || len(values) > 0) && !slices.ContainsFunc(values, func(e ast.Expr) bool { return !w.givesNoObject(e, into) })
}

func (a *Analyzer) rootedIn(site bodySite, e ast.Expr, name string) bool {
	v, ok := dimRoot(e)
	return ok && ast.VariableName(site.src.Text, v) == name
}

// valuesAssigned gives what a body assigns to a variable, and whether nothing else can write
// it.
func (a *Analyzer) valuesAssigned(site bodySite, name string) (values []ast.Expr, all bool) {
	return a.valuesStored(site, func(e ast.Expr) bool {
		v, ok := ast.As[ast.Variable](e)
		return ok && ast.VariableName(site.src.Text, v) == name
	})
}

// valuesStored gives what a body assigns to the targets that are asked for, and whether nothing
// else can write them.
func (a *Analyzer) valuesStored(site bodySite, names func(ast.Expr) bool) (values []ast.Expr, all bool) {
	all = true
	writes := func(target ast.Expr) { all = all && !names(target) }
	ast.Walk(site.body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindVariableVariable, ast.KindInclude, ast.KindEval:
			all = false
		case ast.KindCall:
			all = all && !codex.CallsByName(ast.Narrow[ast.Call](n), site.src.Text)
		case ast.KindGlobal, ast.KindStaticVar, ast.KindCatch, ast.KindParam:
			ast.Children(n, func(c ast.Node) { writes(ast.Narrow[ast.Expr](c)) })
		case ast.KindClosureUse:
			if use := ast.Narrow[ast.ClosureUse](n); use.ByRef() {
				writes(use.Var().Expr())
			}
		case ast.KindAssign:
			if as := ast.Narrow[ast.Assign](n); names(as.Target()) && !as.ByRef() {
				all = all && as.Op() == token.Equals
				values = append(values, as.Value())
				return all
			}
		}
		codex.WriteTargets(n, writes)
		a.eachLent(site, n, names, writes)
		return all
	})
	return values, all
}

// eachLent visits the arguments of a call that it may take by reference, of those asked for.
func (a *Analyzer) eachLent(site bodySite, n ast.Node, asked func(ast.Expr) bool, visit func(ast.Expr)) {
	var few [fewTargets]declared
	var targets []declared
	looked, resolved := false, false
	for i, arg := range handedArgs(n).All() {
		if !asked(arg.Value()) {
			continue
		}
		if !looked {
			targets, resolved = a.siteTargets(site, n, few[:0])
			looked = true
		}
		if !resolved || takesByRef(targets, i, arg, site.src.Text) {
			visit(arg.Value())
		}
	}
}

// neverNullValue tells whether an expression is written so that it never gives null.
func (a *Analyzer) neverNullValue(site bodySite, e ast.Expr) bool {
	each := func(of ...ast.Expr) bool {
		return !slices.ContainsFunc(of, func(e ast.Expr) bool { return !a.neverNullValue(site, e) })
	}
	switch e.Kind() {
	case ast.KindLiteral, ast.KindMagicConst, ast.KindInterpolatedString, ast.KindNew, ast.KindClone, ast.KindArray, ast.KindClosure,
		ast.KindArrowFunction, ast.KindCast, ast.KindIsset, ast.KindEmpty, ast.KindInstanceOf:
		return true
	case ast.KindConstFetch:
		text := e.Span().Text(site.src.Text)
		return strings.EqualFold(text, token.TextTrue) || strings.EqualFold(text, token.TextFalse)
	case ast.KindUnary:
		switch u := ast.Narrow[ast.Unary](e); u.Op() {
		case token.At:
			return each(u.Operand())
		case token.Increment, token.Decrement:
			return false
		}
		return true
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return b.Op() != token.Pipe && (b.Op() != token.Coalesce || each(b.Right()))
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		return (t.Then().IsNil() || each(t.Then())) && each(t.Else())
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			if !each(arm.Body()) {
				return false
			}
		}
		return true
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](e)
		return as.Op() != token.Equals && as.Op() != token.CoalesceEqual || each(as.Value())
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return a.neverNullCall(site, e)
	case ast.KindVariable:
		return a.neverNullVariable(site, ast.VariableName(site.src.Text, ast.Narrow[ast.Variable](e)))
	}
	return false
}

func (a *Analyzer) neverNullCall(site bodySite, e ast.Expr) bool {
	if m, ok := ast.As[ast.MethodCall](e); ok && m.Nullsafe() {
		return false
	}
	var few [fewTargets]declared
	targets, resolved := a.siteTargets(site, e.Node(), few[:0])
	return resolved && len(targets) > 0 && !slices.ContainsFunc(targets, func(d declared) bool {
		if d.kind == FunctionCall {
			return !a.neverNull(a.functionReturnType(d.member))
		}
		return !a.neverNull(a.memberType(d.look))
	})
}

// neverNullVariable tells whether everything that a variable is given is written so that it is
// never null. What it is given of itself adds nothing.
func (a *Analyzer) neverNullVariable(site bodySite, name string) bool {
	if name == token.TextThis || slices.Contains(a.neverNullAsked, name) {
		return true
	}
	a.neverNullAsked = append(a.neverNullAsked, name)
	defer func() { a.neverNullAsked = a.neverNullAsked[:len(a.neverNullAsked)-1] }()
	p, given := parameterNamed(site.member, name)
	if given && (p.Flags()&symbols.ByRef != 0 || !a.neverNull(a.arena.Import(p.Native()))) {
		return false
	}
	values, all := a.valuesAssigned(site, name)
	return all && (given || len(values) > 0) && !slices.ContainsFunc(values, func(e ast.Expr) bool { return !a.neverNullValue(site, e) })
}

// lastingPath is a path that keeps part of what is known of it when code runs that may write
// any property.
type lastingPath struct {
	name  string
	value valued
}

// keepsLasting runs forget, which forgets what code outside of the function can write, and
// leaves what no code of the class can undo: that a property holds a value, or an item, of
// which it keeps but a few.
func (a *Analyzer) keepsLasting(s *scope, forget func()) {
	a.keepsPaths(s, func(path string, held valued) valued { return documented(a.lastingValue(path, held.typ)) }, forget)
}

// keepsPaths runs forget, and leaves on the object of the function what is given for its paths.
func (a *Analyzer) keepsPaths(s *scope, left func(path string, held valued) valued, forget func()) {
	from := len(a.lasting)
	if a.fn.inClass {
		a.ownPaths(s, func(_ int, v *variable) {
			if len(a.lasting)-from >= scannedPaths && strings.Contains(v.name, dimOpen) || !v.path || v.maybe || v.excluded || v.untracked || v.typ.IsNil() || v.bound == boundByAbsence {
				return
			}
			if value := left(v.name, v.valued); !value.typ.IsNil() || value.nothingKnown() {
				a.lasting = append(a.lasting, lastingPath{name: v.name, value: value})
			}
		})
	}
	forget()
	for _, kept := range a.lasting[from:] {
		if s.find(kept.name) < 0 {
			s.narrowPresent(kept.name, kept.value)
		}
	}
	clear(a.lasting[from:])
	a.lasting = a.lasting[:from]
}

// ownPaths gives the paths on the object of the function that only its class can write, and
// others.
func (a *Analyzer) ownPaths(s *scope, visit func(at int, v *variable)) {
	if !s.vars.manyPaths() {
		s.vars.eachPath(visit)
		return
	}
	for look := range a.fn.class.Members() {
		if m := look.Member(); m.Kind() == symbols.Property && m.Flags()&symbols.Static == 0 && a.writtenByClass(look) {
			s.vars.under(a.arena.Text(token.TextThis, pathSeparator, look.Name()), visit)
		}
	}
	s.vars.ofClasses(visit)
}

// lastingValue gives what a path still holds after any code of its class ran, or nothing
// where that is no more than what is declared.
func (a *Analyzer) lastingValue(path string, held types.Type) types.Type {
	look, tail, ok := a.propertyOnPath(path)
	if !ok || !a.writtenByClass(look) {
		return types.Type{}
	}
	name := look.Name()
	receiver := a.arena.Named(a.fn.class.Name(), types.Exact)
	if tail == token.TextNone {
		if !a.neverNull(held) || !a.lossesOf(a.fn.class).keepsValue(name) {
			return types.Type{}
		}
		declared := a.heldBy(a.fn.class, look, receiver)
		if declared.IsNil() || a.neverNull(declared) {
			return types.Type{}
		}
		return a.without(declared, types.KindNull)
	}
	if !lastingOffset(tail) || !a.lossesOf(a.fn.class).keepsItems(name) {
		return types.Type{}
	}
	declared := a.heldBy(a.fn.class, look, receiver)
	if declared.IsNil() || !a.allOf(a.without(declared, types.KindNull), isArray) {
		return types.Type{}
	}
	if items := a.itemTypes(declared); !items.IsNil() {
		return items
	}
	return a.arena.Mixed(types.MixedAny)
}

// lastingOffset tells whether the rest of a path is one offset that no other code changes.
func lastingOffset(tail string) bool {
	if _, ok := variableOffset(tail, token.TextNone); ok {
		return true
	}
	_, ok := itemOffset(tail, token.TextNone)
	return ok
}

// propertyOnPath gives the property of the class of the function that a path starts with, as one
// of $this or a static one.
func (a *Analyzer) propertyOnPath(path string) (look codex.Lookup, tail string, ok bool) {
	root, rest := splitLabel(path)
	if name, tail, member := splitMember(rest); member {
		if root != token.TextThis {
			return codex.Lookup{}, token.TextNone, false
		}
		look, ok = a.fn.class.Property(name)
		return look, tail, ok
	}
	owner, member, static := strings.Cut(path, token.TextDoubleColon)
	member, variable := strings.CutPrefix(member, token.TextVariablePrefix)
	if !static || !variable {
		return codex.Lookup{}, token.TextNone, false
	}
	k, ok := a.classNamedHere(owner)
	if !ok || k.Name() != a.fn.class.Name() {
		return codex.Lookup{}, token.TextNone, false
	}
	name, tail := splitLabel(member)
	look, ok = k.Property(name)
	return look, tail, ok
}

// writtenByClass tells whether only the code of its class can write a property.
func (a *Analyzer) writtenByClass(look codex.Lookup) bool {
	k := a.fn.class
	if !ownCode(k, look) {
		return false
	}
	switch look.Visibility() {
	case symbols.Private:
		return true
	case symbols.Protected:
		return k.Decl().Flags()&symbols.Final != 0 && k.Decl().Parent() == token.TextNone
	}
	return false
}

// holdsNoObjects tells whether a target is a property, or an item in one, in which nothing that
// can write it ever stores an object.
func (a *Analyzer) holdsNoObjects(target ast.Expr) bool {
	root := itemRoot(target)
	if !a.fn.inClass || !isProperty(root) {
		return false
	}
	path, ok := a.stateKey(root)
	if !ok {
		return false
	}
	look, _, ok := a.propertyOnPath(path)
	return ok && a.writtenByClass(look) && a.lossesOf(a.fn.class).holdsNoObject(look.Name())
}
