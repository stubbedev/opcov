package analyzer

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgFailingArgument = "argument $%s of %s is %s, for which every call fails: %s in %s"
	msgRefusedArgument = "argument $%s of %s is %s, for which every call fails: %s"

	demandNesting = 4
	// demandWays is how many pairs are kept of what two ways ask.
	demandWays = 16

	needsMethod    = "%s() is called on it"
	needsProperty  = "$%s is written on it"
	needsCallable  = "it is called"
	needsClass     = "it is used as a class"
	needsObject    = "it is cloned"
	needsThrowable = "it is thrown"
	needsNumber    = "%s takes numbers"
	needsBits      = "%s takes numbers or strings"
	needsNoArray   = "%s takes no array beside a number"
	needsItems     = "it is written to as an array"
	needsOffsets   = "it is read as an array"
	needsKey       = "it is used as a key"
	needsText      = "it is converted to a string"
	needsIterable  = "it is unpacked"
	needsNative    = "$%s of %s takes %s"
	needsDivisor   = "%s takes no zero there"
	needsShift     = "%s takes no negative number there"
)

// demand is what a value must be for the code that takes it not to throw an Error.
type demand uint8

const (
	demandMethod demand = iota
	demandNullOrMethod
	demandProperty
	demandCallable
	demandClass
	demandObject
	demandThrowable
	demandNumber
	demandBits
	demandStep
	demandNoArray
	demandItems
	demandOffsets
	demandKey
	demandText
	demandIterable
	demandNative
	// demandAccepted is asked by a function of PHP that takes only some values of a native type.
	demandAccepted
	demandDivisor
	demandShift
	// demandBoth is asked where each way that a body can go asks something else.
	demandBoth
)

var demandTexts = [...]string{
	demandMethod: needsMethod, demandNullOrMethod: needsMethod, demandProperty: needsProperty,
	demandCallable: needsCallable, demandClass: needsClass, demandObject: needsObject, demandThrowable: needsThrowable,
	demandNumber: needsNumber, demandBits: needsBits, demandStep: needsBits, demandNoArray: needsNoArray,
	demandItems: needsItems, demandOffsets: needsOffsets, demandKey: needsKey, demandText: needsText,
	demandIterable: needsIterable, demandNative: needsNative, demandAccepted: needsNative,
	demandDivisor: needsDivisor, demandShift: needsShift,
}

// demanded is what every run of a body asks of a parameter before anything else can end it.
type demanded struct {
	param string
	what  demand
	// name is the member or the operator that asks it.
	name string
	// taken are the values that a parameter of a native type takes, and by whom.
	taken  types.Type
	native types.Type
	taker  subject
	// in is the function that has the code which asks it.
	in subject
	// both are what two ways ask of which every run goes one.
	both *[2]demanded
}

func (d *demanded) text() string {
	if d.what == demandBoth {
		return d.both[0].text()
	}
	text := demandTexts[d.what]
	switch d.what {
	case demandNative, demandAccepted:
		return fmt.Sprintf(text, d.name, d.taker, d.native)
	case demandMethod, demandNullOrMethod, demandProperty, demandNumber, demandBits, demandStep, demandNoArray, demandDivisor, demandShift:
		return fmt.Sprintf(text, d.name)
	}
	return text
}

func (d *demanded) asker() subject {
	if d.what == demandBoth {
		return d.both[0].asker()
	}
	return d.in
}

// tellsFailing tells whether calls are reported that fail within what they call, which neither
// PHPStan nor Psalm does.
func (a *Analyzer) tellsFailing() bool {
	return a.reports(codes(FailingArgument)) && (a.infersUndeclared() || a.enabled.has(UnprovenOffset)) && a.cb.Version() >= token.PHP80
}

// failingArguments reports what a call passes that its body surely throws an Error for.
func (a *Analyzer) failingArguments(d declared, c callee, args []argument, at ast.Span) {
	if len(c.params) == 0 || !a.tellsFailing() || a.catching() || spreads(args) {
		return
	}
	builtin := a.cb.Builtin(d.member.File())
	if builtin && (len(a.askedByBuiltin(d)) == 0 || slices.Contains(failingCallees, Callee{Name: c.subject.name})) {
		return
	}
	mark := len(a.pairs)
	defer func() { a.pairs = a.pairs[:mark] }()
	judged := a.reports(codes(InvalidArgument))
	matched := a.pair(c, args)
	for _, p := range c.params {
		if p.flags&(symbols.ByRef|symbols.Variadic) != 0 {
			continue
		}
		passed, place := certain(a.expand(p.def)), at
		if i := slices.IndexFunc(matched, func(m pairing) bool { return m.param.name == p.name }); i >= 0 {
			passed, place = matched[i].arg.valued, matched[i].arg.span
		}
		if passed.doubted || passed.typ.IsNil() || isUnknown(passed.typ) || !p.native.IsNil() && !a.check.Contains(p.native, passed.typ) || judged && !p.typ.IsNil() && !a.check.Contains(p.typ, passed.typ) {
			continue
		}
		if first := a.surelyRefused(a.demandsOf(d), p.name, passed); first != nil && a.runsBody(d) {
			if builtin {
				a.breach(FailingArgument, place, msgRefusedArgument, p.name, c.subject, passed.typ, first.text())
			} else {
				a.breach(FailingArgument, place, msgFailingArgument, p.name, c.subject, passed.typ, first.text(), first.asker())
			}
		}
	}
}

// surelyRefused gives what fails first for a value, if something does whatever its declared
// types and the items that it was read from let it be.
func (a *Analyzer) surelyRefused(demands []demanded, param string, passed valued) *demanded {
	first := a.firstRefused(demands, param, passed.typ)
	if first == nil {
		return nil
	}
	for possible := range a.whichever(passed.typ, passed.overflows&overflowsTyped != 0, passed.missable) {
		if a.firstRefused(demands, param, possible) == nil {
			return nil
		}
	}
	if passed.certain() || passed.native.IsNil() {
		return first
	}
	for possible := range a.whichever(passed.native, passed.overflows&overflowsNatively != 0, passed.missable) {
		if a.firstRefused(demands, param, possible) == nil {
			return nil
		}
	}
	return first
}

// firstRefused gives what fails first for a value, if something does for all that it may be.
func (a *Analyzer) firstRefused(demands []demanded, param string, passed types.Type) *demanded {
	var first *demanded
	fails := a.allOf(passed, func(atom types.Type) bool {
		at := slices.IndexFunc(demands, func(d demanded) bool { return d.param == param && a.refuses(&d, atom) })
		if at >= 0 && first == nil {
			first = &demands[at]
		}
		return at >= 0
	})
	if !fails {
		return nil
	}
	return first
}

// runsBody tells whether a call runs this very body and no other.
func (a *Analyzer) runsBody(d declared) bool {
	m := d.member
	if m.Origin() != codex.Declared || m.Flags()&symbols.Abstract != 0 {
		return false
	}
	if d.kind == FunctionCall {
		return a.cb.OnlyFunction(m.Name())
	}
	return !d.among && runsDeclared(d) && d.look.Declaring().Kind() != symbols.Interface && a.inheritsCertainly(d)
}

func (a *Analyzer) refuses(d *demanded, atom types.Type) bool {
	switch {
	case d.what == demandBoth:
		return a.refuses(&d.both[0], atom) && a.refuses(&d.both[1], atom)
	case d.what == demandAccepted:
		return a.triedOnPHP(d.native, atom) && a.check.Contains(d.taken, atom) && a.check.Disjoint(d.native, atom)
	case d.what == demandDivisor:
		return isZeroLit(atom) || atom.Kind() == types.KindFloatLit && atom.FloatValue() == 0
	case d.what == demandShift:
		return isInt(atom) && atom.Range().HasMax && atom.Range().Max < 0
	case isNull(atom):
		return a.refusesNullFor(d)
	case isArray(atom):
		return a.refusesArrayFor(d, atom)
	case isBoolean(atom), isNumber(atom):
		return a.refusesScalarFor(d, atom)
	case stringLike(atom):
		return a.refusesStringFor(d, atom)
	case atom.Kind() == types.KindNamed:
		return a.refusesObjectFor(d, atom)
	case isClosure(atom):
		return a.refusesObjectFor(d, a.arena.Named(token.TextClosure, types.Exact))
	}
	return false
}

// triedOnPHP tells whether a value is of a kind that PHP was asked with for RefusedBy. Where texts
// are accepted by name, as those of hash algorithms, others may be too.
func (a *Analyzer) triedOnPHP(accepted, atom types.Type) bool {
	if isTextLiteral(atom) {
		return !a.anyOf(accepted, isTextLiteral)
	}
	return isInt(atom) || atom.Kind() == types.KindShape && atom.Len() == 0 && types.IsSealedShape(atom)
}

func (a *Analyzer) refusesNullFor(d *demanded) bool {
	switch d.what {
	case demandMethod, demandProperty, demandCallable, demandClass, demandObject, demandThrowable, demandIterable:
		return true
	case demandNative:
		return a.check.Disjoint(d.taken, a.arena.Null())
	}
	return false
}

func (a *Analyzer) refusesArrayFor(d *demanded, atom types.Type) bool {
	switch d.what {
	case demandItems, demandOffsets, demandText, demandIterable, demandCallable:
		return false
	case demandNative:
		return !a.anyOf(d.taken, takesArrays) && a.check.Disjoint(d.taken, atom)
	}
	return true
}

func (a *Analyzer) refusesScalarFor(d *demanded, atom types.Type) bool {
	switch d.what {
	case demandNumber, demandBits, demandStep, demandNoArray, demandOffsets, demandKey, demandText:
		return false
	case demandItems:
		return isNumber(atom) || atom.Kind() == types.KindTrue
	case demandNative:
		return a.check.Disjoint(d.taken, atom)
	}
	return true
}

func (a *Analyzer) refusesStringFor(d *demanded, atom types.Type) bool {
	switch d.what {
	case demandMethod, demandNullOrMethod, demandProperty, demandObject, demandThrowable, demandIterable:
		return true
	case demandNumber:
		return atom.Kind() == types.KindClassStringLit || atom.Kind() == types.KindStringLit && !startsNumber(atom.Literal())
	case demandNative:
		return !a.anyOf(d.taken, func(taken types.Type) bool { return taken.Kind() == types.KindCallable }) && a.check.Disjoint(d.taken, atom)
	}
	return false
}

// startsNumber tells whether PHP finds a number in a string, for which it only warns where more
// follows.
func startsNumber(text string) bool {
	return lexer.LeadingNumber(lexer.TrimNumericSpace(text)) != token.TextNone
}

func (a *Analyzer) refusesObjectFor(d *demanded, atom types.Type) bool {
	k, ok := a.classNamed(atom.Class())
	return ok && a.refusesClassFor(d, atom, k) && a.cb.OnlyClass(k.Name()) && !a.inheritsUnknown(k) && !a.implementsUnknown(k)
}

func (a *Analyzer) refusesClassFor(d *demanded, atom types.Type, k codex.Class) bool {
	switch d.what {
	case demandNumber, demandBits, demandStep, demandNoArray:
		return k.Name() == token.TextClosure || k.Decl().Kind() == symbols.Class && a.onlyWritten(k)
	case demandKey:
		return true
	}
	if !atom.Instance() && !final(k.Decl()) && k.Decl().Kind() != symbols.Enum {
		return false
	}
	switch d.what {
	case demandMethod, demandNullOrMethod:
		return lacksMethod(k, d.name) && lacksMethod(k, token.TextCall)
	case demandCallable:
		return !strings.EqualFold(k.Name(), token.TextClosure) && lacksMethod(k, token.TextInvoke)
	case demandItems, demandOffsets:
		return a.check.Disjoint(atom, a.arena.Named(token.TextArrayAccess, types.Exact))
	case demandText:
		return lacksMethod(k, token.TextToString) && a.onlyWritten(k)
	case demandIterable:
		return a.check.Disjoint(atom, a.arena.Named(token.TextTraversable, types.Exact))
	case demandNative:
		converts := a.anyOf(d.taken, isString) && (!lacksMethod(k, token.TextToString) || !a.onlyWritten(k))
		return !converts && a.check.Disjoint(d.taken, atom)
	}
	return false
}

func lacksMethod(k codex.Class, name string) bool {
	_, found := k.Method(name)
	return !found
}

// onlyWritten tells whether a class and all above it are written in PHP. PHP itself lets the
// objects of some of its own classes be numbers or strings.
func (a *Analyzer) onlyWritten(k codex.Class) bool {
	if a.cb.Builtin(k.Decl().File()) {
		return false
	}
	for above := range k.Ancestors() {
		if above.Kind() == symbols.Class && a.cb.Builtin(above.File()) {
			return false
		}
	}
	return true
}

// demandsKey is a body as a class runs it.
type demandsKey struct {
	class  string
	member codex.Member
	// cut tells that it leads back to itself, or too deep, so that it holds for who asked first.
	cut bool
}

// appendValueParams appends the parameters that hold what a call passes for them alone.
func appendValueParams(named []string, m codex.Member) []string {
	for p := range m.Params() {
		if p.Flags()&(symbols.ByRef|symbols.Variadic) == 0 {
			named = append(named, p.Name())
		}
	}
	return named
}

func demandsKeyOf(d declared) demandsKey {
	key := demandsKey{member: d.member}
	if d.kind != FunctionCall {
		key.class = d.class.Name()
	}
	return key
}

// demandsOf gives what a body asks of its parameters. That of bodies which call each other is
// worked out again by each who asks, as it is left out where it leads back.
func (a *Analyzer) demandsOf(d declared) []demanded {
	a.readsTwin(d.member.File())
	return a.demandsWithin(d, nil)
}

func (a *Analyzer) demandsWithin(d declared, outer *demandWalk) []demanded {
	if a.cb.Builtin(d.member.File()) {
		return a.askedByBuiltin(d)
	}
	key := demandsKeyOf(d)
	if known, ok := a.demands[key]; ok {
		return known
	}
	if known, ok := a.demands[demandsKey{class: key.class, member: key.member, cut: true}]; ok && outer == nil {
		return known
	}
	site, ok := a.siteOf(d)
	if !ok {
		a.demands[key] = nil
		return nil
	}
	w := a.demandWalk(d, site, outer)
	defer a.endDemandWalk(w)
	if generates(site.body) == generatorNo {
		w.stmts(ast.Narrow[ast.Block](site.body).Stmts())
	}
	var asked []demanded
	if len(w.found) > 0 {
		asked = slices.Clone(w.found)
	}
	if key.cut = w.cut; !w.cut || outer == nil {
		a.demands[key] = asked
	} else {
		outer.cut = true
	}
	return asked
}

func (a *Analyzer) demandWalk(d declared, site bodySite, outer *demandWalk) *demandWalk {
	w := &demandWalk{}
	if last := len(a.spareDemandWalks) - 1; last >= 0 {
		w, a.spareDemandWalks = a.spareDemandWalks[last], a.spareDemandWalks[:last]
	}
	*w = demandWalk{a: a, site: site, body: d, outer: outer, live: appendValueParams(w.live, d.member), found: w.found}
	return w
}

// endDemandWalk keeps the buffers of a walk, and nothing of the file that it went through.
func (a *Analyzer) endDemandWalk(w *demandWalk) {
	clear(w.live)
	clear(w.found)
	*w = demandWalk{live: w.live[:0], found: w.found[:0]}
	a.spareDemandWalks = append(a.spareDemandWalks, w)
}

// ending is how code can end that fails with an Error or ends in one of these ways.
type ending uint8

const (
	endGoesOn ending = 1 << iota
	endReturns
	// endBreaks tells that it leaves the loop or switch around it, or goes on with the next item.
	endBreaks
	// endUnsure tells that anything may happen.
	endUnsure
)

func endsIf(runsOn bool) ending {
	if runsOn {
		return endGoesOn
	}
	return endUnsure
}

// askedByBuiltin gives what a function of PHP takes of what the native types of its parameters
// allow, as far as it always throws an Error for anything else.
func (a *Analyzer) askedByBuiltin(d declared) []demanded {
	if d.kind != FunctionCall {
		return nil
	}
	asked, known := a.askedByPHP[d.member]
	if !known {
		asked = a.readAskedByPHP(d)
		a.askedByPHP[d.member] = asked
	}
	return asked
}

func (a *Analyzer) readAskedByPHP(d declared) []demanded {
	name := d.member.Name()
	if name == functionIntdiv {
		divisor, _ := memberParam(d.member, secondArg, token.TextNone)
		return []demanded{{param: divisor.Name(), what: demandDivisor, name: name}}
	}
	refused := builtins.RefusedBy(name, a.cb.Version())
	accepting, ok := codex.Accepting(token.TextNone, name)
	if refused == 0 || !ok {
		return nil
	}
	var asked []demanded
	at := 0
	for limited := range accepting.Params() {
		if p, ok := memberParam(d.member, at, token.TextNone); ok && !p.Native().IsNil() && refused.Has(at) {
			asked = append(asked, demanded{param: p.Name(), what: demandAccepted, name: p.Name(), native: limited.DocType(), taken: p.Native(), taker: subject{name: name}})
		}
		at++
	}
	return asked
}

// demandWalk goes through what every run of a body does, in that order, up to where the first
// run may end or go another way.
type demandWalk struct {
	a     *Analyzer
	site  bodySite
	body  declared
	outer *demandWalk
	live  []string
	found []demanded
	// cut tells that something was left out for how deep it lies.
	cut bool
	// locals tells how the variables of the body are written, once that is asked.
	locals map[string]localWrite
	// toEnd lets it go on where only some runs do, to tell all the ways that code can end.
	toEnd bool
}

func (w *demandWalk) leadsBack(m codex.Member) bool {
	depth := 0
	for at := w; at != nil; at = at.outer {
		if depth++; at.body.member == m || depth == demandNesting {
			return true
		}
	}
	return false
}

func (w *demandWalk) stmts(stmts ast.Nodes[ast.Stmt]) ending {
	ways := endGoesOn
	for _, s := range stmts.All() {
		ways = ways&^endGoesOn | w.stmt(s)
		switch {
		case ways == endGoesOn:
		case ways&endUnsure != 0, ways&endGoesOn == 0:
			return ways
		case !w.toEnd:
			return endUnsure
		}
	}
	return ways
}

func (w *demandWalk) stmt(s ast.Stmt) ending {
	if s.IsNil() {
		return endGoesOn
	}
	switch s.Kind() {
	case ast.KindExprStmt:
		return endsIf(w.expr(ast.Narrow[ast.ExprStmt](s).Expr()))
	case ast.KindBlock:
		return w.stmts(ast.Narrow[ast.Block](s).Stmts())
	case ast.KindNop, ast.KindInlineHTML:
		return endGoesOn
	case ast.KindEcho:
		for _, e := range ast.Narrow[ast.Echo](s).Exprs().All() {
			if !w.expr(e) || !w.text(e) {
				return endUnsure
			}
		}
		return endGoesOn
	case ast.KindReturn:
		return w.returned(ast.Narrow[ast.Return](s).Value())
	case ast.KindIf:
		return w.branches(ast.Narrow[ast.If](s))
	case ast.KindStatic:
		return endsIf(w.kept(ast.Narrow[ast.Static](s)))
	case ast.KindUnset:
		return endsIf(w.unset(ast.Narrow[ast.Unset](s)))
	case ast.KindBreak:
		return innermost(ast.Narrow[ast.Break](s).Levels())
	case ast.KindContinue:
		return innermost(ast.Narrow[ast.Continue](s).Levels())
	case ast.KindWhile:
		loop := ast.Narrow[ast.While](s)
		if !w.expr(loop.Cond()) || loop.Cond().Kind() == ast.KindLiteral || loop.Cond().Kind() == ast.KindConstFetch {
			return endUnsure
		}
		return w.repeated(loop.Body())
	case ast.KindDoWhile:
		loop := ast.Narrow[ast.DoWhile](s)
		if w.stmt(loop.Body()) != endGoesOn {
			return endUnsure
		}
		return endsIf(w.expr(loop.Cond()))
	case ast.KindForeach:
		return w.iterated(ast.Narrow[ast.Foreach](s))
	case ast.KindSwitch:
		return w.chosen(ast.Narrow[ast.Switch](s))
	case ast.KindFor:
		return w.counted(ast.Narrow[ast.For](s))
	case ast.KindTry:
		return w.tried(ast.Narrow[ast.Try](s))
	}
	return endUnsure
}

// innermost takes a break or continue without a number.
func innermost(levels ast.Expr) ending {
	if levels.IsNil() {
		return endBreaks
	}
	return endUnsure
}

func (w *demandWalk) returned(value ast.Expr) ending {
	if !w.expr(value) || !value.IsNil() && w.converts(w.body.member.Native(), value) {
		return endUnsure
	}
	return endReturns
}

// converts tells whether a value may be an object of which code runs to make it a string.
func (w *demandWalk) converts(native types.Type, value ast.Expr) bool {
	return !native.IsNil() && w.a.anyOf(native, isString) && !w.scalar(value)
}

// repeated goes through the body of a loop, which may run often or never.
func (w *demandWalk) repeated(body ast.Stmt) ending {
	return w.unasked(func() ending { return w.stmt(body) })&^endBreaks | endGoesOn
}

// unasked goes to the end of code that not every run comes to.
func (w *demandWalk) unasked(run func() ending) ending {
	mark, toEnd := len(w.found), w.toEnd
	w.toEnd = true
	ways := run()
	w.toEnd, w.found = toEnd, w.found[:mark]
	return ways
}

func (w *demandWalk) iterated(loop ast.Foreach) ending {
	key, value := loop.Key(), loop.Value()
	if !w.expr(loop.Subject()) || !w.holdsNoObject(loop.Subject()) || value.Kind() != ast.KindVariable || !key.IsNil() && key.Kind() != ast.KindVariable {
		return endUnsure
	}
	w.replaced(value)
	if !key.IsNil() {
		w.replaced(key)
	}
	if loop.ByRef() {
		w.replaced(loop.Subject())
	}
	return w.repeated(loop.Body())
}

func (w *demandWalk) holdsNoObject(e ast.Expr) bool {
	if e.Kind() == ast.KindArray || w.scalar(e) {
		return true
	}
	p, ok := parameterNamed(w.body.member, w.nameOf(e))
	return ok && slices.Contains(w.live, p.Name()) && !p.Native().IsNil() && w.a.allOf(p.Native(), runsNothing) && p.Native().Kind() != types.KindMixed
}

func (w *demandWalk) counted(loop ast.For) ending {
	if !w.every(loop.Init()) || loop.Cond().Len() == 0 || !w.every(loop.Cond()) {
		return endUnsure
	}
	ways := w.repeated(loop.Body())
	return ways | w.unasked(func() ending { return endsIf(w.every(loop.Loop())) })
}

func (w *demandWalk) every(exprs ast.Nodes[ast.Expr]) bool {
	for _, e := range exprs.All() {
		if !w.expr(e) {
			return false
		}
	}
	return true
}

func (w *demandWalk) chosen(s ast.Switch) ending {
	if !w.expr(s.Subject()) || !w.scalar(s.Subject()) {
		return endUnsure
	}
	ways := endGoesOn
	for _, c := range s.Cases().All() {
		ways |= w.unasked(func() ending {
			if !c.Cond().IsNil() && (!w.expr(c.Cond()) || !w.scalar(c.Cond())) {
				return endUnsure
			}
			return w.stmts(c.Stmts())
		})
	}
	return ways &^ endBreaks
}

// tried goes past a try, whose catches may take what the code in it fails with.
func (w *demandWalk) tried(s ast.Try) ending {
	ways := w.unasked(func() ending { return w.stmts(s.Body().Stmts()) })
	for _, c := range s.Catches().All() {
		ways |= w.unasked(func() ending {
			if !c.Var().IsNil() {
				w.replaced(c.Var().Expr())
			}
			return w.stmts(c.Body().Stmts())
		})
	}
	if !s.Finally().IsNil() && w.stmts(s.Finally().Stmts()) != endGoesOn {
		return endUnsure
	}
	return ways
}

func (w *demandWalk) branches(s ast.If) ending {
	if !w.expr(s.Cond()) {
		return endUnsure
	}
	ways, others := ending(0), s.ElseIfs()
	w.eachWay(others.Len()+2, func(i int) {
		switch {
		case i == 0:
			ways |= w.stmt(s.Then())
		case i <= others.Len():
			for before := range i - 1 {
				w.expr(others.At(before).Cond())
			}
			if other := others.At(i - 1); w.expr(other.Cond()) {
				ways |= w.stmt(other.Body())
			} else {
				ways |= endUnsure
			}
		default:
			ways |= w.stmt(s.Else())
		}
	})
	return ways
}

// eachWay goes through the ways that a run can go, and asks what each of them asks.
func (w *demandWalk) eachWay(ways int, run func(way int)) {
	mark := len(w.found)
	var common []demanded
	for i := range ways {
		run(i)
		if i == 0 {
			common = slices.Clone(w.found[mark:])
		} else {
			common = askedByBoth(common, w.found[mark:])
		}
		w.found = w.found[:mark]
	}
	w.found = append(w.found, common...)
}

func askedByBoth(one, other []demanded) []demanded {
	var both []demanded
	for _, d := range one {
		for _, e := range other {
			if d.param == e.param && len(both) < demandWays {
				both = append(both, demanded{param: d.param, what: demandBoth, both: &[2]demanded{d, e}})
			}
		}
	}
	return both
}

// aside goes through what only some runs do, of which nothing is asked of all.
func (w *demandWalk) aside(run func() bool) bool {
	mark := len(w.found)
	runsOn := run()
	w.found = w.found[:mark]
	return runsOn
}

func (w *demandWalk) unset(s ast.Unset) bool {
	for _, e := range s.Vars().All() {
		if e.Kind() != ast.KindVariable {
			return false
		}
		w.replaced(e)
	}
	return true
}

// kept goes past static variables, one of which may have the name of a parameter.
func (w *demandWalk) kept(s ast.Static) bool {
	for _, v := range s.Vars().All() {
		if !w.aside(func() bool { return w.expr(v.Default()) }) {
			return false
		}
		w.replaced(v.Var().Expr())
	}
	return true
}

func (w *demandWalk) nameOf(e ast.Expr) string {
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return token.TextNone
	}
	return ast.VariableName(w.site.src.Text, v)
}

func (w *demandWalk) replaced(target ast.Expr) {
	if v, ok := root(target); ok {
		name := ast.VariableName(w.site.src.Text, v)
		w.live = slices.DeleteFunc(w.live, func(live string) bool { return live == name })
	}
}

// asks notes what is asked of a value, if that is what the call passed for a parameter.
func (w *demandWalk) asks(e ast.Expr, d demanded) {
	name := w.nameOf(e)
	if name == token.TextNone || !slices.Contains(w.live, name) {
		return
	}
	d.param = name
	if d.in == (subject{}) {
		d.in = w.body.described()
	}
	w.found = append(w.found, d)
}

// expr tells whether what comes after an expression surely runs too.
func (w *demandWalk) expr(e ast.Expr) bool {
	if e.IsNil() {
		return true
	}
	switch e.Kind() {
	case ast.KindLiteral, ast.KindVariable, ast.KindConstFetch, ast.KindMagicConst, ast.KindIdentifierExpr, ast.KindStringPart, ast.KindArrowFunction:
		return true
	case ast.KindClosure:
		return w.closure(ast.Narrow[ast.Closure](e))
	case ast.KindInterpolatedString:
		return w.interpolated(ast.Narrow[ast.InterpolatedString](e))
	case ast.KindUnary:
		return w.unary(ast.Narrow[ast.Unary](e))
	case ast.KindPostfix:
		p := ast.Narrow[ast.Postfix](e)
		return w.step(p.Operand(), p.Op())
	case ast.KindBinary:
		return w.binary(ast.Narrow[ast.Binary](e))
	case ast.KindAssign:
		return w.assign(ast.Narrow[ast.Assign](e))
	case ast.KindTernary:
		return w.ternary(ast.Narrow[ast.Ternary](e))
	case ast.KindCast:
		c := ast.Narrow[ast.Cast](e)
		return w.expr(c.Operand()) && (c.Token() != token.StringCast || w.text(c.Operand()))
	case ast.KindIsset:
		return onlyVariables(ast.Narrow[ast.Isset](e).Vars())
	case ast.KindEmpty:
		return ast.Narrow[ast.Empty](e).Operand().Kind() == ast.KindVariable
	case ast.KindInstanceOf:
		in := ast.Narrow[ast.InstanceOf](e)
		return w.expr(in.Operand()) && in.Class().Kind() == ast.KindConstFetch
	case ast.KindArray:
		return w.array(ast.Narrow[ast.Array](e))
	case ast.KindArrayDimFetch:
		return w.item(ast.Narrow[ast.ArrayDimFetch](e))
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		return w.expr(p.Object()) && w.ownProperty(p)
	case ast.KindClassConstFetch:
		_, owned := w.site.owner()
		c, known := codex.ClassOf(ast.Narrow[ast.ClassConstFetch](e).Class(), w.site.src)
		return owned && known && c.Late == types.Static
	case ast.KindMethodCall:
		return w.methodCall(ast.Narrow[ast.MethodCall](e))
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](e)
		if w.expr(c.Class()) {
			w.asks(c.Class(), demanded{what: demandClass})
			return w.called(e.Node(), c.Args())
		}
	case ast.KindNew:
		if n := ast.Narrow[ast.New](e); n.Anonymous().IsNil() && w.expr(n.Class()) {
			w.asks(n.Class(), demanded{what: demandClass})
			return w.called(e.Node(), n.Args())
		}
	case ast.KindCall:
		return w.call(ast.Narrow[ast.Call](e))
	case ast.KindClone:
		c := ast.Narrow[ast.Clone](e)
		if w.expr(c.Operand()) {
			w.asks(c.Operand(), demanded{what: demandObject})
		}
	case ast.KindThrow:
		t := ast.Narrow[ast.Throw](e)
		if w.expr(t.Operand()) {
			w.asks(t.Operand(), demanded{what: demandThrowable})
		}
	case ast.KindPrint:
		p := ast.Narrow[ast.Print](e)
		return w.expr(p.Operand()) && w.text(p.Operand())
	case ast.KindMatch:
		return w.matched(ast.Narrow[ast.Match](e))
	case ast.KindInclude:
		w.expr(ast.Narrow[ast.Include](e).Operand())
	}
	return false
}

func onlyVariables(exprs ast.Nodes[ast.Expr]) bool {
	for _, e := range exprs.All() {
		if e.Kind() != ast.KindVariable {
			return false
		}
	}
	return true
}

func (w *demandWalk) closure(c ast.Closure) bool {
	for _, use := range c.Uses().All() {
		if use.ByRef() {
			w.replaced(use.Var().Expr())
		}
	}
	return true
}

func (w *demandWalk) interpolated(s ast.InterpolatedString) bool {
	for _, part := range s.Parts().All() {
		if !w.expr(part) || !w.text(part) {
			return false
		}
	}
	return true
}

// text asks for what PHP converts to a string, and tells whether no code runs for that.
func (w *demandWalk) text(e ast.Expr) bool {
	w.asks(e, demanded{what: demandText})
	return w.scalar(e)
}

// scalar tells whether an expression surely gives neither an object nor an array.
func (w *demandWalk) scalar(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindStringPart, ast.KindInterpolatedString, ast.KindIsset, ast.KindEmpty, ast.KindInstanceOf, ast.KindMagicConst:
		return true
	case ast.KindUnary:
		return ast.Narrow[ast.Unary](e).Op() == token.Bang
	case ast.KindCast:
		c := ast.Narrow[ast.Cast](e).Token()
		return c == token.StringCast || c == token.IntCast || c == token.BoolCast || c == token.FloatCast
	case ast.KindBinary:
		switch ast.Narrow[ast.Binary](e).Op() {
		case token.Dot, token.IsIdentical, token.IsNotIdentical, token.IsEqual, token.IsNotEqual, token.LessThan, token.GreaterThan, token.IsSmallerOrEqual, token.IsGreaterOrEqual:
			return true
		}
	case ast.KindVariable:
		name := w.nameOf(e)
		if p, ok := parameterNamed(w.body.member, name); ok {
			return slices.Contains(w.live, name) && !p.Native().IsNil() && w.a.allOf(p.Native(), isPlainScalar)
		}
		return w.plainLocal(name)
	}
	return false
}

// plainLocal tells whether every write to a local variable gives it neither an object nor an
// array.
func (w *demandWalk) plainLocal(name string) bool {
	if name == token.TextNone || name == token.TextThis {
		return false
	}
	if w.locals == nil {
		w.locals = w.localsWritten()
	}
	return w.locals[name] == writtenPlain
}

type localWrite uint8

const (
	writtenPlain localWrite = iota + 1
	writtenOtherwise
)

func (w *demandWalk) localsWritten() map[string]localWrite {
	written := map[string]localWrite{}
	note := func(e ast.Expr, how localWrite) {
		if v, ok := root(e); ok {
			name := ast.VariableName(w.site.src.Text, v)
			written[name] = max(written[name], how)
		}
	}
	read := map[ast.NodeID]bool{}
	ast.Walk(w.site.body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			as := ast.Narrow[ast.Assign](n)
			op := compoundOps[as.Op()]
			operates := op != 0 && op != token.Coalesce
			if operates {
				read[as.Value().ID()] = true
			}
			if as.Target().Kind() == ast.KindVariable && !as.ByRef() && (operates || as.Op() == token.Equals && alwaysPlain(as.Value())) {
				note(as.Target(), writtenPlain)
				read[as.Target().ID()] = true
			}
		case ast.KindPostfix:
			read[ast.Narrow[ast.Postfix](n).Operand().ID()] = true
		case ast.KindUnary:
			read[ast.Narrow[ast.Unary](n).Operand().ID()] = true
		case ast.KindBinary:
			b := ast.Narrow[ast.Binary](n)
			read[b.Left().ID()], read[b.Right().ID()] = true, true
		case ast.KindEcho:
			for _, e := range ast.Narrow[ast.Echo](n).Exprs().All() {
				read[e.ID()] = true
			}
		case ast.KindReturn:
			read[ast.Narrow[ast.Return](n).Value().ID()] = true
		case ast.KindVariable:
			if v := ast.Narrow[ast.Variable](n); !read[v.ID()] {
				note(v.Expr(), writtenOtherwise)
			}
		}
		return true
	})
	return written
}

func alwaysPlain(e ast.Expr) bool {
	return e.Kind() == ast.KindLiteral || e.Kind() == ast.KindInterpolatedString || e.Kind() == ast.KindIsset || e.Kind() == ast.KindInstanceOf
}

func isPlainScalar(t types.Type) bool { return isNull(t) || isScalar(t) }

func (w *demandWalk) unary(u ast.Unary) bool {
	switch op := u.Op(); op {
	case token.Increment, token.Decrement:
		return w.step(u.Operand(), op)
	case token.Plus, token.Minus:
		if !w.expr(u.Operand()) {
			return false
		}
		w.asks(u.Operand(), demanded{what: demandNumber, name: op.Text()})
		return true
	case token.Tilde:
		if !w.expr(u.Operand()) {
			return false
		}
		w.asks(u.Operand(), demanded{what: demandBits, name: op.Text()})
		return true
	case token.Bang, token.At:
		return w.expr(u.Operand())
	}
	return false
}

func (w *demandWalk) step(e ast.Expr, op token.Kind) bool {
	if e.Kind() != ast.KindVariable {
		return false
	}
	w.asks(e, demanded{what: demandStep, name: op.Text()})
	w.replaced(e)
	return true
}

func (w *demandWalk) binary(b ast.Binary) bool {
	op := b.Op()
	switch op {
	case token.BooleanAnd, token.BooleanOr, token.And, token.Or:
		return w.expr(b.Left()) && w.aside(func() bool { return w.expr(b.Right()) })
	case token.Coalesce:
		return b.Left().Kind() == ast.KindVariable && w.aside(func() bool { return w.expr(b.Right()) })
	}
	return w.expr(b.Left()) && w.expr(b.Right()) && w.operation(op, b.Left(), b.Right())
}

func (w *demandWalk) operation(op token.Kind, l, r ast.Expr) bool {
	number := demanded{what: demandNumber, name: op.Text()}
	switch op {
	case token.Minus, token.Asterisk, token.Slash, token.Percent, token.Pow, token.ShiftLeft, token.ShiftRight:
		w.asks(l, number)
		w.asks(r, number)
		switch op {
		case token.Slash, token.Percent:
			w.asks(r, demanded{what: demandDivisor, name: op.Text()})
		case token.ShiftLeft, token.ShiftRight:
			w.asks(r, demanded{what: demandShift, name: op.Text()})
		}
	case token.Plus:
		w.added(l, r)
		w.added(r, l)
	case token.Ampersand, token.BitwiseOr, token.BitwiseXor:
		bits := demanded{what: demandBits, name: op.Text()}
		w.asks(l, bits)
		w.asks(r, bits)
	case token.Dot:
		plain := w.text(l)
		return w.text(r) && plain
	case token.IsIdentical, token.IsNotIdentical, token.Xor:
	case token.IsEqual, token.IsNotEqual, token.LessThan, token.GreaterThan, token.IsSmallerOrEqual, token.IsGreaterOrEqual, token.Spaceship:
		return w.scalar(l) && w.scalar(r)
	default:
		return false
	}
	return true
}

// added asks for a number where the other side of a plus is no array.
func (w *demandWalk) added(e, other ast.Expr) {
	if w.scalar(other) {
		w.asks(e, demanded{what: demandNumber, name: token.Plus.Text()})
	}
}

func (w *demandWalk) ternary(t ast.Ternary) bool {
	if !w.expr(t.Cond()) {
		return false
	}
	runsOn := true
	w.eachWay(2, func(way int) {
		if way == 0 {
			runsOn = w.expr(t.Then())
		} else {
			runsOn = w.expr(t.Else()) && runsOn
		}
	})
	return runsOn
}

// matched goes through a match, which fails where no arm is taken.
func (w *demandWalk) matched(m ast.Match) bool {
	if !w.expr(m.Subject()) {
		return false
	}
	runsOn, arms := true, m.Arms()
	for _, arm := range arms.All() {
		runsOn = w.aside(func() bool { return w.every(arm.Conds()) }) && runsOn
	}
	if !runsOn {
		return false
	}
	w.eachWay(arms.Len(), func(way int) { runsOn = w.expr(arms.At(way).Body()) && runsOn })
	return runsOn
}

func (w *demandWalk) array(a ast.Array) bool {
	for _, item := range a.Items().All() {
		if item.IsNil() || !w.expr(item.Key()) || !w.expr(item.Value()) {
			return false
		}
		switch {
		case item.ByRef():
			w.replaced(item.Value())
		case item.Unpack():
			w.asks(item.Value(), demanded{what: demandIterable})
			return false
		case !item.Key().IsNil():
			w.asks(item.Key(), demanded{what: demandKey})
		}
	}
	return true
}

func (w *demandWalk) item(d ast.ArrayDimFetch) bool {
	if d.Dim().IsNil() || !w.expr(d.Array()) || !w.expr(d.Dim()) {
		return false
	}
	w.asks(d.Array(), demanded{what: demandOffsets})
	p, ok := parameterNamed(w.body.member, w.nameOf(d.Array()))
	return ok && slices.Contains(w.live, p.Name()) && p.Native().Kind() == types.KindArray
}

// ownProperty tells whether a property is one that the class declares, so that no code runs to
// read or write it.
func (w *demandWalk) ownProperty(p ast.PropertyFetch) bool {
	owner, owned := w.site.owner()
	name, named := codex.PropertyName(p, w.site.src.Text)
	if !owned || !named || !codex.IsThis(p.Object(), w.site.src.Text) {
		return false
	}
	look, found := owner.class.Property(name)
	return found && !hasHooks(look.Member())
}

func (w *demandWalk) assign(as ast.Assign) bool {
	target := as.Target()
	if as.ByRef() {
		w.replaced(as.Value())
		w.replaced(target)
		return target.Kind() == ast.KindVariable && as.Value().Kind() == ast.KindVariable
	}
	if op := compoundOps[as.Op()]; op != 0 {
		runsOn := (target.Kind() == ast.KindVariable || target.Kind() == ast.KindPropertyFetch) && op != token.Coalesce &&
			w.expr(target) && w.expr(as.Value()) && w.operation(op, target, as.Value())
		w.replaced(target)
		return runsOn
	}
	if as.Op() != token.Equals {
		w.replaced(target)
		return false
	}
	switch target.Kind() {
	case ast.KindVariable:
		runsOn := w.expr(as.Value())
		w.replaced(target)
		return runsOn
	case ast.KindPropertyFetch:
		return w.written(ast.Narrow[ast.PropertyFetch](target), as.Value())
	case ast.KindArrayDimFetch:
		return w.itemWritten(ast.Narrow[ast.ArrayDimFetch](target), as.Value())
	}
	return false
}

func (w *demandWalk) written(p ast.PropertyFetch, value ast.Expr) bool {
	name, named := codex.PropertyName(p, w.site.src.Text)
	if !named || p.Object().Kind() != ast.KindVariable || !w.expr(value) {
		return false
	}
	w.asks(p.Object(), demanded{what: demandProperty, name: name})
	if !w.ownProperty(p) {
		return false
	}
	owner, _ := w.site.owner()
	look, _ := owner.class.Property(name)
	return !w.converts(look.Member().Native(), value)
}

func (w *demandWalk) itemWritten(d ast.ArrayDimFetch, value ast.Expr) bool {
	if d.Array().Kind() != ast.KindVariable || !w.expr(d.Dim()) || !w.expr(value) {
		return false
	}
	w.asks(d.Array(), demanded{what: demandItems})
	w.replaced(d.Array())
	return false
}

func (w *demandWalk) methodCall(c ast.MethodCall) bool {
	name, named := codex.MemberName(c.Name(), w.site.src.Text)
	if !named || !w.expr(c.Object()) {
		return false
	}
	what := demandMethod
	if c.Nullsafe() {
		what = demandNullOrMethod
	}
	w.asks(c.Object(), demanded{what: what, name: name})
	return !c.Nullsafe() && w.called(c.Node(), c.Args())
}

func (w *demandWalk) call(c ast.Call) bool {
	if c.Callee().Kind() != ast.KindConstFetch {
		if w.expr(c.Callee()) {
			w.asks(c.Callee(), demanded{what: demandCallable})
		}
		return false
	}
	return w.called(c.Node(), c.Args())
}

// called asks of what a call hands on what the callee asks, and tells whether the callee
// surely returns.
func (w *demandWalk) called(n ast.Node, args ast.ArgList) bool {
	if args.IsNil() || args.RestPlaceholder() {
		return false
	}
	var few [fewTargets]declared
	targets, known := w.a.siteTargets(w.site, n, few[:0])
	if !known || len(targets) != 1 {
		return w.arguments(args) && known && n.Kind() == ast.KindNew
	}
	d := targets[0]
	d.exact = n.Kind() == ast.KindNew || w.namesOther(n)
	builtin := w.a.cb.Builtin(d.member.File())
	switch {
	case builtin && d.kind == FunctionCall && strings.EqualFold(d.member.Name(), token.TextAssert):
		return false
	case !w.arguments(args):
		return false
	case d.kind == FunctionCall && !w.a.cb.OnlyFunction(d.member.Name()), d.kind != FunctionCall && !w.a.runsBody(d):
		return false
	}
	w.passes(d, args, builtin)
	if builtin {
		return d.kind == FunctionCall && w.returnsQuietly(d, args)
	}
	return (len(w.live) > 0 || w.toEnd) && w.comesBack(d, args)
}

// comesBack tells whether a call of a body of the program surely returns, unless it fails with
// an Error.
func (w *demandWalk) comesBack(d declared, args ast.ArgList) bool {
	given := args.Args()
	for i, arg := range given.All() {
		p, ok := memberParam(d.member, i, w.argumentName(arg))
		switch {
		case !ok:
		case p.Flags()&symbols.ByRef != 0:
			w.replaced(arg.Value())
		case w.converts(w.a.paramNative(d, p), arg.Value()):
			return false
		}
	}
	for p := range d.member.Params() {
		if def := p.Default(); !def.IsNil() && !w.a.allOf(def, cannotHoldObject) {
			return false
		}
	}
	return w.a.returnsSurely(d, w)
}

// returnsSurely tells whether every run of a body returns, or fails with an Error.
func (a *Analyzer) returnsSurely(d declared, outer *demandWalk) bool {
	key := demandsKeyOf(d)
	if known, ok := a.surelyReturns[key]; ok {
		return known
	}
	if outer.leadsBack(d.member) {
		outer.cut = true
		return false
	}
	site, ok := a.siteOf(d)
	if !ok {
		return false
	}
	comes := generates(site.body) == generatorYes
	if generates(site.body) == generatorNo {
		w := a.demandWalk(d, site, outer)
		defer a.endDemandWalk(w)
		w.toEnd = true
		comes = w.stmts(ast.Narrow[ast.Block](site.body).Stmts())&^(endGoesOn|endReturns) == 0
		if !comes && w.cut {
			outer.cut = true
			return false
		}
	}
	a.surelyReturns[key] = comes
	return comes
}

func (w *demandWalk) arguments(args ast.ArgList) bool {
	for _, arg := range args.Args().All() {
		if !w.expr(arg.Value()) || arg.Unpack() || arg.Placeholder() {
			return false
		}
	}
	return true
}

// namesOther tells whether a static call names a class other than the one that has the code,
// which may stand for a class below it.
func (w *demandWalk) namesOther(n ast.Node) bool {
	c, ok := ast.As[ast.StaticCall](n)
	if !ok {
		return false
	}
	ref, ok := codex.ClassOf(c.Class(), w.site.src)
	owner, owned := w.site.owner()
	return ok && ref.Late == types.Exact && (!owned || !strings.EqualFold(ref.Name, owner.declaring.Name()))
}

// passes asks of the parameters that are handed on what the callee takes and asks.
func (w *demandWalk) passes(d declared, args ast.ArgList, builtin bool) {
	strict := w.body.file().StrictTypes()
	for i, arg := range args.Args().All() {
		p, ok := memberParam(d.member, i, w.argumentName(arg))
		if !ok || p.Flags()&symbols.Variadic != 0 || !slices.Contains(w.live, w.nameOf(arg.Value())) {
			continue
		}
		native := w.a.paramNative(d, p)
		if !native.IsNil() && !isUnknown(native) {
			w.asks(arg.Value(), demanded{what: demandNative, name: p.Name(), native: native, taken: w.a.takenBy(native, builtin, strict), taker: d.described()})
		}
		if p.Flags()&symbols.ByRef != 0 || !builtin && !native.IsNil() && !strict && w.a.anyOf(native, coercesScalars) {
			continue
		}
		if w.leadsBack(d.member) {
			w.cut = true
			continue
		}
		for _, asked := range w.a.demandsWithin(d, w) {
			if asked.param == p.Name() {
				w.asks(arg.Value(), asked)
			}
		}
	}
}

func (d declared) described() subject {
	if d.kind == FunctionCall {
		return subject{name: d.member.Name()}
	}
	return subject{class: d.class.Name(), name: d.look.Name()}
}

func (w *demandWalk) argumentName(arg ast.Arg) string {
	if arg.Name().IsNil() {
		return token.TextNone
	}
	return arg.Name().Span().Text(w.site.src.Text)
}

// takenBy gives the values that a parameter takes from code with or without strict types.
func (a *Analyzer) takenBy(native types.Type, builtin, strict bool) types.Type {
	outer := a.strictTypes
	a.strictTypes = strict
	defer func() { a.strictTypes = outer }()
	return a.coercible(native, builtin)
}

// returnsQuietly tells whether a builtin function runs no code of the program and changes
// nothing that is passed.
func (w *demandWalk) returnsQuietly(d declared, args ast.ArgList) bool {
	if !w.a.onlyFails(d.member) {
		return false
	}
	for i, arg := range args.Args().All() {
		p, ok := memberParam(d.member, i, w.argumentName(arg))
		if !ok || p.Flags()&symbols.ByRef != 0 || !w.scalar(arg.Value()) && !w.a.allOf(p.Native(), runsNothing) {
			return false
		}
	}
	return true
}

// onlyFails tells whether a builtin function changes nothing, and throws nothing but an Error.
func (a *Analyzer) onlyFails(m codex.Member) bool {
	fails, known := a.failsOnly[m]
	if known {
		return fails
	}
	if pure, _ := a.purityOf(m, codex.Class{}); pure {
		thrown, probed := builtins.ThrownBy(m.Name())
		fails = probed && !slices.ContainsFunc(thrown.Classes, func(class string) bool { return !a.isError(a.arena.Named(class, types.Exact)) })
	}
	a.failsOnly[m] = fails
	return fails
}

// runsNothing tells whether no value that a native type takes has code that taking it runs.
func runsNothing(native types.Type) bool {
	return isNull(native) || isBoolean(native) || isNumber(native) || native.Kind() == types.KindArray || native.Kind() == types.KindMixed
}
