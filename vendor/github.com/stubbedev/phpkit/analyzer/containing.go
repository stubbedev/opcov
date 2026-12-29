package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionFnmatch       = "fnmatch"
	functionStrContains   = "str_contains"
	functionStrStartsWith = "str_starts_with"
	functionStrEndsWith   = "str_ends_with"
	functionStrpos        = "strpos"
	functionStrrpos       = "strrpos"
	functionStripos       = "stripos"
	functionStrripos      = "strripos"
	functionStrstr        = "strstr"
	functionMbStrpos      = "mb_strpos"
	functionMbStrrpos     = "mb_strrpos"
	functionMbStripos     = "mb_stripos"
	functionMbStrripos    = "mb_strripos"
	functionMbStrstr      = "mb_strstr"
)

type containingArgs struct {
	haystack, needle int
	onlyAnswers      bool
	exact            bool
}

var (
	haystackFirst      = containingArgs{haystack: 0, needle: 1}
	haystackAsWritten  = containingArgs{haystack: 0, needle: 1, exact: true}
	haystackHasNeedle  = containingArgs{haystack: 0, needle: 1, onlyAnswers: true, exact: true}
	containingFunction = map[string]containingArgs{
		functionFnmatch:       {haystack: 1, needle: 0},
		functionStrContains:   haystackHasNeedle,
		functionStrStartsWith: haystackHasNeedle,
		functionStrEndsWith:   haystackHasNeedle,
		functionStrpos:        haystackAsWritten,
		functionStrrpos:       haystackAsWritten,
		functionStripos:       haystackFirst,
		functionStrripos:      haystackFirst,
		functionStrstr:        haystackAsWritten,
		functionMbStrpos:      haystackFirst,
		functionMbStrrpos:     haystackFirst,
		functionMbStripos:     haystackFirst,
		functionMbStrripos:    haystackFirst,
		functionMbStrstr:      haystackFirst,
	}
)

func (a *Analyzer) containingCall(c ast.Expr) (containingArgs, ast.ArgList, bool) {
	name, args, ok := a.calledFunction(c)
	if !ok {
		return containingArgs{}, ast.ArgList{}, false
	}
	at, ok := containingFunction[strings.ToLower(name)]
	return at, args, ok && args.Args().Len() > max(at.haystack, at.needle)
}

func (a *Analyzer) narrowNotFalse(call ast.Expr, s *scope) {
	a.narrowContaining(call, s)
	a.applyDeclaredAssertions(call, s, codex.AssertsIfTrue)
	a.certainMatches(call, s)
}

func (a *Analyzer) certainMatches(call ast.Expr, s *scope) {
	name, args, ok := a.calledFunction(call)
	if !ok || name != functionPregMatchAll || args.Args().Len() <= pregMatchesArg {
		return
	}
	matches := args.Args().At(pregMatchesArg).Value()
	if held := a.quietly(matches, s); settled(held.typ) {
		a.refine(matches, s, refinement{to: held.typ})
	}
}

// narrowFound notes the item that array_search found the key of, which key holds.
func (a *Analyzer) narrowFound(call ast.Expr, key ast.Variable, s *scope) {
	_, args, _ := a.calledFunction(call)
	needle, hasNeedle := args.Find(0, inArrayNeedle, a.src.Text)
	haystack, hasHaystack := args.Find(1, inArrayHaystack, a.src.Text)
	if !hasNeedle || !hasHaystack || !a.narrowable(haystack) || a.mentions(call.Node(), []string{ast.VariableName(a.src.Text, key)}) {
		return
	}
	item := a.quietly(haystack, s).typ
	switch {
	case a.allOf(item, isArray):
		_, item = a.keyValue(item)
	case item.IsNil() || !isUnknown(item):
		return
	default:
		item = a.arena.WithOrigin(a.arena.Mixed(types.MixedAny), item)
	}
	if a.comparesStrictly(args, s) {
		item = a.refinedType(item, refinement{to: a.quietly(needle, s).typ, exact: true})
	}
	if item.IsNil() || item.Kind() == types.KindNever {
		return
	}
	for e := haystack; e.Kind() == ast.KindArrayDimFetch; e = inner(e) {
		s.narrowPath(a.pathKey(e), a.quietly(e, s))
	}
	s.narrowPath(a.variableDim(a.pathKey(haystack), key), documented(item))
}

func (a *Analyzer) searchesKey(call ast.Expr) bool {
	name, _, ok := a.calledFunction(call)
	return ok && name == functionArraySearch && !a.infersAsPsalm()
}

func (a *Analyzer) rememberNotFalse(value ast.Expr, target ast.Variable, s *scope) {
	subject, searches := ast.VariableName(a.src.Text, target), a.searchesKey(value)
	call, _ := a.asserting.at(value.ID())
	if _, _, ok := a.containingCall(value); !ok && !call.asserts && !searches {
		return
	}
	assigned, ok := s.get(subject)
	if !ok || assigned.typ.IsNil() {
		return
	}
	guard := a.check.Subtract(a.arena, assigned.typ, a.arena.False(), &a.cases)
	if guard.Kind() == types.KindNever || types.Equal(guard, assigned.typ) {
		return
	}
	branch := a.clone(s)
	a.quiet++
	a.narrowNotFalse(value, branch)
	if searches {
		a.narrowFound(value, target, branch)
	}
	if a.narrowable(value) {
		a.refine(value, branch, refinement{removed: a.arena.False()})
	}
	a.quiet--
	facts := a.listed.over(s.facts)
	for _, narrowed := range branch.vars.apart(&s.vars) {
		if narrowed.maybe || narrowed.name == subject || narrowed.typ.IsNil() {
			continue
		}
		before, ok := s.get(narrowed.name)
		if ok && (before.maybe || before.typ == narrowed.typ) || !ok && !narrowed.path {
			continue
		}
		a.addFact(facts, fact{subject: subject, variable: narrowed.name, typ: narrowed.typ, overflows: narrowed.overflows, guard: guard, narrows: true, path: narrowed.path})
	}
	s.facts = facts.facts
	a.release(branch)
}

func (a *Analyzer) narrowContaining(c ast.Expr, s *scope) {
	at, args, ok := a.containingCall(c)
	if !ok {
		return
	}
	haystack := args.Args().At(at.haystack).Value()
	a.quiet++
	needle, text := a.expr(args.Args().At(at.needle).Value(), s), a.expr(haystack, s)
	a.quiet--
	if !a.allOf(needle, nonEmptyString) || !a.allOf(text, func(t types.Type) bool {
		return isString(t) || isNull(t) || isClassString(t) || isArrayKey(t) && a.infersAsPsalm()
	}) {
		return
	}
	flags := types.NonEmpty
	if types.Truthiness(needle) == types.AlwaysTruthy {
		flags = types.NonFalsy
	}
	a.refine(haystack, s, refinement{to: a.arena.String(flags)})
}

func (a *Analyzer) refineCoalesced(c ast.Binary, s *scope, r refinement) bool {
	if c.Op() != token.Coalesce {
		return false
	}
	fallback := a.fallbackType(c, s)
	if fallback.IsNil() || a.refinedType(fallback, r).Kind() != types.KindNever {
		a.leavesKeyOpen(c.Left(), r.removed, s)
		return false
	}
	a.findsKey(c.Left(), s)
	a.refine(c.Left(), s, refinement{removed: a.arena.Null()})
	a.refine(c.Left(), s, r)
	return true
}

func (a *Analyzer) leavesKeyOpen(read ast.Expr, removed types.Type, s *scope) {
	if !a.infersAsPsalm() || removed.IsNil() || literal(removed) || read.Kind() != ast.KindArrayDimFetch {
		return
	}
	if path, ok := a.pathOf(read); ok {
		s.enterState(openKey, path)
	}
}

func (a *Analyzer) findsKey(read ast.Expr, s *scope) {
	if path, ok := a.pathOf(read); ok && a.infersAsPsalm() {
		s.leaveState(openKey, path)
	}
}

func (a *Analyzer) keyLeftOpen(d ast.ArrayDimFetch, array types.Type, s *scope) bool {
	if a.undefinedRead != definedRead || !a.infersAsPsalm() || a.creates(d.Expr()) || !a.allOf(array, generalArray) {
		return false
	}
	path, ok := a.pathOf(d.Expr())
	return ok && s.inState(openKey, path)
}

func (c Call) provenToContain(haystack, needle int) bool {
	if !c.from.enabled.has(UnprovenOffset) && !c.from.infersAsPsalm() || c.scope == nil || max(haystack, needle) >= len(c.args) {
		return false
	}
	in, text := c.args[haystack], c.args[needle]
	if in.unpack || text.unpack || in.value.IsNil() || text.value.IsNil() {
		return false
	}
	for name, at := range containingFunction {
		if !at.exact {
			continue
		}
		qualified := c.from.binaryCallKey(token.TextNamespaceSeparator+name, in.value, text.value)
		if c.scope.excludesFalse(qualified) || c.scope.excludesFalse(qualified[len(token.TextNamespaceSeparator):]) {
			return true
		}
	}
	return false
}

func (s *scope) excludesFalse(name string) bool {
	held, ok := s.get(name)
	return ok && !held.maybe && !held.typ.IsNil() && isFalse(held.typ) == trinaryNo
}
