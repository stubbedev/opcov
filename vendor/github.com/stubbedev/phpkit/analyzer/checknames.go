package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
)

const (
	msgNameCase      = "%s is written as %s"
	msgPrefixedClass = "class %s belongs to a tool that bundles it under the prefix %s"

	scopePHPStan   = "_PHPStan_"
	scopeRector    = "RectorPrefix"
	scopePHPScoper = "_PhpScoper"
	scopePHPUnit   = "PHPUnitPHAR"
	scopeBox       = "_HumbugBox"
)

var scopePrefixes = [...]string{scopePHPStan, scopeRector, scopePHPScoper, scopePHPUnit, scopeBox}

func miscased(declared, written string) bool {
	return declared != written && strings.EqualFold(declared, written)
}

func scopeOf(class string) string {
	for _, prefix := range scopePrefixes {
		if strings.HasPrefix(class, prefix) {
			return prefix
		}
	}
	return token.TextNone
}

func scoped(class string) bool { return scopeOf(class) != token.TextNone }

func (a *Analyzer) prefixedClass(written string, at ast.Span) {
	if prefix := scopeOf(written); prefix != token.TextNone {
		a.breach(PrefixedClass, at, msgPrefixedClass, written, prefix)
	}
}

func (a *Analyzer) classNameCase(k codex.Class, written string, at ast.Span) {
	a.prefixedClass(written, at)
	if !miscased(k.Name(), written) {
		return
	}
	code := IncorrectClassCase
	if a.cb.Builtin(k.Decl().File()) {
		code = IncorrectNameCase
	}
	a.breach(code, at, msgNameCase, k.Name(), written)
}

func (a *Analyzer) importedCase(written string, at ast.Span) {
	if k, ok := a.classNamed(written); ok {
		a.classNameCase(k, written, at)
		return
	}
	a.prefixedClass(written, at)
}

func (a *Analyzer) nameCase(declared, written string, at ast.Span) {
	if a.enabled.has(IncorrectNameCase) && miscased(declared, written) {
		a.breach(IncorrectNameCase, at, msgNameCase, declared, written)
	}
}
