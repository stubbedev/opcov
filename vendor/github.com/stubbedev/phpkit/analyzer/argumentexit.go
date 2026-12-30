package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// passedKinds are the kinds of what a call passes for a parameter that is taken by reference.
// A body is read once for all that passes the same kinds.
type passedKinds uint8

const (
	passedNull passedKinds = 1 << iota
	passedBool
	passedInt
	passedFloat
	passedString
	passedArray

	// passedAnything holds no kind: nothing is known of what is passed.
	passedAnything passedKinds = 0
)

func passedKindOf(atom types.Type) passedKinds {
	switch {
	case isNull(atom):
		return passedNull
	case isBoolean(atom):
		return passedBool
	case isInt(atom):
		return passedInt
	case isFloat(atom):
		return passedFloat
	case stringLike(atom):
		return passedString
	case isArray(atom):
		return passedArray
	}
	return passedAnything
}

func passedKindsOf(t types.Type) (kinds passedKinds) {
	for atom := range t.Atoms() {
		kind := passedKindOf(atom)
		if kind == passedAnything {
			return passedAnything
		}
		kinds |= kind
	}
	return kinds
}

func (a *Analyzer) typeOfKinds(kinds passedKinds) types.Type {
	if kinds == passedAnything {
		return a.arena.Mixed(types.MixedAny)
	}
	t := a.arena.Never()
	for _, of := range [...]struct {
		kind passedKinds
		typ  types.Type
	}{
		{passedNull, a.arena.Null()},
		{passedBool, a.arena.Bool()},
		{passedInt, a.arena.Int()},
		{passedFloat, a.arena.Float()},
		{passedString, a.arena.String(0)},
		{passedArray, a.arena.MixedArray(types.MaybeEmpty)},
	} {
		if kinds&of.kind != 0 {
			t = a.arena.Union(t, of.typ)
		}
	}
	return t
}

// leftParam names a parameter taken by reference, of which a body is read for what it leaves
// in it when it returns. The zero one stands for what the body returns.
type leftParam struct {
	name  string
	given passedKinds
	// shared tells that code outside of the body may hold a reference to what is passed too.
	shared bool
}

// leftReading is what is found of a parameter while a body is read for what it leaves in it.
// A call that is lent the parameter may keep the reference, unless it is known not to.
type leftReading struct {
	// shared is that of the parameter.
	shared bool
	file   *codex.File
	lent   []ast.NodeID
	safe   []ast.NodeID
	lost   bool
}

func (r *leftReading) lends(e ast.Expr, in *codex.File) bool {
	return r != nil && r.file == in && slices.Contains(r.lent, e.ID())
}

func (r *leftReading) settles(e ast.Expr, known bool) {
	r.lost = r.lost || !known
	if !slices.Contains(r.safe, e.ID()) {
		r.safe = append(r.safe, e.ID())
	}
}

func (r *leftReading) kept() bool { return r.lost || len(r.safe) < len(r.lent) }

// leftFrom reads a body for what it leaves in a parameter that it takes by reference. That is
// the value it was given where the body never writes to it, for which the stand-in stands.
func (a *Analyzer) leftFrom(f function, body ast.Block, param leftParam, s *scope) (valued, bool) {
	reading, does, ok := a.lendsOnlyToCalls(body, param)
	switch {
	case !ok || f.head.returnsRef || does == changesParam && param.given == passedAnything:
		return valued{}, false
	case does == keepsParam:
		return documented(a.standIn(param.name)), true
	}
	s.set(param.name, documented(a.typeOfKinds(param.given)))
	s.bind(param.name, boundByParameter)
	if !param.shared {
		s.conceal(param.name)
	}
	a.inferred.left = &reading
	exit := a.fresh()
	defer a.release(exit)
	exit.exited = true
	f.exit = exit
	a.body(f, body, s)
	a.absorb(exit, s)
	if exit.exited {
		return certain(a.arena.Never()), true
	}
	left, held := exit.get(param.name)
	if !held || left.maybe || reading.kept() {
		return valued{}, false
	}
	return left.valued, true
}

// paramWrites is what a body does at most to the value of a parameter.
type paramWrites uint8

const (
	keepsParam paramWrites = iota
	// changesParam never replaces all of the value, so that nothing is known of what is left of
	// an unknown one.
	changesParam
	replacesParam
)

// lendsOnlyToCalls tells whether the calls that a body lends a parameter to are all that may
// keep a reference to it, and what is written to it.
func (a *Analyzer) lendsOnlyToCalls(body ast.Block, param leftParam) (reading leftReading, does paramWrites, ok bool) {
	reading.shared, reading.file = param.shared, a.file
	if generates(body.Node()) == generatorYes || a.rebinds(body.Node(), param.name) {
		return reading, keepsParam, false
	}
	var aliased aliasedNames
	a.collectAliased(&aliased, body.Node())
	uses := a.variableUses(nil)
	ast.Walk(body.Node(), uses.visit)
	if aliased.has(param.name) || uses.opaque {
		return reading, keepsParam, false
	}
	names := func(e ast.Expr) bool {
		v, ok := dimRoot(e)
		return ok && ast.VariableName(a.src.Text, v) == param.name
	}
	ok = true
	ast.WalkOwnCode(body.Node(), func(n ast.Node) bool {
		codex.WriteTargets(n, func(target ast.Expr) {
			if !names(target) {
				return
			}
			ok = ok && !refersToTarget(n, target)
			if does = max(does, changesParam); target.Kind() == ast.KindVariable {
				does = replacesParam
			}
		})
		lends := func(e ast.Expr) {
			if names(e) {
				does = replacesParam
				reading.lent = append(reading.lent, e.ID())
			}
		}
		a.argumentsLent(n, lends, lends)
		return ok
	})
	return reading, does, ok
}

// refersToTarget tells whether code that writes to a target does so by a reference to it.
func refersToTarget(n ast.Node, target ast.Expr) bool {
	switch n.Kind() {
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		return as.ByRef() || as.Value().ID() == target.ID()
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		return loop.ByRef() || loop.Subject().ID() == target.ID()
	case ast.KindArrayItem:
		return true
	}
	return false
}

// argumentsLeft notes of the variables that a call takes by reference what the callee leaves in
// them, where its parameter declares nothing. An exception may leave them something else.
// A class that is read for what its properties hold does not ask it: its methods are read
// again until that settles, where asking costs far more than it tells.
func (a *Analyzer) argumentsLeft(d declared, args []argument) {
	if !d.ok || !a.infersUndeclared() || !takesReference(d.member) {
		return
	}
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if !ok || p.Flags()&symbols.ByRef == 0 {
			continue
		}
		lends := a.inferred.left.lends(arg.value, a.file)
		if a.cb.Builtin(d.member.File()) {
			if lends {
				a.inferred.left.settles(arg.value, !arg.unpack && a.keptBy(d, p) == 0)
			}
			continue
		}
		left, known := a.leftInArgument(d, p, args, i, lends)
		if lends {
			a.inferred.left.settles(arg.value, known)
		}
		if known {
			args[i].left = new(valued)
			*args[i].left = left
		}
	}
}

func (a *Analyzer) leftInArgument(d declared, p codex.Param, args []argument, i int, lent bool) (valued, bool) {
	arg := args[i]
	if a.inferred.reader != nil || d.among || arg.variable == token.TextNone || arg.shared || a.catching() || spreads(args) || p.Flags()&symbols.Variadic != 0 {
		return valued{}, false
	}
	params := a.declaredParams(d)
	declares := params[slices.IndexFunc(params, func(q parameter) bool { return q.name == p.Name() })]
	if !declares.typ.IsNil() || !declares.out.IsNil() || a.keptBy(d, p) != 0 || !a.runsReadably(d) {
		return valued{}, false
	}
	if a.writesLater(args[i+1:], arg.variable) || a.lentTwice(args, i) || a.capturesReference(arg.variable) {
		return valued{}, false
	}
	held := arg.valued
	switch {
	case held.typ.IsNil():
		held = certain(a.arena.Null())
	case arg.unset:
		held = held.with(certain(a.arena.Null()), a.either)
	}
	body := bodyRun(d)
	body.left = leftParam{name: p.Name(), given: passedKindsOf(held.typ)}
	if lent {
		body.left.shared = a.inferred.left.shared
	} else {
		body.left.shared = a.aliased(arg.variable)
	}
	found := a.inferenceFor(neededInference{body: body})
	if found == nil || found.typ.IsNil() {
		return valued{}, false
	}
	if isStandIn(found.typ) {
		return documented(a.withoutState(held.typ)).overflowing(held.overflows).doubting(held.doubted).missing(held.missable), true
	}
	left := a.arena.Import(found.typ)
	if beside := a.orOverflown(left, found.overflows&besideTyped); beside != left {
		left = a.arena.Benevolent(beside)
	}
	return documented(left).doubting(found.doubted).missing(found.missable), true
}

// capturesReference tells whether the closure that is read has a variable by reference, so that
// others see what it holds when the closure throws.
func (a *Analyzer) capturesReference(variable string) bool {
	var captured aliasedNames
	a.aliasedUses(&captured, a.fn.head.uses)
	return captured.has(variable)
}

// lentTwice tells whether another argument may be a reference to the same variable.
func (a *Analyzer) lentTwice(args []argument, i int) bool {
	for j, other := range args {
		if v, ok := dimRoot(other.value); ok && i != j && ast.VariableName(a.src.Text, v) == args[i].variable {
			return true
		}
	}
	return false
}
