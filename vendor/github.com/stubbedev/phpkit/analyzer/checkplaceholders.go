package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgPlaceholderValue = "placeholder %s of %s expects %s, %s given"

	printfIntegers = "ducoxXb"
	printfFloats   = "eEfFgGhH"
)

func (u printfUse) String() string {
	if u.kind != printfValueUse {
		return string(rune(token.CharAsterisk))
	}
	return string(rune(token.CharPercent)) + string(rune(u.specifier))
}

func (a *Analyzer) placeholderValues(name string, valuesAt int, args []argument, at ast.Span) {
	if !a.enabled.has(InvalidPlaceholderValue) {
		return
	}
	uses, _, ok := thrownCall{from: a, args: args}.printfFormat(valuesAt-1, a.printfUses[:0])
	if !ok || args[valuesAt-1].typ.IsUnion() {
		return
	}
	printable := a.printable()
	for _, u := range uses {
		value := valuesAt + u.index
		if value >= len(args) || args[value].unpack {
			continue
		}
		given := args[value].typ
		wanted := a.placeholderType(u)
		fits := a.accepts(wanted, given)
		if fits == acceptsAll || fits == acceptsSome && a.strict&StrictMaybes == 0 || a.accepts(printable, given) != acceptsAll {
			continue
		}
		a.breach(InvalidPlaceholderValue, at, msgPlaceholderValue, u, name, wanted, given)
	}
}

func (a *Analyzer) printable() types.Type {
	return a.arena.Union(a.arena.Scalar(), a.arena.Null(), a.arena.Named(token.TextStringable, types.Exact))
}

func (a *Analyzer) placeholderType(u printfUse) types.Type {
	strict := a.features&FeatureCheckPlaceholdersStrictly != 0
	integer, number := strings.IndexByte(printfIntegers, u.specifier) >= 0, strings.IndexByte(printfFloats, u.specifier) >= 0
	switch {
	case u.kind != printfValueUse:
		return a.arena.Int()
	case strict && integer:
		return a.arena.Union(a.arena.Int(), a.arena.String(types.DecimalInt))
	case strict && number:
		return a.arena.Union(a.arena.Float(), a.arena.Int(), a.arena.String(types.Numeric))
	case integer || number:
		return a.arena.Union(a.arena.Scalar(), a.arena.Null())
	case strict:
		return a.arena.Union(a.arena.String(0), a.arena.Int(), a.arena.Float(), a.arena.Null(), a.arena.Named(token.TextStringable, types.Exact))
	}
	return a.printable()
}
