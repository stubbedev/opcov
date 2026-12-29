package analyzer

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionChr                     = "chr"
	functionOrd                     = "ord"
	functionPow                     = "pow"
	functionMbDetectOrder           = "mb_detect_order"
	functionXMLElementHandler       = "xml_set_element_handler"
	functionXMLTextHandler          = "xml_set_character_data_handler"
	functionXMLInstructionHandler   = "xml_set_processing_instruction_handler"
	functionXMLDefaultHandler       = "xml_set_default_handler"
	functionXMLUnparsedHandler      = "xml_set_unparsed_entity_decl_handler"
	functionXMLNotationHandler      = "xml_set_notation_decl_handler"
	functionXMLExternalHandler      = "xml_set_external_entity_ref_handler"
	functionXMLNamespaceHandler     = "xml_set_start_namespace_decl_handler"
	functionXMLNamespaceLeftHandler = "xml_set_end_namespace_decl_handler"
	methodGetConstant               = "getConstant"
	constantFetchSerialize          = "FETCH_SERIALIZE"
	classSplTempFileObject          = "SplTempFileObject"

	prefixMb             = "mb_"
	targetEncodingParam  = "to_encoding"
	charsetParam         = "charset"
	handlerParam         = "handler"
	modeParam            = "mode"
	fetchModeParam       = "fetchMode"
	escapeParam          = "escape"
	encodingBase64       = "BASE64"
	encodingHTML         = "HTML"
	encodingHTMLEntities = "HTML-ENTITIES"
	encodingQPrint       = "Quoted-Printable"
	encodingQPrintAlias  = "qprint"
	encodingUUEncode     = "UUENCODE"

	writtenEncoding    = "%s() with an encoding that is not of characters"
	writtenManyBytes   = "%s() of a string that is not one byte"
	writtenNoByte      = "%s() of a number that is not from 0 to 255"
	writtenNotCallable = "%s() with a string that is not callable"
	writtenZeroPower   = "%s() of 0 with a negative exponent"
	writtenNullKey     = "%s() of the key null"
	writtenNoConstant  = "ReflectionClass::getConstant() of a missing constant"
	writtenSerialized  = "%s::%s() in the mode PDO::FETCH_SERIALIZE"
	writtenNoEscape    = "SplFileObject::%s() without $escape"
	syntaxZeroPower    = "raising 0 to a negative power"
	syntaxTraitAccess  = "accessing a static member of the trait %s itself"
	largestDigit       = 9
	fgetcsvEscapeGiven = 3
	fputcsvEscapeGiven = 4
)

type argumentRule struct {
	written string
	since   token.Version
	holds   func(a *Analyzer, fn codex.Member, args []argument) bool
}

var (
	encodingRule    = argumentRule{writtenEncoding, token.PHP82, givesNoCharacters}
	nullKeyRule     = argumentRule{writtenNullKey, token.PHP85, looksForNull}
	notCallableRule = argumentRule{writtenNotCallable, token.PHP84, givesNoCallable}

	argumentRules = map[string]argumentRule{
		functionArrayKeyExists:          nullKeyRule,
		functionKeyExists:               nullKeyRule,
		functionChr:                     {writtenNoByte, token.PHP85, givesNoByte},
		functionOrd:                     {writtenManyBytes, token.PHP85, givesManyBytes},
		functionPow:                     {writtenZeroPower, token.PHP84, givesZeroPower},
		functionXMLElementHandler:       notCallableRule,
		functionXMLTextHandler:          notCallableRule,
		functionXMLInstructionHandler:   notCallableRule,
		functionXMLDefaultHandler:       notCallableRule,
		functionXMLUnparsedHandler:      notCallableRule,
		functionXMLNotationHandler:      notCallableRule,
		functionXMLExternalHandler:      notCallableRule,
		functionXMLNamespaceHandler:     notCallableRule,
		functionXMLNamespaceLeftHandler: notCallableRule,
	}

	settingEncodings  = [...]string{functionMbInternalEncoding, functionMbHTTPOutput, functionMbRegexEncoding, functionMbPreferredMimeName, functionMbDetectOrder}
	encodingParams    = [...]string{encodingParameter, targetEncodingParam, charsetParam}
	fetchModeParams   = [...]string{modeParam, fetchModeParam}
	contentEncodings  = [...]string{encodingBase64, encodingHTML, encodingHTMLEntities, encodingQPrint, encodingQPrintAlias, encodingUUEncode}
	csvEscapePosition = map[string]int{functionFgetcsv: fgetcsvEscapeGiven, functionFputcsv: fputcsvEscapeGiven}
)

func argumentRuleOf(fn string) (argumentRule, bool) {
	if strings.HasPrefix(fn, prefixMb) {
		return encodingRule, !slices.Contains(settingEncodings[:], fn)
	}
	rule, ok := argumentRules[fn]
	return rule, ok
}

func (a *Analyzer) deprecatedArguments(fn codex.Member, args []argument, at ast.Span) {
	rule, ok := argumentRuleOf(fn.Name())
	if ok && a.deprecates(rule.since) && rule.holds(a, fn, args) {
		a.report(named(DeprecatedUsage, at, fmt.Sprintf(rule.written, fn.Name())))
	}
}

func (a *Analyzer) surely(t types.Type, holds func(types.Type) bool) bool {
	return !t.IsNil() && t.Kind() != types.KindNever && a.allOf(t, holds)
}

func givesNoCharacters(a *Analyzer, fn codex.Member, args []argument) bool {
	for i, arg := range args {
		p, ok := memberParam(fn, i, arg.name)
		if ok && !arg.unpack && slices.Contains(encodingParams[:], p.Name()) && a.surely(arg.typ, encodesContent) {
			return true
		}
	}
	return false
}

func encodesContent(t types.Type) bool {
	return isTextLiteral(t) && slices.ContainsFunc(contentEncodings[:], func(name string) bool { return strings.EqualFold(name, t.Literal()) })
}

func givesNoCallable(a *Analyzer, fn codex.Member, args []argument) bool {
	for i, arg := range args {
		p, ok := memberParam(fn, i, arg.name)
		if ok && !arg.unpack && strings.HasSuffix(p.Name(), handlerParam) && a.surely(arg.typ, a.namesNothingCallable) {
			return true
		}
	}
	return false
}

func (a *Analyzer) namesNothingCallable(t types.Type) bool {
	if !isTextLiteral(t) {
		return t.Kind() == types.KindFalse
	}
	_, found := a.cb.Function(t.Literal())
	return !found && !strings.Contains(t.Literal(), token.TextDoubleColon)
}

func givesNoByte(a *Analyzer, _ codex.Member, args []argument) bool {
	return len(args) == 1 && !args[0].unpack && a.surely(args[0].typ, func(t types.Type) bool {
		if isInt(t) {
			held := t.Range()
			return held.HasMax && held.Max < 0 || held.HasMin && held.Min > math.MaxUint8
		}
		number, ok := scalarNumber(t)
		return ok && !a.strictTypes && (number <= -1 || number >= math.MaxUint8+1)
	})
}

func givesManyBytes(a *Analyzer, _ codex.Member, args []argument) bool {
	return len(args) == 1 && !args[0].unpack && a.surely(args[0].typ, func(t types.Type) bool {
		return isTextLiteral(t) && len(t.Literal()) != 1 || !a.strictTypes && isIntLit(t) && (t.IntValue() < 0 || t.IntValue() > largestDigit)
	})
}

func looksForNull(a *Analyzer, _ codex.Member, args []argument) bool {
	return len(args) > 0 && !args[0].unpack && a.surely(args[0].typ, isNull)
}

func givesZeroPower(a *Analyzer, fn codex.Member, args []argument) bool {
	if len(args) != fn.NumParams() || slices.ContainsFunc(args, func(arg argument) bool { return arg.unpack }) {
		return false
	}
	base, exponent := args[0], args[1]
	if base.name == fn.Param(1).Name() || exponent.name == fn.Param(0).Name() {
		base, exponent = exponent, base
	}
	return a.zeroPower(base.typ, exponent.typ)
}

func (a *Analyzer) zeroPower(base, exponent types.Type) bool {
	return a.surely(base, isZero) && a.surely(exponent, isNegative)
}

func (a *Analyzer) zeroRaised(base, exponent types.Type, at ast.Span) {
	if a.reports(codes(DeprecatedSyntax)) && a.zeroPower(base, exponent) {
		a.deprecatedSyntax(at, syntaxZeroPower, token.PHP84)
	}
}

func scalarNumber(t types.Type) (float64, bool) {
	if isTextLiteral(t) {
		v, ok := consteval.NumericString(t.Literal())
		return v.FloatCast(), ok
	}
	v, ok := t.ScalarValue()
	return v.FloatCast(), ok
}

func isZero(t types.Type) bool {
	number, ok := scalarNumber(t)
	return ok && number == 0
}

func isNegative(t types.Type) bool {
	if isInt(t) {
		held := t.Range()
		return held.HasMax && held.Max < 0
	}
	number, ok := scalarNumber(t)
	return ok && number < 0
}

func (a *Analyzer) traitAccessed(target classTarget, ref ast.Expr) {
	if k := target.class; k != (codex.Class{}) && open(k) && !codex.ClassKeyword(ref, a.src.Text) && a.reports(codes(DeprecatedSyntax)) {
		a.deprecatedSyntax(ref.Span(), fmt.Sprintf(syntaxTraitAccess, k.Name()), token.PHP81)
	}
}

func (a *Analyzer) missingConstantRead(look codex.Lookup, receiver types.Type, args []argument, at ast.Span) {
	if a.cb.Version() < token.PHP85 || look.Name() != methodGetConstant || look.Declaring().Name() != token.TextReflectionClass || len(args) != 1 || args[0].unpack {
		return
	}
	if a.surely(args[0].typ, isTextLiteral) && a.surely(receiver, func(reflection types.Type) bool { return a.lacksConstants(reflection, args[0].typ) }) {
		a.report(named(DeprecatedUsage, at, writtenNoConstant))
	}
}

func (a *Analyzer) lacksConstants(reflection, names types.Type) bool {
	if reflection.Kind() != types.KindNamed || reflection.Len() == 0 {
		return false
	}
	return a.surely(reflection.At(0), func(reflected types.Type) bool {
		if reflected.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(reflected.Class())
		return ok && k.Decl().Flags()&symbols.Final != 0 && a.allOf(names, func(name types.Type) bool {
			_, constant := k.Constant(name.Literal())
			_, enumCase := k.Case(name.Literal())
			return !constant && !enumCase
		})
	})
}

func (a *Analyzer) serializedFetch(look codex.Lookup, args []argument, at ast.Span) {
	class := look.Declaring().Name()
	if class != classPDO && class != token.TextPDOStatement || a.cb.Version() < token.PHP81 {
		return
	}
	for i, arg := range args {
		p, ok := memberParam(look.Member(), i, arg.name)
		if ok && !arg.unpack && slices.Contains(fetchModeParams[:], p.Name()) && a.surely(arg.typ, a.serializesFetch) {
			a.report(named(DeprecatedUsage, at, fmt.Sprintf(writtenSerialized, class, look.Name())))
		}
	}
}

func (a *Analyzer) serializesFetch(mode types.Type) bool {
	pdo, ok := a.classNamed(classPDO)
	if !ok || !isIntLit(mode) {
		return false
	}
	serialize, ok := pdo.Constant(constantFetchSerialize)
	return ok && mode.IntValue()&serialize.ValueType(a.arena).IntValue() != 0
}

func (a *Analyzer) csvWithoutEscape(m ast.MethodCall, name string, object types.Type, args []argument) {
	if !a.deprecates(token.PHP84) || !a.reports(codes(DeprecatedUsage)) || !a.surely(object, freshFile) {
		return
	}
	name = strings.ToLower(name)
	given, ok := csvEscapePosition[name]
	if !ok || m.Args().RestPlaceholder() || len(args) >= given || slices.ContainsFunc(args, mayGiveEscape) || !a.keepsControl(m.Object()) {
		return
	}
	a.report(named(DeprecatedUsage, m.Span(), fmt.Sprintf(writtenNoEscape, name)))
}

func mayGiveEscape(arg argument) bool { return arg.unpack || arg.name == escapeParam }

func freshFile(t types.Type) bool {
	return t.Instance() && (t.Class() == classSplFileObject || t.Class() == classSplTempFileObject)
}

func (a *Analyzer) keepsControl(object ast.Expr) bool {
	if object.Kind() == ast.KindNew {
		return true
	}
	v, ok := ast.As[ast.Variable](object)
	if !ok || a.fn.body.IsNil() {
		return false
	}
	file, kept := ast.VariableName(a.src.Text, v), true
	var allowed []ast.NodeID
	ast.Walk(a.fn.body.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			if as := ast.Narrow[ast.Assign](n); as.Op() == token.Equals && !as.ByRef() && as.Value().Kind() == ast.KindNew {
				allowed = append(allowed, as.Target().ID())
			}
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			if name, named := codex.MemberName(call.Name(), a.src.Text); named && !strings.EqualFold(name, methodSetCSVControl) {
				allowed = append(allowed, call.Object().ID())
			}
		case ast.KindForeach:
			allowed = append(allowed, ast.Narrow[ast.Foreach](n).Subject().ID())
		case ast.KindVariable:
			kept = kept && (ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n)) != file || slices.Contains(allowed, n.ID()))
		}
		kept = kept && !a.opensScope(n)
		return kept
	})
	return kept
}
