package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionHTTPBuildQuery = "http_build_query"
	printfText             = 's'
	nestedTexts            = 8
)

var listedFrom = map[string]int{functionVsprintf: secondArg, functionVprintf: secondArg, functionVfprintf: thirdArg}

var textsAt = map[string]int{
	functionFilePutContents: secondArg, functionFputcsv: secondArg, functionFilterVar: firstArg, functionFilterVarArray: firstArg, functionHTTPBuildQuery: firstArg,
}

func (a *Analyzer) convertedNumbers(name string, params []parameter, args []argument) {
	if !a.reports(codes(UnprovenCast)) || slices.ContainsFunc(args, func(arg argument) bool { return arg.unpack || arg.typ.IsNil() }) {
		return
	}
	values, formats := formattedFrom[name]
	list, lists := listedFrom[name]
	at, converts := textsAt[name]
	switch {
	case formats && values <= len(args):
		a.formattedNumbers(name, args, values, func(i int) argument { return args[min(values+i, len(args)-1)] })
	case lists && list < len(args):
		a.formattedNumbers(name, args, list, func(i int) argument {
			return argument{typ: a.listedItem(args[list].typ, i), span: args[list].span}
		})
	case converts && at < len(args):
		given := args[at].typ
		for range nestedTexts {
			a.provenText(given, args[at].span)
			given = a.itemTypes(given)
		}
	case name == functionSettype && len(args) > settypeCastArg:
		a.settledNumber(args[firstArg], args[settypeCastArg].typ)
	case name == functionIntval && len(args) > 0:
		a.provenInteger(functionIntval, args[firstArg].typ, args[firstArg].span)
	default:
		for i, p := range params[:min(len(params), len(args))] {
			if items := a.itemTypes(p.typ); !items.IsNil() && a.anyOf(items, isPlainString) {
				a.provenText(a.itemTypes(args[i].typ), args[i].span)
			}
		}
	}
}

func (a *Analyzer) formattedNumbers(name string, args []argument, from int, value func(int) argument) {
	uses, required, ok := thrownCall{from: a, args: args}.printfFormat(from-1, a.printfUses[:0])
	if !ok {
		for _, arg := range args[from:] {
			a.provenText(arg.typ, arg.span)
			a.provenText(a.itemTypes(arg.typ), arg.span)
		}
		return
	}
	if from+required > len(args) && formattedFrom[name] == from {
		return
	}
	for _, u := range uses {
		given := value(u.index)
		switch {
		case u.kind != printfValueUse:
		case u.specifier == printfText:
			a.provenText(given.typ, given.span)
		case strings.IndexByte(printfIntegers, u.specifier) >= 0:
			a.provenInteger(name, given.typ, given.span)
		}
	}
}

func (a *Analyzer) listedItem(list types.Type, i int) types.Type {
	if types.IsSealedShape(list) && list.IsList() && i < list.Len() {
		return list.At(i).Value()
	}
	return a.itemTypes(list)
}

func (a *Analyzer) settledNumber(value argument, name types.Type) {
	to, known := settypeCasts[name.Literal()]
	if !known || to == token.StringCast {
		a.convertsToString(value.typ, functionSettype, value.span)
	}
	if to == token.IntCast {
		a.provenInteger(functionSettype, value.typ, value.span)
	}
	if !known || to == token.IntCast || to == token.FloatCast {
		a.convertsMixed(value.typ, functionSettype, value.span)
		a.provenNumber(functionSettype, to, value.typ, value.span)
	}
}
