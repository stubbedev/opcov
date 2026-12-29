package codex

import (
	"iter"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	wildcard      = string(rune(token.CharAsterisk))
	maxExpanded   = 128
	maxExpansions = 1 << 14
	expandedAfter = 64
	maxReapplied  = 4
)

// Expand replaces the parts of a type that stand for others, such as Foo::*, key-of<T> and
// type aliases.
func (c *Codebase) Expand(dst *types.Arena, t types.Type) types.Type {
	known := expandedTypes.Get().(*expanded)
	defer func() {
		known.steps, known.open = 0, math.MaxInt
		clear(known.done)
		expandedTypes.Put(known)
	}()
	return c.expandOnce(dst, t, expansion{known: known})
}

type expansion struct {
	depth   int
	aliases []types.Type
	known   *expanded
}

type expanded struct {
	steps int
	open  int
	done  map[types.Type]types.Type
}

var expandedTypes = sync.Pool{New: func() any { return &expanded{open: math.MaxInt, done: map[types.Type]types.Type{}} }}

func (e expansion) deeper() expansion {
	e.depth++
	return e
}

func (e expansion) expanding(alias types.Type) bool {
	at := slices.IndexFunc(e.aliases, func(t types.Type) bool { return types.Equal(t, alias) })
	if at < 0 {
		return false
	}
	e.known.open = min(e.known.open, at)
	return true
}

func (e expansion) reapplying(ref types.Type) bool {
	times := 0
	for _, t := range e.aliases {
		if t.Kind() == types.KindAppliedAlias && types.Equal(t.Alias(), ref) {
			times++
		}
	}
	return times >= maxReapplied
}

func (c *Codebase) expand(dst *types.Arena, t types.Type, e expansion) types.Type {
	known := e.known
	if done, ok := known.done[t]; ok {
		return done
	}
	known.steps++
	if e.depth > maxExpanded || known.steps > maxExpansions {
		return dst.ExplicitMixed()
	}
	around := known.open
	known.open = math.MaxInt
	out := c.expandOnce(dst, t, e)
	if known.open < len(e.aliases) {
		known.open = min(known.open, around)
		return out
	}
	known.open = around
	if known.steps > expandedAfter {
		known.done[t] = out
	}
	return out
}

func (c *Codebase) expandOnce(dst *types.Arena, t types.Type, e expansion) types.Type {
	return dst.Map(t, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindAlias, types.KindAppliedAlias:
			return c.expandAlias(dst, atom, e)
		}
		out, ok := c.expandAtom(dst, atom, e)
		if !ok {
			return types.Type{}, false
		}
		return c.expand(dst, out, e.deeper()), true
	})
}

func (c *Codebase) expandAlias(dst *types.Arena, atom types.Type, e expansion) (types.Type, bool) {
	if e.expanding(atom) {
		return atom, true
	}
	ref, applied := atom, types.Type{}
	if atom.Kind() == types.KindAppliedAlias {
		ref, applied = atom.Alias(), atom
	}
	if e.reapplying(ref) {
		return dst.ExplicitMixed(), true
	}
	body, ok := c.alias(dst, ref, applied)
	if !ok {
		return atom, true
	}
	inner := e.deeper()
	inner.aliases = append(slices.Clip(e.aliases), atom)
	out, ok := dst.RecursiveOver(c.expand(dst, body, inner), atom)
	if !ok {
		return atom, true
	}
	return out, true
}

func (c *Codebase) expandAtom(dst *types.Arena, atom types.Type, e expansion) (types.Type, bool) {
	switch atom.Kind() {
	case types.KindClassConst:
		return c.classConst(dst, atom)
	case types.KindOperator:
		return c.operator(dst, atom, e)
	case types.KindNamed:
		if original, ok := c.Aliased(atom.Class()); ok {
			return dst.WithClass(atom, original), true
		}
		return c.namedConstant(dst, atom)
	case types.KindShape:
		return c.constKeyed(dst, atom)
	case types.KindIntersection:
		return c.openShapes(dst, atom, e)
	case types.KindClassString:
		if unresolvable(atom) {
			return dst.Mixed(types.MixedAny), true
		}
	}
	return types.Type{}, false
}

func (c *Codebase) openShapes(dst *types.Arena, intersection types.Type, e expansion) (types.Type, bool) {
	if !holdsArrays(intersection) {
		return types.Type{}, false
	}
	parts := make([]types.Type, 0, intersection.Len())
	for part := range intersection.Elems() {
		parts = append(parts, c.expand(dst, part, e.deeper()))
	}
	rest := slices.IndexFunc(parts, isGenericArray)
	if rest < 0 || !slices.ContainsFunc(parts, types.IsSealedShape) {
		return types.Type{}, false
	}
	check := c.checkers.Get().(*types.Checker)
	defer c.checkers.Put(check)
	opened := parts[rest]
	for at, part := range parts {
		if at == rest {
			continue
		}
		if types.IsSealedShape(part) {
			part = opening(dst, part, parts[rest])
		}
		opened = check.Intersect(dst, opened, part)
	}
	return opened, opened.Kind() != types.KindNever
}

func holdsArrays(intersection types.Type) bool {
	for part := range intersection.Elems() {
		switch part.Kind() {
		case types.KindArray, types.KindShape, types.KindAlias, types.KindAppliedAlias:
		default:
			return false
		}
	}
	return true
}

func opening(dst *types.Arena, shape, rest types.Type) types.Type {
	spec := shape.Spec()
	spec.List, spec.Unsealed, spec.RestKey, spec.RestValue = false, true, rest.Key(), rest.Value()
	return dst.Shape(spec)
}

func isGenericArray(t types.Type) bool { return t.Kind() == types.KindArray }

func unresolvable(t types.Type) bool {
	return t.Kind() == types.KindClassString && t.Of().HoldsNonObjects()
}

func constantKey(item types.Type) bool { return item.Key().Kind() == types.KindClassConst }

func (c *Codebase) constKeyed(dst *types.Arena, shape types.Type) (types.Type, bool) {
	constants := false
	for item := range shape.Elems() {
		constants = constants || constantKey(item)
	}
	if !constants {
		return types.Type{}, false
	}
	spec := shape.Spec()
	items := make([]types.Type, 0, len(spec.Items))
	for _, item := range spec.Items {
		if constantKey(item) {
			key := c.literalKey(dst, item.Key())
			if key.IsNil() {
				return dst.Array(dst.ArrayKey(), itemValues(dst, spec.Items), types.NonEmptySize), true
			}
			item = dst.ShapeItem(key, item.Value(), item.Optional())
		}
		if at := slices.IndexFunc(items, func(held types.Type) bool { return types.Equal(held.Key(), item.Key()) }); at >= 0 {
			items[at] = item
			continue
		}
		items = append(items, item)
	}
	spec.Items = items
	return dst.Shape(spec), true
}

func itemValues(dst *types.Arena, items []types.Type) types.Type {
	values := make([]types.Type, len(items))
	for i, item := range items {
		values[i] = item.Value()
	}
	return dst.Union(values...)
}

func (c *Codebase) literalKey(dst *types.Arena, constant types.Type) types.Type {
	value, ok := c.classConst(dst, constant)
	if !ok {
		return types.Type{}
	}
	switch key := dst.CastKey(c.Expand(dst, value)); key.Kind() {
	case types.KindIntLit, types.KindStringLit, types.KindClassStringLit:
		return key
	}
	return types.Type{}
}

func (c *Codebase) namedConstant(dst *types.Arena, atom types.Type) (types.Type, bool) {
	name := atom.Class()
	if atom.Len() > 0 || atom.Late() != types.Exact || !constantShaped(name) {
		return types.Type{}, false
	}
	if _, ok := c.d.index.Class(name); ok {
		return types.Type{}, false
	}
	return c.constantType(dst, name, lexer.LastSegment(name))
}

func (c *Codebase) constantType(dst *types.Arena, candidates ...string) (types.Type, bool) {
	for _, name := range candidates {
		if strings.Contains(name, wildcard) {
			if t, ok := c.constantsMatching(dst, name); ok {
				return t, true
			}
			continue
		}
		if k, ok := c.Constant(name); ok {
			t := k.valueType(dst)
			return t, !t.IsNil()
		}
	}
	return types.Type{}, false
}

func (k Constant) valueType(dst *types.Arena) types.Type {
	if t, ok := PredefinedConstant(dst, k.Name()); ok {
		return t
	}
	return k.Type()
}

func (c *Codebase) constantsMatching(dst *types.Arena, pattern string) (types.Type, bool) {
	c.noteName(ofAllConstants, token.TextNone)
	var found []types.Type
	namespace := len(pattern) - len(lexer.LastSegment(pattern))
	for name := range c.d.index.ConstantNames() {
		if len(name)-len(lexer.LastSegment(name)) != namespace || !matches(pattern, name) {
			continue
		}
		if k, ok := c.Constant(name); ok {
			if t := k.valueType(dst); !t.IsNil() {
				found = append(found, t)
			}
		}
	}
	return dst.Union(found...), len(found) > 0
}

func constantShaped(name string) bool {
	last := lexer.LastSegment(name)
	upper := false
	for i := range len(last) {
		switch c := last[i]; {
		case token.IsUpperASCII(c):
			upper = true
		case token.IsLowerASCII(c):
			return false
		}
	}
	return upper
}

func (c *Codebase) alias(dst *types.Arena, ref, applied types.Type) (types.Type, bool) {
	k, ok := c.Class(ref.Class())
	if !ok {
		return types.Type{}, false
	}
	decl := k.Decl()
	a, ok := decl.Alias(ref.Name())
	switch {
	case !ok:
		return types.Type{}, false
	case a.Imported() && !applied.IsNil():
		return dst.AppliedAlias(dst.Import(a.Type()), slices.Collect(applied.Elems())...), true
	case a.r().templates.count == 0:
		return a.Type(), true
	}
	owner := templateOwner{class: decl.Name(), member: a.Name()}
	return dst.Map(a.Type(), func(atom types.Type) (types.Type, bool) {
		return a.bind(dst, owner, applied, atom)
	}), true
}

func (a Alias) bind(dst *types.Arena, owner templateOwner, applied, atom types.Type) (types.Type, bool) {
	if atom.Kind() != types.KindTemplate || !ownedBy(atom.Owner(), owner) {
		return types.Type{}, false
	}
	i := 0
	for t := range a.Templates() {
		switch {
		case t.Name() != atom.Name():
			i++
		case i < applied.Len():
			return applied.At(i), true
		default:
			return templateArg(t, func() *types.Arena { return dst }), true
		}
	}
	return types.Type{}, false
}

func matches(pattern, name string) bool {
	before, after, glob := strings.Cut(pattern, wildcard)
	if !glob {
		return pattern == name
	}
	return len(name) >= len(before)+len(after) && strings.HasPrefix(name, before) && strings.HasSuffix(name, after)
}

func (c *Codebase) classConst(dst *types.Arena, atom types.Type) (types.Type, bool) {
	class, pattern := atom.Class(), atom.Name()
	switch {
	case class != token.TextNone:
	case atom.Fallback():
		return c.constantType(dst, pattern, lexer.LastSegment(pattern))
	default:
		return c.constantType(dst, pattern)
	}
	k, ok := c.Class(class)
	if !ok {
		return types.Type{}, false
	}
	if atom.Late() != types.Exact && !c.Final(class) {
		return k.lateConstant(dst, pattern, false), true
	}
	return k.constants(dst, pattern, Lookup.ValueType)
}

// LateConstant gives what the constants of a class that a pattern matches may hold in it or in a
// class below it.
func (c *Codebase) LateConstant(dst *types.Arena, class, pattern string) (types.Type, bool) {
	k, ok := c.Class(class)
	if !ok {
		return types.Type{}, false
	}
	return k.lateConstant(dst, pattern, true), true
}

func (k Class) lateConstant(dst *types.Arena, pattern string, known bool) types.Type {
	decl := k.Decl()
	extended := !known || decl.Kind() == symbols.Interface || decl.Flags()&symbols.Abstract != 0
	if strings.Contains(pattern, wildcard) && extended && !k.by.Final(decl.Name()) {
		return dst.Mixed(types.MixedAny)
	}
	t, ok := k.constants(dst, pattern, Lookup.Type)
	if !ok {
		return dst.Mixed(types.MixedAny)
	}
	return t
}

const constantsBuffer = 8

func (k Class) constants(dst *types.Arena, pattern string, typeOf func(Lookup, *types.Arena) types.Type) (types.Type, bool) {
	var buf [constantsBuffer]types.Type
	found := buf[:0]
	for l := range k.matching(pattern) {
		switch l.Member().Kind() {
		case symbols.Case:
			found = append(found, dst.EnumCase(l.Declaring().Name(), l.Name()))
		case symbols.Constant:
			if t := typeOf(l, dst); !t.IsNil() {
				found = append(found, t)
			}
		}
	}
	if len(found) == 0 {
		return types.Type{}, false
	}
	return dst.Union(found...), true
}

// matching gives the constants and cases of a name, or the members of all names that a pattern
// stands for.
func (k Class) matching(pattern string) iter.Seq[Lookup] {
	return func(yield func(Lookup) bool) {
		if !strings.Contains(pattern, wildcard) {
			for _, kind := range [...]symbols.MemberKind{symbols.Constant, symbols.Case} {
				if l, ok := k.Member(kind, pattern); ok && !yield(l) {
					return
				}
			}
			return
		}
		for l := range k.Members() {
			if matches(pattern, l.Name()) && !yield(l) {
				return
			}
		}
	}
}

func (c *Codebase) operator(dst *types.Arena, op types.Type, e expansion) (types.Type, bool) {
	if op.Operator().Binary() {
		return c.binary(dst, op.Operator(), c.expand(dst, op.At(0), e.deeper()), c.expand(dst, op.At(1), e.deeper()))
	}
	switch op.Operator() {
	case types.Item:
		return dst.Item(c.expand(dst, op.At(0), e.deeper()), c.expand(dst, op.At(1), e.deeper())), true
	case types.Spread:
		return dst.Spread(c.expand(dst, op.At(0), e.deeper()), c.expand(dst, op.At(1), e.deeper())), true
	case types.ClassOr:
		if _, ok := c.Class(op.At(0).Class()); ok {
			return op.At(0), true
		}
		return op.At(1), true
	case types.CaseName:
		return caseNames(dst, c.expand(dst, op.At(0), e.deeper()))
	}
	if _, _, projection := op.Projection(); projection || op.Len() != 1 {
		return types.Type{}, false
	}
	arg := c.expand(dst, op.At(0), e.deeper())
	var parts []types.Type
	for atom := range arg.Atoms() {
		part, ok := c.project(dst, op.Operator(), atom)
		if !ok {
			return types.Type{}, false
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return types.Type{}, false
	}
	return dst.Union(parts...), true
}

func (c *Codebase) binary(dst *types.Arena, op types.Operator, l, r types.Type) (types.Type, bool) {
	if result, ok := dst.Binary(op, l, r); ok {
		return result, true
	}
	if op == types.Sum {
		check := c.checkers.Get().(*types.Checker)
		defer c.checkers.Put(check)
		if sum, ok := check.ArrayPlus(dst, l, r); ok {
			return sum, true
		}
	}
	return dst.ResultOf(op, l, r)
}

func (c *Codebase) project(dst *types.Arena, op types.Operator, atom types.Type) (types.Type, bool) {
	switch atom.Kind() {
	case types.KindShape:
		var parts []types.Type
		for item := range atom.Elems() {
			parts = append(parts, pick(op, item.Key(), item.Value()))
		}
		if len(parts) == 0 {
			return dst.Never(), true
		}
		return dst.Union(parts...), op == types.KeyOf || op == types.ValueOf
	case types.KindArray, types.KindList, types.KindIterable:
		key := atom.Key()
		if atom.Kind() == types.KindList {
			key = dst.IntRange(types.Range{HasMin: true})
		}
		return pick(op, key, atom.Value()), op == types.KeyOf || op == types.ValueOf
	case types.KindNamed:
		if op != types.ValueOf {
			return types.Type{}, false
		}
		return c.caseValues(dst, atom.Class())
	case types.KindEnumCase:
		if op != types.ValueOf {
			return types.Type{}, false
		}
		return c.caseValue(atom.Class(), atom.Name())
	}
	return types.Type{}, false
}

func caseNames(dst *types.Arena, cases types.Type) (types.Type, bool) {
	for atom := range cases.Atoms() {
		if atom.Kind() != types.KindEnumCase {
			return types.Type{}, false
		}
	}
	return dst.Map(cases, func(atom types.Type) (types.Type, bool) { return dst.StringLit(atom.Name()), true }), true
}

func pick(op types.Operator, key, value types.Type) types.Type {
	if op == types.KeyOf {
		return key
	}
	return value
}

func (c *Codebase) caseValue(enum, name string) (types.Type, bool) {
	k, ok := c.Class(enum)
	if !ok {
		return types.Type{}, false
	}
	l, ok := k.Case(name)
	if !ok || l.Member().Value().IsNil() {
		return types.Type{}, false
	}
	return l.Member().Value(), true
}

func (c *Codebase) caseValues(dst *types.Arena, enum string) (types.Type, bool) {
	k, ok := c.Class(enum)
	if !ok || k.Decl().Kind() != symbols.Enum {
		return types.Type{}, false
	}
	var values []types.Type
	for l := range k.Members() {
		if l.Member().Kind() == symbols.Case && !l.Member().Value().IsNil() {
			values = append(values, l.Member().Value())
		}
	}
	if len(values) == 0 {
		return types.Type{}, false
	}
	return dst.Union(values...), true
}
