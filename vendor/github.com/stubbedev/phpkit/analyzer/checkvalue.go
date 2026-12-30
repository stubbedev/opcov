package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	methodOffsetGet         = "offsetGet"
	methodOffsetSet         = "offsetSet"
	conversionInterpolation = "interpolation"
	conversionCast          = "(string)"
	conversionIntCast       = "(int)"
	conversionFloatCast     = "(float)"
)

var extraOffsetAccessible = [...]string{
	token.TextDOMNamedNodeMap, token.TextDomNamedNodeMap, token.TextDOMNodeList, token.TextDomNodeList, token.TextDomHTMLCollection,
	token.TextDomDtdNamedNodeMap, token.TextPDORow, token.TextResourceBundle, token.TextFFICData, token.TextSimpleXMLElement, token.TextThreaded,
}

var (
	propertyCodes       = codes(InvalidPropertyAssignmentValue, PossiblyInvalidPropertyAssignmentValue, ImplicitStringCast)
	assignedCodes       = propertyCodes.union(codes(InvalidReferenceAssignment))
	missingOffsetCodes  = codes(UndefinedArrayIndex, PossiblyUndefinedArrayIndex)
	testedOffsetCodes   = missingOffsetCodes.union(codes(UnprovenOffset))
	offsetCodes         = testedOffsetCodes.union(codes(InvalidArrayAccess))
	createdOffsetCodes  = testedOffsetCodes.union(codes(AppendRead))
	writableOffsetCodes = offsetCodes.union(createdOffsetCodes)
)

func (a *Analyzer) assignable(k codex.Class, declared types.Type, x access) {
	a.textRuns(declared, x.value, x.at)
	if a.reports(propertyCodes) && (!a.unknownWritten(x.value) || a.uncheckedMixed(x.value) && a.ruledOutOfMixed(declared, x.value)) {
		a.misassigned(k, declared, x, a.accepts(declared, x.value))
	}
}

func (a *Analyzer) misassigned(k codex.Class, declared types.Type, x access, fit acceptance) {
	a.coercedToString(declared, x.value, x.at)
	issue := Issue{Span: x.at, subject: subject{name: k.Name()}, name: x.name, types: [2]types.Type{declared, x.value}}
	switch fit {
	case acceptsNone:
		issue.Code = InvalidPropertyAssignmentValue
	case acceptsSome:
		issue.Code = PossiblyInvalidPropertyAssignmentValue
	default:
		if a.coercesUnknown(declared, x.value) {
			a.breach(MixedPropertyCoercion, x.at, msgMixedPropertyCoercion, x.name, declared, x.value)
		}
		return
	}
	a.report(issue)
}

func (a *Analyzer) stringable(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindArray, types.KindList, types.KindShape, types.KindObject, types.KindObjectShape, types.KindEnumCase, types.KindCallable, types.KindIterable:
		return false
	case types.KindNamed:
		k, ok := a.classNamed(atom.Class())
		return !ok || convertsItself(k) || convertsNumerically(k)
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.stringable(part) {
				return true
			}
		}
		return false
	}
	return true
}

func (a *Analyzer) refusesText(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindEnumCase:
		return true
	case types.KindNamed:
		k, ok := a.classNamed(atom.Class())
		return ok && !convertsItself(k) && !convertsNumerically(k)
	}
	return false
}

func anonymousObject(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindObject, types.KindObjectShape:
		return true
	case types.KindIntersection:
		object := false
		for part := range atom.Elems() {
			switch part.Kind() {
			case types.KindNamed, types.KindEnumCase:
				return false
			case types.KindObject:
				object = true
			}
		}
		return object
	}
	return false
}

func convertsNumerically(k codex.Class) bool {
	return k.Extends(token.TextGMP) || k.Extends(token.TextBcNumber)
}

func (a *Analyzer) toCheck(t types.Type, keep func(types.Type) bool) types.Type {
	if !t.Benevolent() {
		return t
	}
	return a.partsToCheck(t, keep)
}

func (a *Analyzer) partsToCheck(t types.Type, keep func(types.Type) bool) types.Type {
	if kept := a.filter(t, keep); kept.Kind() != types.KindNever {
		return kept
	}
	return t
}

var stringConversionCodes = codes(ArrayToStringConversion, ObjectToStringConversion)

func (a *Analyzer) convertsToString(t types.Type, context string, at ast.Span) {
	a.implicitToString(t, at)
	a.provenText(t, at)
	if a.convertsMixed(t, context, at) || isUnknown(t) || !a.reports(stringConversionCodes) {
		return
	}
	t = a.toCheck(t, a.stringable)
	if !a.misfits(t, a.stringable) {
		return
	}
	code := ArrayToStringConversion
	if a.anyReceiver(t, a.unstringableObject) {
		code = ObjectToStringConversion
	}
	a.report(typed(code, at, context, t))
}

func (a *Analyzer) unstringableObject(atom types.Type) bool {
	return !a.stringable(atom) && !isArray(atom) && (!isIntersection(atom) || !anyPart(atom, isArray))
}

func (a *Analyzer) anyReceiver(t types.Type, test func(types.Type) bool) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(t, a.typeBuf)
	return slices.ContainsFunc(a.typeBuf[mark:], test)
}

func (a *Analyzer) misfits(t types.Type, fits func(types.Type) bool) bool {
	if !a.anyReceiver(t, func(atom types.Type) bool { return !fits(atom) }) {
		return false
	}
	return a.strict&StrictMaybes != 0 || !a.anyReceiver(t, func(atom types.Type) bool { return fits(atom) || anonymousObject(atom) })
}

func (a *Analyzer) destructurable(value types.Type, at ast.Span) bool {
	if a.checkedMixed(value) {
		a.report(described(InvalidDestructuring, at, value))
		return false
	}
	if a.strict&StrictNulls == 0 && value.IsUnion() {
		value = a.without(value, types.KindNull)
	}
	if isUnknown(value) || !a.misfits(a.toCheck(value, a.destructurableAtom), a.destructurableAtom) {
		return true
	}
	a.report(described(InvalidDestructuring, at, value))
	return false
}

func (a *Analyzer) destructurableAtom(atom types.Type) bool {
	switch {
	case isArray(atom), a.uncheckedMixed(atom), unresolved(atom):
		return true
	case unboundTemplate(atom):
		return a.strict&StrictMixed == 0
	}
	switch atom.Kind() {
	case types.KindNamed:
		k, ok := a.classNamed(atom.Class())
		return !ok || a.hasArrayAccess(k)
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.destructurableAtom(part) {
				return true
			}
		}
	case types.KindNever, types.KindConditional, types.KindParamRef:
		return true
	}
	return false
}

func (a *Analyzer) convertsMixed(t types.Type, context string, at ast.Span) bool {
	t = a.openly(t)
	if !a.checkedMixed(t) {
		return false
	}
	if !a.infersAsPsalm() || !isCast(context) {
		a.report(typed(MixedConversion, at, context, t))
	}
	return true
}

func isCast(conversion string) bool {
	return conversion == conversionCast || conversion == conversionIntCast || conversion == conversionFloatCast
}

func (a *Analyzer) interpolated(n ast.InterpolatedString, s *scope) types.Type {
	if n.Token() == token.Backtick {
		a.deprecatedSyntax(n.Span(), syntaxBacktick, token.PHP85)
	}
	return a.interpolation(n, func(part ast.Expr) types.Type {
		t := a.expr(part, s)
		if part.Kind() != ast.KindStringPart {
			a.convertsToString(t, conversionInterpolation, part.Span())
			if start := part.Span().Start; strings.HasPrefix(a.src.Text[start:], token.TextDollarOpenCurlyBraces) && a.src.Text[start-1] != token.CharLeftBrace {
				a.deprecatedForm(part.Span(), writtenBraces, token.PHP82)
			}
		}
		return a.objectsAsText(t)
	})
}

func (a *Analyzer) interpolation(n ast.InterpolatedString, valueOf func(part ast.Expr) types.Type) types.Type {
	if n.Token() == token.StartHeredoc {
		if text, ok := lexer.UnquoteHeredoc(n.Span().Text(a.src.Text)); ok {
			return a.arena.StringLit(text)
		}
	}
	folds := n.Token() == token.DoubleQuote
	folded := a.arena.StringLit(token.TextNone)
	for _, part := range n.Parts().All() {
		t := valueOf(part)
		if part.Kind() == ast.KindStringPart {
			text, ok := lexer.UnescapeStringPart(part.Span().Text(a.src.Text))
			folds = folds && ok
			t = a.arena.StringLit(text)
		}
		if folds {
			folded = a.arena.Concat(folded, a.arena.ToString(t))
		}
	}
	switch {
	case n.Token() == token.Backtick:
		a.breach(DisallowedConstruct, n.Span(), msgDisallowed, constructBacktick)
		return a.arena.Union(a.arena.String(0), a.arena.False(), a.arena.Null())
	case !folds && a.printsText(n):
		return a.arena.String(types.NonEmpty)
	case !folds:
		return a.arena.String(0)
	}
	return folded
}

func (a *Analyzer) printsText(n ast.InterpolatedString) bool {
	for _, part := range n.Parts().All() {
		if part.Kind() == ast.KindStringPart && strings.TrimSpace(part.Span().Text(a.src.Text)) != token.TextNone {
			return true
		}
	}
	return false
}

func (a *Analyzer) offsetAccessible(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit, types.KindBool, types.KindTrue, types.KindFalse,
		types.KindEnumCase, types.KindResource, types.KindCallable, types.KindObject, types.KindIterable:
		return false
	case types.KindNamed:
		k, ok := a.classNamed(atom.Class())
		return !ok || a.hasArrayAccess(k) || slices.ContainsFunc(extraOffsetAccessible[:], k.Extends)
	case types.KindIntersection:
		for i := range atom.Len() {
			if a.offsetAccessible(atom.At(i)) {
				return true
			}
		}
		return false
	}
	return true
}

func (a *Analyzer) offsetAccessIllegal(array types.Type) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(array, a.typeBuf)
	return slices.ContainsFunc(a.typeBuf[mark:], func(atom types.Type) bool {
		return !a.offsetAccessible(atom) && !isScalar(atom) && atom.Kind() != types.KindResource
	})
}

func (a *Analyzer) maybeOffsetAccessible(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindObject, types.KindIterable:
		return true
	case types.KindCallable:
		return atom.Form() != types.Closure
	case types.KindNamed:
		k, ok := a.classNamed(atom.Class())
		return ok && k.Decl().Flags()&symbols.Final == 0 && k.Decl().Kind() != symbols.Enum
	case types.KindIntersection:
		for part := range atom.Elems() {
			if !a.maybeOffsetAccessible(part) {
				return false
			}
		}
		return true
	}
	return false
}

type presence uint8

const (
	present presence = iota
	maybePresent
	absent
)

func (a *Analyzer) unsetsBesideArray(container types.Type) bool {
	return a.infersAsPsalm() && a.undefinedRead.unsets() && a.anyOf(container, isArray) && !a.anyOf(container, isString)
}

func (a *Analyzer) callLeavesNoType(e ast.Expr, s *scope) bool {
	if !a.infersAsPsalm() {
		return false
	}
	switch e.Kind() {
	case ast.KindMethodCall:
		return a.undefinedRead == issetRead && isUnknown(a.quietlyApart(ast.Narrow[ast.MethodCall](e).Object(), s).typ)
	case ast.KindStaticCall:
		class := ast.Narrow[ast.StaticCall](e).Class()
		return !writtenClass(class) && a.allOf(a.quietlyApart(class, s).typ, func(atom types.Type) bool { return isUnknown(atom) || isString(atom) })
	}
	return false
}

func (a *Analyzer) offsetRead(d ast.ArrayDimFetch, array, key types.Type, s *scope) {
	if !isUnknown(array) && a.stopsAtUndeclared(array, d.Span(), s) {
		return
	}
	array = a.openly(array)
	if isUnknown(array) {
		if !a.uncheckedMixed(array) && !a.leavesUnread(d.Array(), s) && !a.callLeavesNoType(d.Array(), s) {
			a.misaccessed(MixedArrayAccess, d, key, array)
		}
		return
	}
	if !a.reports(offsetCodes) {
		return
	}
	if a.undefinedRead == issetRead {
		array = a.without(array, types.KindNull)
	}
	if a.offsetInaccessible(array) {
		if a.undefinedRead == definedRead || a.offsetAccessIllegal(array) || a.unsetsBesideArray(array) {
			a.misaccessed(InvalidArrayAccess, d, key, array)
		}
		if !a.infersAsPsalm() {
			return
		}
		array = a.filter(array, a.offsetAccessible)
		if array.Kind() == types.KindNever {
			return
		}
	}
	if key.IsNil() {
		return
	}
	if a.strict&StrictNulls == 0 && array.IsUnion() {
		array = a.without(array, types.KindNull)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(a.toCheck(array, a.offsetAccessible), a.typeBuf)
	if a.undefinedRead == definedRead && a.infersAsPsalm() && !constant(d.Array()) && a.allOf(key, a.validArrayKey) {
		a.invalidKey(key, a.keyHeld(array, key), true, d.Dim())
	}
	a.missingOffset(offsetLookup{atoms: a.typeBuf[mark:], array: array, key: key, at: d.Span(), keepsOpen: a.keepsOpen(d.Array(), array, s), read: d, in: s})
}

// numberOrText tells of the types of values that are either, of which only the text has offsets.
func numberOrText(atom types.Type) bool {
	return isArrayKey(atom) || atom.Kind() == types.KindNumeric
}

func (a *Analyzer) offsetInaccessible(array types.Type) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(array, a.typeBuf)
	accessible, inaccessible := 0, 0
	for _, atom := range a.typeBuf[mark:] {
		switch {
		case a.checksUndeclared(atom) && !a.partOffsetAccessible(atom):
			inaccessible++
		case a.offsetAccessible(atom), a.strict&StrictMaybes == 0 && a.maybeOffsetAccessible(atom):
			accessible++
		default:
			inaccessible++
		}
	}
	return inaccessible > 0 && (a.strict&StrictMaybes != 0 && !array.Benevolent() || accessible == 0)
}

func (a *Analyzer) partOffsetAccessible(atom types.Type) bool {
	return isIntersection(atom) && anyPart(atom, func(part types.Type) bool { return !a.unknownObject(part) && a.offsetAccessible(part) })
}

type offsetLookup struct {
	atoms []types.Type
	array types.Type
	key   types.Type
	at    ast.Span
	// keepsOpen tells that writes under unknown keys opened the shape of the array.
	keepsOpen bool
	// read is what looks up, in a scope, unless that takes an array apart.
	read ast.ArrayDimFetch
	in   *scope
}

// keepsOpen tells whether the code before opened the shape of an array, which is no more
// than an array with some known items where shapes are not sealed.
func (a *Analyzer) keepsOpen(array ast.Expr, held types.Type, s *scope) bool {
	return a.features&FeatureSealShapes == 0 && a.allOf(held, isOpenShape) && a.anyOf(a.quietly(array, s).native, isOpenShape)
}

func (a *Analyzer) missingOffset(l offsetLookup) {
	held := a.readOffsetPresence(l.atoms, l.key)
	if held == present && a.listMayLack(l.atoms, l.key) {
		held = maybePresent
	}
	switch held {
	case absent:
		a.report(typed(UndefinedArrayIndex, l.at, l.key.String(), l.array))
	case maybePresent:
		if l.keepsOpen {
			a.provenOffsets(l)
		} else if !l.array.Benevolent() || a.allOf(l.array, isArray) {
			a.report(typed(PossiblyUndefinedArrayIndex, l.at, l.key.String(), l.array))
		}
	case present:
		a.provenOffsets(l)
	}
}

func (a *Analyzer) listMayLack(atoms []types.Type, key types.Type) bool {
	return slices.ContainsFunc(atoms, isShape) && slices.ContainsFunc(atoms, func(atom types.Type) bool { return a.leavesOut(atom, key) })
}

func (a *Analyzer) leavesOut(array, key types.Type) bool {
	return a.features&FeatureCheckListsAmongShapes != 0 && array.Kind() == types.KindList && literalKey(key) && a.atomPresence(array, key) != present
}

func (a *Analyzer) classNamesAsText(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindClassStringLit {
			return types.Type{}, false
		}
		return a.arena.StringLit(atom.Class()), true
	})
}

func (a *Analyzer) readOffsetPresence(atoms []types.Type, offset types.Type) presence {
	offset = a.classNamesAsText(offset)
	key := a.arena.CastKey(offset)
	if !a.allOf(key, literalKey) {
		return a.unknownKeyPresence(atoms, offset)
	}
	found, missing, maybe := false, false, false
	if generalArrays(atoms) {
		found, missing = a.generalArrayPresence(atoms, offset)
	} else {
		found, missing, maybe = a.readPresence(atoms, key)
	}
	switch {
	case missing && !found && !maybe:
		return absent
	case missing || maybe:
		return maybePresent
	}
	return present
}

func (a *Analyzer) destructuredOffset(array, key types.Type, at ast.Span) {
	if !a.reports(offsetCodes) || key.IsNil() {
		return
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(array, a.typeBuf)
	atoms := a.typeBuf[mark:]
	if len(atoms) == 0 || slices.ContainsFunc(atoms, func(atom types.Type) bool { return !isArray(atom) }) {
		return
	}
	a.missingOffset(offsetLookup{atoms: atoms, array: array, key: key, at: at})
}

func (a *Analyzer) readPresence(atoms []types.Type, key types.Type) (found, missing, maybe bool) {
	for _, atom := range atoms {
		switch atom.Kind() {
		case types.KindShape:
			switch a.shapePresence(atom, key) {
			case present:
				found = true
			case maybePresent:
				maybe = true
			case absent:
				missing = true
			}
		case types.KindList:
			if a.listPresence(atom, key) == absent {
				missing = true
			} else {
				found = true
			}
		case types.KindString, types.KindStringLit:
			if a.allOf(key, neverInteger) {
				missing = true
			} else {
				found = true
			}
		case types.KindArray, types.KindIterable, types.KindNamed, types.KindClassString, types.KindClassStringLit, types.KindMixed:
			found = true
		default:
			missing = missing || elementless(atom)
		}
	}
	return found, missing, maybe
}

func elementless(atom types.Type) bool { return scalarOrNull(atom) && !stringLike(atom) }

func (a *Analyzer) unknownKeyPresence(atoms []types.Type, offset types.Type) presence {
	found, missing := false, false
	for _, atom := range atoms {
		for key := range offset.Atoms() {
			switch {
			case elementless(atom) || a.shapeLacks(atom, a.arena.CastKey(key)) || a.lacksLiteral(atom, key):
				missing = true
			case !offset.Benevolent() && a.keyedOtherThan(atom, key):
				found, missing = true, true
			default:
				found = true
			}
		}
	}
	switch {
	case !missing:
		return present
	case found:
		return maybePresent
	}
	return absent
}

func (a *Analyzer) shapeLacks(atom, key types.Type) bool {
	return types.IsSealedShape(atom) && !key.IsNil() && a.shapeHolds(atom, key) == absent
}

func generalArrays(atoms []types.Type) bool {
	return !slices.ContainsFunc(atoms, func(atom types.Type) bool { return !generalArray(atom) })
}

func (a *Analyzer) generalArrayPresence(atoms []types.Type, raw types.Type) (found, missing bool) {
	for offset := range raw.Atoms() {
		key := a.arena.CastKey(offset)
		if slices.ContainsFunc(atoms, func(atom types.Type) bool { return !a.generalArrayLacks(atom, key) }) {
			found = true
		} else {
			missing = true
		}
	}
	return found, missing
}

func (a *Analyzer) lacksLiteral(array, offset types.Type) bool {
	key := a.arena.CastKey(offset)
	return generalArray(array) && literalKey(key) && a.generalArrayLacks(array, key)
}

// keyedOtherThan tells whether a key is no int where a list is read, or an int where all
// keys are strings. PHP finds an element only where it converts the key.
func (a *Analyzer) keyedOtherThan(array, offset types.Type) bool {
	switch array.Kind() {
	case types.KindList:
		return scalarOrNull(offset) && !isInt(offset)
	case types.KindArray:
		return isInt(offset) && a.allOf(array.Key(), wordKey)
	}
	return false
}

func wordKey(key types.Type) bool {
	return isString(key) && key.StringFlags()&(types.Numeric|types.DecimalInt) == 0
}

func (a *Analyzer) generalArrayLacks(atom, key types.Type) bool {
	if atom.Kind() == types.KindArray {
		return a.keyTypeExcludes(atom.Key(), key)
	}
	natural := key.Kind() == types.KindIntLit && key.IntValue() >= 0
	if !natural {
		return true
	}
	bound := atom.KeyBound()
	return !bound.IsNil() && !a.check.Contains(bound, key)
}

func (a *Analyzer) keyTypeExcludes(keyType, key types.Type) bool {
	for atom := range keyType.Atoms() {
		if !a.keyAtomExcludes(atom, key) {
			return false
		}
	}
	return true
}

func (a *Analyzer) keyAtomExcludes(atom, key types.Type) bool {
	switch atom.Kind() {
	case types.KindInt, types.KindIntLit, types.KindStringLit:
		return !a.check.Contains(atom, key)
	case types.KindString:
		return a.stringKeyExcludes(atom, key)
	case types.KindClassString:
		return a.classStringKeyExcludes(atom, key)
	case types.KindTemplate:
		bound := a.expand(atom.Bound())
		return !bound.IsNil() && a.keyTypeExcludes(bound, key)
	}
	return false
}

func (a *Analyzer) stringKeyExcludes(atom, key types.Type) bool {
	flags := atom.StringFlags()
	switch {
	case key.Kind() == types.KindIntLit:
		return flags&(types.Numeric|types.DecimalInt) == 0
	case flags&types.CallableString == 0:
		return !a.check.Contains(atom, key)
	case !a.check.Contains(a.arena.String(flags&^types.CallableString), key):
		return true
	}
	name, ok := key.StringValue()
	return ok && a.cb.NamesCallable(name) == types.AlwaysFalsy
}

func (a *Analyzer) classStringKeyExcludes(atom, key types.Type) bool {
	name, ok := key.StringValue()
	if !ok {
		return true
	}
	k, known := a.classNamed(name)
	if !known {
		return anyObject(atom.Of())
	}
	return !a.check.Contains(a.arena.ClassString(types.AnyClass, atom.Of()), a.arena.ClassStringLit(k.Name()))
}

func constant(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindClassConstFetch, ast.KindConstFetch:
		return true
	case ast.KindUnary:
		return constant(ast.Narrow[ast.Unary](e).Operand())
	}
	return false
}

func (a *Analyzer) misaccessed(code Code, d ast.ArrayDimFetch, key, container types.Type) {
	if a.reports(codes(code)) {
		a.report(typed(code, d.Span(), offsetText(d, key, a.src.Text), container))
	}
}

func offsetText(d ast.ArrayDimFetch, key types.Type, src string) string {
	switch {
	case d.Dim().IsNil():
		return appendedOffset
	case !key.IsNil():
		return key.String()
	}
	return d.Dim().Span().Text(src)
}

func (a *Analyzer) offsetExists(array, key types.Type) bool {
	if key.IsNil() {
		return false
	}
	key = a.arena.CastKey(key)
	return a.allOf(a.unfolded(array), func(atom types.Type) bool {
		return atom.Kind() == types.KindShape && a.allOf(key, func(k types.Type) bool {
			item, ok := a.arena.ItemOf(atom, k)
			return ok && !item.Optional()
		})
	})
}

func (a *Analyzer) shapePresence(shape, key types.Type) presence {
	seen, missing, optional := false, false, false
	for i := range key.NumAtoms() {
		item, ok := a.arena.ItemOf(shape, key.Atom(i))
		switch {
		case !ok && shape.Unsealed() && a.keyPresence(shape.Key(), key.Atom(i)) != absent:
			optional = true
		case !ok:
			missing = true
		case item.Optional():
			optional = true
		default:
			seen = true
		}
	}
	switch {
	case missing && !seen && !optional:
		return absent
	case missing || optional:
		return maybePresent
	}
	return present
}

func (a *Analyzer) operands(op token.Kind, l, r types.Type, at ast.Span) {
	if l.IsNil() || r.IsNil() || l.Kind() == types.KindNever || r.Kind() == types.KindNever || !a.enabled.has(InvalidOperand) {
		return
	}
	invalid := Issue{Code: InvalidOperand, Span: at, subject: subject{name: op.Text()}, types: [2]types.Type{l, r}}
	given := invalid.types
	l, r = a.operandType(a.uncalled(l)), a.operandType(a.uncalled(r))
	if a.uncheckedMixed(l) || a.uncheckedMixed(r) {
		return
	}
	mixed := isUnknown(l) || isUnknown(r)
	if op == token.Dot {
		if mixed {
			a.report(invalid)
			return
		}
		l, r = a.toCheck(l, a.stringable), a.toCheck(r, a.stringable)
		if a.strict&StrictMaybes == 0 && (a.allOf(l, anonymousObject) || a.allOf(r, anonymousObject)) {
			return
		}
		if a.refusesConcatenation(l) || a.refusesConcatenation(r) {
			invalid.types = [2]types.Type{shownOperand(given[0], l), shownOperand(given[1], r)}
			a.report(invalid)
		}
		return
	}
	if !numericOperators[op] {
		return
	}
	if mixed && op != token.Pow {
		a.report(invalid)
		return
	}
	left, right := a.operandsToCheck(op, l, r)
	keep := a.operandOf(op)
	if a.operationFails(op, a.operandToCheck(left, keep), a.operandToCheck(right, keep)) {
		l, r = left, right
	} else if op != token.Plus || !a.partlyAdds(l, r) {
		a.provenOperands(op, l, r, at)
		return
	}
	invalid.types = [2]types.Type{shownOperand(given[0], l), shownOperand(given[1], r)}
	a.report(invalid)
}

func (a *Analyzer) refusesConcatenation(t types.Type) bool {
	return a.strict&StrictMaybes != 0 && !a.allOf(t, a.stringable) || !a.anyOf(t, a.stringable)
}

func shownOperand(given, checked types.Type) types.Type {
	if types.HasTemplate(given) {
		return given
	}
	return checked
}

var numericOperators = [token.NumKinds]bool{
	token.Plus: true, token.Minus: true, token.Asterisk: true, token.Slash: true, token.Percent: true, token.Pow: true,
	token.Ampersand: true, token.BitwiseOr: true, token.BitwiseXor: true, token.ShiftLeft: true, token.ShiftRight: true,
}

var comparisonOperators = [token.NumKinds]bool{
	token.IsEqual: true, token.IsNotEqual: true, token.LessThan: true, token.IsSmallerOrEqual: true,
	token.GreaterThan: true, token.IsGreaterOrEqual: true, token.Spaceship: true,
}

func (a *Analyzer) comparedOperands(op token.Kind, l, r types.Type, at ast.Span) {
	switch {
	case !comparisonOperators[op]:
	case a.enabled.has(InvalidComparison) && a.incomparable(l, r):
		a.report(Issue{Code: InvalidComparison, Span: at, subject: subject{name: op.Text()}, types: [2]types.Type{l, r}})
	default:
		a.provenComparison(op, l, r, at)
	}
}

func (a *Analyzer) incomparable(l, r types.Type) bool {
	l, r = a.unbound(l), a.unbound(r)
	if !a.known(l) || !a.known(r) {
		return false
	}
	numberLeft, numberRight := a.comparesAsNumber(l), a.comparesAsNumber(r)
	if numberLeft == numberRight {
		return false
	}
	other := r
	if numberRight {
		other = l
	}
	return a.nullableArrayOrObject(other) && !a.numberObjectCompares(l, r) && !a.numberObjectCompares(r, l)
}

func (a *Analyzer) comparesAsNumber(t types.Type) bool {
	switch {
	case isUnknown(t), a.strict&StrictNulls == 0 && a.anyOf(t, isNull):
		return false
	case a.anyOf(t, overlapsNumber):
		return a.strict&StrictMaybes != 0 && !t.Benevolent() || a.allOf(t, isNumber)
	}
	return a.anyOf(t, a.convertsToAnyNumber) && a.allOf(t, func(atom types.Type) bool {
		return a.convertsToAnyNumber(atom) || isNull(atom) || isBoolean(atom)
	})
}

func overlapsNumber(atom types.Type) bool {
	return isNumber(atom) || atom.Kind() == types.KindScalar || atom.Kind() == types.KindNumeric
}

func (a *Analyzer) convertsToAnyNumber(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindString:
		return atom.StringFlags()&(types.Numeric|types.DecimalInt) == types.Numeric
	case types.KindNamed:
		return a.convertsToNumber(atom.Class())
	}
	return false
}

func (a *Analyzer) nullableArrayOrObject(t types.Type) bool {
	if isUnknown(t) || isNull(t) {
		return false
	}
	ar := a.arena
	return a.check.Contains(ar.Union(casts[token.ArrayCast](ar), ar.Null()), t) || a.check.Contains(ar.Union(ar.Object(), ar.Null()), t)
}

func (a *Analyzer) numberObjectCompares(object, other types.Type) bool {
	return slices.ContainsFunc(numberObjects[:], func(o numberObject) bool {
		return a.cb.Version() >= o.since && a.allNumberObjects(o, object) && (o.comparesFloats || !a.allOf(other, isFloat))
	})
}

func (a *Analyzer) operandOf(op token.Kind) func(types.Type) bool {
	if op != token.Plus {
		return a.arithmeticOperand
	}
	return func(atom types.Type) bool { return isArray(atom) || a.arithmeticOperand(atom) }
}

func (a *Analyzer) hasNoResult(op token.Kind, l, r types.Type) bool {
	if !numericOperators[op] || isUnknown(l) || isUnknown(r) || l.Kind() == types.KindNever || r.Kind() == types.KindNever {
		return false
	}
	l, r = a.operandsToCheck(op, a.uncalled(l), a.uncalled(r))
	return a.operationFails(op, l, r)
}

func (a *Analyzer) operandsToCheck(op token.Kind, l, r types.Type) (types.Type, types.Type) {
	keep := a.operandOf(op)
	left, right := a.toCheck(l, keep), a.toCheck(r, keep)
	if op != token.Plus {
		return left, right
	}
	if l.Benevolent() && a.anyOf(left, isArray) && !a.partlyArray(right) {
		left = a.partsToCheck(left, func(atom types.Type) bool { return !a.operationFails(op, atom, right) })
	}
	if r.Benevolent() && a.anyOf(right, isArray) && !a.partlyArray(left) {
		right = a.partsToCheck(right, func(atom types.Type) bool { return !a.operationFails(op, left, atom) })
	}
	return left, right
}

func (a *Analyzer) partlyAdds(l, r types.Type) bool {
	return a.infersAsPsalm() && a.strict&StrictMaybes != 0 && a.anyOf(l, isArray) && a.anyOf(r, isArray) && (a.partlyArray(l) || a.partlyArray(r))
}

func (a *Analyzer) partlyArray(t types.Type) bool { return a.anyOf(t, isArray) && !a.allOf(t, isArray) }

func (a *Analyzer) operandToCheck(t types.Type, keep func(types.Type) bool) types.Type {
	if a.strict&StrictMaybes != 0 {
		return t
	}
	return a.partsToCheck(t, keep)
}

func (a *Analyzer) operationFails(op token.Kind, l, r types.Type) bool {
	if number, other, ok := a.numberObjectOperation(op, l, r); ok {
		return !a.numberObjectAccepts(number, other)
	}
	switch op {
	case token.Pow:
		return a.anyOf(l, func(base types.Type) bool { return a.powerBaseFails(base, r) })
	case token.Plus:
		if fails, decided := a.arrayAdditionFails(l, r); decided {
			return fails
		}
	case token.Ampersand, token.BitwiseOr, token.BitwiseXor:
		if a.anyOf(l, isString) && a.anyOf(r, isString) {
			return !a.allOf(l, isString) || !a.allOf(r, isString)
		}
	}
	return !a.calculable(l) || !a.calculable(r) || divides(op) && a.zeroDivisor(r)
}

// calculable takes an array-key for a number only on its own: PHPStan lets it pass as a loose
// type, which it no longer is beside a null where every part of a type counts.
func (a *Analyzer) calculable(t types.Type) bool {
	return a.allOf(t, a.arithmeticOperand) && (a.strict&StrictMaybes == 0 || !t.IsUnion() || !a.anyOf(t, isArrayKey))
}

type numberObject struct {
	class          string
	since          token.Version
	ops            [token.NumKinds]bool
	unaryOps       [token.NumKinds]bool
	comparesFloats bool
}

var numberObjects = [...]numberObject{
	{
		class: token.TextGMP,
		ops: [token.NumKinds]bool{
			token.Plus: true, token.Minus: true, token.Asterisk: true, token.Slash: true, token.Pow: true, token.Percent: true,
			token.Ampersand: true, token.BitwiseOr: true, token.BitwiseXor: true, token.ShiftLeft: true, token.ShiftRight: true,
		},
		unaryOps:       [token.NumKinds]bool{token.Minus: true, token.Plus: true, token.Tilde: true},
		comparesFloats: true,
	},
	{
		class: token.TextBcNumber,
		since: token.PHP84,
		ops: [token.NumKinds]bool{
			token.Plus: true, token.Minus: true, token.Asterisk: true, token.Slash: true, token.Pow: true, token.Percent: true,
		},
		unaryOps: [token.NumKinds]bool{token.Minus: true, token.Plus: true},
	},
}

func (a *Analyzer) numberObjectUnary(op token.Kind, operand types.Type) (numberObject, bool) {
	for _, number := range numberObjects {
		if number.unaryOps[op] && a.cb.Version() >= number.since && a.allNumberObjects(number, operand) {
			return number, true
		}
	}
	return numberObject{}, false
}

func (a *Analyzer) numberObjectOperation(op token.Kind, l, r types.Type) (number numberObject, other types.Type, ok bool) {
	for _, number := range numberObjects {
		if !number.ops[op] || a.cb.Version() < number.since {
			continue
		}
		switch {
		case a.allNumberObjects(number, l):
			return number, r, true
		case a.allNumberObjects(number, r):
			return number, l, true
		}
	}
	return numberObject{}, types.Type{}, false
}

func (a *Analyzer) allNumberObjects(number numberObject, t types.Type) bool {
	return a.allOf(t, func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(atom.Class())
		return ok && k.Extends(number.class)
	})
}

func (a *Analyzer) numberObjectAccepts(number numberObject, other types.Type) bool {
	return a.allOf(other, isInt) || a.allOf(other, numericString) || a.allNumberObjects(number, other)
}

func (a *Analyzer) powerBaseFails(base, exponent types.Type) bool {
	switch base.Kind() {
	case types.KindMixed, types.KindArray, types.KindList, types.KindShape, types.KindIterable, types.KindResource:
		return true
	case types.KindCallable:
		return base.Form() != types.Closure || a.allOf(exponent, powerNonObject)
	case types.KindNamed:
		_, known := a.classNamed(base.Class())
		return known && a.allOf(exponent, powerNonObject)
	case types.KindEnumCase, types.KindIntersection, types.KindObjectShape:
		return a.allOf(exponent, powerNonObject)
	case types.KindStringLit:
		return !lexer.IsNumeric(base.Literal()) || !a.allOf(exponent, powerScalarExponent)
	case types.KindClassStringLit:
		return true
	}
	return powerNonObject(base) && !a.allOf(exponent, powerScalarExponent)
}

func powerNonObject(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindNull, types.KindBool, types.KindTrue, types.KindFalse, types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit,
		types.KindString, types.KindStringLit, types.KindClassString, types.KindClassStringLit, types.KindScalar, types.KindNumeric, types.KindArrayKey,
		types.KindArray, types.KindList, types.KindShape, types.KindResource:
		return true
	}
	return false
}

func powerScalarExponent(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindMixed, types.KindObject, types.KindNamed, types.KindEnumCase, types.KindIntersection, types.KindObjectShape, types.KindCallable,
		types.KindIterable, types.KindArray, types.KindList, types.KindShape, types.KindResource, types.KindClassStringLit:
		return false
	case types.KindStringLit:
		return lexer.IsNumeric(atom.Literal())
	}
	return true
}

func (a *Analyzer) arrayAdditionFails(l, r types.Type) (fails, decided bool) {
	leftArrays, rightArrays := a.anyOf(l, isArray), a.anyOf(r, isArray)
	leftOnly, rightOnly := a.allOf(l, isArray), a.allOf(r, isArray)
	switch {
	case !leftArrays && !rightArrays:
		return false, false
	case leftOnly && rightArrays, rightOnly && leftArrays:
		return false, true
	case leftArrays && rightArrays:
		return !a.allOf(l, plusable) || !a.allOf(r, plusable), true
	}
	return true, true
}

func plusable(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindNull, types.KindResource, types.KindObject, types.KindNamed, types.KindEnumCase, types.KindIntersection, types.KindCallable:
		return false
	}
	return true
}

func divides(op token.Kind) bool { return op == token.Slash || op == token.Percent }

func (a *Analyzer) zeroDivisor(divisor types.Type) bool {
	return a.allOf(divisor, finiteScalar) && a.anyOf(a.asNumber(divisor), isZeroNumber)
}

func finiteScalar(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindNull, types.KindTrue, types.KindFalse, types.KindBool, types.KindIntLit, types.KindFloatLit, types.KindStringLit:
		return true
	}
	return false
}

func (a *Analyzer) checkedMixed(t types.Type) bool {
	return isUnknown(t) && !a.uncheckedMixed(t)
}

func (a *Analyzer) uncheckedTemplate(t types.Type) bool {
	return unboundTemplate(t) && a.strict&StrictMixed == 0
}

func (a *Analyzer) arithmeticOperand(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindArray, types.KindList, types.KindShape, types.KindIterable, types.KindObject, types.KindEnumCase, types.KindResource, types.KindScalar, types.KindCallable:
		return false
	case types.KindNamed:
		return a.convertsToNumber(atom.Class())
	case types.KindTemplate:
		return isUnknown(atom.Bound()) || a.anyOf(a.expand(atom.Bound()), a.arithmeticOperand)
	case types.KindStringLit, types.KindString:
		return numericString(atom)
	case types.KindClassString, types.KindClassStringLit:
		return false
	case types.KindArrayKey:
		return !a.infersAsPsalm()
	}
	return true
}

func numericString(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindStringLit:
		return lexer.IsNumeric(atom.Literal())
	case types.KindString:
		return atom.StringFlags()&types.Numeric != 0
	}
	return false
}

func (a *Analyzer) yielded(at ast.Span, key, value types.Type) {
	if a.fn.returns.IsNil() || !a.enabled.has(InvalidYield) && !a.observingTemplates() {
		return
	}
	if a.fn.yields[0].IsNil() {
		a.fn.yields[0], a.fn.yields[1] = a.keyValue(a.declaredReturn())
	}
	a.yieldPart(at, a.fn.yields[1], value)
	a.yieldPart(at, a.fn.yields[0], key)
}

func (a *Analyzer) delegated(at ast.Span, from types.Type) {
	if a.fn.returns.IsNil() || !a.enabled.has(InvalidDelegation) {
		return
	}
	taken, sent := a.generatorPart(from, generatorSend), a.generatorPart(a.declaredReturn(), generatorSend)
	if !taken.IsNil() && a.refused(taken, sent) {
		a.breach(InvalidDelegation, at, msgDelegation, taken, a.fn.subject, sent)
	}
}

func (a *Analyzer) refused(declared, given types.Type) bool {
	switch a.accepts(declared, given) {
	case acceptsAll:
		return false
	case acceptsSome:
		return a.strict&StrictMaybes != 0
	}
	return true
}

func (a *Analyzer) yieldPart(at ast.Span, declared, given types.Type) {
	if isUnknown(declared) || declared.Kind() == types.KindNever {
		return
	}
	a.sentTo(declared, given)
	if a.refused(declared, given) {
		a.report(Issue{Code: InvalidYield, Span: at, subject: a.fn.subject, types: [2]types.Type{given, declared}})
	}
}

func (a *Analyzer) echoed(e ast.Expr, s *scope) {
	a.convertsToString(a.expr(e, s), token.Echo.Text(), e.Span())
}

func (a *Analyzer) checkUnsetOffsets(vars ast.Nodes[ast.Expr], s *scope) {
	if !a.reports(codes(InvalidOffsetUnset)) {
		return
	}
	for _, v := range vars.All() {
		for d, ok := ast.As[ast.ArrayDimFetch](v); ok && !d.Dim().IsNil() && !a.checkUnsetOffset(d, s); {
			d, ok = ast.As[ast.ArrayDimFetch](d.Array())
		}
	}
}

func (a *Analyzer) checkUnsetOffset(d ast.ArrayDimFetch, s *scope) bool {
	read := a.clone(s)
	a.quiet++
	container := a.expr(d.Array(), read)
	key := a.keyAmong(a.evaluate(d.Dim(), read), container).typ
	a.quiet--
	a.release(read)
	if isUnknown(container) || !a.unsetsText(container) && (isUnknown(key) || !a.lacksOffset(container, key)) {
		return false
	}
	a.report(typed(InvalidOffsetUnset, d.Span(), key.String(), container))
	return true
}

func (a *Analyzer) unsetsText(container types.Type) bool {
	return a.infersAsPsalm() && a.anyOf(container, isString)
}

func (a *Analyzer) lacksOffset(container, key types.Type) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(container, a.typeBuf)
	return len(a.typeBuf) > mark && !slices.ContainsFunc(a.typeBuf[mark:], func(atom types.Type) bool {
		if !a.offsetAccessible(atom) {
			return a.maybeOffsetAccessible(atom)
		}
		return !numberOrText(atom) && a.atomPresence(atom, key) != absent
	})
}

func (a *Analyzer) unsetOffset(e ast.Expr, s *scope) {
	a.onlyAssigned(e, s)
	if v, ok := dimRoot(e); ok {
		s.unlink(ast.VariableName(a.src.Text, v))
	}
	if _, offset := ast.As[ast.ArrayDimFetch](e); offset {
		a.propertyOffsetModified(e, s)
	}
	if e.Kind() == ast.KindVariable {
		a.noteReleased(e, a.expr(e, s))
	} else {
		a.unsetWithin(e, s)
		outer, whole := a.enterUnset(e), a.testedWhole
		a.testedWhole = e.ID()
		a.noteReleased(e, a.expr(e, s))
		a.testedWhole = whole
		a.leaveUndefinedRead(outer)
	}
	if path, ok := a.pathOf(e); ok {
		s.dropPath(path)
	}
	a.createdBeneath(e, s)
	d, ok := ast.As[ast.ArrayDimFetch](e)
	if !ok {
		return
	}
	if d.Dim().IsNil() || !repeatable(e) {
		a.impureAt()
		return
	}
	key, container, ok := a.unsetIn(d, s)
	if !ok || !a.inert(container.typ) {
		a.impureAt()
	}
	if !ok {
		if v, ok := dimRoot(e); ok {
			s.variableWritten(ast.VariableName(a.src.Text, v))
		}
		return
	}
	left := container.with(key, a.withoutOffset)
	for {
		outer, nested := ast.As[ast.ArrayDimFetch](d.Array())
		if !nested {
			break
		}
		if outer.Dim().IsNil() {
			return
		}
		d = outer
		if key, container, ok = a.unsetIn(d, s); !ok {
			return
		}
		held := key.typ
		left = container.with(left, func(array, rest types.Type) types.Type { return a.withHeld(array, held, rest) })
	}
	name, ok := a.stateKey(d.Array())
	if !ok {
		return
	}
	remove := func() {
		if d.Array().Kind() == ast.KindVariable {
			s.set(name, left)
			a.referenceWritten(name, e.Span(), s)
			return
		}
		a.overwrite(d.Array(), left, s)
	}
	if !literalKey(key.typ) {
		remove()
		return
	}
	a.rewriteOffset(dimWrite{container: name, array: container.typ, key: key.typ, count: countMayShrink}, s, remove)
	if a.holdsAnyOffset(name, s) {
		a.refineNonEmpty(d.Array(), s)
	}
}

func (a *Analyzer) createdBeneath(target ast.Expr, s *scope) {
	for e := inner(target); !e.IsNil(); e = inner(e) {
		if e.Kind() != ast.KindPropertyFetch || !a.reportedWithin(e.Span(), undeclaredCodes, e.Span()) {
			continue
		}
		if path, ok := a.pathOf(e); ok {
			s.narrowPath(path, certain(a.arena.Mixed(types.MixedAny)))
		}
	}
}

func (a *Analyzer) holdsAnyOffset(container string, s *scope) bool {
	return s.vars.any(pathVariable, func(v *variable) bool {
		offset, below := strings.CutPrefix(v.name, container)
		return below && strings.HasPrefix(offset, dimOpen) && a.neverNull(v.typ)
	})
}

func (a *Analyzer) unsetIn(d ast.ArrayDimFetch, s *scope) (key, container valued, ok bool) {
	if v, named := ast.As[ast.Variable](d.Array()); named {
		if held, found := s.get(ast.VariableName(a.src.Text, v)); !found || held.maybe {
			return valued{}, valued{}, false
		}
	}
	a.quiet++
	container = a.evaluate(d.Array(), s)
	key = a.evaluate(d.Dim(), s).each(a.arena.CastKey)
	a.quiet--
	return key, container, !isUnknown(container.typ) && !key.typ.IsNil()
}

// withHeld gives a container one of whose items lost an offset. Where the item was not there
// or was null, PHP leaves it so.
func (a *Analyzer) withHeld(container, key, value types.Type) types.Type {
	ar := a.arena
	return ar.Map(container, func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindShape:
			spec := atom.Spec()
			for i, item := range spec.Items {
				switch {
				case types.Equal(item.Key(), key):
					spec.Items[i] = ar.ShapeItem(item.Key(), a.leftIn(item.Value(), value), item.Optional())
				case a.check.MayBeKey(key, item.Key()):
					spec.Items[i] = ar.ShapeItem(item.Key(), ar.Union(item.Value(), a.leftIn(item.Value(), value)), item.Optional())
				}
			}
			return ar.Shape(spec), true
		case types.KindList:
			return ar.BoundedList(atom.KeyBound(), ar.Union(atom.Value(), a.leftIn(atom.Value(), value)), sizeOf(atom.NonEmpty())), true
		case types.KindArray:
			return ar.Array(atom.Key(), ar.Union(atom.Value(), a.leftIn(atom.Value(), value)), sizeOf(atom.NonEmpty())), true
		}
		return atom, true
	})
}

// leftIn takes the null out of what unset() left in an item that is never null, as it only
// stands for the item not being there.
func (a *Analyzer) leftIn(held, left types.Type) types.Type {
	if isUnknown(held) || a.anyOf(held, isNull) {
		return left
	}
	return a.nonNull(left)
}

func (a *Analyzer) withoutOffset(container, key types.Type) types.Type {
	ar := a.arena
	literal := literalKey(key)
	if !a.infersAsPsalm() && a.anyOf(container, scalarContainer) {
		return ar.UnresolvedMixed()
	}
	return ar.Map(a.uncalled(container), func(atom types.Type) (types.Type, bool) {
		switch atom.Kind() {
		case types.KindShape:
			return a.shapeWithoutOffset(atom, key, literal), true
		case types.KindIntersection:
			parts := make([]types.Type, 0, atom.Len())
			for part := range atom.Elems() {
				parts = append(parts, a.withoutOffset(part, key))
			}
			return ar.Intersection(parts...), true
		case types.KindArray, types.KindList:
			arrayKey, value := a.keyValue(atom)
			switch {
			case !literal:
				return ar.Array(arrayKey, value, types.MaybeEmpty), true
			case !a.check.Contains(arrayKey, key):
				return atom, true
			case arrayKey.Kind() == types.KindArrayKey, a.greatestIndex(arrayKey, key):
				return ar.Array(arrayKey, value, types.MaybeEmpty), true
			}
			if left := a.check.Subtract(ar, arrayKey, key, &a.cases); left.Kind() != types.KindNever {
				return ar.Array(left, value, types.MaybeEmpty), true
			}
			return ar.Shape(types.ShapeSpec{}), true
		}
		return atom, true
	})
}

// greatestIndex tells whether no key of an array is greater than one, which then tells
// what comes after them also when its item is gone.
func (a *Analyzer) greatestIndex(keys, key types.Type) bool {
	bound, ok := intBounds(a.filter(keys, isInt))
	return ok && bound.HasMax && key.Kind() == types.KindIntLit && bound.Max == key.IntValue()
}

func scalarContainer(t types.Type) bool {
	return !isNull(t) && !isArray(t) && notObject(t.Kind())
}

func (a *Analyzer) shapeWithoutOffset(shape, key types.Type, literal bool) types.Type {
	ar := a.arena
	spec := shape.Spec()
	items := make([]types.Type, 0, len(spec.Items))
	changed := spec.Unsealed && (spec.RestKey.IsNil() || !a.check.Disjoint(key, spec.RestKey))
	for _, item := range spec.Items {
		switch {
		case literal && types.Equal(item.Key(), key):
			changed = true
			continue
		case !literal && a.check.MayBeKey(key, item.Key()):
			changed = true
			item = ar.ShapeItem(item.Key(), item.Value(), true)
		}
		items = append(items, item)
	}
	if !changed {
		return shape
	}
	spec.Items, spec.List, spec.NonEmpty = items, false, false
	left := ar.Shape(spec)
	if next, ok := a.nextKeyKept(shape, left); ok {
		spec.NextKey = next
		return ar.Shape(spec)
	}
	return left
}

// nextKeyKept gives the key that appending to a shape goes on from where another one is
// left of it, unless what is left tells as much.
func (a *Analyzer) nextKeyKept(shape, left types.Type) (next types.Type, kept bool) {
	if shape.Unsealed() {
		return types.Type{}, false
	}
	var before, after [spareIndexes]int64
	counted, ok := a.nextIndexes(before[:0], shape)
	if !ok {
		return a.arena.Int(), true
	}
	if told, ok := a.nextIndexes(after[:0], left); ok && slices.Equal(told, counted) {
		return types.Type{}, false
	}
	return a.oneOfIndexes(counted), true
}

func (a *Analyzer) oneOfIndexes(indexes []int64) types.Type {
	index := a.arena.Never()
	for _, i := range indexes {
		index = a.arena.Union(index, a.arena.IntLit(i))
	}
	return index
}

var iteratorCodes = codes(InvalidIterator, PossiblyInvalidIterator)

func (a *Analyzer) iterated(t types.Type, at ast.Span, s *scope) {
	if a.neverIterates(t) {
		a.report(described(EmptyIterator, at, t))
	}
	if isUnknown(t) {
		if !a.uncheckedMixed(t) {
			a.report(described(MixedIterator, at, t))
		}
		return
	}
	if !a.stopsAtUndeclared(t, at, s) {
		a.checkIterable(t, at)
	}
}

func (a *Analyzer) checkIterable(t types.Type, at ast.Span) {
	if isUnknown(t) || !a.reports(iteratorCodes) {
		return
	}
	switch checked, fits, misses := a.iterability(t); {
	case misses == 0 && !a.anyOf(checked, a.maybeIterable):
	case fits == 0:
		a.report(described(InvalidIterator, at, checked))
	default:
		a.report(described(PossiblyInvalidIterator, at, checked))
	}
}

func (a *Analyzer) maybeIterable(atom types.Type) bool {
	return a.checksUndeclared(atom) && !a.iterableAtom(atom)
}

func (a *Analyzer) checksUndeclared(atom types.Type) bool {
	return a.strict&StrictMaybes != 0 && !a.infersAsPsalm() && a.unknownObject(atom)
}

func (a *Analyzer) iterability(t types.Type) (checked types.Type, fits, misses int) {
	checked = a.toCheck(a.expand(t), a.iterableAtom)
	if checked.IsUnion() && a.strict&StrictNulls == 0 {
		checked = a.without(checked, types.KindNull)
	}
	fits, misses = tally(checked, a.iterates)
	return checked, fits, misses
}

func tally(t types.Type, fits func(types.Type) bool) (fitting, missing int) {
	for atom := range t.Atoms() {
		if fits(atom) {
			fitting++
		} else {
			missing++
		}
	}
	return fitting, missing
}

func (a *Analyzer) iterates(atom types.Type) bool {
	switch {
	case unboundTemplate(atom):
		return a.strict&StrictMixed == 0
	case isTemplate(atom):
		return a.allOf(a.expand(atom.Bound()), a.iterates)
	case isUnknown(atom), atom.Kind() == types.KindNever, a.unknownClass(atom):
		return true
	case atom.Kind() == types.KindObject, atom.Kind() == types.KindObjectShape:
		return a.strict&StrictMaybes == 0
	}
	return a.iterableAtom(atom)
}

func (a *Analyzer) notIterable(t types.Type) bool {
	if isUnknown(t) {
		return a.checkedMixed(t)
	}
	checked, fits, misses := a.iterability(t)
	return misses > 0 && (fits == 0 || a.strict&StrictMaybes != 0) || !a.allOf(checked, ofClass) && a.anyOf(checked, a.maybeIterable)
}

func (a *Analyzer) neverIterates(t types.Type) bool {
	return a.anyOf(t, types.IsEmptyShape) && a.allOf(t, func(atom types.Type) bool { return types.IsEmptyShape(atom) || scalarOrNull(atom) })
}

func (a *Analyzer) iterableAtom(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindRecursive:
		return a.allOf(a.arena.Unfold(atom), a.iterableAtom)
	case types.KindTemplate:
		return isUnknown(atom.Bound()) || a.allOf(atom.Bound(), a.iterableAtom)
	case types.KindConditional:
		return a.allOf(atom.Then(), a.iterableAtom) && a.allOf(atom.Else(), a.iterableAtom)
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.iterableAtom(part) {
				return true
			}
		}
		return false
	}
	return a.iterable(atom)
}

var invocationCodes = codes(InvalidFunctionCall, PossiblyInvalidFunctionCall)

func (a *Analyzer) invocable(t types.Type, at ast.Span, s *scope) {
	if a.uncheckedMixed(t) || a.stopsAtUndeclared(t, at, s) || !a.reports(invocationCodes) {
		return
	}
	t = a.toCheck(a.expand(t), a.invokes)
	if a.infersAsPsalm() && callableOfUnknownTemplate(t) {
		a.report(described(PossiblyInvalidFunctionCall, at, t))
		return
	}
	var yes, no, maybe int
	for atom := range t.Atoms() {
		if a.uncheckedMixed(atom) || a.uncheckedTemplate(atom) {
			return
		}
		if atom.Kind() == types.KindNull && a.strict&StrictNulls == 0 || atom.Kind() == types.KindNever {
			continue
		}
		switch a.callability(atom) {
		case types.AlwaysTruthy:
			yes++
		case types.AlwaysFalsy:
			no++
		default:
			maybe++
		}
	}
	switch {
	case no > 0 && yes == 0 && maybe == 0:
		a.report(described(InvalidFunctionCall, at, t))
	case (no > 0 || maybe > 0) && !a.inTrait():
		a.report(described(PossiblyInvalidFunctionCall, at, t))
	}
}

func callableOfUnknownTemplate(t types.Type) bool {
	if t.Kind() != types.KindIntersection || !isCallable(t.At(0)) || isClosure(t.At(0)) {
		return false
	}
	for part := range t.Elems() {
		if unboundTemplate(part) {
			return true
		}
	}
	return false
}

func (a *Analyzer) uninvokable(atom types.Type) bool {
	return a.callability(atom) == types.AlwaysFalsy && (atom.Kind() != types.KindNamed || a.isFinal(atom))
}

func (a *Analyzer) callability(atom types.Type) types.Truth {
	switch atom.Kind() {
	case types.KindCallable:
		return types.AlwaysTruthy
	case types.KindNamed:
		if a.unknownClass(atom) {
			return types.MaybeTruthy
		}
		if strings.EqualFold(atom.Class(), token.TextClosure) || a.cb.Invokable(atom.Class()) {
			return types.AlwaysTruthy
		}
		return types.AlwaysFalsy
	case types.KindString:
		if atom.StringFlags()&types.CallableString != 0 {
			return types.AlwaysTruthy
		}
		return types.MaybeTruthy
	case types.KindStringLit:
		return a.cb.NamesCallable(atom.Literal())
	case types.KindShape:
		return a.callableArray(atom).truth()
	case types.KindTemplate:
		if isUnknown(atom.Bound()) {
			return types.MaybeTruthy
		}
		return a.callability(atom.Bound())
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.callability(part) == types.AlwaysTruthy {
				return types.AlwaysTruthy
			}
		}
		return types.MaybeTruthy
	case types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit, types.KindBool, types.KindTrue, types.KindFalse,
		types.KindNull, types.KindVoid, types.KindEnumCase, types.KindResource:
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

func (a *Analyzer) unaryOperand(u ast.Unary, given types.Type) {
	t := a.operandType(given)
	if a.uncheckedMixed(t) || t.Kind() == types.KindNever || !a.enabled.has(InvalidUnaryOperand) {
		return
	}
	if isUnknown(t) {
		a.report(typed(InvalidUnaryOperand, u.Span(), u.Op().Text(), given))
		return
	}
	check, surely := a.arithmeticOperand, a.surelyNumeric
	if u.Op() == token.Tilde {
		check = func(atom types.Type) bool {
			return isNumber(atom) || isString(atom) || atom.Kind() == types.KindArrayKey
		}
		surely = check
	}
	if !a.anyOf(a.toCheck(t, check), check) {
		a.report(typed(InvalidUnaryOperand, u.Span(), u.Op().Text(), given))
		return
	}
	a.provenOperand(u.Op(), t, surely, u.Span())
}

func (a *Analyzer) stepOperand(op token.Kind, t types.Type, at ast.Span) {
	if !a.enabled.has(InvalidStepOperand) || t.Kind() == types.KindNever {
		return
	}
	if a.checkedMixed(t) {
		a.report(typed(InvalidStepOperand, at, op.Text(), t))
		return
	}
	steps := func(atom types.Type) bool { return a.steps(op, atom) }
	if a.strict&StrictNulls == 0 && t.IsUnion() && !steps(a.arena.Null()) {
		t = a.without(t, types.KindNull)
	}
	if isUnknown(t) {
		return
	}
	if !a.misfits(a.toCheck(t, steps), steps) {
		a.provenOperand(op, t, func(atom types.Type) bool { return atom.Kind() != types.KindArrayKey && steps(atom) }, at)
		return
	}
	a.report(typed(InvalidStepOperand, at, op.Text(), t))
}

func (a *Analyzer) steps(op token.Kind, atom types.Type) bool {
	strictDecrement := a.cb.Version() >= token.PHP83
	switch atom.Kind() {
	case types.KindMixed, types.KindNumeric, types.KindArrayKey:
		return true
	case types.KindNull:
		return op == token.Increment || !strictDecrement
	case types.KindBool, types.KindTrue, types.KindFalse:
		return !strictDecrement
	case types.KindNamed:
		return a.steppedObject(atom.Class())
	}
	if isNumber(atom) {
		return true
	}
	if !stringLike(atom) {
		return false
	}
	deprecated := strictDecrement
	if op == token.Increment {
		deprecated = a.cb.Version() >= token.PHP85
	}
	return !deprecated && !a.infersAsPsalm() || numericString(atom)
}

func (a *Analyzer) steppedObject(class string) bool {
	k, ok := a.classNamed(class)
	return !ok || k.Extends(token.TextSimpleXMLElement) || slices.ContainsFunc(numberObjects[:], func(o numberObject) bool {
		return a.cb.Version() >= o.since && k.Extends(o.class)
	})
}

var throwCodes = codes(InvalidThrow, PossiblyInvalidThrow)

func (a *Analyzer) thrown(t types.Type, at ast.Span, s *scope) {
	if a.uncheckedMixed(t) || isUnknown(t) && a.infersAsPsalm() || !a.reports(throwCodes) {
		return
	}
	t = a.expand(t)
	if a.strict&StrictMaybes == 0 && a.allOf(t, plainObject) || a.undeclaredObjects(t, at, s) {
		return
	}
	t = a.toCheck(t, a.throwable)
	fits, misses := 0, 0
	for atom := range t.Atoms() {
		switch {
		case atom.Kind() == types.KindNull && a.strict&StrictNulls == 0, a.uncheckedMixed(atom), atom.Kind() == types.KindNever, a.uncheckedTemplate(atom):
		case a.throwable(atom):
			fits++
		default:
			misses++
		}
	}
	switch {
	case misses == 0:
	case fits == 0:
		a.report(described(InvalidThrow, at, t))
	default:
		a.report(described(PossiblyInvalidThrow, at, t))
	}
}

func (a *Analyzer) instanceTarget(class ast.Expr, t types.Type) {
	if !a.enabled.has(InvalidInstanceOf) || a.allOf(t, a.instanceTestable) || t.IsNil() {
		return
	}
	a.report(typed(InvalidInstanceOf, class.Span(), class.Span().Text(a.src.Text), t))
}

func (a *Analyzer) instanceTestable(atom types.Type) bool {
	switch {
	case isObject(atom), isString(atom), a.uncheckedMixed(atom), unresolved(atom):
		return true
	case unboundTemplate(atom):
		return a.strict&StrictMixed == 0
	case isTemplate(atom):
		return a.allOf(atom.Bound(), a.instanceTestable)
	}
	switch atom.Kind() {
	case types.KindCallable:
		return atom.Form() == types.Closure
	case types.KindClassString, types.KindClassStringLit, types.KindObjectShape, types.KindEnumCase, types.KindNever, types.KindConditional:
		return true
	}
	return false
}

func (a *Analyzer) undeclaredObjects(t types.Type, at ast.Span, s *scope) bool {
	if a.anyOf(t, isArray) {
		return false
	}
	t = a.expand(t)
	if a.strict&StrictNulls == 0 && t.IsUnion() {
		t = a.without(t, types.KindNull)
	}
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	a.typeBuf = a.receivers(t, a.typeBuf)
	objects := a.typeBuf[mark:]
	if slices.ContainsFunc(objects, func(object types.Type) bool { return !ofClass(object) }) {
		return false
	}
	unknown := false
	for _, object := range objects {
		if !isIntersection(object) {
			unknown = a.undeclaredObject(t, object, at, s) || unknown
			continue
		}
		for part := range object.Elems() {
			unknown = a.undeclaredObject(t, part, at, s) || unknown
		}
	}
	return unknown
}

func ofClass(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindNamed, types.KindEnumCase:
		return true
	case types.KindCallable:
		return atom.Form() == types.Closure
	case types.KindIntersection:
		return anyPart(atom, ofClass)
	}
	return false
}

func (a *Analyzer) undeclaredObject(value, object types.Type, at ast.Span, s *scope) bool {
	if object.Kind() != types.KindNamed {
		return false
	}
	if k, ok := a.classNamed(object.Class()); ok && (k.Decl().Kind() != symbols.Trait || a.inTrait()) {
		return false
	}
	if !guarded(s, names.Class, object.Class()) {
		a.report(Issue{Code: NonExistentClass, Span: at, subject: subject{value: value}, name: object.Class()})
	}
	return true
}

func (a *Analyzer) stopsAtUndeclared(t types.Type, at ast.Span, s *scope) bool {
	return !a.infersAsPsalm() && a.undeclaredObjects(t, at, s)
}

func (a *Analyzer) throwable(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindNamed:
		return a.cb.Extends(atom.Class(), token.TextThrowable)
	case types.KindTemplate:
		return !isUnknown(atom.Bound()) && a.allOf(atom.Bound(), a.throwable)
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.throwable(part) {
				return true
			}
		}
	}
	return false
}

func (a *Analyzer) neverNull(t types.Type) bool {
	return !t.IsNil() && a.allOf(t, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindNull, types.KindVoid, types.KindNever, types.KindConditional, types.KindParamRef:
			return false
		case types.KindMixed:
			return atom.Mixed() == types.MixedNonNull || atom.Mixed() == types.MixedTruthy
		case types.KindTemplate:
			return !isUnknown(atom.Bound()) && a.neverNull(atom.Bound())
		}
		return !unresolved(atom)
	})
}

func (a *Analyzer) listPresence(list, key types.Type) presence {
	bound := list.KeyBound()
	if bound.IsNil() || a.anyOf(key, func(k types.Type) bool { return a.check.Contains(bound, k) }) {
		return maybePresent
	}
	return absent
}

var arrayKeyCodes = codes(InvalidArrayOffset, PossiblyInvalidArrayOffset)

func (a *Analyzer) arrayKey(array, key types.Type, dim ast.Expr) {
	if dim.IsNil() || isUnknown(array) || a.uncheckedMixed(key) || a.unknownResult(key) || !a.reports(arrayKeyCodes) {
		return
	}
	arrays, others := 0, 0
	for atom := range array.Atoms() {
		switch {
		case isArray(atom):
			arrays++
		case atom.Kind() == types.KindIterable:
			arrays++
			others++
		case atom.Kind() == types.KindNull && a.strict&StrictNulls == 0:
		default:
			others++
		}
	}
	if arrays == 0 {
		return
	}
	fits, ok := a.keyFits(key)
	if ok && fits == acceptsNone && others > 0 {
		fits = acceptsSome
	}
	a.invalidKey(key, fits, ok, dim)
}

func (a *Analyzer) keyHeld(array, key types.Type) acceptance {
	if a.allOf(array, isListed) {
		if a.anyOf(key, isString) && !a.openKey(key) {
			return acceptsSome
		}
		return startsBefore(key)
	}
	if array.IsUnion() || array.Kind() != types.KindArray || a.anyOf(key, isUnknown) || a.keysByValue(array.Key()) {
		return acceptsAll
	}
	fits := a.accepts(array.Key(), key)
	if fits == acceptsNone && a.accepts(key, array.Key()) != acceptsNone {
		return acceptsSome
	}
	return fits
}

func (a *Analyzer) keysByValue(keys types.Type) bool {
	return isUnknown(keys) || a.anyOf(keys, func(key types.Type) bool {
		return isTemplate(key) || literalKey(key) || key.Kind() == types.KindClassStringLit || key.Kind() == types.KindInt && key.Range() != types.Range{}
	})
}

func startsBefore(position types.Type) acceptance {
	if position.Kind() != types.KindInt {
		return acceptsAll
	}
	if r := position.Range(); r.HasMin && r.Min < 0 && (!r.HasMax || r.Max >= 0) {
		return acceptsSome
	}
	return acceptsAll
}

func (a *Analyzer) createdKey(d ast.ArrayDimFetch, container, key types.Type) {
	if d.Dim().IsNil() || !dimRooted(d) || a.uncheckedMixed(key) || a.unknownResult(key) || !a.reports(arrayKeyCodes) || a.anyOf(container, isArray) || !a.becomesArray(container) {
		return
	}
	fits, ok := a.keyFits(key)
	if fits == acceptsNone && a.anyOf(container, isPresent) {
		fits = acceptsSome
	} else if fits == acceptsSome && !a.reports(codes(UnprovenOffset)) {
		return
	}
	a.invalidKey(key, fits, ok, d.Dim())
}

func (a *Analyzer) becomesArray(container types.Type) bool {
	if a.strict&StrictNulls == 0 {
		return a.allOf(container, isFalseOrNull)
	}
	return a.anyOf(container, isFalseOrNull)
}

func (a *Analyzer) literalKey(key types.Type, e ast.Expr) {
	if a.uncheckedMixed(key) || a.unknownResult(key) || !a.reports(arrayKeyCodes) {
		return
	}
	fits, ok := a.keyFits(key)
	a.invalidKey(key, fits, ok, e)
}

func (a *Analyzer) invalidKey(key types.Type, fits acceptance, known bool, e ast.Expr) {
	switch {
	case !known:
	case fits == acceptsNone:
		a.report(typed(InvalidArrayOffset, e.Span(), e.Span().Text(a.src.Text), key))
	case fits == acceptsSome:
		a.report(typed(PossiblyInvalidArrayOffset, e.Span(), e.Span().Text(a.src.Text), key))
	}
}

func (a *Analyzer) neverRefusedAsKey(key types.Type) bool {
	return a.check.Disjoint(key, a.arena.MixedArray(types.MaybeEmpty)) && a.check.Disjoint(key, a.arena.Object())
}

// keyFits tells how a key fits an array. PHP takes all but arrays and objects, while PHPStan
// reports an unknown key also where both are ruled out.
func (a *Analyzer) keyFits(key types.Type) (acceptance, bool) {
	if kind := key.Kind(); kind == types.KindIntLit || kind == types.KindStringLit || a.infersUndeclared() && isUnknown(key) && a.neverRefusedAsKey(key) {
		return acceptsAll, true
	}
	if isUnknown(key) {
		return acceptsSome, true
	}
	valid, invalid := 0, 0
	nullable := a.strict&StrictNulls == 0 && !a.allOf(key, isNull)
	checked := a.expand(key)
	if checked.Benevolent() {
		checked = a.toCheck(checked, a.validArrayKey)
	}
	for i := range checked.NumAtoms() {
		atom := checked.Atom(i)
		switch {
		case unresolved(atom), atom.Kind() == types.KindConditional, atom.Kind() == types.KindObject && a.strict&StrictMaybes == 0,
			unboundTemplate(atom) && a.strict&StrictMixed == 0, a.uncheckedMixed(atom):
			return acceptsAll, false
		case unboundTemplate(atom), isUnknown(atom), isTemplate(atom) && !a.validArrayKey(atom), atom.Kind() == types.KindScalar,
			atom.Kind() == types.KindCallable && atom.Form() != types.Closure:
			valid++
			invalid++
		case a.validArrayKey(atom):
			valid++
		case nullable && isNull(atom):
		default:
			invalid++
		}
	}
	switch {
	case invalid == 0:
		return acceptsAll, true
	case valid == 0:
		return acceptsNone, true
	}
	return acceptsSome, true
}

func (a *Analyzer) castsKeys() bool { return a.features&rejectsCastKeys != rejectsCastKeys }

func (a *Analyzer) validArrayKey(atom types.Type) bool {
	switch atom.Kind() {
	case types.KindInt, types.KindIntLit, types.KindString, types.KindStringLit, types.KindClassString, types.KindClassStringLit,
		types.KindArrayKey, types.KindNever:
		return true
	case types.KindBool, types.KindTrue, types.KindFalse:
		return a.castsKeys()
	case types.KindFloat, types.KindFloatLit:
		return a.castsKeys() && a.cb.Version() < token.PHP81
	case types.KindNull:
		return a.castsKeys() && a.cb.Version() < token.PHP85
	case types.KindTemplate:
		return atom.Bound().IsNil() || atom.Bound().NumAtoms() > 0 && allAtoms(atom.Bound(), a.validArrayKey)
	case types.KindIntersection:
		for part := range atom.Elems() {
			if a.validArrayKey(part) {
				return true
			}
		}
	}
	return false
}

func allAtoms(t types.Type, test func(types.Type) bool) bool {
	for atom := range t.Atoms() {
		if !test(atom) {
			return false
		}
	}
	return true
}
