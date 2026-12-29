package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionGmpDivQr            = "gmp_div_qr"
	functionGetDefinedConstants = "get_defined_constants"

	classPDO           = "PDO"
	methodGetAttribute = "getAttribute"
	methodFetchAll     = "fetchAll"
	pdoDriverName      = 16
	pdoFetchAssoc      = 2
	pdoFetchNum        = 3
	pdoFetchBoth       = 4

	functionStreamSelect = "stream_select"
	streamSets           = 3
	functionPcntlSignal  = "pcntl_signal"
	signalHandlerArg     = 1

	serverSelf             = "PHP_SELF"
	serverRequestTime      = "REQUEST_TIME"
	serverRequestTimeFloat = "REQUEST_TIME_FLOAT"

	envAppDebug = "APP_DEBUG"
)

// RuntimeValues types what depends on the running process, such as the superglobals, as Psalm
// does.
func RuntimeValues() Extensions {
	return Extensions{
		ReturnTypes:   []ReturnTypeExtension{runtimeReturning{}},
		ParameterOuts: []ParameterOutExtension{selectedStreams{}},
		ClosureParams: []ClosureParamsExtension{signalHandling{}},
		Globals:       []GlobalsExtension{superglobalTyping{}},
	}
}

type superglobalTyping struct{}

func (superglobalTyping) Global(ar *types.Arena, name string) (types.Type, bool) {
	switch name {
	case superServer:
		return ar.Shape(types.ShapeSpec{
			Items: []types.Type{
				ar.ShapeItem(ar.StringLit(argv), ar.List(ar.String(0), types.NonEmptySize), true),
				ar.ShapeItem(ar.StringLit(argc), ar.IntRange(types.Range{Min: 1, HasMin: true}), true),
				ar.ShapeItem(ar.StringLit(serverSelf), ar.String(types.NonEmpty), true),
				ar.ShapeItem(ar.StringLit(serverRequestTime), ar.IntRange(types.Range{Min: 1, HasMin: true}), true),
				ar.ShapeItem(ar.StringLit(serverRequestTimeFloat), ar.Float(), true),
			},
			Unsealed: true, RestKey: ar.String(types.NonEmpty), RestValue: ar.String(0),
		}), true
	case superEnv:
		return ar.Shape(types.ShapeSpec{
			Items:    []types.Type{ar.ShapeItem(ar.StringLit(envAppDebug), ar.Union(ar.Bool(), ar.String(0)), true)},
			Unsealed: true, RestKey: ar.String(types.NonEmpty), RestValue: ar.String(0),
		}), true
	case superGet, superPost, superCookie, superRequest:
		return ar.Array(ar.ArrayKey(), ar.Union(ar.String(0), ar.MixedArray(types.MaybeEmpty)), types.MaybeEmpty), true
	}
	return types.Type{}, false
}

type runtimeReturning struct{}

func (runtimeReturning) Callees() []Callee {
	return []Callee{
		{Name: functionGmpDivQr},
		{Name: functionGetDefinedConstants},
		{Name: functionPregGrep},
		{Name: functionGetObjectVars},
		{Class: classPDO, Name: methodGetAttribute},
		{Class: token.TextPDOStatement, Name: methodFetchAll},
	}
}

func (runtimeReturning) ReturnType(c Call) (types.Type, bool) {
	switch c.Callee.Name {
	case functionGmpDivQr:
		return quotientAndRemainder(c.Arena), true
	case functionGetDefinedConstants:
		return definedConstants(c), true
	case functionGetObjectVars:
		return c.Arena.Array(c.propertyNames(), c.Arena.Mixed(types.MixedAny), types.MaybeEmpty), true
	case functionPregGrep:
		return matchingValues(c)
	case methodFetchAll:
		return fetchedRows(c)
	}
	return pdoAttribute(c), true
}

// propertyNames gives the keys of the properties of an object as an array. PHP makes an
// int of the name of a dynamic property such as "5".
func (c Call) propertyNames() types.Type {
	object, ok := c.arg(0)
	switch {
	case ok && c.from.allOf(object, c.from.refusesDynamicProperties):
		return c.Arena.String(types.NonEmpty | types.NonDecimalInt)
	case ok && c.from.hidesAsPsalm() && c.from.allOf(object, c.from.declaresProperties):
		return c.Arena.String(0)
	}
	return c.Arena.ArrayKey()
}

// refusesDynamicProperties tells whether PHP throws where an object gets a property that
// its class does not declare.
func (a *Analyzer) refusesDynamicProperties(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(atom.Class())
	return ok && (k.Decl().Kind() == symbols.Enum || k.Decl().Flags()&symbols.Readonly != 0)
}

func (a *Analyzer) declaresProperties(atom types.Type) bool {
	if atom.Kind() != types.KindNamed {
		return atom.Kind() == types.KindObject
	}
	k, ok := a.classNamed(atom.Class())
	if !ok || k.Extends(token.TextStdClass) || k.Decl().Kind() == symbols.Interface {
		return false
	}
	return !lineage(k, allowsDynamicProperties)
}

func allowsDynamicProperties(c codex.ClassLike) bool {
	for attr := range c.Attributes() {
		if strings.EqualFold(attr.Name(), token.TextDynamicProperties) {
			return true
		}
	}
	return false
}

func quotientAndRemainder(ar *types.Arena) types.Type {
	number := ar.Class(token.TextGMP)
	return ar.Shape(types.ShapeSpec{Items: []types.Type{ar.ShapeItem(ar.IntLit(0), number, false), ar.ShapeItem(ar.IntLit(1), number, false)}, List: true})
}

func definedConstants(c Call) types.Type {
	ar := c.Arena
	value := ar.Union(ar.Scalar(), ar.MixedArray(types.MaybeEmpty), ar.Resource(types.AnyResource), ar.Null())
	named := ar.Array(ar.String(types.NonEmpty), value, types.NonEmptySize)
	grouped := ar.Array(ar.String(types.NonEmpty), named, types.NonEmptySize)
	switch categorized, ok := c.flagAt(0); {
	case !ok:
		return ar.Union(named, grouped)
	case categorized:
		return grouped
	}
	return named
}

func pdoAttribute(c Call) types.Type {
	ar := c.Arena
	if attribute, ok := c.arg(0); ok && isIntLit(attribute) && attribute.IntValue() == pdoDriverName {
		return ar.String(types.NonEmpty)
	}
	return ar.Union(ar.Bool(), ar.Int(), ar.String(0), ar.MixedArray(types.MaybeEmpty), ar.Null())
}

func matchingValues(c Call) (types.Type, bool) {
	a, ok := c.arrayAt(1)
	if !ok || isUnknown(a.value) {
		return types.Type{}, false
	}
	a.value = c.from.check.Intersect(c.Arena, a.value, c.Arena.String(0))
	return c.withFalse(c.kept(a, false)), true
}

func fetchedRows(c Call) (types.Type, bool) {
	ar := c.Arena
	mode, ok := c.arg(0)
	if !ok || !isIntLit(mode) {
		return types.Type{}, false
	}
	column := ar.Union(ar.Scalar(), ar.Null(), ar.Resource(types.AnyResource))
	var row types.Type
	switch mode.IntValue() {
	case pdoFetchAssoc:
		row = ar.Array(ar.String(0), column, types.MaybeEmpty)
	case pdoFetchNum:
		row = ar.List(column, types.MaybeEmpty)
	case pdoFetchBoth:
		row = ar.Array(ar.ArrayKey(), column, types.MaybeEmpty)
	default:
		return types.Type{}, false
	}
	return ar.List(row, types.MaybeEmpty), true
}

type selectedStreams struct{}

func (selectedStreams) Callees() []Callee { return []Callee{{Name: functionStreamSelect}} }

func (selectedStreams) ParameterOut(c Call, arg int) (types.Type, bool) {
	if arg >= streamSets || !c.from.anyOf(c.Args[arg], isArray) {
		return types.Type{}, false
	}
	ar := c.Arena
	key, _ := c.from.keyValue(c.from.filter(c.Args[arg], isArray))
	if isUnknown(key) {
		key = ar.ArrayKey()
	}
	return ar.Array(key, ar.Resource(types.AnyResource), types.MaybeEmpty), true
}

type signalHandling struct{}

func (signalHandling) Callees() []Callee { return []Callee{{Name: functionPcntlSignal}} }

func (signalHandling) ClosureParams(c Call, arg int) ([]types.Type, bool) {
	return []types.Type{c.Arena.Int(), c.Arena.Mixed(types.MixedAny)}, arg == signalHandlerArg
}
