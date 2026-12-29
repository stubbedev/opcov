package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// ThrowsExtent tells how much of what may leave a body Result.Throws knows.
type ThrowsExtent uint8

const (
	// ThrowsOpen is for code that runs something of which nothing says what it throws.
	ThrowsOpen ThrowsExtent = iota
	// ThrowsStated is for code where all that runs says what it throws: by throwing it, by a
	// @throws tag, or as a builtin. An Error may be missing that PHP raises itself, such as a
	// TypeError for a value that a tag promised to be another, and what the destructor throws
	// of an object that is let go and not known, for which Uses has a UseRelease.
	ThrowsStated
	// ThrowsAll is for code that PHP's own types show to throw nothing else, whatever tags say.
	// An error handler or a signal handler that throws is not counted.
	ThrowsAll
)

const (
	textThrowsOpen   = "open"
	textThrowsStated = "stated"
	textThrowsAll    = "all"
)

func (x ThrowsExtent) String() string {
	return [...]string{ThrowsOpen: textThrowsOpen, ThrowsStated: textThrowsStated, ThrowsAll: textThrowsAll}[x]
}

// Unstated is a function, closure, method, hook or destructor that a node runs, and that says
// nothing of what it throws. One that is not Known may throw anything.
type Unstated struct {
	Node ast.NodeID
	Use
}

// Throws gives the classes of what may leave a function, method, closure or hook, by the ID
// of its body: what it throws, what its calls declare and the errors that PHP is known to
// raise in it, less what it catches. A TypeError for its own arguments belongs to its caller.
// It is open where the body runs code of the project that does not say what it throws, into
// which session.Session.Throws goes.
func (r Result) Throws(body ast.NodeID) (classes []string, extent ThrowsExtent) {
	classes, extent, unstated := r.ThrowsBesides(body)
	if len(unstated) > 0 {
		extent = ThrowsOpen
	}
	return classes, extent
}

// ThrowsBesides is Throws but for the code that says nothing of what it throws, which it
// gives. The body may catch what that throws.
func (r Result) ThrowsBesides(body ast.NodeID) (classes []string, extent ThrowsExtent, unstated []Unstated) {
	if r = r.traced(); r.inspection == nil {
		return nil, ThrowsOpen, nil
	}
	found, _ := r.inspection.called(body)
	extent = ThrowsAll
	known := false
	for _, c := range r.inspection.callees[found.first:found.last] {
		switch c.kind {
		case bodyThrowsOpen:
			extent = ThrowsOpen
		case bodyThrowsStated:
			extent, known = min(extent, ThrowsStated), true
		case bodyThrowsAll:
			known = true
		case bodyThrowsFrom:
			callee := r.inspection.callee(c)
			if callee == (Callee{}) {
				unstated = append(unstated, r.called(c.from)...)
				continue
			}
			unstated = append(unstated, Unstated{Node: c.from, Kind: UseCall, Class: callee.Class, Name: callee.Name})
		case bodyThrowsHanded:
			unstated = append(unstated, r.handed(c.from)...)
		case bodyThrows:
			classes = append(classes, r.inspection.nameAt(c.class))
		}
	}
	if !known {
		extent = ThrowsOpen
	}
	return classes, extent, unstated
}

// called gives all that a node calls, with a Use that is not Known where there may be more.
func (r Result) called(n ast.NodeID) (called []Unstated) {
	for _, use := range r.Uses(n) {
		if use.Kind == UseCall {
			called = append(called, Unstated{Node: n, Use: use})
		}
	}
	return called
}

// handed gives the closures that a builtin runs which a call gives it, with a Use that is not
// Known where there may be others. What it runs that has a name is noted by itself.
func (r Result) handed(n ast.NodeID) (called []Unstated) {
	for _, use := range r.Uses(n) {
		if use.Kind == UseImplicitCall && (use.Closure != 0 || !use.Known()) {
			called = append(called, Unstated{Node: n, Use: use})
		}
	}
	return called
}

// followsThrows tells whether to keep what each part of the code may throw.
func (a *Analyzer) followsThrows() bool {
	return a.traces() || a.enabled.intersects(throwPointCodes)
}

// noteLeaving notes what may be thrown here besides the points that reports follow.
func (a *Analyzer) noteLeaving(thrown types.Type) {
	if !a.traces() || a.quiet > 0 || a.flow.unreached {
		return
	}
	for atom := range thrown.Atoms() {
		if atom.Kind() != types.KindNever && atom.Kind() != types.KindVoid && !isWarning(atom) && !a.catchesAround(atom) {
			a.rec.leaving = append(a.rec.leaving, atom)
		}
	}
}

func (a *Analyzer) noteAnythingLeaving() {
	if a.traces() {
		a.noteLeaving(a.arena.Named(token.TextThrowable, types.Exact))
	}
}

// noteLeavingFrom notes what code may throw that PHP calls itself.
func (a *Analyzer) noteLeavingFrom(c codex.Code, callee Callee) {
	switch {
	case !a.traces() || a.cb.Builtin(c.File()):
	case !tagged(c):
		a.noteUnstated(callee)
	default:
		for t := range c.Throws() {
			a.noteLeaving(a.expand(a.arena.Import(t)))
		}
	}
}

func calleeOn(k codex.Class, look codex.Lookup) Callee {
	return Callee{Class: k.Name(), Name: look.Name()}
}

// throwsUnstated notes that code runs of which no tag says what it throws.
func (a *Analyzer) throwsUnstated(c codex.Code, callee Callee) {
	if !a.traces() || a.quiet > 0 || a.flow.unreached || a.cb.Builtin(c.File()) {
		a.throwsAnything()
		return
	}
	a.flow.anything, a.flow.threw = true, true
	a.noteUnstated(callee)
}

// throwsAsCalled notes that what is called tells what is thrown: a closure of the file is
// known by what Result.Uses finds for the call.
func (a *Analyzer) throwsAsCalled(e ast.Expr) {
	if !a.traces() || a.quiet > 0 || a.flow.unreached || a.useSite.node != e.ID() || !a.rec.usesValue(e.ID(), UseCall) {
		a.throwsAnything()
		return
	}
	a.flow.anything, a.flow.threw = true, true
	a.noteUnstated(Callee{})
}

// usesValue tells whether a node uses a value, of which Origins tells what it may be.
func (in *recorder) usesValue(n ast.NodeID, kind UseKind) bool {
	for _, r := range slices.Backward(in.sites) {
		if r.site.node != n {
			break
		}
		if r.from != 0 && r.kind == kind {
			return true
		}
	}
	return false
}

func (a *Analyzer) noteUnstated(callee Callee) {
	if a.quiet > 0 || a.flow.unreached {
		return
	}
	a.rec.unstated = append(a.rec.unstated, resolution{callee: callee, kind: bodyThrowsFrom, from: a.useSite.node})
}

// noteHanded notes that a builtin runs the closures it is given here.
func (a *Analyzer) noteHanded() {
	if a.quiet > 0 || a.flow.unreached {
		return
	}
	a.rec.unstated = append(a.rec.unstated, resolution{kind: bodyThrowsHanded, from: a.useSite.node})
}

// propertyThrows takes a property that is read or written, of which opensByProperty tells once it
// is noted what the node uses.
func (a *Analyzer) propertyThrows() {
	a.flow.anything, a.flow.threw = true, true
}

// readThrows takes a property that is read. One that no hook and no __get() stands in for throws
// no more than the Error for having no value yet.
func (a *Analyzer) readThrows(p ast.PropertyFetch, mark int) {
	if !a.tellsThrowsApart() {
		a.propertyThrows()
		return
	}
	object, ok := a.evaluatedType(p.Object(), mark)
	look, unhandled := a.readUnhandled(object, p)
	if !ok || !unhandled {
		a.propertyThrows()
		return
	}
	m := look.Member()
	awaitsValue := !m.Native().IsNil() && (startsUnset(m) || a.cb.MayBeUnset(look.Declaring().Name(), look.Name()))
	a.notePoint(throwPoint{typ: a.arena.Named(token.TextError, types.Exact), origin: thrownImplicitly, at: p.Span(), unstated: !awaitsValue})
}

// tellsThrowsApart tells whether anything asks what is thrown here, and not only whether
// something is.
func (a *Analyzer) tellsThrowsApart() bool {
	return a.traces() || !a.flow.anything && a.followsThrows() && (a.catching() || a.fn.throws != (codex.Code{}) && tagged(a.fn.throws))
}

// readUnhandled finds the property that is read where PHP runs no other code to read it.
func (a *Analyzer) readUnhandled(object types.Type, p ast.PropertyFetch) (codex.Lookup, bool) {
	name, named := codex.PropertyName(p, a.src.Text)
	if !named || object.Kind() != types.KindNamed {
		return codex.Lookup{}, false
	}
	k, ok := a.classNamed(object.Class())
	if !ok {
		return codex.Lookup{}, false
	}
	look, ok := a.ownedProperty(k, name)
	if !ok || look.Member().Origin() != codex.Declared || a.mayRunHook(look, getHook) || look.Member().Stated()&getHook.declared != 0 {
		return codex.Lookup{}, false
	}
	_, magic := k.Method(token.TextGet)
	return look, !magic && a.visible(k, look, look.Visibility())
}

// opensByProperty notes that a node may run anything if it is not known what property it reads
// or writes. What the hooks and methods throw that PHP calls for a known one is noted by itself,
// but for the hook that a subclass may give it.
func (a *Analyzer) opensByProperty(e ast.Expr) {
	if !a.traces() || a.quiet > 0 {
		return
	}
	property := e
	if e.Kind() == ast.KindAssign {
		property = ast.Narrow[ast.Assign](e).Target()
	}
	if property.Kind() != ast.KindPropertyFetch {
		return
	}
	known := false
	for _, r := range slices.Backward(a.rec.sites) {
		if r.site.node != e.ID() && r.site.node != property.ID() {
			break
		}
		if r.callee == (Callee{}) {
			known = false
			break
		}
		if r.kind == UseRead || r.kind == UseWrite {
			known = true
			a.hookBelow(r.callee, r.kind)
		}
	}
	a.flow.open = a.flow.open || !known
}

func (a *Analyzer) hookBelow(property Callee, use UseKind) {
	hook := getHook
	if use == UseWrite {
		hook = setHook
	}
	k, ok := a.classNamed(property.Class)
	if !ok {
		return
	}
	if look, ok := k.Property(property.Name); ok && look.Member().Stated()&hook.declared == 0 && a.mayRunHook(look, hook) {
		a.noteUnstated(Callee{Class: property.Class, Name: a.hookName(hook, property.Name)})
	}
}

// dropsThrows forgets what a branch throws that only tags show never to run, but for Throws.
func (a *Analyzer) dropsThrows(f throwFrame, natively bool) {
	if a.traces() && !natively {
		for _, p := range a.flow.points[f.from:] {
			if !p.unstated {
				a.noteLeaving(p.typ)
			}
		}
		if a.flow.open {
			a.noteAnythingLeaving()
		}
		f.leaving, f.unstated = len(a.rec.leaving), len(a.rec.unstated)
	}
	a.closeThrows(f)
}

// bodyEnd is how a body ends: whether control falls off its end, and whether it lets go of
// objects whose destructors are not known.
type bodyEnd struct{ falls, released bool }

// notesThrown notes what leaves a body that ends here.
func (a *Analyzer) notesThrown(body ast.Node, f throwFrame, end bodyEnd) {
	if !a.traces() {
		return
	}
	defer a.leavesUse(a.entersUse(body.ID()))
	for _, p := range a.flow.points[f.from:] {
		if !p.unstated {
			a.noteEscaping(p.typ)
		}
	}
	for _, r := range a.rec.unstated[f.unstated:] {
		r.site = a.useSite
		a.rec.sites = append(a.rec.sites, r)
	}
	for _, t := range a.rec.leaving[f.leaving:] {
		a.noteEscaping(t)
	}
	switch q := (quietCode{a: a, end: end, from: f}); {
	case a.flow.open:
		a.noteMark(bodyThrowsOpen)
	case q.raisesNothingElse(body):
		a.noteMark(bodyThrowsAll)
	default:
		a.noteMark(bodyThrowsStated)
	}
}

func (a *Analyzer) noteEscaping(thrown types.Type) {
	for atom := range thrown.Atoms() {
		switch {
		case atom.Kind() == types.KindNever:
		case atom.Kind() != types.KindNamed || token.EqualFoldASCII(atom.Class(), token.TextThrowable):
			a.noteMark(bodyThrowsOpen)
		default:
			a.noteUse(bodyThrows, atom.Class(), token.TextNone)
		}
	}
}

// quietCode proves from native types alone that code raises no error that is not noted.
type quietCode struct {
	a    *Analyzer
	end  bodyEnd
	from throwFrame
	// overflows tells that an integer may have become a float, which some types refuse.
	overflows bool
	// refuses tells that a type is there to refuse a float.
	refuses bool
}

func (q *quietCode) raisesNothingElse(body ast.Node) bool {
	fn := q.a.fn.member
	if fn == (codex.Member{}) || q.a.inClosure() || q.end.released || q.end.falls && !q.returnsNothing() {
		return false
	}
	for p := range fn.Params() {
		if p.Flags()&symbols.ByRef != 0 {
			return false
		}
	}
	return q.quiet(body) && (!q.overflows || !q.refuses)
}

// lists tells whether an error is among what is known to leave.
func (q *quietCode) lists(class string) bool {
	is := func(t types.Type) bool { return t.Kind() == types.KindNamed && t.Class() == class }
	return slices.ContainsFunc(q.a.rec.leaving[q.from.leaving:], is) ||
		slices.ContainsFunc(q.a.flow.points[q.from.from:], func(p throwPoint) bool { return is(p.typ) })
}

func (q *quietCode) returnsNothing() bool {
	native := q.a.fn.member.Native()
	return native.IsNil() || native.Kind() == types.KindVoid
}

func (q *quietCode) native(e ast.Expr) types.Type {
	n := q.a.rec.nodes[e.ID()].native
	if n == 0 {
		return types.Type{}
	}
	return q.a.rec.arena.Type(n)
}

func (q *quietCode) holds(e ast.Expr, is func(types.Type) bool) bool {
	t := q.native(e)
	return !t.IsNil() && !slices.ContainsFunc(slices.Collect(t.Atoms()), func(atom types.Type) bool { return !is(atom) })
}

func isPlainValue(atom types.Type) bool { return isScalar(atom) || isNull(atom) }

func (q *quietCode) parts(n ast.Node) bool {
	quiet := true
	ast.Children(n, func(c ast.Node) { quiet = quiet && q.quiet(c) })
	return quiet
}

func (q *quietCode) quiet(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindLiteral, ast.KindMagicConst, ast.KindVariable, ast.KindNop, ast.KindInlineHTML, ast.KindBreak, ast.KindContinue,
		ast.KindClosure, ast.KindArrowFunction, ast.KindStringPart:
		return true
	case ast.KindConstFetch:
		return q.holds(ast.Narrow[ast.Expr](n), isBooleanOrNull)
	case ast.KindBlock, ast.KindExprStmt, ast.KindIf, ast.KindElseIf, ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindTernary, ast.KindIsset, ast.KindEmpty:
		return q.parts(n)
	case ast.KindEcho, ast.KindPrint, ast.KindInterpolatedString, ast.KindCast:
		return q.each(n, isPlainValue)
	case ast.KindReturn:
		return q.returns(ast.Narrow[ast.Return](n))
	case ast.KindThrow:
		return q.makes(ast.Narrow[ast.Throw](n).Operand())
	case ast.KindBinary:
		return q.binary(ast.Narrow[ast.Binary](n))
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](n)
		return (u.Op() == token.Bang || u.Op() == token.At || q.computes(u.Operand())) && q.parts(n)
	case ast.KindMatch:
		return (q.lists(token.TextUnhandledMatch) || hasDefault(ast.Narrow[ast.Match](n))) && q.parts(n)
	case ast.KindMatchArm:
		return q.parts(n)
	case ast.KindArray:
		return q.fills(ast.Narrow[ast.Array](n))
	case ast.KindPostfix:
		return q.computes(ast.Narrow[ast.Postfix](n).Operand())
	case ast.KindAssign:
		return q.assigns(ast.Narrow[ast.Assign](n))
	case ast.KindTry:
		return q.tries(ast.Narrow[ast.Try](n))
	case ast.KindCall:
		return q.calls(ast.Narrow[ast.Call](n))
	}
	return false
}

func (q *quietCode) tries(t ast.Try) bool {
	for _, c := range t.Catches().All() {
		if !q.quiet(c.Body().Node()) {
			return false
		}
	}
	return q.quiet(t.Body().Node()) && (t.Finally().IsNil() || q.quiet(t.Finally().Node()))
}

// fills takes an array whose keys PHP takes as they are. An item without a key has none left
// after the largest integer, so either all have one or none.
func (q *quietCode) fills(made ast.Array) bool {
	keyed := 0
	for _, item := range made.Items().All() {
		if item.IsNil() || item.ByRef() || item.Unpack() || !q.quiet(item.Value().Node()) {
			return false
		}
		if key := item.Key(); !key.IsNil() {
			if keyed++; !q.holds(key, isOffset) || !q.quiet(key.Node()) {
				return false
			}
		}
	}
	return keyed == 0 || keyed == made.Items().Len()
}

func isOffset(atom types.Type) bool { return isInt(atom) || stringLike(atom) }

// calls takes a call of a function that the file or PHP always declares, so that the call finds
// it, with as many arguments of its own types as it takes. What it throws itself is noted,
// unless it has a tag, which may be wrong.
func (q *quietCode) calls(c ast.Call) bool {
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return false
	}
	fn, _, found := q.a.function(fetch.Name())
	if !found || c.Args().Args().Len() < requiredParams(fn) || !q.given(fn, c.Args()) {
		return false
	}
	if q.a.cb.Builtin(fn.File()) {
		return q.asNoted(fn, c.Args())
	}
	return !tagged(fn.Code()) && q.a.declaresAlways(fn)
}

// asNoted tells whether a builtin throws nothing that is not noted, whatever the values of the
// native types of its arguments are.
func (q *quietCode) asNoted(fn codex.Member, args ast.ArgList) bool {
	given := make([]argument, 0, args.Args().Len())
	for i, arg := range args.Args().All() {
		native := q.a.arena.Import(q.native(arg.Value()))
		p, _ := memberParam(fn, i, token.TextNone)
		if q.a.takesCallable(p) && !isNull(native) {
			return false
		}
		given = append(given, argument{typ: native, span: arg.Span(), value: arg.Value()})
	}
	return builtins.PermanentFunction(fn.Name()) && q.a.throwsAsNoted(fn, given)
}

// given tells whether arguments fit the types of the parameters they are for.
func (q *quietCode) given(callee codex.Member, args ast.ArgList) bool {
	if args.RestPlaceholder() {
		return false
	}
	for i, arg := range args.Args().All() {
		p, ok := memberParam(callee, i, token.TextNone)
		given := q.native(arg.Value())
		if !ok || p.Flags()&symbols.ByRef != 0 || arg.Unpack() || !arg.Name().IsNil() || given.IsNil() || !q.accepts(p, given) || !q.quiet(arg.Value().Node()) {
			return false
		}
	}
	return true
}

func (q *quietCode) accepts(p codex.Param, given types.Type) bool {
	native := p.Native()
	if native.IsNil() {
		return true
	}
	accepted := q.a.arena.Import(native)
	q.refuses = q.refuses || !q.a.check.Contains(accepted, q.a.arena.Float())
	return q.a.check.Contains(accepted, q.a.arena.Import(given))
}

// declaresAlways tells whether the file declares a function whatever it runs.
func (a *Analyzer) declaresAlways(fn codex.Member) bool {
	if fn.File().Path() != a.src.Path {
		return false
	}
	for st := range a.tree.Program().TopLevel() {
		if st.Kind() == ast.KindFunctionDecl && st.Span() == fn.Span() {
			return true
		}
	}
	return false
}

func hasDefault(m ast.Match) bool {
	for _, arm := range m.Arms().All() {
		if arm.Conds().Len() == 0 {
			return true
		}
	}
	return false
}

func (q *quietCode) each(n ast.Node, is func(types.Type) bool) bool {
	quiet := true
	ast.Children(n, func(c ast.Node) {
		if e, ok := ast.As[ast.Expr](c); ok && c.Kind() != ast.KindStringPart {
			quiet = quiet && q.holds(e, is)
		}
		quiet = quiet && q.quiet(c)
	})
	return quiet
}

func (q *quietCode) returns(r ast.Return) bool {
	declared := q.a.fn.member.Native()
	switch {
	case r.Value().IsNil():
		return q.returnsNothing()
	case declared.IsNil() || declared.Kind() == types.KindMixed:
		return q.quiet(r.Value().Node())
	}
	accepted := q.a.arena.Import(declared)
	q.refuses = q.refuses || !q.a.check.Contains(accepted, q.a.arena.Float())
	given := q.native(r.Value())
	return !given.IsNil() && q.a.check.Contains(accepted, q.a.arena.Import(given)) && q.quiet(r.Value().Node())
}

// makes tells whether an exception is made that no code of the project constructs.
func (q *quietCode) makes(e ast.Expr) bool {
	n, ok := ast.As[ast.New](e)
	if !ok || !n.Anonymous().IsNil() {
		return false
	}
	r, ok := codex.ClassOf(n.Class(), q.a.src)
	if !ok {
		return false
	}
	k, ok := q.a.classNamed(r.Name)
	if !ok || k.Decl().Flags()&symbols.Abstract != 0 || !q.a.check.Contains(q.a.arena.Named(token.TextThrowable, types.Exact), q.a.arena.Named(k.Name(), types.Exact)) {
		return false
	}
	look, ok := k.Method(token.TextConstructor)
	if !ok || !q.a.cb.Builtin(look.Member().File()) {
		return false
	}
	return q.given(look.Member(), n.Args())
}

func (q *quietCode) binary(b ast.Binary) bool {
	switch op := b.Op(); {
	case op == token.BooleanAnd, op == token.BooleanOr, op == token.And, op == token.Or, op == token.Xor,
		op == token.IsIdentical, op == token.IsNotIdentical, op == token.Coalesce:
		return q.parts(b.Expr().Node())
	case op == token.Dot, comparisonOperators[op], op == token.IsEqual, op == token.IsNotEqual:
		return q.each(b.Expr().Node(), isPlainValue)
	case op == token.Plus, op == token.Minus, op == token.Asterisk:
		q.overflows = true
		return q.each(b.Expr().Node(), isNumber)
	case op == token.Slash:
		return q.each(b.Expr().Node(), isNumber) && (q.holds(b.Right(), nonZero) || q.lists(token.TextDivisionByZero))
	case op == token.Percent:
		return q.each(b.Expr().Node(), isInt) && (q.holds(b.Right(), nonZero) || q.lists(token.TextDivisionByZero))
	case op == token.ShiftLeft, op == token.ShiftRight:
		return q.each(b.Expr().Node(), isInt) && (q.holds(b.Right(), nonNegative) || q.lists(token.TextArithmeticError))
	}
	return false
}

func (q *quietCode) computes(operand ast.Expr) bool {
	q.overflows = true
	return operand.Kind() != ast.KindArrayDimFetch && q.holds(operand, isNumber) && q.quiet(operand.Node())
}

// assigns takes a write to a variable that holds no object before, whose destructor would run.
func (q *quietCode) assigns(as ast.Assign) bool {
	return as.Op() == token.Equals && !as.ByRef() && as.Target().Kind() == ast.KindVariable && q.quiet(as.Value().Node())
}
