package parser

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

type magicMethod struct {
	name    string
	counted token.Version
	typed   token.Version
	static  bool
	params  int
	takes   [2]string
	returns []string
}

const (
	anyParams   = -1
	magicPrefix = "__"
)

var magicMethods = [...]magicMethod{
	{name: token.TextConstructor, params: anyParams, returns: []string{}},
	{name: token.TextDestructor, returns: []string{}},
	{name: token.TextCloneMethod, returns: []string{token.TextVoid}},
	{name: token.TextGet, typed: token.PHP80, params: 1, takes: [2]string{token.TextString}},
	{name: token.TextSet, typed: token.PHP80, params: 2, takes: [2]string{token.TextString}, returns: []string{token.TextVoid}},
	{name: token.TextIssetMethod, typed: token.PHP80, params: 1, takes: [2]string{token.TextString}, returns: []string{token.TextBool, token.TextTrue, token.TextFalse}},
	{name: token.TextUnsetMethod, typed: token.PHP80, params: 1, takes: [2]string{token.TextString}, returns: []string{token.TextVoid}},
	{name: token.TextCall, typed: token.PHP80, params: 2, takes: [2]string{token.TextString, token.TextArray}},
	{name: token.TextCallStatic, typed: token.PHP80, static: true, params: 2, takes: [2]string{token.TextString, token.TextArray}},
	{name: token.TextToString, typed: token.PHP80, returns: []string{token.TextString}},
	{name: token.TextDebugInfo, typed: token.PHP80, returns: []string{token.TextArray, token.TextNull}},
	{name: token.TextSerializeMethod, counted: token.PHP80, typed: token.PHP80, returns: []string{token.TextArray}},
	{name: token.TextUnserializeMethod, counted: token.PHP80, typed: token.PHP80, params: 1, takes: [2]string{token.TextArray}, returns: []string{token.TextVoid}},
	{name: token.TextSetState, counted: token.PHP80, typed: token.PHP80, static: true, params: 1, takes: [2]string{token.TextArray}, returns: []string{token.TextObject}},
	{name: token.TextInvoke, counted: token.PHP80, typed: token.PHP80, params: anyParams},
	{name: token.TextSleep, counted: token.PHP80, typed: token.PHP80, returns: []string{token.TextArray}},
	{name: token.TextWakeup, counted: token.PHP80, typed: token.PHP80, returns: []string{token.TextVoid}},
}

func (p *parser) magicMethodsOf(members ast.Nodes[ast.Member], typedSince token.Version) {
	for _, m := range members.All() {
		method, ok := ast.As[ast.Method](m)
		if !ok || !strings.HasPrefix(method.Name().Span().Text(p.src), magicPrefix) {
			continue
		}
		for i := range magicMethods {
			if token.EqualFoldASCII(method.Name().Span().Text(p.src), magicMethods[i].name) {
				p.magicMethod(method, &magicMethods[i], max(typedSince, magicMethods[i].typed))
			}
		}
	}
}

func (p *parser) magicMethod(m ast.Method, magic *magicMethod, typedSince token.Version) {
	if p.version >= typedSince {
		p.staticMagicMethod(m, magic.static)
	}
	if p.version >= magic.counted && magic.params != anyParams {
		p.magicParams(m, magic)
	}
	if p.version >= typedSince && !m.ReturnType().IsNil() && magic.returns != nil {
		p.magicReturn(m, magic)
	}
}

func (p *parser) staticMagicMethod(m ast.Method, required bool) {
	static, name := false, m.Name().Span()
	for _, mod := range m.Modifiers().All() {
		if mod.Token() != token.Static {
			continue
		}
		if static = true; !required {
			p.errorAt(mod.Span(), fmt.Sprintf(msgStaticMagicMethod, name.Text(p.src)))
		}
	}
	if required && !static {
		p.errorAt(name, fmt.Sprintf(msgMagicNotStatic, name.Text(p.src)))
	}
}

func (p *parser) magicParams(m ast.Method, magic *magicMethod) {
	name, count := m.Name().Span().Text(p.src), 0
	for _, param := range m.Params().All() {
		if !param.Variadic() {
			count++
		}
	}
	if count != magic.params {
		p.errorAt(m.Name().Span(), fmt.Sprintf(msgMagicParams, name, magic.params))
		return
	}
	for i := range count {
		param := m.Params().At(i)
		typ, want := param.Type(), magic.takes[i]
		switch {
		case param.ByRef():
			p.errorAt(param.Span(), fmt.Sprintf(msgMagicReference, name))
		case want != token.TextNone && p.version >= magic.typed && !typ.IsNil() && !p.hasType(typ, want) && !p.isType(typ, token.TextMixed):
			p.errorAt(typ.Span(), fmt.Sprintf(msgMagicParamType, param.Var().Span().Text(p.src), name, want))
		}
	}
}

func (p *parser) magicReturn(m ast.Method, magic *magicMethod) {
	declared, name := m.ReturnType(), m.Name().Span().Text(p.src)
	switch {
	case len(magic.returns) == 0 || p.version < token.PHP80:
		p.errorAt(declared.Span(), fmt.Sprintf(msgMagicWithoutReturn, name))
	case !p.magicReturns(declared, magic):
		p.errorAt(declared.Span(), fmt.Sprintf(msgMagicReturn, name, magic.returns[0]))
	}
}

func (p *parser) magicReturns(t ast.Type, magic *magicMethod) bool {
	switch t.Kind() {
	case ast.KindNullableType:
		return slices.Contains(magic.returns, token.TextNull) && p.magicReturns(ast.Narrow[ast.NullableType](t).Inner(), magic)
	case ast.KindUnionType:
		for _, member := range ast.Narrow[ast.UnionType](t).Types().All() {
			if !p.magicReturns(member, magic) {
				return false
			}
		}
		return true
	}
	if _, builtin := p.typeText(t); !builtin {
		return slices.Contains(magic.returns, token.TextObject)
	}
	if p.isType(t, token.TextNever) {
		return true
	}
	_, allowed := p.isTypeOf(t, magic.returns)
	return allowed
}
