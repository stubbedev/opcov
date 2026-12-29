package analyzer

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/pcre"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionPregFilter    = "preg_filter"
	functionPregQuote     = "preg_quote"
	paramDelimiter        = "delimiter"
	alwaysQuoted          = ".\\+*?[^]$(){}=!<>|:-#"
	msgMissingDelimiter   = "preg_quote() needs the delimiter %s of the pattern to quote it"
	repeatedText          = functionStrRepeat + "(%s, %d)"
	joinedTexts           = " . "
	escapedDollar         = `\$`
	msgDifferentDelimiter = "preg_quote() quotes the delimiter %s, but the pattern uses %s"
)

type patternPlace uint8

const (
	patternInString patternPlace = 1 << iota
	patternInValues
	patternInKeys
)

var patternPlaces = map[string]patternPlace{
	functionPregMatch:                patternInString,
	functionPregMatchAll:             patternInString,
	functionPregSplit:                patternInString,
	functionPregGrep:                 patternInString,
	functionPregReplace:              patternInString | patternInValues,
	functionPregReplaceCallback:      patternInString | patternInValues,
	functionPregFilter:               patternInString | patternInValues,
	functionPregReplaceCallbackArray: patternInKeys,
}

type regexChecking struct{}

func (regexChecking) Callees() []Callee { return calleesOf(patternPlaces) }

var patternCodes = codes(InvalidRegex, UnescapedPatternDelimiter, ExponentialPattern)

func (regexChecking) CheckCall(c Call) {
	a := c.from
	fn, ok := a.functionSeen(c.Callee.Name)
	if !ok || !a.reports(patternCodes) {
		return
	}
	var boundBuf [boundBuffer]int
	bound, ok := boundArguments(boundBuf[:0], fn, c.args)
	if !ok || len(bound) == 0 || bound[pregPatternArg] == unboundArgument {
		return
	}
	at := bound[pregPatternArg]
	place := patternPlaces[c.Callee.Name]
	a.quotedPatterns(c.args[at].value, place)
	check := func(pattern types.Type) {
		var buf [literalBuffer]string
		patterns, literal := literalStrings(buf[:0], pattern)
		if !literal {
			return
		}
		for _, p := range patterns {
			if err := pcre.Check(p); err != nil {
				c.Report(InvalidRegex, WholeCall, p, err.Error())
				continue
			}
			if !a.enabled.has(ExponentialPattern) {
				continue
			}
			if r, ok := pcre.Exponential(p); ok {
				c.Report(ExponentialPattern, WholeCall, c.Callee.Name, p, asExpression(r))
			}
		}
	}
	pattern := c.Args[at]
	if place&patternInString != 0 {
		check(pattern)
	}
	for atom := range pattern.Atoms() {
		if atom.Kind() != types.KindShape {
			continue
		}
		for item := range atom.Elems() {
			if place&patternInValues != 0 {
				check(item.Value())
			}
			if place&patternInKeys != 0 {
				check(item.Key())
			}
		}
	}
}

// asExpression writes the input as PHP code that gives it.
func asExpression(r pcre.Runaway) string {
	parts := make([]string, 0, 3)
	if r.Start != token.TextNone {
		parts = append(parts, doubleQuoted(r.Start))
	}
	parts = append(parts, fmt.Sprintf(repeatedText, doubleQuoted(r.Repeated), r.Times))
	if r.End != token.TextNone {
		parts = append(parts, doubleQuoted(r.End))
	}
	return strings.Join(parts, joinedTexts)
}

func doubleQuoted(text string) string {
	return strings.ReplaceAll(strconv.Quote(text), token.TextVariablePrefix, escapedDollar)
}

func (a *Analyzer) quotedPatterns(pattern ast.Expr, place patternPlace) {
	if !a.enabled.has(UnescapedPatternDelimiter) {
		return
	}
	if place&patternInString != 0 {
		a.quotedPattern(pattern)
	}
	list, ok := ast.As[ast.Array](pattern)
	if !ok || place&patternInValues == 0 {
		return
	}
	for _, item := range list.Items().All() {
		a.quotedPattern(item.Value())
	}
}

func (a *Analyzer) quotedPattern(pattern ast.Expr) {
	first := pattern
	for left, ok := concatenation(first); ok; left, ok = concatenation(first) {
		first = left.Left()
	}
	if first == pattern {
		return
	}
	start := a.constantOperand(first)
	if start.Kind() != types.KindStringLit {
		return
	}
	delimiter := strings.TrimLeft(start.Literal(), pcre.LeadingSpace)
	if delimiter == token.TextNone || strings.IndexByte(alwaysQuoted, delimiter[0]) >= 0 {
		return
	}
	a.quotedParts(pattern, delimiter[:1])
}

func concatenation(e ast.Expr) (ast.Binary, bool) {
	b, ok := ast.As[ast.Binary](e)
	return b, ok && b.Op() == token.Dot
}

func (a *Analyzer) quotedParts(e ast.Expr, delimiter string) {
	if b, ok := concatenation(e); ok {
		a.quotedParts(b.Left(), delimiter)
		a.quotedParts(b.Right(), delimiter)
		return
	}
	name, args, ok := a.calledFunction(e)
	if !ok || !strings.EqualFold(name, functionPregQuote) || args.IsNil() || args.Args().Len() == 0 {
		return
	}
	for i, arg := range args.Args().All() {
		if arg.Unpack() {
			return
		}
		if named := arg.Name(); !named.IsNil() && named.Span().Text(a.src.Text) != paramDelimiter || named.IsNil() && i == 0 {
			continue
		}
		given := a.constantOperand(arg.Value())
		if given.Kind() != types.KindStringLit || len(given.Literal()) == 1 && strings.Contains(alwaysQuoted, given.Literal()) || given.Literal() == delimiter {
			return
		}
		a.breach(UnescapedPatternDelimiter, e.Span(), msgDifferentDelimiter, given.Literal(), delimiter)
		return
	}
	a.breach(UnescapedPatternDelimiter, e.Span(), msgMissingDelimiter, delimiter)
}
