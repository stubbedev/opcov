package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

var publicMagicMethods = [...]string{
	token.TextCall, token.TextCallStatic, token.TextGet, token.TextSet, token.TextIssetMethod, token.TextUnsetMethod, token.TextInvoke, token.TextToString,
	token.TextSleep, token.TextWakeup, token.TextSerializeMethod, token.TextUnserializeMethod, token.TextDebugInfo, token.TextSetState,
}

func (a *Analyzer) publicMagic(k codex.Class, m codex.Member) {
	if m.Visibility() == symbols.Public || !strings.HasPrefix(m.Name(), token.TextMagicPrefix) {
		return
	}
	for _, name := range publicMagicMethods {
		if strings.EqualFold(m.Name(), name) {
			a.report(member(NonPublicMagicMethod, memberHead(m), k.Name(), m.Name()))
		}
	}
}

type magicScope struct {
	class, trait, function bool
}

func (a *Analyzer) magicScope() magicScope {
	return magicScope{
		class:    a.fn.inClass,
		trait:    a.traitScope(),
		function: a.fn.subject.name != token.TextNone || a.fn.closure || a.fn.lambda != noLambda,
	}
}

func (a *Analyzer) magicContext(c ast.MagicConst, in magicScope) {
	set := true
	switch c.Token() {
	case token.ClassConst:
		set = in.class
	case token.TraitConst:
		set = in.trait
	case token.FunctionConst, token.MethodConst:
		set = in.function
	case token.NamespaceConst:
		set = a.src.Names.Namespace(c.Span().Start) != token.TextNone
	}
	if !set {
		a.report(named(EmptyMagicConstant, c.Span(), c.Span().Text(a.src.Text)))
	}
}
