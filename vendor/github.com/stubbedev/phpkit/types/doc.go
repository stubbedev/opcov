package types

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
)

// Scope tells what the names in a doc comment stand for.
type Scope interface {
	Class(name string, at uint32) string
	Imported(name string, at uint32) (string, bool)
	Template(name string) (Type, bool)
	Alias(name string) (Type, bool)
	Self() string
	Parent(a *Arena) (Type, bool)
}

const (
	errUnknownKeyword = "unknown type keyword %q"
	errArguments      = "%s takes %d to %d type arguments, got %d"
	errNotInClass     = "%s outside a class"
	errDeclaration    = "template declaration %s is only allowed as the key of an array or class-string-map"
	errDependentKey   = "the template %s of %s is bound by %s, which is not %s"
	errLiteral        = "reading the literal %s: %w"
	errRangeBound     = "int range bound %s is neither an integer, min nor max"
	errFloatBound     = "float range bound %s is neither a number, min nor max"
	errRecursion      = "%s outside of %s"
	errRecursionLevel = "%s refers to recursive type %d out of %d"
	errRecursionArg   = "%s takes the integer level of a recursive type, not %s"
	errUnguarded      = "%s refers to itself outside of a type that holds values of it"
	errGenericBase    = "%s takes no type arguments"
	errShapeBase      = "%s has no shape"
	errCallableBase   = "%s has no signature"
	errParamType      = "parameter %s has no type"
	errType           = "%s: %w"
	errEmptyType      = "empty type"

	intBase      = 0
	intBits      = 64
	maxArguments = 2
)

var errNoType = errors.New(errEmptyType)

type docReader struct {
	a         *Arena
	scope     Scope
	locals    []localTemplate
	recursive uint32
}

type localTemplate struct {
	name    string
	owner   string
	bound   phpdoc.Type
	reading bool
	typ     Type
}

// FromDoc makes the type that a docblock writes. The scope resolves its names.
func (a *Arena) FromDoc(t phpdoc.Type, scope Scope) (Type, error) {
	r := docReader{a: a, scope: scope}
	out, err := r.read(t)
	if err != nil {
		return Type{}, fmt.Errorf(errType, t.String(), err)
	}
	return out, nil
}

func (r *docReader) word(text string) string {
	for i := range len(text) {
		if token.LowerASCII(text[i]) == text[i] {
			continue
		}
		lower := []byte(text)
		for j := i; j < len(lower); j++ {
			lower[j] = token.LowerASCII(lower[j])
		}
		return string(lower)
	}
	return text
}

func (r *docReader) read(t phpdoc.Type) (Type, error) {
	a := r.a
	switch t.Kind() {
	case phpdoc.KindNone:
		return Type{}, errNoType
	case phpdoc.KindKeyword:
		return r.keyword(t)
	case phpdoc.KindName:
		return r.name(t)
	case phpdoc.KindThis:
		return r.self(t.Text(), This)
	case phpdoc.KindInt, phpdoc.KindFloat, phpdoc.KindString:
		return r.literal(t)
	case phpdoc.KindNullable:
		inner, err := r.read(t.Inner())
		if err != nil {
			return Type{}, err
		}
		return a.Union(inner, a.Null()), nil
	case phpdoc.KindUnion:
		if hasElem(t, phpdoc.KindArray) {
			return r.unionWithSuffixedArray(t)
		}
		return r.joined(t, (*Arena).Union)
	case phpdoc.KindIntersection:
		return r.joined(t, (*Arena).docIntersection)
	case phpdoc.KindArray:
		inner, err := r.read(t.Inner())
		if err != nil {
			return Type{}, err
		}
		return a.Array(a.ArrayKey(), inner, MaybeEmpty), nil
	case phpdoc.KindOffset:
		inner, err := r.read(t.Inner())
		if err != nil {
			return Type{}, err
		}
		key, err := r.read(t.Key())
		if err != nil {
			return Type{}, err
		}
		return a.Operator(OffsetOf, inner, key), nil
	case phpdoc.KindGeneric:
		return r.generic(t)
	case phpdoc.KindShape:
		return r.shape(t)
	case phpdoc.KindCallable:
		return r.callable(t)
	case phpdoc.KindConditional:
		return r.conditional(t)
	case phpdoc.KindConstFetch:
		return r.constFetch(t)
	case phpdoc.KindVariance:
		inner, err := r.read(t.Inner())
		if err != nil {
			return Type{}, err
		}
		if t.Variance() == phpdoc.Contravariant {
			return a.Operator(ContravariantArg, inner), nil
		}
		return a.Operator(CovariantArg, inner), nil
	case phpdoc.KindWildcard:
		return a.Operator(AnyArg), nil
	case phpdoc.KindTemplate:
		return Type{}, fmt.Errorf(errDeclaration, t)
	}
	return Type{}, fmt.Errorf(errUnknownKeyword, t.Text())
}

func (r *docReader) all(t phpdoc.Type) ([]Type, error) {
	a := r.a
	mark := len(a.parts)
	for e := range t.Elems() {
		t, err := r.read(e)
		if err != nil {
			return nil, err
		}
		a.parts = append(a.parts, t)
	}
	return a.parts[mark:], nil
}

func (r *docReader) self(text string, late Late) (Type, error) {
	class := r.scope.Self()
	if class == token.TextNone {
		return Type{}, fmt.Errorf(errNotInClass, text)
	}
	return r.a.Named(class, late), nil
}

func (r *docReader) keyword(t phpdoc.Type) (Type, error) {
	word := r.word(t.Text())
	switch word {
	case token.TextSelf:
		return r.self(word, Exact)
	case token.TextStatic:
		return r.self(word, Static)
	case token.TextParent:
		parent, ok := r.scope.Parent(r.a)
		if !ok {
			return Type{}, fmt.Errorf(errNotInClass, word)
		}
		return parent, nil
	case phpdoc.KeywordRecursion:
		return r.recursion(1)
	case phpdoc.KeywordInteger, phpdoc.KeywordScalar, phpdoc.KeywordNumber, phpdoc.KeywordNumeric, phpdoc.KeywordBoolean,
		phpdoc.KeywordDouble, phpdoc.KeywordResource, token.TextNever, phpdoc.KeywordNoreturn, phpdoc.KeywordEmpty:
		if class, ok := r.scope.Imported(t.Text(), t.Span().Start); ok {
			return r.a.Class(class), nil
		}
		if class := r.scope.Class(t.Text(), t.Span().Start); token.IsUpperASCII(t.Text()[0]) && strings.Contains(class, token.TextNamespaceSeparator) {
			if out, ok := r.a.Keyword(word); ok {
				return r.a.Operator(ClassOr, r.a.Class(class), out), nil
			}
		}
	}
	out, ok := r.a.Keyword(word)
	if !ok {
		return Type{}, fmt.Errorf(errUnknownKeyword, t.Text())
	}
	return out, nil
}

func hasElem(t phpdoc.Type, k phpdoc.TypeKind) bool {
	for e := range t.Elems() {
		if e.Kind() == k {
			return true
		}
	}
	return false
}

func (r *docReader) unionWithSuffixedArray(t phpdoc.Type) (Type, error) {
	a := r.a
	defer a.drop(len(a.parts))
	parts, err := r.all(t)
	if err != nil {
		return Type{}, err
	}
	for i, part := range parts {
		switch {
		case part.Kind() == KindArray && isImplicitMixed(part.Value()):
			parts[i] = a.Array(part.Key(), a.ExplicitMixed(), sizeOf(part))
		case part.Kind() == KindIterable && isImplicitMixed(part.Value()):
			parts[i] = a.Iterable(part.Key(), a.ExplicitMixed())
		}
	}
	suffixed, i := noItem, 0
	for e := range t.Elems() {
		switch {
		case e.Kind() != phpdoc.KindArray:
		case suffixed == noItem:
			suffixed = i
		default:
			parts[suffixed] = a.mergeArrays(parts[suffixed], parts[i])
			parts[i] = parts[suffixed]
		}
		i++
	}
	return a.Union(r.withElements(t, parts, parts[suffixed].Value())...), nil
}

func (r *docReader) withElements(t phpdoc.Type, parts []Type, element Type) []Type {
	a := r.a
	named, i := false, 0
	for e := range t.Elems() {
		if e.Kind() != phpdoc.KindArray {
			if held, ok := a.iteratingOnly(parts[i], element); ok {
				parts[i], named = held, true
			}
		}
		i++
	}
	if !named {
		return parts
	}
	kept := parts[:0]
	i = 0
	for e := range t.Elems() {
		if e.Kind() != phpdoc.KindArray {
			kept = append(kept, parts[i])
		}
		i++
	}
	return kept
}

func (a *Arena) iteratingOnly(t, element Type) (Type, bool) {
	switch t.Kind() {
	case KindArray, KindShape:
		_, value := a.arrayParams(t)
		if (t.Kind() == KindShape || !t.NonEmpty()) && !t.IsList() && a.normalizer().Contains(value, element) {
			return a.besideUntyped(a.Array(a.ArrayKey(), element, MaybeEmpty), value), true
		}
	case KindIterable:
		if a.normalizer().Contains(t.Value(), element) {
			return a.besideUntyped(a.Iterable(a.ExplicitMixed(), element), t.Value()), true
		}
	}
	return Type{}, false
}

func sizeOf(t Type) Size {
	if t.NonEmpty() {
		return NonEmptySize
	}
	return MaybeEmpty
}

func (r *docReader) joined(t phpdoc.Type, join func(*Arena, ...Type) Type) (Type, error) {
	defer r.a.drop(len(r.a.parts))
	parts, err := r.all(t)
	if err != nil {
		return Type{}, err
	}
	return join(r.a, parts...), nil
}

func (r *docReader) name(t phpdoc.Type) (Type, error) {
	text := t.Text()
	if !strings.ContainsRune(text, token.CharBackslash) {
		for i, local := range slices.Backward(r.locals) {
			if local.name == text {
				return r.declared(i)
			}
		}
		if tpl, ok := r.scope.Template(text); ok {
			return r.a.Import(tpl), nil
		}
		if alias, ok := r.scope.Alias(text); ok {
			return r.a.Import(alias), nil
		}
	}
	return r.a.Class(r.scope.Class(text, t.Span().Start)), nil
}

func (r *docReader) literal(t phpdoc.Type) (Type, error) {
	text := t.Text()
	switch t.Kind() {
	case phpdoc.KindInt:
		v, err := strconv.ParseInt(text, intBase, intBits)
		if err != nil {
			return Type{}, fmt.Errorf(errLiteral, text, err)
		}
		return r.a.IntLit(v), nil
	case phpdoc.KindFloat:
		v, err := strconv.ParseFloat(text, intBits)
		if err != nil {
			return Type{}, fmt.Errorf(errLiteral, text, err)
		}
		return r.a.FloatLit(v), nil
	}
	v, ok := lexer.Unquote(text)
	if !ok {
		return Type{}, fmt.Errorf(errLiteral, text, errNoType)
	}
	return r.a.StringLit(v), nil
}

type generic struct {
	min, max int
	build    func(a *Arena, args []Type) Type
}

func (r *docReader) generic(t phpdoc.Type) (Type, error) {
	base := t.Base()
	defer r.a.drop(len(r.a.parts))
	if base.Kind() == phpdoc.KindName {
		args, err := r.all(t)
		if err != nil {
			return Type{}, err
		}
		named, err := r.name(base)
		if err != nil {
			return Type{}, err
		}
		switch named.Kind() {
		case KindNamed:
			return r.a.Named(named.Class(), Exact, iterationArgs(r.a, named.Class(), args)...), nil
		case KindAlias:
			return r.a.AppliedAlias(named, args...), nil
		}
		return Type{}, fmt.Errorf(errGenericBase, base.Text())
	}
	word := r.word(base.Text())
	if first := firstElem(t); word == phpdoc.KeywordClassStringMap || first.Kind() == phpdoc.KindTemplate {
		return r.dependentArray(t, word, first)
	}
	switch word {
	case token.TextInt:
		return r.intRange(t)
	case token.TextFloat:
		return r.floatRange(t)
	case phpdoc.KeywordRecursive:
		return r.recursiveType(t)
	case phpdoc.KeywordRecursion:
		return r.outerRecursion(t)
	case token.TextSelf, token.TextStatic, token.TextParent:
		return r.genericClass(t, base)
	}
	spec, ok := generics[word]
	if !ok {
		return Type{}, fmt.Errorf(errGenericBase, base.Text())
	}
	args, err := r.all(t)
	if err != nil {
		return Type{}, err
	}
	if len(args) < spec.min || len(args) > spec.max {
		return Type{}, fmt.Errorf(errArguments, word, spec.min, spec.max, len(args))
	}
	for i, arg := range args {
		args[i] = r.unprojected(arg)
	}
	return spec.build(r.a, args), nil
}

func (r *docReader) unprojected(arg Type) Type {
	_, inner, projected := arg.Projection()
	switch {
	case !projected:
		return arg
	case inner.IsNil():
		return r.a.ExplicitMixed()
	}
	return inner
}

func firstElem(t phpdoc.Type) phpdoc.Type {
	for e := range t.Elems() {
		return e
	}
	return phpdoc.Type{}
}

func (r *docReader) dependentArray(t phpdoc.Type, word string, key phpdoc.Type) (Type, error) {
	size := MaybeEmpty
	switch word {
	case token.TextArray, phpdoc.KeywordClassStringMap:
	case phpdoc.KeywordNonEmptyArray:
		size = NonEmptySize
	default:
		return Type{}, fmt.Errorf(errDeclaration, key)
	}
	if t.Len() != maxArguments {
		return Type{}, fmt.Errorf(errArguments, word, maxArguments, maxArguments, t.Len())
	}
	var value phpdoc.Type
	for e := range t.Elems() {
		value = e
	}
	classes := word == phpdoc.KeywordClassStringMap
	defer r.scoped(len(r.locals))
	tpl, err := r.keyDeclaration(key, t, classes)
	if err != nil {
		return Type{}, err
	}
	out, err := r.read(value)
	if err != nil {
		return Type{}, err
	}
	if classes {
		return r.a.Array(r.a.ClassString(AnyClass, tpl), out, size), nil
	}
	return r.a.Array(tpl, out, size), nil
}

func (r *docReader) keyDeclaration(key, owner phpdoc.Type, classes bool) (Type, error) {
	var bound Type
	switch {
	case key.Kind() == phpdoc.KindTemplate:
		b, err := r.read(key.Bound())
		if err != nil {
			return Type{}, err
		}
		bound = b
	case classes && key.Kind() == phpdoc.KindName:
		bound = r.a.Object()
	default:
		return Type{}, fmt.Errorf(errDeclaration, key)
	}
	want, fits := phpdoc.KeywordArrayKey, keyBound
	if classes {
		want, fits = token.TextObject, objectBound
	}
	if !allAtoms(bound, fits) {
		return Type{}, fmt.Errorf(errDependentKey, key.Text(), owner, bound, want)
	}
	return r.local(key.Text(), owner.String(), bound), nil
}

func allAtoms(t Type, test func(Type) bool) bool {
	for atom := range t.Atoms() {
		if !test(atom) {
			return false
		}
	}
	return true
}

func keyBound(t Type) bool {
	return t.is(arrayKeyKinds) || t.Kind() == KindOperator && t.Operator() == KeyOf
}

func objectBound(t Type) bool { return t.is(objectKinds) }

func (r *docReader) genericClass(t, base phpdoc.Type) (Type, error) {
	class, err := r.keyword(base)
	if err != nil {
		return Type{}, err
	}
	defer r.a.drop(len(r.a.parts))
	args, err := r.all(t)
	if err != nil {
		return Type{}, err
	}
	return r.a.Named(class.Class(), class.Late(), args...), nil
}

func (r *docReader) rangeArgs(t phpdoc.Type, word string) (low, high phpdoc.Type, err error) {
	if t.Len() != maxArguments {
		return low, high, fmt.Errorf(errArguments, word, maxArguments, maxArguments, t.Len())
	}
	for bound := range t.Elems() {
		if low.IsNil() {
			low = bound
		} else {
			high = bound
		}
	}
	return low, high, nil
}

func (r *docReader) openBound(t phpdoc.Type, keyword string) bool {
	return t.Kind() == phpdoc.KindKeyword && r.word(t.Text()) == keyword
}

func (r *docReader) intRange(t phpdoc.Type) (Type, error) {
	low, high, err := r.rangeArgs(t, token.TextInt)
	if err != nil {
		return Type{}, err
	}
	var rng Range
	if rng.Min, rng.HasMin, err = r.intBound(low, phpdoc.KeywordMin); err != nil {
		return Type{}, err
	}
	if rng.Max, rng.HasMax, err = r.intBound(high, phpdoc.KeywordMax); err != nil {
		return Type{}, err
	}
	return r.a.IntRange(rng), nil
}

func (r *docReader) intBound(t phpdoc.Type, keyword string) (int64, bool, error) {
	if r.openBound(t, keyword) {
		return 0, false, nil
	}
	if t.Kind() != phpdoc.KindInt {
		return 0, false, fmt.Errorf(errRangeBound, t.Text())
	}
	v, err := r.literal(t)
	if err != nil {
		return 0, false, err
	}
	return v.IntValue(), true, nil
}

func (r *docReader) floatRange(t phpdoc.Type) (Type, error) {
	low, high, err := r.rangeArgs(t, token.TextFloat)
	if err != nil {
		return Type{}, err
	}
	var rng FloatRange
	if rng.Min, err = r.floatBound(low, phpdoc.KeywordMin, math.Inf(-1)); err != nil {
		return Type{}, err
	}
	if rng.Max, err = r.floatBound(high, phpdoc.KeywordMax, math.Inf(1)); err != nil {
		return Type{}, err
	}
	return r.a.FloatRange(rng), nil
}

func (r *docReader) floatBound(t phpdoc.Type, keyword string, open float64) (float64, error) {
	if r.openBound(t, keyword) {
		return open, nil
	}
	switch t.Kind() {
	case phpdoc.KindInt, phpdoc.KindFloat:
	default:
		return 0, fmt.Errorf(errFloatBound, t.Text())
	}
	v, err := r.literal(t)
	if err != nil {
		return 0, err
	}
	if v.Kind() == KindIntLit {
		return float64(v.IntValue()), nil
	}
	if math.IsNaN(v.FloatValue()) {
		return 0, fmt.Errorf(errFloatBound, t.Text())
	}
	return v.FloatValue(), nil
}

func (r *docReader) recursiveType(t phpdoc.Type) (Type, error) {
	if t.Len() != 1 {
		return Type{}, fmt.Errorf(errArguments, phpdoc.KeywordRecursive, 1, 1, t.Len())
	}
	r.recursive++
	body, err := r.read(firstElem(t))
	r.recursive--
	if err != nil {
		return Type{}, err
	}
	out, ok := r.a.enclose(body)
	if !ok {
		return Type{}, fmt.Errorf(errUnguarded, t)
	}
	return out, nil
}

func (r *docReader) outerRecursion(t phpdoc.Type) (Type, error) {
	if t.Len() != 1 {
		return Type{}, fmt.Errorf(errArguments, phpdoc.KeywordRecursion, 1, 1, t.Len())
	}
	arg := firstElem(t)
	if arg.Kind() != phpdoc.KindInt {
		return Type{}, fmt.Errorf(errRecursionArg, phpdoc.KeywordRecursion, arg.Text())
	}
	level, err := r.literal(arg)
	if err != nil {
		return Type{}, err
	}
	return r.recursion(level.IntValue())
}

func (r *docReader) recursion(level int64) (Type, error) {
	switch {
	case r.recursive == 0:
		return Type{}, fmt.Errorf(errRecursion, phpdoc.KeywordRecursion, phpdoc.KeywordRecursive)
	case level < 1 || level > int64(r.recursive):
		return Type{}, fmt.Errorf(errRecursionLevel, phpdoc.KeywordRecursion, level, r.recursive)
	}
	return r.a.Recursion(uint32(level), token.TextNone), nil
}

func (r *docReader) shape(t phpdoc.Type) (Type, error) {
	word := r.word(t.Base().Text())
	spec := ShapeSpec{Unsealed: t.Unsealed()}
	switch word {
	case token.TextArray:
	case phpdoc.KeywordNonEmptyArray:
		spec.NonEmpty = true
	case phpdoc.KeywordList:
		spec.List = true
	case phpdoc.KeywordNonEmptyList:
		spec.List, spec.NonEmpty = true, true
	case token.TextObject:
	default:
		return Type{}, fmt.Errorf(errShapeBase, t.Base().Text())
	}
	mark := len(r.a.parts)
	defer r.a.drop(mark)
	next := int64(0)
	for e := range t.Elems() {
		if e.Kind() == phpdoc.KindShapeRest {
			if err := r.rest(e, &spec, t); err != nil {
				return Type{}, err
			}
			continue
		}
		if word == token.TextObject && r.templateKey(e.Key()) {
			continue
		}
		key, err := r.shapeKey(e.Key(), next)
		if err != nil {
			return Type{}, err
		}
		if key.Kind() == KindIntLit {
			next = max(next, key.IntValue()+1)
		}
		value, err := r.read(e.Value())
		if err != nil {
			return Type{}, err
		}
		r.a.parts = append(r.a.parts, r.a.ShapeItem(key, value, e.Optional()))
	}
	spec.Items = r.a.parts[mark:]
	if word == token.TextObject {
		if len(spec.Items) == 0 && t.Len() > 0 {
			return r.a.Object(), nil
		}
		return r.a.ObjectShape(spec.Items, spec.Unsealed), nil
	}
	if spec.Unsealed && len(spec.Items) == 0 {
		return r.a.openArray(spec), nil
	}
	spec.UnorderedKeys = !sequential(len(spec.Items), func(i int) Type { return spec.Items[i] })
	return r.a.Shape(spec), nil
}

func (a *Arena) openArray(spec ShapeSpec) Type {
	key, value := spec.RestKey, spec.RestValue
	if key.IsNil() {
		key = a.ArrayKey()
	}
	if value.IsNil() {
		value = a.Mixed(MixedAny)
	}
	if spec.List {
		return a.List(value, size(spec.NonEmpty))
	}
	return a.Array(key, value, size(spec.NonEmpty))
}

func (r *docReader) templateKey(key phpdoc.Type) bool {
	if key.Kind() != phpdoc.KindKey {
		return false
	}
	_, ok := r.scope.Template(key.Text())
	return ok
}

func (r *docReader) shapeKey(key phpdoc.Type, next int64) (Type, error) {
	var text string
	switch key.Kind() {
	case phpdoc.KindNone:
		return r.a.IntLit(next), nil
	case phpdoc.KindInt:
		return r.literal(key)
	case phpdoc.KindString:
		v, ok := lexer.Unquote(key.Text())
		if !ok {
			return Type{}, fmt.Errorf(errLiteral, key.Text(), errNoType)
		}
		text = v
	case phpdoc.KindConstFetch:
		return r.constKey(key)
	default:
		text = key.Text()
	}
	return r.a.ArrayKeyLit(text), nil
}

func (r *docReader) constKey(key phpdoc.Type) (Type, error) {
	t, err := r.constFetch(key)
	if err != nil {
		return Type{}, err
	}
	if t.Kind() == KindClassStringLit {
		return r.a.ArrayKeyLit(t.Class()), nil
	}
	return t, nil
}

func (r *docReader) rest(e phpdoc.Type, spec *ShapeSpec, shape phpdoc.Type) error {
	if key := firstElem(e); key.Kind() == phpdoc.KindTemplate {
		return r.dependentRest(e, spec, shape, key)
	}
	defer r.a.drop(len(r.a.parts))
	args, err := r.all(e)
	if err != nil {
		return err
	}
	switch len(args) {
	case 1:
		spec.RestValue = args[0]
	case maxArguments:
		spec.RestKey, spec.RestValue = args[0], args[1]
	}
	return nil
}

func (r *docReader) dependentRest(e phpdoc.Type, spec *ShapeSpec, shape, key phpdoc.Type) error {
	if e.Len() != maxArguments {
		return fmt.Errorf(errArguments, token.TextEllipsis, maxArguments, maxArguments, e.Len())
	}
	defer r.scoped(len(r.locals))
	tpl, err := r.keyDeclaration(key, shape, false)
	if err != nil {
		return err
	}
	var value phpdoc.Type
	for v := range e.Elems() {
		value = v
	}
	out, err := r.read(value)
	if err != nil {
		return err
	}
	spec.RestKey, spec.RestValue = tpl, out
	return nil
}

func (r *docReader) callable(t phpdoc.Type) (Type, error) {
	base := t.Base().Text()
	spec, ok := callableBase(r.word(base))
	if !ok {
		return Type{}, fmt.Errorf(errCallableBase, base)
	}
	spec.Signature = true
	defer r.scoped(len(r.locals))
	mark := len(r.a.parts)
	defer r.a.drop(mark)
	first := len(r.locals)
	for decl := range t.Templates() {
		r.locals = append(r.locals, localTemplate{name: decl.Text(), owner: t.String(), bound: decl.Bound()})
	}
	for i := first; i < len(r.locals); i++ {
		tpl, err := r.declared(i)
		if err != nil {
			return Type{}, err
		}
		r.a.parts = append(r.a.parts, tpl)
	}
	templates := len(r.a.parts)
	for p := range t.Elems() {
		param, err := r.param(p)
		if err != nil {
			return Type{}, err
		}
		r.a.parts = append(r.a.parts, param)
	}
	spec.Templates, spec.Params = r.a.parts[mark:templates], r.a.parts[templates:]
	if ret := t.Return(); !ret.IsNil() {
		out, err := r.read(ret)
		if err != nil {
			return Type{}, err
		}
		spec.Return = out
	}
	return r.a.Callable(spec), nil
}

func (r *docReader) scoped(mark int) { r.locals = r.locals[:mark] }

func (r *docReader) declared(i int) (Type, error) {
	local := r.locals[i]
	if !local.typ.IsNil() {
		return local.typ, nil
	}
	var bound Type
	if !local.reading && !local.bound.IsNil() {
		r.locals[i].reading = true
		out, err := r.read(local.bound)
		if err != nil {
			return Type{}, err
		}
		bound = out
	}
	tpl := r.a.Template(local.name, local.owner, bound)
	if !local.reading {
		r.locals[i].typ = tpl
	}
	return tpl, nil
}

func (r *docReader) local(name, owner string, bound Type) Type {
	tpl := r.a.Template(name, owner, bound)
	r.locals = append(r.locals, localTemplate{name: name, typ: tpl})
	return tpl
}

func (r *docReader) param(p phpdoc.Type) (Type, error) {
	spec := ParamSpec{ByRef: p.ByRef(), Variadic: p.Variadic(), Optional: p.Optional()}
	if name := p.Name(); !name.IsNil() {
		spec.Name = name.VariableName()
	}
	if inner := p.Inner(); !inner.IsNil() {
		t, err := r.read(inner)
		if err != nil {
			return Type{}, err
		}
		spec.Type = t
	} else {
		spec.Type = r.a.Mixed(MixedAny)
	}
	return r.a.Param(spec), nil
}

func (r *docReader) conditional(t phpdoc.Type) (Type, error) {
	var out [conditionParts]Type
	subject := t.Subject()
	if subject.Kind() == phpdoc.KindVariable {
		out[conditionSubject] = r.a.ParamRef(subject.VariableName())
	} else {
		s, err := r.read(subject)
		if err != nil {
			return Type{}, err
		}
		out[conditionSubject] = s
	}
	from := [conditionParts]phpdoc.Type{conditionTarget: t.Target(), conditionThen: t.Then(), conditionElse: t.Else()}
	for i := conditionTarget; i < conditionParts; i++ {
		part, err := r.read(from[i])
		if err != nil {
			return Type{}, err
		}
		out[i] = part
	}
	return r.a.Conditional(ConditionalSpec{
		Subject: out[conditionSubject], Target: out[conditionTarget], Then: out[conditionThen], Else: out[conditionElse],
		Negated: t.Negated(),
	}), nil
}

func (r *docReader) constFetch(t phpdoc.Type) (Type, error) {
	name := t.Name().Text()
	class := t.Class()
	if class.IsNil() {
		return r.a.FallbackConstant(r.scope.Class(name, t.Span().Start)), nil
	}
	owner, err := r.read(class)
	if err != nil {
		return Type{}, err
	}
	naming := strings.EqualFold(name, token.TextClass)
	switch {
	case owner.Kind() == KindTemplate && naming:
		return r.a.ClassString(AnyClass, owner), nil
	case owner.Kind() == KindTemplate:
		return r.a.Mixed(MixedAny), nil
	case owner.Kind() != KindNamed:
		return Type{}, fmt.Errorf(errGenericBase, class.Text())
	}
	if naming {
		return r.a.ClassStringLit(owner.Class()), nil
	}
	return r.a.ClassConst(owner.Class(), owner.Late(), name), nil
}

func iterationArgs(a *Arena, class string, args []Type) []Type {
	class = strings.TrimPrefix(class, token.TextNamespaceSeparator)
	switch {
	case len(args) == 1 && (strings.EqualFold(class, token.TextTraversable) || strings.EqualFold(class, token.TextIterator) ||
		strings.EqualFold(class, token.TextIteratorAggregate)):
		return []Type{a.ExplicitMixed(), args[0]}
	case len(args) == 1 && strings.EqualFold(class, token.TextGenerator):
		return []Type{a.ExplicitMixed(), args[0], a.ExplicitMixed(), a.ExplicitMixed()}
	case len(args) == 2 && strings.EqualFold(class, token.TextGenerator):
		return []Type{args[0], args[1], a.ExplicitMixed(), a.ExplicitMixed()}
	}
	return args
}
