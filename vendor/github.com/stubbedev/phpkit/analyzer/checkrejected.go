package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionBcDiv      = "bcdiv"
	functionBcMod      = "bcmod"
	functionBcPowMod   = "bcpowmod"
	functionIdnToASCII = "idn_to_ascii"

	msgRejected = "%s takes %s, but %s is given, and the call fails for the rest"
)

type narrowParams struct {
	count int
	needs types.StringFlags
}

var (
	patternParam = narrowParams{count: 1, needs: types.NonEmpty}
	narrowOf     = map[Callee]narrowParams{
		{Name: functionBcDiv}:                                        {count: 2, needs: types.Numeric},
		{Name: functionBcMod}:                                        {count: 2, needs: types.Numeric},
		{Name: functionBcPowMod}:                                     {count: 3, needs: types.Numeric},
		{Name: functionIdnToASCII}:                                   patternParam,
		{Name: functionPregMatch}:                                    patternParam,
		{Name: functionPregMatchAll}:                                 patternParam,
		{Name: functionPregReplace}:                                  patternParam,
		{Name: functionPregReplaceCallback}:                          patternParam,
		{Name: functionPregSplit}:                                    patternParam,
		{Class: token.TextDateTimeZone, Name: token.TextConstructor}: patternParam,
	}
)

type rejectedChecking struct{}

func (rejectedChecking) Callees() []Callee {
	callees := make([]Callee, 0, len(narrowOf))
	for callee := range narrowOf {
		callees = append(callees, callee)
	}
	return callees
}

func (rejectedChecking) CheckCall(c Call) { c.from.rejectedArguments(c.Callee, c.args) }

func (a *Analyzer) rejectedArguments(callee Callee, args []argument) {
	narrow, ok := narrowOf[callee]
	if !ok || !a.reports(codes(UnprovenArgument)) {
		return
	}
	needs := a.arena.String(narrow.needs)
	for i := range min(narrow.count, len(args)) {
		if arg := args[i]; !arg.unpack && arg.name == token.TextNone && a.partlyRejected(arg.typ, needs) {
			a.breach(UnprovenArgument, arg.span, msgRejected, subject{class: callee.Class, name: callee.Name}, needs, arg.typ)
		}
	}
}

func (a *Analyzer) partlyRejected(given, needs types.Type) bool {
	if isUnknown(given) {
		return false
	}
	return a.anyOf(given, func(atom types.Type) bool {
		if isArray(atom) {
			_, value := a.keyValue(atom)
			return a.partlyRejected(value, needs)
		}
		return isString(atom) && !a.check.Contains(needs, atom)
	})
}
