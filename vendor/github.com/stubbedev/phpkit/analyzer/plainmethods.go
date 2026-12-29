package analyzer

import (
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	plainCalls = 4
	readSuffix = token.TextLeftParen + "\\read\\" + string(rune(token.CharRightParen))
)

// plainMethod is a method without parameters that no class overrides and that only returns what
// one expression gives, which then says of the properties of the object what the result says.
type plainMethod struct {
	site     bodySite
	returned ast.Expr
}

// plainMethodOf gives the plain method that is called on an object at a path, and the path.
func (a *Analyzer) plainMethodOf(m ast.MethodCall, s *scope) (p plainMethod, base string, ok bool) {
	name, ok := codex.MemberName(m.Name(), a.src.Text)
	if !ok || m.Args().RestPlaceholder() || m.Args().Args().Len() > 0 {
		return plainMethod{}, token.TextNone, false
	}
	object := a.quietlyApart(m.Object(), s).typ
	if object.IsNil() || object.NumAtoms() != 1 {
		return plainMethod{}, token.TextNone, false
	}
	if object.Kind() == types.KindNamed && !a.declaresPlain(object.Class(), name) {
		return plainMethod{}, token.TextNone, false
	}
	if p, ok = a.plainDeclared(a.methodDeclared(MethodCall, object, name, m.Span())); !ok {
		return plainMethod{}, token.TextNone, false
	}
	base, ok = a.objectPath(m.Object())
	return p, base, ok
}

func (a *Analyzer) declaresPlain(class, method string) bool {
	k, ok := a.classNamed(class)
	if !ok {
		return false
	}
	look, ok := k.Method(method)
	return ok && mayBePlain(look.Member(), k)
}

func mayBePlain(m codex.Member, class codex.Class) bool {
	return m.NumParams() == 0 && m.Flags()&(symbols.Static|symbols.Abstract) == 0 && m.Doc()&codex.Impure == 0 && runsExactly(declared{member: m, class: class})
}

func (a *Analyzer) plainDeclared(d declared) (plainMethod, bool) {
	if !d.ok || d.kind == FunctionCall || !mayBePlain(d.member, d.class) {
		return plainMethod{}, false
	}
	site, ok := a.siteOf(d)
	if !ok {
		return plainMethod{}, false
	}
	body, ok := ast.As[ast.Block](site.body)
	if !ok || body.Stmts().Len() != 1 {
		return plainMethod{}, false
	}
	returned, ok := ast.As[ast.Return](body.Stmts().At(0))
	return plainMethod{site: site, returned: returned.Value()}, ok && !returned.Value().IsNil()
}

// calledOwn gives the plain method of the same object that an expression of this one calls.
func (a *Analyzer) calledOwn(p plainMethod, e ast.Expr) (plainMethod, bool) {
	m, ok := ast.As[ast.MethodCall](e)
	if !ok || !codex.IsThis(m.Object(), p.site.src.Text) || m.Args().RestPlaceholder() || m.Args().Args().Len() > 0 {
		return plainMethod{}, false
	}
	name, ok := codex.MemberName(m.Name(), p.site.src.Text)
	if !ok {
		return plainMethod{}, false
	}
	return a.plainDeclared(a.methodDeclared(MethodCall, a.arena.Named(p.site.ownedBy.class.Name(), types.Exact), name, m.Span()))
}

// plainProperty gives the property that an expression of the method reads, itself or by a getter.
func (a *Analyzer) plainProperty(p plainMethod, e ast.Expr) (string, bool) {
	for range plainCalls {
		if fetch, ok := ast.As[ast.PropertyFetch](e); ok && codex.IsThis(fetch.Object(), p.site.src.Text) {
			name, named := codex.PropertyName(fetch, p.site.src.Text)
			return name, named && p.readsSame(name)
		}
		called, ok := a.calledOwn(p, e)
		if !ok {
			return token.TextNone, false
		}
		p, e = called, called.returned
	}
	return token.TextNone, false
}

// readsSame tells whether a property is the same for the method and for those that call it: they
// may not see that of a parent, and get what __get() gives for one that they do not see.
func (p plainMethod) readsSame(property string) bool {
	class, declaring := p.site.ownedBy.class, p.site.ownedBy.declaring
	look, ok := class.Property(property)
	if !ok || reachedFrom(declaring, class, property, codex.Class.Property) != class {
		return false
	}
	if look.Visibility() == symbols.Public {
		return true
	}
	_, magic := class.Method(token.TextGet)
	return !magic && (look.Visibility() != symbols.Private || look.Declaring().Name() == declaring.Name())
}

// plainlyCounted gives the property of which an expression of the method counts the items.
func (a *Analyzer) plainlyCounted(p plainMethod, e ast.Expr) (string, bool) {
	for range plainCalls {
		if c, ok := ast.As[ast.Call](e); ok {
			callee, named := ast.As[ast.ConstFetch](c.Callee())
			if !named || c.Args().Args().Len() != 1 || c.Args().Args().At(0).Unpack() {
				return token.TextNone, false
			}
			fn, _, found := a.functionIn(p.site.src, callee.Name())
			if !found || !a.cb.Builtin(fn.File()) || fn.Name() != functionCount && fn.Name() != functionSizeof {
				return token.TextNone, false
			}
			return a.plainProperty(p, c.Args().Args().At(0).Value())
		}
		called, ok := a.calledOwn(p, e)
		if !ok {
			return token.TextNone, false
		}
		p, e = called, called.returned
	}
	return token.TextNone, false
}

// plainlyTold is what the result of a plain method says of a property.
type plainlyTold struct {
	property string
	refinement
	counts bool
}

// plainlyTells gives what holds of the properties when an expression of the method is true or false.
func (a *Analyzer) plainlyTells(p plainMethod, e ast.Expr, truthy bool, calls int, tell func(plainlyTold)) {
	if property, ok := a.plainProperty(p, e); ok {
		tell(plainlyTold{property: property, refinement: a.truthiness(truthy)})
		return
	}
	if property, ok := a.plainlyCounted(p, e); ok {
		tell(plainlyTold{property: property, refinement: a.truthiness(truthy), counts: true})
		return
	}
	switch e.Kind() {
	case ast.KindMethodCall:
		if called, ok := a.calledOwn(p, e); ok && calls < plainCalls {
			a.plainlyTells(called, called.returned, truthy, calls+1, tell)
		}
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](e); u.Op() == token.Bang {
			a.plainlyTells(p, u.Operand(), !truthy, calls, tell)
		}
	case ast.KindIsset:
		if vars := ast.Narrow[ast.Isset](e).Vars(); truthy || vars.Len() == 1 {
			for _, v := range vars.All() {
				if property, ok := a.plainProperty(p, v); ok && v.Kind() == ast.KindPropertyFetch {
					tell(plainlyTold{property: property, refinement: assertedRefinement(a.arena.Null(), truthy)})
				}
			}
		}
	case ast.KindEmpty:
		if property, ok := a.plainProperty(p, ast.Narrow[ast.Empty](e).Expr()); ok {
			tell(plainlyTold{property: property, refinement: a.truthiness(!truthy)})
		}
	case ast.KindInstanceOf:
		i := ast.Narrow[ast.InstanceOf](e)
		ref, named := codex.ClassOf(i.Class(), p.site.src)
		if property, ok := a.plainProperty(p, i.Operand()); ok && named && ref.Late == types.Exact {
			tell(plainlyTold{property: property, refinement: assertedRefinement(a.referred(ref), !truthy)})
		}
	case ast.KindBinary:
		a.tellsCompared(p, ast.Narrow[ast.Binary](e), truthy, calls, tell)
	}
}

func (a *Analyzer) tellsCompared(p plainMethod, b ast.Binary, truthy bool, calls int, tell func(plainlyTold)) {
	left, right, op := b.Left(), b.Right(), b.Op()
	switch op {
	case token.BooleanAnd, token.BooleanOr:
		if truthy == (op == token.BooleanAnd) {
			a.plainlyTells(p, left, truthy, calls, tell)
			a.plainlyTells(p, right, truthy, calls, tell)
		}
		return
	}
	if !truthy {
		op = negated[op]
	}
	switch left.Kind() {
	case ast.KindLiteral, ast.KindConstFetch, ast.KindArray:
		left, right, op = right, left, flipped[op]
	}
	if property, ok := a.plainProperty(p, left); ok && (op == token.IsIdentical || op == token.IsNotIdentical) {
		if strings.EqualFold(right.Span().Text(p.site.src.Text), token.TextNull) {
			tell(plainlyTold{property: property, refinement: assertedRefinement(a.arena.Null(), op == token.IsNotIdentical)})
		} else if array, ok := ast.As[ast.Array](right); ok && array.Items().Len() == 0 {
			tell(plainlyTold{property: property, refinement: a.truthiness(op == token.IsNotIdentical), counts: true})
		}
		return
	}
	property, ok := a.plainlyCounted(p, left)
	if !ok {
		return
	}
	if some, decided := someCounted(op, right.Span().Text(p.site.src.Text)); decided {
		tell(plainlyTold{property: property, refinement: a.truthiness(some), counts: true})
	}
}

// someCounted tells what a comparison of the size of an array that holds says of whether it has
// items.
func someCounted(op token.Kind, limit string) (some, decided bool) {
	n, err := strconv.ParseInt(limit, 10, 64)
	if err != nil || n < 0 {
		return false, false
	}
	switch op {
	case token.IsIdentical, token.IsEqual:
		return n > 0, true
	case token.IsNotIdentical, token.IsNotEqual:
		return true, n == 0
	case token.GreaterThan:
		return true, true
	case token.IsGreaterOrEqual:
		return true, n > 0
	case token.LessThan:
		return false, n == 1
	case token.IsSmallerOrEqual:
		return false, n == 0
	}
	return false, false
}

// plainRead is what a plain method returns when that is a property, or how many items it has.
type plainRead struct {
	property string
	counts   bool
}

func (a *Analyzer) plainReadOf(d declared) (plainRead, bool) {
	p, ok := a.plainDeclared(d)
	if !ok {
		return plainRead{}, false
	}
	if property, ok := a.plainProperty(p, p.returned); ok {
		return plainRead{property: property}, true
	}
	property, ok := a.plainlyCounted(p, p.returned)
	return plainRead{property: property, counts: true}, ok
}

func (a *Analyzer) plainlyReads(d declared) bool {
	read, ok := a.plainReadOf(d)
	if !ok {
		return false
	}
	look, ok := d.class.Property(read.property)
	return ok && (!read.counts || a.allOf(a.expand(look.Type(a.arena)), isArray))
}

// plainlyHeld gives what a method of an object returns when it is a plain one and more is known of
// the property that it reads or counts than what that is declared as.
func (a *Analyzer) plainlyHeld(object ast.Expr, d declared, t types.Type, s *scope) types.Type {
	if t.IsNil() {
		return t
	}
	read, ok := a.plainReadOf(d)
	if !ok {
		return t
	}
	base, ok := a.objectPath(object)
	if !ok {
		return t
	}
	return a.plainlyHeldAt(base, read, t, s)
}

func (a *Analyzer) plainlyHeldAt(base string, read plainRead, t types.Type, s *scope) types.Type {
	held, known := s.get(a.plainKey(base, read.property))
	switch {
	case !known || held.typ.IsNil():
		return t
	case !read.counts:
		return a.heldWithin(t, held.typ)
	case !a.allOf(held.typ, isArray):
		return t
	}
	return a.heldWithin(t, a.arena.Map(held.typ, func(atom types.Type) (types.Type, bool) {
		return a.arena.IntRange(itemCount(atom)), true
	}))
}

func (a *Analyzer) heldWithin(declared, held types.Type) types.Type {
	if both := a.check.Intersect(a.arena, declared, held); both.Kind() != types.KindNever {
		return both
	}
	return declared
}

// plainKey gives the path of what is known of a property that a plain method reads. That of
// another object is known by its methods only, so that it is forgotten when their results are.
func (a *Analyzer) plainKey(base, property string) string {
	key := a.memberKey(base, access{kind: propertyAccess, name: property})
	if base == token.TextThis {
		return key
	}
	return key + readSuffix
}

// readByMethods gives the property of which a path below an object holds what its methods tell.
func readByMethods(rest string) (string, bool) {
	name, tail, ok := splitMember(rest)
	return name, ok && tail == readSuffix
}

// toldOfProperties refines the properties of the object with what was learnt of the result of a
// plain method.
func (a *Analyzer) toldOfProperties(tested ast.Expr, result types.Type, s *scope, r refinement) {
	m, ok := ast.As[ast.MethodCall](tested)
	if !ok {
		return
	}
	p, base, ok := a.plainMethodOf(m, s)
	if !ok {
		return
	}
	tell := func(t plainlyTold) {
		key := a.plainKey(base, t.property)
		held, known := s.get(key)
		if !known || held.typ.IsNil() {
			held.valued = a.accessed(m.Object(), access{kind: propertyAccess, name: t.property, at: m.Object().Span()}, s)
		}
		if t.counts && !a.allOf(held.typ, isArray) {
			return
		}
		if changed := a.refined(held.valued, t.refinement); !changed.typ.IsNil() {
			s.narrowPath(key, changed)
		}
	}
	if property, ok := a.plainProperty(p, p.returned); ok {
		tell(plainlyTold{property: property, refinement: r})
	} else if truth := types.Truthiness(result); truth != types.MaybeTruthy {
		a.plainlyTells(p, p.returned, truth == types.AlwaysTruthy, 0, tell)
	}
}
