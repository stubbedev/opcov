package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/types"
)

func (a *Analyzer) compiles(e ast.Eval, code types.Type) {
	var buf [literalBuffer]string
	sources, literal := literalStrings(buf[:0], code)
	if !literal || a.quiet > 0 || !a.enabled.has(InvalidEval) {
		return
	}
	for _, src := range sources {
		err := parser.InspectCode(src, a.cb.Version(), func(f *ast.File) {
			if len(f.Errors) > 0 {
				a.reportFormatted(InvalidEval, e.Operand().Span(), []any{f.Errors[0].Message})
			}
		})
		if err != nil {
			panic(err)
		}
	}
}
