package symbols

import (
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
)

const existenceBuffer = 32

var existenceChecks = map[string]names.Symbol{
	token.TextDefined: names.Constant, token.TextFunctionExists: names.Function, token.TextClassExists: names.Class,
	token.TextInterfaceExists: names.Class, token.TextTraitExists: names.Class, token.TextEnumExists: names.Class,
}

// ExistenceCheck gives what a function such as class_exists() or defined() asks for.
func ExistenceCheck(function string) (names.Symbol, bool) {
	function = lexer.TrimLeadingSeparator(function)
	if len(function) > existenceBuffer {
		return 0, false
	}
	var buf [existenceBuffer]byte
	sym, ok := existenceChecks[string(token.AppendLowerASCII(buf[:0], function))]
	return sym, ok
}
