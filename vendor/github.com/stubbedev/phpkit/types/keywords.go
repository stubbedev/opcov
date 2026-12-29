package types

import (
	"math"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
)

const (
	DecimalDigits = "0123456789"
	unbounded     = 1<<31 - 1
	templateArgs  = 3
)

// PreciseIntLimit is up to where a float holds every integer.
const PreciseIntLimit = 1 << 53

// ArrayKeyLit gives the key that PHP makes of a string: '1' becomes 1.
func (a *Arena) ArrayKeyLit(key string) Type {
	if v, ok := canonicalInt(key); ok {
		return a.IntLit(v)
	}
	return a.StringLit(key)
}

func canonicalInt(key string) (int64, bool) {
	digits := strings.TrimPrefix(key, string(rune(token.CharMinus)))
	if len(digits) == 0 || strings.TrimLeft(digits, DecimalDigits) != token.TextNone {
		return 0, false
	}
	if digits[0] == token.CharDigitZero && (len(digits) > 1 || len(digits) != len(key)) {
		return 0, false
	}
	v, err := strconv.ParseInt(key, decimal, intBits)
	return v, err == nil
}

// Keyword gives the type of a word that docblocks reserve, written in lower case.
func (a *Arena) Keyword(lower string) (Type, bool) {
	build, ok := keywordTypes[lower]
	if !ok {
		return Type{}, false
	}
	return build(a), true
}

// CastKey gives the key that an array has after $array[$value].
func (a *Arena) CastKey(t Type) Type {
	if !t.IsUnion() {
		return a.castKeyAtom(t)
	}
	mark := len(a.parts)
	defer a.drop(mark)
	for atom := range t.Atoms() {
		key := a.castKeyAtom(atom)
		if key.IsNil() {
			return Type{}
		}
		a.parts = append(a.parts, key)
	}
	return a.Union(a.parts[mark:]...)
}

func (a *Arena) castKeyAtom(t Type) Type {
	switch t.Kind() {
	case KindIntLit:
		return t
	case KindStringLit:
		return a.ArrayKeyLit(t.Literal())
	case KindTrue:
		return a.IntLit(1)
	case KindFalse:
		return a.IntLit(0)
	case KindNull:
		return a.StringLit(token.TextNone)
	case KindString:
		if t.StringFlags()&DecimalInt != 0 {
			return a.Int()
		}
		return a.Import(t)
	case KindInt, KindClassString, KindClassStringLit:
		return a.Import(t)
	case KindBool:
		return a.IntRange(Range{Min: 0, Max: 1, HasMin: true, HasMax: true})
	case KindFloatLit:
		if whole := math.Trunc(t.FloatValue()); math.Abs(whole) <= PreciseIntLimit {
			return a.IntLit(int64(whole))
		}
		return a.Int()
	case KindFloat:
		return a.Int()
	case KindArrayKey, KindMixed:
		return a.ArrayKey()
	case KindTemplate:
		if b := t.Bound(); !b.IsNil() && allAtoms(b, keyBound) {
			return a.Import(t)
		}
	case KindIntersection:
		for part := range t.Elems() {
			if keyBound(part) {
				return a.Import(t)
			}
		}
	}
	return Type{}
}

func (a *Arena) anyCallable() Type { return a.Callable(CallableSpec{}) }

func (a *Arena) callableObject() Type { return a.Intersection(a.Object(), a.anyCallable()) }

func (a *Arena) callableArray() Type {
	return a.Intersection(a.MixedArray(NonEmptySize), a.anyCallable())
}

func stringOf(f StringFlags) func(*Arena) Type { return func(a *Arena) Type { return a.String(f) } }

func rangeOf(r Range) func(*Arena) Type { return func(a *Arena) Type { return a.IntRange(r) } }

func classString(f ClassFilter) func(*Arena) Type {
	return func(a *Arena) Type { return a.ClassString(f, Type{}) }
}

func mixedOf(k MixedKind) func(*Arena) Type { return func(a *Arena) Type { return a.Mixed(k) } }

func resourceOf(s ResourceState) func(*Arena) Type {
	return func(a *Arena) Type { return a.Resource(s) }
}

func floatRangeOf(r FloatRange) func(*Arena) Type {
	return func(a *Arena) Type { return a.FloatRange(r) }
}

func callableOf(c CallableSpec) func(*Arena) Type {
	return func(a *Arena) Type { return a.Callable(c) }
}

var floatKeywords = [...]struct {
	word string
	r    FloatRange
}{
	{phpdoc.KeywordPositiveFloat, FloatRange{Min: math.SmallestNonzeroFloat64, Max: math.Inf(1)}},
	{phpdoc.KeywordNegativeFloat, FloatRange{Min: math.Inf(-1), Max: -math.SmallestNonzeroFloat64}},
	{phpdoc.KeywordNonPositiveFloat, FloatRange{Min: math.Inf(-1), Max: 0}},
	{phpdoc.KeywordNonNegativeFloat, FloatRange{Min: 0, Max: math.Inf(1)}},
	{phpdoc.KeywordFiniteFloat, FloatRange{Min: -math.MaxFloat64, Max: math.MaxFloat64}},
}

var callableKeywords = [...]struct {
	word, text string
	spec       CallableSpec
}{
	{token.TextCallable, token.TextCallable, CallableSpec{}},
	{phpdoc.KeywordPureCallable, phpdoc.KeywordPureCallable, CallableSpec{Purity: Pure}},
	{phpdoc.KeywordPureClosure, phpdoc.TextPureClosure, CallableSpec{Form: Closure, Purity: Pure}},
	{phpdoc.KeywordStaticClosure, phpdoc.TextStaticClosure, CallableSpec{Form: Closure, Static: true}},
	{phpdoc.KeywordStaticPureClosure, phpdoc.TextStaticPureClosure, CallableSpec{Form: Closure, Purity: Pure, Static: true}},
}

func withTables(m map[string]func(*Arena) Type) map[string]func(*Arena) Type {
	for _, k := range floatKeywords {
		m[k.word] = floatRangeOf(k.r)
	}
	for _, k := range callableKeywords {
		m[k.word] = callableOf(k.spec)
	}
	return m
}

func callableBase(word string) (CallableSpec, bool) {
	if word == phpdoc.KeywordClosure || word == phpdoc.KeywordQualifiedClosure {
		return CallableSpec{Form: Closure}, true
	}
	for _, k := range callableKeywords {
		if k.word == word {
			return k.spec, true
		}
	}
	return CallableSpec{}, false
}

func callableWord(t Type) string {
	for _, k := range callableKeywords {
		if k.spec.Form == t.Form() && (k.spec.Purity == Pure) == t.Pure() && k.spec.Static == t.Static() {
			return k.text
		}
	}
	return token.TextClosure
}

var (
	positive    = Range{Min: 1, HasMin: true}
	negative    = Range{Max: -1, HasMax: true}
	nonPositive = Range{Max: 0, HasMax: true}
	nonNegative = Range{Min: 0, HasMin: true}
)

var keywordTypes = withTables(map[string]func(*Arena) Type{
	token.TextInt:                         (*Arena).Int,
	phpdoc.KeywordInteger:                 (*Arena).Int,
	phpdoc.KeywordLiteralInt:              (*Arena).Int,
	phpdoc.KeywordPositiveInt:             rangeOf(positive),
	phpdoc.KeywordNegativeInt:             rangeOf(negative),
	phpdoc.KeywordNonPositiveInt:          rangeOf(nonPositive),
	phpdoc.KeywordNonNegativeInt:          rangeOf(nonNegative),
	phpdoc.KeywordNonZeroInt:              func(a *Arena) Type { return a.Union(a.IntRange(negative), a.IntRange(positive)) },
	token.TextFloat:                       (*Arena).Float,
	phpdoc.KeywordDouble:                  (*Arena).Float,
	token.TextString:                      stringOf(0),
	phpdoc.KeywordNonEmptyString:          stringOf(NonEmpty),
	phpdoc.KeywordNonFalsyString:          stringOf(NonFalsy),
	phpdoc.KeywordTruthyString:            stringOf(NonFalsy),
	phpdoc.KeywordNumericString:           stringOf(Numeric),
	phpdoc.KeywordLiteralString:           stringOf(Literal),
	phpdoc.KeywordNonEmptyLiteralString:   stringOf(NonEmpty | Literal),
	phpdoc.KeywordLowercaseString:         stringOf(Lowercase),
	phpdoc.KeywordNonEmptyLowercaseString: stringOf(NonEmpty | Lowercase),
	phpdoc.KeywordUppercaseString:         stringOf(Uppercase),
	phpdoc.KeywordNonEmptyUppercaseString: stringOf(NonEmpty | Uppercase),
	phpdoc.KeywordCallableString:          stringOf(CallableString),
	phpdoc.KeywordDecimalIntString:        stringOf(DecimalInt),
	phpdoc.KeywordNonDecimalIntString:     stringOf(NonDecimalInt),
	token.TextBool:                        (*Arena).Bool,
	phpdoc.KeywordBoolean:                 (*Arena).Bool,
	token.TextTrue:                        (*Arena).True,
	token.TextFalse:                       (*Arena).False,
	token.TextNull:                        (*Arena).Null,
	token.TextVoid:                        (*Arena).Void,
	token.TextNever:                       (*Arena).Never,
	phpdoc.KeywordNeverReturn:             (*Arena).Never,
	phpdoc.KeywordNeverReturns:            (*Arena).Never,
	phpdoc.KeywordNoReturn:                (*Arena).Never,
	phpdoc.KeywordNoreturn:                (*Arena).Never,
	token.TextMixed:                       func(a *Arena) Type { return a.ExplicitMixed() },
	phpdoc.KeywordImplicitMixed:           func(a *Arena) Type { return a.Mixed(MixedAny) },
	phpdoc.KeywordNonEmptyMixed:           mixedOf(MixedTruthy),
	phpdoc.KeywordEmpty:                   (*Arena).falsey,
	token.TextObject:                      (*Arena).Object,
	token.TextArray:                       func(a *Arena) Type { return a.MixedArray(MaybeEmpty) },
	phpdoc.KeywordAssociativeArray:        func(a *Arena) Type { return a.MixedArray(MaybeEmpty) },
	phpdoc.KeywordNonEmptyArray:           func(a *Arena) Type { return a.MixedArray(NonEmptySize) },
	phpdoc.KeywordList:                    func(a *Arena) Type { return a.List(a.Mixed(MixedAny), MaybeEmpty) },
	phpdoc.KeywordNonEmptyList:            func(a *Arena) Type { return a.List(a.Mixed(MixedAny), NonEmptySize) },
	token.TextIterable:                    func(a *Arena) Type { return a.Iterable(a.Mixed(MixedAny), a.Mixed(MixedAny)) },
	phpdoc.KeywordResource:                resourceOf(AnyResource),
	phpdoc.KeywordOpenResource:            resourceOf(OpenResource),
	phpdoc.KeywordClosedResource:          resourceOf(ClosedResource),
	phpdoc.KeywordScalar:                  (*Arena).Scalar,
	phpdoc.KeywordNonEmptyScalar:          (*Arena).NonEmptyScalar,
	phpdoc.KeywordNumeric:                 (*Arena).Numeric,
	phpdoc.KeywordNumber:                  func(a *Arena) Type { return a.Union(a.Int(), a.Float()) },
	phpdoc.KeywordArrayKey:                (*Arena).ArrayKey,
	phpdoc.KeywordClassString:             classString(AnyClass),
	phpdoc.KeywordInterfaceString:         classString(InterfaceOnly),
	phpdoc.KeywordTraitString:             classString(TraitOnly),
	phpdoc.KeywordEnumString:              classString(EnumOnly),
	phpdoc.KeywordCallableObject:          (*Arena).callableObject,
	phpdoc.KeywordCallableArray:           (*Arena).callableArray,
	phpdoc.KeywordEmptyScalar: func(a *Arena) Type {
		return a.Union(a.False(), a.IntLit(0), a.FloatLit(0), a.StringLit(token.TextNone), a.StringLit(falsyDigit))
	},
	phpdoc.KeywordStringAndStringable: func(a *Arena) Type { return a.Union(a.String(0), a.Named(token.TextStringable, Exact)) },
	phpdoc.KeywordStringNotStringable: func(a *Arena) Type { return a.String(0) },
})

func (a *Arena) falsey() Type { return a.Union(a.Null(), a.falseyValue()) }

func (a *Arena) falseyValue() Type {
	return a.Union(a.False(), a.IntLit(0), a.FloatLit(0), a.StringLit(token.TextNone), a.StringLit(falsyDigit), a.Shape(ShapeSpec{}))
}

func arrayOf(s Size) func(*Arena, []Type) Type {
	return func(a *Arena, args []Type) Type {
		if len(args) == 1 {
			return a.Array(a.ArrayKey(), args[0], s)
		}
		if key := args[0]; key.Kind() == KindStringLit || key.Kind() == KindIntLit {
			return a.Shape(ShapeSpec{Items: []Type{a.ShapeItem(key, args[1], true)}, NonEmpty: s == NonEmptySize})
		}
		return a.Array(args[0], args[1], s)
	}
}

func listOf(s Size) func(*Arena, []Type) Type {
	return func(a *Arena, args []Type) Type { return a.List(args[0], s) }
}

func classStringOf(f ClassFilter) func(*Arena, []Type) Type {
	return func(a *Arena, args []Type) Type { return a.ClassString(f, args[0]) }
}

func operator(op Operator) func(*Arena, []Type) Type {
	return func(a *Arena, args []Type) Type { return a.Operator(op, args...) }
}

var generics = map[string]generic{
	token.TextArray:                {1, maxArguments, arrayOf(MaybeEmpty)},
	phpdoc.KeywordAssociativeArray: {1, maxArguments, arrayOf(MaybeEmpty)},
	phpdoc.KeywordNonEmptyArray:    {1, maxArguments, arrayOf(NonEmptySize)},
	phpdoc.KeywordList:             {1, 1, listOf(MaybeEmpty)},
	phpdoc.KeywordNonEmptyList:     {1, 1, listOf(NonEmptySize)},
	token.TextIterable: {1, maxArguments, func(a *Arena, args []Type) Type {
		if len(args) == 1 {
			return a.Iterable(a.ExplicitMixed(), args[0])
		}
		return a.Iterable(args[0], args[1])
	}},
	phpdoc.KeywordClassString:     {1, 1, classStringOf(AnyClass)},
	phpdoc.KeywordInterfaceString: {1, 1, classStringOf(InterfaceOnly)},
	phpdoc.KeywordTraitString:     {1, 1, classStringOf(TraitOnly)},
	phpdoc.KeywordEnumString:      {1, 1, classStringOf(EnumOnly)},
	phpdoc.KeywordKeyOf:           {1, 1, operator(KeyOf)},
	phpdoc.KeywordValueOf:         {1, 1, operator(ValueOf)},
	phpdoc.KeywordIntMask:         {1, unbounded, operator(IntMask)},
	phpdoc.KeywordIntMaskOf:       {1, 1, operator(IntMaskOf)},
	phpdoc.KeywordPropertiesOf:    {1, 1, operator(PropertiesOf)},
	phpdoc.KeywordNew:             {1, 1, operator(New)},
	phpdoc.KeywordTemplateType:    {templateArgs, templateArgs, operator(TemplateType)},
	phpdoc.KeywordBenevolent:      {1, 1, func(a *Arena, args []Type) Type { return a.Benevolent(args[0]) }},
}
