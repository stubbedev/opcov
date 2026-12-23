package analyzer

import (
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	paramHaystack       = "haystack"
	msgLiteralHaystack  = "%s searches the literal %s: its arguments might be swapped"
	directorySeparator  = string(rune(token.CharSlash))
	alphabetLength      = 12
	alphabetRising      = 0.8
	pathSeparatorsLimit = 2
)

func (a *Analyzer) literalSearched(c callee, matched []pairing) {
	if !a.enabled.has(InvalidLiteralArgument) || !a.builtin(c) {
		return
	}
	for _, m := range matched {
		if m.param.name != paramHaystack || m.arg.typ.IsNil() || m.arg.typ.Kind() != types.KindStringLit || namesConstant(m.arg.value) || searchable(m.arg.typ.Literal()) {
			continue
		}
		a.breach(InvalidLiteralArgument, m.arg.span, msgLiteralHaystack, c.subject, m.arg.typ.Describe())
	}
}

func namesConstant(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindConstFetch, ast.KindClassConstFetch, ast.KindMagicConst:
		return true
	}
	return false
}

func searchable(literal string) bool {
	if strings.Count(literal, directorySeparator) > pathSeparatorsLimit {
		return true
	}
	last, rising := rune(0), 0
	for _, r := range literal {
		if r > last {
			rising++
		}
		last = r
	}
	length := utf8.RuneCountInString(literal)
	return length >= alphabetLength && float64(rising)/float64(length) >= alphabetRising
}
