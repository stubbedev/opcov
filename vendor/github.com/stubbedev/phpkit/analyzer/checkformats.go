package analyzer

import (
	"math"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	scanfSpecifiers = "dDiouxXeEfgGscn"
	scanfSizes      = "hlL"
	scanfLeastArgs  = 3

	countRangeSeparator = "-"

	msgInvalidPlaceholder = "the format of %s contains an invalid placeholder"
	msgPlaceholderCount   = "the format of %s contains %s placeholders, %s values given"
)

type countRange struct {
	least int
	most  int
}

func (r countRange) constant() bool { return r.least == r.most }

func (r countRange) String() string {
	if r.constant() {
		return strconv.Itoa(r.least)
	}
	return strconv.Itoa(r.least) + countRangeSeparator + strconv.Itoa(r.most)
}

func (r *countRange) include(n int) {
	r.least, r.most = min(r.least, n), max(r.most, n)
}

func (a *Analyzer) formatArguments(name string, args []argument, at ast.Span) {
	if !a.enabled.has(MismatchedPlaceholders) || len(args) == 0 {
		return
	}
	for _, arg := range args {
		if arg.unpack || arg.name != token.TextNone {
			return
		}
	}
	switch name {
	case token.TextSprintf, functionPrintf:
		a.placeholderCount(name, args[0].typ, a.printfArguments, len(args)-1, at)
	case functionSscanf, functionFscanf:
		if len(args) >= scanfLeastArgs {
			a.placeholderCount(name, args[scanfFormatArg].typ, scanfArguments, len(args)-1-scanfFormatArg, at)
		}
	case functionVsprintf, functionVprintf:
		a.placeholderArray(name, args, at)
	}
}

func (a *Analyzer) printfArguments(format string) (int, bool) {
	f := a.printfFormat(format)
	if a.cb.Version() < token.PHP80 && (f.uses(printfShort) || f.uses(printfShortUpper)) {
		return 0, false
	}
	return f.required, f.valid
}

func (a *Analyzer) placeholders(name string, format types.Type, count func(string) (int, bool), at ast.Span) (countRange, bool) {
	if !a.allOf(format, func(atom types.Type) bool { return atom.Kind() == types.KindStringLit }) {
		return countRange{}, false
	}
	counts := countRange{least: math.MaxInt}
	for atom := range format.Atoms() {
		n, ok := count(atom.Literal())
		if !ok {
			a.breach(MismatchedPlaceholders, at, msgInvalidPlaceholder, name)
			return countRange{}, false
		}
		counts.include(n)
	}
	return counts, true
}

func (a *Analyzer) placeholderCount(name string, format types.Type, count func(string) (int, bool), given int, at ast.Span) {
	if wanted, ok := a.placeholders(name, format, count, at); ok && wanted.most != given {
		a.breach(MismatchedPlaceholders, at, msgPlaceholderCount, name, strconv.Itoa(wanted.most), strconv.Itoa(given))
	}
}

func (a *Analyzer) placeholderArray(name string, args []argument, at ast.Span) {
	wanted, ok := a.placeholders(name, args[0].typ, a.printfArguments, at)
	if !ok {
		return
	}
	given := countRange{}
	if len(args) > printfValuesArg {
		values := a.expand(args[printfValuesArg].typ)
		if !a.allOf(values, types.IsSealedShape) {
			return
		}
		given.least = math.MaxInt
		for shape := range values.Atoms() {
			given.include(requiredItems(shape))
			given.include(shape.Len())
		}
	}
	if !wanted.takes(given) {
		a.breach(MismatchedPlaceholders, at, msgPlaceholderCount, name, wanted, given)
	}
}

func (r countRange) takes(given countRange) bool {
	switch {
	case r.constant() && given.constant():
		return r == given
	case r.constant():
		return r.most == 0
	}
	return !given.constant() && r.least > 0 && r.least <= given.least && given.most <= r.most
}

func scanfArguments(format string) (int, bool) {
	count := 0
	for i := 0; i < len(format); i++ {
		if format[i] != token.CharPercent {
			continue
		}
		i++
		if i < len(format) && format[i] == token.CharPercent {
			continue
		}
		position, end, ok := printfPosition(format, i)
		if !ok {
			return 0, false
		}
		i = end
		assigned := i >= len(format) || format[i] != token.CharAsterisk
		if !assigned {
			i++
		}
		_, i = digits(format, i)
		if i < len(format) && strings.IndexByte(scanfSizes, format[i]) >= 0 {
			i++
		}
		switch {
		case i >= len(format):
			return 0, false
		case format[i] == token.CharLeftBracket:
			if i, ok = scanfSet(format, i+1); !ok {
				return 0, false
			}
		case strings.IndexByte(scanfSpecifiers, format[i]) < 0:
			return 0, false
		}
		switch {
		case !assigned:
		case position == printfNextArg:
			count++
		default:
			count = max(count, position+1)
		}
	}
	return count, true
}

func scanfSet(format string, i int) (int, bool) {
	if i < len(format) && format[i] == token.CharCaret {
		i++
	}
	if i < len(format) && format[i] == token.CharRightBracket {
		i++
	}
	end := strings.IndexByte(format[min(i, len(format)):], token.CharRightBracket)
	return i + end, end >= 0
}
