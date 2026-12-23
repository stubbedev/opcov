package evaluate

import (
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
)

type truth uint8

const (
	undecided truth = iota
	surely
	never
)

func (t truth) negated() truth {
	switch t {
	case surely:
		return never
	case never:
		return surely
	}
	return undecided
}

var kindChecks = map[string]Kind{"is_array": Array, "is_string": Text, "is_null": Null}

func (a *activation) source() codex.Source {
	return codex.Source{Text: a.view.source.Src, Names: a.view.source.Names(), In: codex.Enclosing{Self: a.frame.own}}
}

func (a *activation) effects(n ast.Node, s *state) {
	ast.Children(n, func(child ast.Node) {
		if e, ok := ast.As[ast.Expr](child); ok {
			a.eval(e, s)
			return
		}
		a.effects(child, s)
	})
}

func (a *activation) analysed(e ast.Expr, s *state) Possible {
	a.effects(e.Node(), s)
	return a.view.of(e)
}

func (a *activation) eval(e ast.Expr, s *state) Possible {
	if e.IsNil() {
		return null
	}
	switch e.Kind() {
	case ast.KindLiteral:
		return a.literal(e)
	case ast.KindConstFetch:
		return a.keyword(e)
	case ast.KindMagicConst:
		return a.magic(e)
	case ast.KindArray:
		return a.array(ast.Narrow[ast.Array](e), s)
	case ast.KindVariable:
		return a.variable(e, s)
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		array := a.eval(fetch.Array(), s)
		return array.at(a.eval(fetch.Dim(), s))
	case ast.KindBinary:
		return a.binary(ast.Narrow[ast.Binary](e), s)
	case ast.KindTernary:
		return a.ternary(ast.Narrow[ast.Ternary](e), s)
	case ast.KindMatch:
		return a.match(ast.Narrow[ast.Match](e), s)
	case ast.KindAssign:
		return a.assign(ast.Narrow[ast.Assign](e), s)
	case ast.KindUnary:
		return a.unary(ast.Narrow[ast.Unary](e), s)
	case ast.KindPostfix:
		a.overwrite(ast.Narrow[ast.Postfix](e).Operand(), s)
		return a.view.of(e)
	case ast.KindPropertyFetch:
		return a.fetched(ast.Narrow[ast.PropertyFetch](e), s)
	case ast.KindStaticPropertyFetch:
		return a.staticProperty(ast.Narrow[ast.StaticPropertyFetch](e), s)
	case ast.KindClassConstFetch:
		return a.classConstant(ast.Narrow[ast.ClassConstFetch](e), s)
	case ast.KindCall:
		return a.function(ast.Narrow[ast.Call](e), s)
	case ast.KindMethodCall:
		return a.methodCall(ast.Narrow[ast.MethodCall](e), s)
	case ast.KindStaticCall:
		return a.staticCall(ast.Narrow[ast.StaticCall](e), s)
	case ast.KindNew:
		return a.created(ast.Narrow[ast.New](e), s)
	case ast.KindClosure:
		closure := ast.Narrow[ast.Closure](e)
		for _, use := range closure.Uses().All() {
			if use.ByRef() {
				a.overwrite(use.Var().Expr(), s)
			}
		}
		return a.closure(closure.Params())
	case ast.KindArrowFunction:
		return a.closure(ast.Narrow[ast.ArrowFunction](e).Params())
	case ast.KindThrow, ast.KindExit:
		a.effects(e.Node(), s)
		s.ended = true
		return Possible{}
	}
	return a.analysed(e, s)
}

func (a *activation) literal(e ast.Expr) Possible {
	if text, ok := ast.StringValue(e, a.view.source.Src); ok {
		return TextOf(text)
	}
	if ast.Narrow[ast.Literal](e).Token() == token.IntegerLiteral {
		if value, err := strconv.ParseInt(a.view.text(e.Node()), 0, 64); err == nil {
			return Of(Value{Kind: Int, Int: value})
		}
	}
	return a.view.of(e)
}

func (a *activation) keyword(e ast.Expr) Possible {
	switch strings.ToLower(ast.ClassName(a.view.source.Src, e)) {
	case token.TextNull:
		return null
	case token.TextTrue:
		return boolOf(true)
	case token.TextFalse:
		return boolOf(false)
	}
	return a.view.of(e)
}

func (a *activation) magic(e ast.Expr) Possible {
	switch ast.Narrow[ast.MagicConst](e).Token() {
	case token.ClassConst:
		if a.frame.own != "" {
			return TextOf(a.frame.own)
		}
	case token.DirConst:
		return TextOf(a.view.directory())
	}
	return a.view.of(e)
}

func (a *activation) array(array ast.Array, s *state) Possible {
	var entries []Entry
	for _, item := range array.Items().All() {
		if item.IsNil() {
			continue
		}
		if item.Unpack() {
			entries = spread(entries, a.eval(item.Value(), s))
			continue
		}
		key := a.eval(item.Key(), s)
		value := a.eval(item.Value(), s)
		if item.ByRef() {
			a.overwrite(item.Value(), s)
		}
		if item.Key().IsNil() {
			entries = pushed(entries, value)
			continue
		}
		for _, k := range key.values {
			entries = inserted(entries, k.key(), value)
		}
	}
	return arrayOf(entries)
}

func spread(entries []Entry, added Possible) []Entry {
	for _, v := range added.values {
		if v.Kind == Array {
			entries = combined(entries, v.Entries, renumbered)
		} else {
			entries = inserted(entries, Key{Kind: UnknownKey}, unknown)
		}
	}
	return entries
}

func (a *activation) variable(e ast.Expr, s *state) Possible {
	name := ast.VariableName(a.view.source.Src, ast.Narrow[ast.Variable](e))
	if name == token.TextThis {
		if a.frame.this == "" {
			return unknown
		}
		return ObjectOf(a.frame.this)
	}
	if a.dynamic {
		return unknown
	}
	if value, ok := s.values[variable{name: name}]; ok {
		return value
	}
	return a.view.of(e)
}

func (a *activation) either(s *state, arms ...func(*state) Possible) Possible {
	var found Possible
	var joined *state
	for _, arm := range arms {
		forked := s.fork()
		found = found.Or(arm(forked))
		joined = a.join(joined, forked)
	}
	if joined == nil {
		s.ended = true
	} else {
		s.values = joined.values
	}
	return found
}

func kept(value Possible) func(*state) Possible { return func(*state) Possible { return value } }

func (a *activation) binary(b ast.Binary, s *state) Possible {
	switch b.Op() {
	case token.Dot:
		first := a.eval(b.Left(), s)
		return concatenated(first, a.eval(b.Right(), s))
	case token.Coalesce:
		first := a.eval(b.Left(), s)
		if !first.IsEmpty() && !first.Has(Null) && !first.Has(Unknown) {
			return first
		}
		return a.either(s, kept(first.without(Null)), func(s *state) Possible { return a.eval(b.Right(), s) })
	case token.BooleanAnd, token.BooleanOr, token.And, token.Or:
		a.eval(b.Left(), s)
		a.either(s, kept(null), func(s *state) Possible { return a.eval(b.Right(), s) })
		return a.view.of(b.Expr())
	}
	return a.analysed(b.Expr(), s)
}

func (a *activation) ternary(t ast.Ternary, s *state) Possible {
	otherwise := func(s *state) Possible { return a.eval(t.Else(), s) }
	if t.Then().IsNil() {
		return a.either(s, kept(a.eval(t.Cond(), s)), otherwise)
	}
	then := func(s *state) Possible { return a.eval(t.Then(), s) }
	switch a.condition(t.Cond(), s) {
	case surely:
		return then(s)
	case never:
		return otherwise(s)
	}
	return a.either(s, then, otherwise)
}

func (a *activation) match(m ast.Match, s *state) Possible {
	a.eval(m.Subject(), s)
	arms := make([]func(*state) Possible, 0, m.Arms().Len())
	for _, arm := range m.Arms().All() {
		arms = append(arms, func(s *state) Possible {
			for _, cond := range arm.Conds().All() {
				a.eval(cond, s)
			}
			return a.eval(arm.Body(), s)
		})
	}
	return a.either(s, arms...)
}

func (a *activation) unary(u ast.Unary, s *state) Possible {
	switch u.Op() {
	case token.Increment, token.Decrement:
		a.overwrite(u.Operand(), s)
		return a.view.of(u.Expr())
	}
	return a.analysed(u.Expr(), s)
}

func (a *activation) condition(e ast.Expr, s *state) truth {
	switch e.Kind() {
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](e); u.Op() == token.Bang {
			return a.condition(u.Operand(), s).negated()
		}
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](e); b.Op() == token.BooleanAnd {
			first := a.condition(b.Left(), s)
			if first == never {
				return never
			}
			second := undecided
			a.either(s, kept(null), func(s *state) Possible {
				second = a.condition(b.Right(), s)
				return null
			})
			if second == never || first == surely {
				return second
			}
			return undecided
		}
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		kind, checks := fold.Lookup(kindChecks, ast.FunctionName(a.view.source.Src, call))
		if checks && call.Args().Args().Len() == 1 {
			return a.eval(call.Args().Args().At(0).Value(), s).is(kind)
		}
	}
	return a.eval(e, s).truthiness()
}

func (p Possible) is(kind Kind) truth {
	switch {
	case p.IsEmpty() || p.Has(Unknown):
		return undecided
	case p.without(kind).IsEmpty():
		return surely
	case !p.Has(kind):
		return never
	}
	return undecided
}

func (p Possible) truthiness() truth {
	if !p.without(Bool).IsEmpty() || p.HasBool(true) == p.HasBool(false) {
		return undecided
	}
	if p.HasBool(true) {
		return surely
	}
	return never
}

func (a *activation) fetched(fetch ast.PropertyFetch, s *state) Possible {
	name, named := codex.MemberName(fetch.Name(), a.view.source.Src)
	if !named || a.frame.this == "" || !codex.IsThis(fetch.Object(), a.view.source.Src) {
		return a.analysed(fetch.Expr(), s)
	}
	if value, ok := s.values[variable{name: name, property: true}]; ok {
		return value
	}
	if declared, ok := a.e.Property(a.frame.this, name); ok {
		return declared
	}
	return a.view.of(fetch.Expr())
}

func (a *activation) staticProperty(fetch ast.StaticPropertyFetch, s *state) Possible {
	if name, ok := ast.As[ast.Variable](fetch.Name()); ok {
		if class, ok := a.class(fetch.Class(), s); ok {
			if value, ok := a.e.Property(class, ast.VariableName(a.view.source.Src, name)); ok {
				return value
			}
		}
	}
	return a.view.of(fetch.Expr())
}

func (a *activation) classConstant(fetch ast.ClassConstFetch, s *state) Possible {
	name, named := codex.MemberName(fetch.Name(), a.view.source.Src)
	class, ok := a.class(fetch.Class(), s)
	if !named || !ok {
		return a.view.of(fetch.Expr())
	}
	if strings.EqualFold(name, token.TextClass) {
		return TextOf(a.e.Hierarchy.Canonical(class))
	}
	if value, ok := a.e.constant(class, name); ok {
		return value
	}
	return a.view.of(fetch.Expr())
}

func (a *activation) class(e ast.Expr, s *state) (string, bool) {
	switch {
	case !codex.ClassKeyword(e, a.view.source.Src):
	case a.lateBound(e):
		return a.frame.late, a.frame.late != ""
	case strings.EqualFold(ast.ClassName(a.view.source.Src, e), token.TextSelf):
		return a.frame.own, a.frame.own != ""
	default:
		k, ok := a.e.Hierarchy.Class(a.frame.own)
		if !ok || k.Decl().Parent() == "" {
			return "", false
		}
		return a.e.Hierarchy.Canonical(k.Decl().Parent()), true
	}
	if ref, ok := codex.ClassOf(e, a.source()); ok {
		return ref.Name, true
	}
	for _, v := range a.eval(e, s).values {
		switch v.Kind {
		case Text:
			return strings.TrimPrefix(v.Text, token.TextNamespaceSeparator), true
		case Object:
			return v.Class, true
		}
	}
	return "", false
}

func (a *activation) lateBound(e ast.Expr) bool {
	return strings.EqualFold(ast.ClassName(a.view.source.Src, e), token.TextStatic)
}

func (a *activation) created(created ast.New, s *state) Possible {
	a.given(created.Args(), s)
	if !created.Anonymous().IsNil() {
		return a.view.of(created.Expr())
	}
	if class, ok := a.class(created.Class(), s); ok {
		return ObjectOf(class)
	}
	return a.view.of(created.Expr())
}

func (a *activation) closure(params ast.Nodes[ast.Param]) Possible {
	v := Value{Kind: Closure, Class: a.unit.owner, Method: a.unit.within}
	if params.Len() > 0 {
		v.Events = a.hinted(params.At(0).Type())
	}
	return Of(v)
}

func (a *activation) hinted(hint ast.Type) []string {
	if hint.IsNil() {
		return nil
	}
	switch hint.Kind() {
	case ast.KindNullableType:
		return a.hinted(ast.Narrow[ast.NullableType](hint).Inner())
	case ast.KindUnionType:
		var found []string
		for _, alternative := range ast.Narrow[ast.UnionType](hint).Types().All() {
			found = append(found, a.hinted(alternative)...)
		}
		return found
	case ast.KindNamedType:
		if ref, ok := codex.ClassNamed(ast.Narrow[ast.NamedType](hint).Name(), a.source()); ok {
			return []string{ref.Name}
		}
	}
	return nil
}
