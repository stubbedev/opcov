package names

import (
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

func foldedLength(sym Symbol, name string) int {
	if sym != Constant || keywordConstant(name) {
		return len(name)
	}
	return len(name) - len(lexer.LastSegment(name))
}

func keywordConstant(name string) bool {
	return token.EqualFoldASCII(name, token.TextTrue) || token.EqualFoldASCII(name, token.TextFalse) || token.EqualFoldASCII(name, token.TextNull)
}

func AppendKey(dst []byte, sym Symbol, name string) []byte {
	upTo := foldedLength(sym, name)
	return append(token.AppendLowerASCII(dst, name[:upTo]), name[upTo:]...)
}

func Key(sym Symbol, name string) string { return string(AppendKey(nil, sym, name)) }

func SameName(sym Symbol, x, y string) bool {
	upTo := foldedLength(sym, x)
	return len(x) == len(y) && upTo == foldedLength(sym, y) && token.EqualFoldASCII(x[:upTo], y[:upTo]) && x[upTo:] == y[upTo:]
}
