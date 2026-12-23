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

type containingArgs struct{ haystack, needle int }

var (
	haystackFirst      = containingArgs{haystack: 0, needle: 1}
	containingFunction = map[string]containingArgs{
		functionFnmatch:       {haystack: 1, needle: 0},
		functionStrContains:   haystackFirst,
		functionStrStartsWith: haystackFirst,
		functionStrEndsWith:   haystackFirst,
		functionStrpos:        haystackFirst,
		functionStrrpos:       haystackFirst,
		functionStripos:       haystackFirst,
		functionStrripos:      haystackFirst,
		functionStrstr:        haystackFirst,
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

func (a *Analyzer) rememberNotFalse(value ast.Expr, subject string, s *scope) {
	call, _ := a.asserting.at(value.ID())
	if _, _, ok := a.containingCall(value); !ok && !call.asserts {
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
	a.quiet--
	facts := a.listed.over(s.facts)
	in := scopeCursor{scope: s}
	for _, narrowed := range branch.vars {
		if narrowed.maybe || narrowed.name == subject || narrowed.typ.IsNil() {
			continue
		}
		before, ok := in.get(narrowed.name)
		if ok && (before.maybe || before.typ == narrowed.typ) || !ok && !narrowed.path {
			continue
		}
		a.addFact(facts, fact{subject: subject, variable: narrowed.name, typ: narrowed.typ, guard: guard, narrows: true, path: narrowed.path})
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
		return isString(t) || isClassString(t) || isArrayKey(t) && a.infersFromValidParts()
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
	a.quiet++
	fallback := a.expr(c.Right(), s)
	a.quiet--
	if fallback.IsNil() || a.refinedType(fallback, r).Kind() != types.KindNever {
		return false
	}
	a.refine(c.Left(), s, refinement{removed: a.arena.Null()})
	a.refine(c.Left(), s, r)
	return true
}
