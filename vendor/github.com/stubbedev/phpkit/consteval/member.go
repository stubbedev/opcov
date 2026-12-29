package consteval

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const memberKeySize = 128

type MemberKind uint8

const (
	MemberConstant MemberKind = iota
	MemberProperty
	MemberStaticProperty
	MemberMethod
	MemberStaticMethod
)

// Member is a constant, a property or a call that Options.Member is asked for. Class is as the
// code names it, which may be self, static or parent, and empty for one of $this. The name of
// a property is without the $, and Args are of a call: they are gone once it is answered.
type Member struct {
	Kind        MemberKind
	Class, Name string
	Args        []Value
}

func (c compiler) memberClass(x ast.Expr) (string, bool) {
	class, ok := ast.As[ast.ConstFetch](x)
	if !ok {
		return token.TextNone, false
	}
	if r, ok := c.names.Lookup(class.Name().ID()); ok {
		return r.Name, true
	}
	word := class.Name().Span().Text(c.src)
	return word, token.IsClassFetchWord(word)
}

func (c compiler) ofThis(kind MemberKind, object, name ast.Expr, args ast.ArgList) int32 {
	of, ok := ast.As[ast.Variable](object)
	id, named := ast.As[ast.IdentifierExpr](name)
	if !ok || !named || ast.VariableName(c.src, of) != token.TextThis {
		return c.unknown()
	}
	return c.member(Member{Kind: kind, Name: id.Span().Text(c.src)}, args)
}

func (c compiler) staticProperty(fetch ast.StaticPropertyFetch) int32 {
	class, ok := c.memberClass(fetch.Class())
	name, named := ast.As[ast.Variable](fetch.Name())
	if !ok || !named {
		return c.unknown()
	}
	return c.member(Member{Kind: MemberStaticProperty, Class: class, Name: ast.VariableName(c.src, name)}, ast.ArgList{})
}

func (c compiler) member(m Member, args ast.ArgList) int32 {
	c.code.members = append(c.code.members, m)
	return c.callTo(op{kind: opMember, c: int32(len(c.code.members) - 1)}, args)
}

func (m *machine) member(c *code, o *op) Value {
	of := c.members[o.c]
	if of.Kind == MemberStaticMethod {
		var buf [memberKeySize]byte
		if fn, ok := m.opts.Functions[string(appendMethodKey(buf[:0], of.Class, of.Name))]; ok {
			return m.callWith(c, o, fn)
		}
	}
	if m.opts.Member == nil {
		return UnknownValue()
	}
	return m.withArgs(c, o, func(args []Value) Value {
		of.Args = args
		if v, ok := m.opts.Member(of); ok {
			return v
		}
		return UnknownValue()
	})
}
