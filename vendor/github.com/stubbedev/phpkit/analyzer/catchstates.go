package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const functionDefined = "defined"

type clauseRange struct{ from, to int }

// clauseStates are the states a clause of a try may start with. Its own scope is nil as
// long as they are those of all clauses.
type clauseStates struct {
	caught types.Type
	known  bool
	// builtin tells that PHP itself can throw what the clause names.
	builtin bool
	scope   *scope
}

// thrownAtMost is all that an expression can throw, where that is known: what is of the type,
// and for a call that runs nothing but PHP what PHP throws, which is of its own classes.
type thrownAtMost struct {
	id    ast.NodeID
	typ   types.Type
	known bool
	byPHP bool
}

// runsNamed are the builtin functions that load a class by its name, for which PHP runs
// the autoloaders, that make objects of the project, or that call a function named in an array.
var runsNamed = map[string]bool{
	token.TextClassExists: true, token.TextInterfaceExists: true, token.TextTraitExists: true, token.TextEnumExists: true,
	functionIsA: true, functionIsSubclassOf: true, functionIsCallable: true, functionMethodExists: true, functionPropertyExists: true,
	functionGetParentClass: true, functionGetClassMethods: true, functionGetClassVars: true,
	functionClassImplements: true, functionClassParents: true, functionClassUses: true,
	token.TextConstantFunction: true, functionDefined: true, functionUnserialize: true,
	functionFilterVar: true, functionFilterVarArray: true, functionFilterInput: true, functionFilterInputArray: true,
}

func (a *Analyzer) reachCatches(c catching, s *scope, thrown thrownAtMost) {
	passed := false
	for i := range a.flow.clauses[c.clauses.from:c.clauses.to] {
		clause := &a.flow.clauses[c.clauses.from+i]
		reached := !passed && a.reachesClause(thrown, *clause)
		if !reached && clause.scope == nil {
			clause.scope = a.clone(c.scope)
		}
		if reached && clause.scope != nil {
			a.absorb(clause.scope, s)
		}
		passed = passed || thrown.known && !thrown.byPHP && a.check.Contains(clause.caught, thrown.typ)
	}
	a.absorb(c.scope, s)
}

func (a *Analyzer) methodMayThrow(object ast.Expr, d declared, thrown thrownAtMost, s *scope) {
	if key, ok := a.stateKey(object); ok {
		a.objectMayThrow(key, d, thrown, s)
		return
	}
	a.mayThrowAtMost(s, thrown)
}

// objectMayThrow leaves for the clauses what a method may have written on its object before
// it threw: doubted, for it may have thrown before, and forgotten if it always throws.
func (a *Analyzer) objectMayThrow(key string, d declared, thrown thrownAtMost, s *scope) {
	if !a.catching() || !d.ok || d.member.Flags()&symbols.Static != 0 || a.cb.Builtin(d.member.File()) {
		a.mayThrowAtMost(s, thrown)
		return
	}
	within := a.file
	if key == token.TextThis {
		within = nil
	}
	var own ownUse
	a.callsWrite(d.class, []ownCall{{look: d.look, exact: true}}, within, &own)
	if !own.unknown && own.properties.empty() || own.unknown && a.receiverEffect(d) != writesReceiver {
		a.mayThrowAtMost(s, thrown)
		return
	}
	written := everyPath
	if !own.unknown {
		written = a.touchedBy(d.class, d.look.Name(), own)
	}
	left := a.clone(s)
	if d.member.Type().Kind() == types.KindNever {
		left.mutateObject(key, written)
	} else {
		a.doubtWrites(key, written, left)
	}
	a.mayThrowAtMost(left, thrown)
	a.release(left)
}

// statesOf gives what the body of a try may leave a clause with. Where nothing is known to
// reach the clause, that is what may reach any.
func (a *Analyzer) statesOf(clause int, states *scope) *scope {
	if own := a.flow.clauses[clause].scope; own != nil && !own.exited {
		return own
	}
	return states
}

func (a *Analyzer) leaveClauses(from int) {
	for _, clause := range a.flow.clauses[from:] {
		if clause.scope != nil {
			a.release(clause.scope)
		}
	}
	a.flow.clauses = a.flow.clauses[:from]
}

func (a *Analyzer) reachesClause(thrown thrownAtMost, clause clauseStates) bool {
	return !thrown.known || !clause.known || !thrown.typ.IsNil() && !a.check.Disjoint(clause.caught, thrown.typ) ||
		thrown.byPHP && (clause.builtin || a.takesFailures(clause.caught))
}

// takesFailures tells whether a clause takes an error of PHP, or the exception that error
// handlers make of a warning.
func (a *Analyzer) takesFailures(caught types.Type) bool {
	return !a.check.Disjoint(caught, a.arena.Named(token.TextError, types.Exact)) ||
		!a.check.Disjoint(caught, a.arena.Named(token.TextErrorException, types.Exact))
}

// throwsAtMost notes whether a call runs nothing but PHP: a builtin that has no effects and
// runs no code of the project. The @throws tags of the project are not taken for complete.
func (a *Analyzer) throwsAtMost(e ast.Expr, d declared, args []argument) {
	if !a.catching() {
		return
	}
	runs := a.runsOnlyPHP(d, args, false)
	a.noteAtMost(thrownAtMost{id: e.ID(), known: runs, byPHP: runs})
}

func (a *Analyzer) constructsAtMost(n ast.New, d declared, args []argument) {
	if !a.catching() {
		return
	}
	if a.cb.Builtin(d.member.File()) && d.class.Extends(token.TextThrowable) {
		a.noteAtMost(thrownAtMost{id: n.ID(), typ: a.arena.Named(token.TextError, types.Exact), known: a.allOfArguments(args, a.plainOrThrowable)})
		return
	}
	runs := a.runsOnlyPHP(d, args, true)
	a.noteAtMost(thrownAtMost{id: n.ID(), known: runs, byPHP: runs})
}

// noteAtMost keeps what a call throws until its state is taken. An expression that makes
// several calls throws more than is known.
func (a *Analyzer) noteAtMost(thrown thrownAtMost) {
	thrown.known = thrown.known && a.flow.atMost.id != thrown.id
	a.flow.atMost = thrown
}

func (a *Analyzer) takeAtMost(id ast.NodeID) thrownAtMost {
	noted := a.flow.atMost
	a.flow.atMost = thrownAtMost{}
	if noted.id != id {
		return thrownAtMost{}
	}
	return noted
}

func (a *Analyzer) expressionThrowsAtMost(e ast.Expr, mark int) thrownAtMost {
	t, ok := ast.As[ast.Throw](e)
	if !ok {
		return a.takeAtMost(e.ID())
	}
	operand, ok := a.evaluation(t.Operand(), mark)
	known := ok && !operand.native.IsNil() && settled(operand.native) && a.allOf(operand.native, a.knownThrowable)
	return thrownAtMost{typ: operand.native, known: known}
}

func (a *Analyzer) knownThrowable(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	return ok && k.Extends(token.TextThrowable)
}

func (a *Analyzer) runsOnlyPHP(d declared, args []argument, exact bool) bool {
	if !d.ok || d.among || d.construct || !a.cb.Builtin(d.member.File()) || !a.allOfArguments(args, a.plain) || !exact && !a.runsAlone(d) {
		return false
	}
	pure, _ := a.purityOf(d.member, d.class)
	return pure
}

// runsAlone tells whether a builtin runs no code of the project: none that overrides it,
// that it is given, or that loads or makes what it names.
func (a *Analyzer) runsAlone(d declared) bool {
	if d.kind == FunctionCall {
		return !a.takesCallback(d.member) && !runsNamed[d.member.Name()]
	}
	switch {
	case d.receiver.IsNil(), d.receiver.Kind() != types.KindNamed, d.member.Flags()&symbols.Abstract != 0:
		return false
	case !runsExactly(d) && !d.receiver.Instance() && (!a.cb.Builtin(d.class.Decl().File()) || a.cb.Extended(d.class.Name())):
		return false
	case d.class.Extends(classReflector):
		return a.allOf(a.arena.Import(d.member.Type()), a.knownReflection)
	}
	return !a.runsGiven(d)
}

// knownReflection tells whether what a method of a reflection class gives is not a value of the
// reflected code, which PHP may have to run code for.
func (a *Analyzer) knownReflection(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return a.plain(atom)
	}
	k, ok := a.classNamed(atom.Class())
	return ok && a.cb.Builtin(k.Decl().File()) && !strings.EqualFold(k.Name(), token.TextClosure)
}

func (a *Analyzer) allOfArguments(args []argument, holds func(types.Type) bool) bool {
	return !slices.ContainsFunc(args, func(arg argument) bool { return arg.unpack || arg.typ.IsNil() || !a.allOf(arg.typ, holds) })
}

func (a *Analyzer) plainOrThrowable(atom types.Type) bool {
	return a.plain(atom) || a.knownThrowable(atom)
}

// plain tells whether nothing in a value has code of its own that a builtin could run.
func (a *Analyzer) plain(atom types.Type) bool { return a.plainWithin(atom, 0) }

func (a *Analyzer) plainWithin(atom types.Type, depth int) bool {
	switch atom.Kind() {
	case types.KindArray, types.KindList, types.KindShape:
		_, value := a.keyValue(atom)
		return depth < deepestLeaves && !value.IsNil() && a.allOf(value, func(item types.Type) bool { return a.plainWithin(item, depth+1) })
	}
	return a.inert(atom)
}
