package composer

import (
	"cmp"
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/token"
)

//go:embed schema/composer-schema.json
var composerSchemaJSON string

var loadSchema = sync.OnceValues(func() (*schema, error) { return compileSchema(composerSchemaJSON) })

func checkSchema(data []byte) error {
	s, err := loadSchema()
	if err != nil {
		return err
	}
	doc, err := decodePHPJSON(string(data))
	if err != nil {
		return err
	}
	v := validator{schema: s, doc: doc}
	if violation := v.check(jsonRoot, s.root); violation != nil {
		return violation.err()
	}
	return nil
}

type typeSet uint8

const (
	typeNull typeSet = 1 << iota
	typeBoolean
	typeInteger
	typeNumber
	typeString
	typeArray
	typeObject
)

const (
	typeNameNull    = "null"
	typeNameBoolean = "boolean"
	typeNameInteger = "integer"
	typeNameNumber  = "number"
	typeNameString  = "string"
	typeNameArray   = "array"
	typeNameObject  = "object"

	wordingNull    = typeNameNull
	wordingBoolean = "a boolean"
	wordingInteger = "an integer"
	wordingFloat   = "a float"
	wordingNumber  = "a number"
	wordingString  = "a string"
	wordingArray   = "an array"
	wordingObject  = "an object"
	wordingOr      = " or "
)

var schemaTypes = [...]struct {
	name    string
	set     typeSet
	wording string
}{
	{typeNameNull, typeNull, wordingNull},
	{typeNameBoolean, typeBoolean, wordingBoolean},
	{typeNameInteger, typeInteger, wordingInteger},
	{typeNameNumber, typeNumber, wordingNumber},
	{typeNameString, typeString, wordingString},
	{typeNameArray, typeArray, wordingArray},
	{typeNameObject, typeObject, wordingObject},
}

var valueKinds = [...]struct {
	types   typeSet
	wording string
}{
	kindNull:   {typeNull, wordingNull},
	kindBool:   {typeBoolean, wordingBoolean},
	kindInt:    {typeInteger | typeNumber, wordingInteger},
	kindFloat:  {typeNumber, wordingFloat},
	kindString: {typeString, wordingString},
	kindArray:  {typeArray, wordingArray},
	kindObject: {typeObject, wordingObject},
}

func (t typeSet) wording() string {
	var words []string
	for _, st := range schemaTypes {
		if t&st.set != 0 {
			words = append(words, st.wording)
		}
	}
	return strings.Join(words, wordingOr)
}

type schemaFormat struct {
	name  string
	valid func(string) bool
}

const (
	formatNameURI   = "uri"
	formatNameEmail = "email"
)

var schemaFormats = [...]schemaFormat{
	{formatNameURI, validURI},
	{formatNameEmail, validEmail},
}

type additionalKind uint8

const (
	additionalAllowed additionalKind = iota
	additionalForbidden
	additionalSchema
)

const (
	noSchema       int32 = -1
	definitionBusy int32 = -2
)

const (
	noLimit = -1
	noIndex = -1

	inlineSchemaProperty = "$schema"
)

type schemaProperty struct {
	name string
	node int32
}

type schemaPatternProperty struct {
	pattern pcrePattern
	node    int32
}

type bound struct {
	set   bool
	value int64
}

type schemaNode struct {
	types             typeSet
	required          []string
	not               int32
	allOf             []int32
	anyOf             []int32
	oneOf             []int32
	enum              int32
	items             int32
	minItems          int
	properties        []schemaProperty
	patternProperties []schemaPatternProperty
	additional        additionalKind
	additionalNode    int32
	minProperties     int
	maxProperties     int
	pattern           *pcrePattern
	patternSource     string
	format            *schemaFormat
	minimum           bound
	maximum           bound
}

func newSchemaNode() schemaNode {
	return schemaNode{
		not:            noSchema,
		enum:           noSchema,
		items:          noSchema,
		additionalNode: noSchema,
		minItems:       noLimit,
		minProperties:  noLimit,
		maxProperties:  noLimit,
	}
}

type schema struct {
	doc   *jsonDoc
	nodes []schemaNode
	root  int32
}

const (
	kwType                 = "type"
	kwProperties           = "properties"
	kwPatternProperties    = "patternProperties"
	kwAdditionalProperties = "additionalProperties"
	kwItems                = "items"
	kwEnum                 = "enum"
	kwRequired             = "required"
	kwAllOf                = "allOf"
	kwAnyOf                = "anyOf"
	kwOneOf                = "oneOf"
	kwNot                  = "not"
	kwRef                  = "$ref"
	kwPattern              = "pattern"
	kwFormat               = "format"
	kwMinimum              = "minimum"
	kwMaximum              = "maximum"
	kwMinItems             = "minItems"
	kwMinProperties        = "minProperties"
	kwMaxProperties        = "maxProperties"
	kwDefinitions          = "definitions"
	kwSchema               = inlineSchemaProperty
	kwDescription          = "description"
	kwDefault              = "default"
	kwExample              = "example"
	kwTitle                = "title"
	kwDeprecated           = "deprecated"
	kwComment              = "$comment"

	refDefinitionsPrefix = "#/definitions/"

	errSchemaCompile    = "compiling Composer's JSON schema: %w"
	errSchemaKeyword    = "keyword %s holds %s, which phpkit does not evaluate"
	errSchemaUnknown    = "keyword %s is not one phpkit evaluates"
	errSchemaRef        = "$ref %s does not name a definition"
	errSchemaRefCycle   = "$ref %s refers to itself"
	errSchemaNotSchema  = "a subschema is %s, not an object"
	errSchemaBounds     = "minimum or maximum on a schema that admits %s"
	errSchemaType       = "type %s is not a JSON schema type"
	errSchemaFormat     = "format %s is not one phpkit evaluates"
	errSchemaViolation  = "property %s %s: %w"
	errSchemaRootReason = "the document %s: %w"

	reasonType          = "is %s, but %s is required"
	reasonRequired      = "is required but missing"
	reasonAdditional    = "is not an allowed property"
	reasonPattern       = "does not match the regex pattern %s"
	reasonFormat        = "is not a valid %s"
	reasonEnum          = "is not one of the allowed values"
	reasonNot           = "matches a schema it must not match"
	reasonAnyOf         = "matches none of the allowed schemas"
	reasonOneOf         = "matches %d of the schemas, but exactly one is required"
	reasonMinItems      = "has %d items, but at least %d are required"
	reasonMinProperties = "has %d properties, but at least %d are required"
	reasonMaxProperties = "has %d properties, but at most %d are allowed"
	reasonMinimum       = "is below the minimum %d"
	reasonMaximum       = "is above the maximum %d"

	pathSeparator = token.CharDot
	indexOpen     = token.CharLeftBracket
	indexClose    = token.CharRightBracket
)

type schemaCompiler struct {
	doc         *jsonDoc
	definitions int32
	defs        map[string]int32
	nodes       []schemaNode
}

func compileSchema(src string) (*schema, error) {
	doc, err := decodePHPJSON(src)
	if err != nil {
		return nil, fmt.Errorf(errSchemaCompile, err)
	}
	c := schemaCompiler{doc: doc, definitions: noSchema, defs: map[string]int32{}}
	if doc.values[jsonRoot].kind == kindObject {
		if defs, ok := doc.member(jsonRoot, kwDefinitions); ok {
			c.definitions = defs
		}
	}
	root, err := c.compile(jsonRoot)
	if err != nil {
		return nil, fmt.Errorf(errSchemaCompile, err)
	}
	return &schema{doc: doc, nodes: c.nodes, root: root}, nil
}

func (c *schemaCompiler) compile(v int32) (int32, error) {
	if kind := c.doc.values[v].kind; kind != kindObject {
		return 0, fmt.Errorf(errSchemaNotSchema, valueKinds[kind].wording)
	}
	if ref, ok := c.doc.member(v, kwRef); ok {
		return c.ref(ref)
	}
	idx := c.reserve()
	return idx, c.fill(idx, v)
}

func (c *schemaCompiler) reserve() int32 {
	c.nodes = append(c.nodes, newSchemaNode())
	return int32(len(c.nodes) - 1)
}

func (c *schemaCompiler) ref(v int32) (int32, error) {
	ref := c.doc.values[v]
	name, ok := strings.CutPrefix(ref.s, refDefinitionsPrefix)
	if ref.kind != kindString || !ok || c.definitions == noSchema {
		return 0, fmt.Errorf(errSchemaRef, ref.s)
	}
	if idx, done := c.defs[name]; done {
		if idx == definitionBusy {
			return 0, fmt.Errorf(errSchemaRefCycle, ref.s)
		}
		return idx, nil
	}
	def, ok := c.doc.member(c.definitions, name)
	if !ok || c.doc.values[def].kind != kindObject {
		return 0, fmt.Errorf(errSchemaRef, ref.s)
	}
	if inner, isRef := c.doc.member(def, kwRef); isRef {
		c.defs[name] = definitionBusy
		idx, err := c.ref(inner)
		c.defs[name] = idx
		return idx, err
	}
	idx := c.reserve()
	c.defs[name] = idx
	return idx, c.fill(idx, def)
}

func (c *schemaCompiler) fill(idx, v int32) error {
	node := newSchemaNode()
	for _, m := range c.doc.membersOf(v) {
		if err := c.keyword(&node, m); err != nil {
			return err
		}
	}
	if (node.minimum.set || node.maximum.set) && (node.types == 0 || node.types&^(typeInteger|typeNumber) != 0) {
		return fmt.Errorf(errSchemaBounds, node.types.wording())
	}
	c.nodes[idx] = node
	return nil
}

func (c *schemaCompiler) keyword(node *schemaNode, m jsonMember) error {
	val := c.doc.values[m.value]
	var err error
	switch m.key {
	case kwType:
		node.types, err = c.types(m.value)
	case kwProperties:
		node.properties, err = c.properties(m)
	case kwPatternProperties:
		node.patternProperties, err = c.patternProperties(m)
	case kwAdditionalProperties:
		err = c.additional(node, m.value)
	case kwItems:
		node.items, err = c.compile(m.value)
	case kwEnum:
		node.enum, err = m.value, c.expect(m, kindArray)
	case kwRequired:
		node.required, err = c.strings(m)
	case kwAllOf:
		node.allOf, err = c.schemas(m)
	case kwAnyOf:
		node.anyOf, err = c.schemas(m)
	case kwOneOf:
		node.oneOf, err = c.schemas(m)
	case kwNot:
		node.not, err = c.compile(m.value)
	case kwPattern:
		err = c.pattern(node, m)
	case kwFormat:
		node.format, err = c.format(m)
	case kwMinimum:
		node.minimum, err = bound{set: true, value: val.i}, c.expect(m, kindInt)
	case kwMaximum:
		node.maximum, err = bound{set: true, value: val.i}, c.expect(m, kindInt)
	case kwMinItems:
		node.minItems, err = int(val.i), c.expect(m, kindInt)
	case kwMinProperties:
		node.minProperties, err = int(max(val.i, 0)), c.expect(m, kindInt)
	case kwMaxProperties:
		node.maxProperties, err = int(max(val.i, 0)), c.expect(m, kindInt)
	case kwDefinitions, kwSchema, kwDescription, kwDefault, kwExample, kwTitle, kwDeprecated, kwComment:
	default:
		err = fmt.Errorf(errSchemaUnknown, m.key)
	}
	return err
}

func (c *schemaCompiler) expect(m jsonMember, kind valueKind) error {
	if got := c.doc.values[m.value].kind; got != kind {
		return fmt.Errorf(errSchemaKeyword, m.key, valueKinds[got].wording)
	}
	return nil
}

func (c *schemaCompiler) types(v int32) (typeSet, error) {
	val := c.doc.values[v]
	if val.kind == kindString {
		return typeNamed(val.s)
	}
	if val.kind != kindArray {
		return 0, fmt.Errorf(errSchemaKeyword, kwType, valueKinds[val.kind].wording)
	}
	var set typeSet
	for _, m := range c.doc.membersOf(v) {
		item := c.doc.values[m.value]
		if item.kind != kindString {
			return 0, fmt.Errorf(errSchemaKeyword, kwType, valueKinds[item.kind].wording)
		}
		t, err := typeNamed(item.s)
		if err != nil {
			return 0, err
		}
		set |= t
	}
	return set, nil
}

func typeNamed(name string) (typeSet, error) {
	for _, st := range schemaTypes {
		if st.name == name {
			return st.set, nil
		}
	}
	return 0, fmt.Errorf(errSchemaType, name)
}

func (c *schemaCompiler) properties(m jsonMember) ([]schemaProperty, error) {
	if err := c.expect(m, kindObject); err != nil {
		return nil, err
	}
	members := c.doc.membersOf(m.value)
	props := make([]schemaProperty, 0, len(members))
	for _, prop := range members {
		node, err := c.compile(prop.value)
		if err != nil {
			return nil, err
		}
		props = append(props, schemaProperty{name: prop.key, node: node})
	}
	return props, nil
}

func (c *schemaCompiler) patternProperties(m jsonMember) ([]schemaPatternProperty, error) {
	if err := c.expect(m, kindObject); err != nil {
		return nil, err
	}
	members := c.doc.membersOf(m.value)
	props := make([]schemaPatternProperty, 0, len(members))
	for _, prop := range members {
		pattern, err := compilePCRE(prop.key)
		if err != nil {
			return nil, err
		}
		node, err := c.compile(prop.value)
		if err != nil {
			return nil, err
		}
		props = append(props, schemaPatternProperty{pattern: pattern, node: node})
	}
	return props, nil
}

func (c *schemaCompiler) additional(node *schemaNode, v int32) error {
	val := c.doc.values[v]
	switch {
	case val.kind == kindBool && val.b:
		node.additional = additionalAllowed
	case val.kind == kindBool:
		node.additional = additionalForbidden
	default:
		idx, err := c.compile(v)
		node.additional, node.additionalNode = additionalSchema, idx
		return err
	}
	return nil
}

func (c *schemaCompiler) strings(m jsonMember) ([]string, error) {
	if err := c.expect(m, kindArray); err != nil {
		return nil, err
	}
	members := c.doc.membersOf(m.value)
	out := make([]string, 0, len(members))
	for _, item := range members {
		if err := c.expect(jsonMember{key: m.key, value: item.value}, kindString); err != nil {
			return nil, err
		}
		out = append(out, c.doc.values[item.value].s)
	}
	return out, nil
}

func (c *schemaCompiler) schemas(m jsonMember) ([]int32, error) {
	if err := c.expect(m, kindArray); err != nil {
		return nil, err
	}
	members := c.doc.membersOf(m.value)
	out := make([]int32, 0, len(members))
	for _, item := range members {
		idx, err := c.compile(item.value)
		if err != nil {
			return nil, err
		}
		out = append(out, idx)
	}
	return out, nil
}

func (c *schemaCompiler) pattern(node *schemaNode, m jsonMember) error {
	if err := c.expect(m, kindString); err != nil {
		return err
	}
	source := c.doc.values[m.value].s
	pattern, err := compilePCRE(source)
	if err != nil {
		return err
	}
	node.pattern, node.patternSource = &pattern, source
	return nil
}

func (c *schemaCompiler) format(m jsonMember) (*schemaFormat, error) {
	if err := c.expect(m, kindString); err != nil {
		return nil, err
	}
	name := c.doc.values[m.value].s
	for i := range schemaFormats {
		if schemaFormats[i].name == name {
			return &schemaFormats[i], nil
		}
	}
	return nil, fmt.Errorf(errSchemaFormat, name)
}

type pathSegment struct {
	key   string
	index int
}

type schemaViolation struct {
	path   []pathSegment
	reason string
}

func violation(format string, args ...any) *schemaViolation {
	return &schemaViolation{reason: fmt.Sprintf(format, args...)}
}

func (v *schemaViolation) within(segment pathSegment) *schemaViolation {
	v.path = append(v.path, segment)
	return v
}

func keySegment(key string) pathSegment { return pathSegment{key: key, index: noIndex} }

func (v *schemaViolation) err() error {
	if len(v.path) == 0 {
		return fmt.Errorf(errSchemaRootReason, v.reason, ErrSchema)
	}
	var b strings.Builder
	for _, segment := range slices.Backward(v.path) {
		if segment.index != noIndex {
			b.WriteByte(indexOpen)
			b.WriteString(strconv.Itoa(segment.index))
			b.WriteByte(indexClose)
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(pathSeparator)
		}
		b.WriteString(segment.key)
	}
	return fmt.Errorf(errSchemaViolation, b.String(), v.reason, ErrSchema)
}

type validator struct {
	schema *schema
	doc    *jsonDoc
}

func (v validator) check(val, node int32) *schemaViolation {
	n := &v.schema.nodes[node]
	value := v.doc.values[val]
	if value.kind == kindObject {
		for _, key := range n.required {
			if _, ok := v.doc.member(val, key); !ok {
				return violation(reasonRequired).within(keySegment(key))
			}
		}
	}
	if n.types != 0 && n.types&valueKinds[value.kind].types == 0 {
		return violation(reasonType, valueKinds[value.kind].wording, n.types.wording())
	}
	if n.not != noSchema && v.check(val, n.not) == nil {
		return violation(reasonNot)
	}
	for _, s := range n.allOf {
		if f := v.check(val, s); f != nil {
			return f
		}
	}
	if len(n.anyOf) > 0 && v.matching(val, n.anyOf, 1) == 0 {
		return violation(reasonAnyOf)
	}
	if len(n.oneOf) > 0 {
		if matched := v.matching(val, n.oneOf, len(n.oneOf)); matched != 1 {
			return violation(reasonOneOf, matched)
		}
	}
	if f := v.checkKind(val, n); f != nil {
		return f
	}
	if n.enum != noSchema && !v.inEnum(val, n.enum) {
		return violation(reasonEnum)
	}
	return nil
}

func (v validator) matching(val int32, schemas []int32, enough int) int {
	matched := 0
	for _, s := range schemas {
		if v.check(val, s) == nil {
			matched++
			if matched == enough {
				break
			}
		}
	}
	return matched
}

func (v validator) checkKind(val int32, n *schemaNode) *schemaViolation {
	value := v.doc.values[val]
	switch value.kind {
	case kindArray:
		return v.checkArray(val, n)
	case kindObject:
		return v.checkObject(val, n)
	case kindString:
		if n.pattern != nil && !n.pattern.matches(value.s) {
			return violation(reasonPattern, n.patternSource)
		}
		if n.format != nil && !n.format.valid(value.s) {
			return violation(reasonFormat, n.format.name)
		}
	case kindInt:
		return checkBounds(n, func(b int64) int { return cmp.Compare(value.i, b) })
	case kindFloat:
		return checkBounds(n, func(b int64) int { return cmp.Compare(value.f, float64(b)) })
	}
	return nil
}

func checkBounds(n *schemaNode, compare func(int64) int) *schemaViolation {
	if n.minimum.set && compare(n.minimum.value) < 0 {
		return violation(reasonMinimum, n.minimum.value)
	}
	if n.maximum.set && compare(n.maximum.value) > 0 {
		return violation(reasonMaximum, n.maximum.value)
	}
	return nil
}

func (v validator) checkArray(val int32, n *schemaNode) *schemaViolation {
	items := v.doc.membersOf(val)
	if n.minItems != noLimit && len(items) < n.minItems {
		return violation(reasonMinItems, len(items), n.minItems)
	}
	if n.items == noSchema {
		return nil
	}
	for i, item := range items {
		if f := v.check(item.value, n.items); f != nil {
			return f.within(pathSegment{index: i})
		}
	}
	return nil
}

func (v validator) checkObject(val int32, n *schemaNode) *schemaViolation {
	members := v.doc.membersOf(val)
	for _, pp := range n.patternProperties {
		for _, m := range members {
			if !pp.pattern.matches(m.key) {
				continue
			}
			if f := v.check(m.value, pp.node); f != nil {
				return f.within(keySegment(m.key))
			}
		}
	}
	for _, p := range n.properties {
		if mv, ok := v.doc.member(val, p.name); ok {
			if f := v.check(mv, p.node); f != nil {
				return f.within(keySegment(p.name))
			}
		}
	}
	for _, m := range members {
		if f := v.checkAdditional(m, n); f != nil {
			return f.within(keySegment(m.key))
		}
	}
	if n.minProperties != noLimit && len(members) < n.minProperties {
		return violation(reasonMinProperties, len(members), n.minProperties)
	}
	if n.maxProperties != noLimit && len(members) > n.maxProperties {
		return violation(reasonMaxProperties, len(members), n.maxProperties)
	}
	return nil
}

func (v validator) checkAdditional(m jsonMember, n *schemaNode) *schemaViolation {
	if n.additional == additionalAllowed || n.declares(m.key) {
		return nil
	}
	if n.additional == additionalSchema {
		return v.check(m.value, n.additionalNode)
	}
	if m.key == inlineSchemaProperty {
		return nil
	}
	return violation(reasonAdditional)
}

func (n *schemaNode) declares(key string) bool {
	for _, p := range n.properties {
		if p.name == key {
			return true
		}
	}
	for _, pp := range n.patternProperties {
		if pp.pattern.matches(key) {
			return true
		}
	}
	return false
}

func (v validator) inEnum(val, enum int32) bool {
	for _, m := range v.schema.doc.membersOf(enum) {
		if phpDeepEqual(v.doc, val, v.schema.doc, m.value) {
			return true
		}
	}
	return false
}

func phpDeepEqual(a *jsonDoc, av int32, b *jsonDoc, bv int32) bool {
	x, y := a.values[av], b.values[bv]
	xScalar, yScalar := x.kind.scalar(), y.kind.scalar()
	switch {
	case x.kind == kindNull && y.kind == kindNull:
		return true
	case xScalar && yScalar && x.kind.numeric() && y.kind.numeric():
		return x.float() == y.float()
	case xScalar && yScalar:
		return x.kind == y.kind && x.b == y.b && x.s == y.s
	case xScalar != yScalar, x.kind != y.kind, x.count != y.count:
		return false
	case x.kind == kindArray:
		ym := b.membersOf(bv)
		for i, m := range a.membersOf(av) {
			if !phpDeepEqual(a, m.value, b, ym[i].value) {
				return false
			}
		}
		return true
	}
	for _, m := range a.membersOf(av) {
		other, ok := b.member(bv, m.key)
		if !ok || !phpDeepEqual(a, m.value, b, other) {
			return false
		}
	}
	return true
}

func (k valueKind) scalar() bool {
	return k == kindBool || k == kindInt || k == kindFloat || k == kindString
}

func (k valueKind) numeric() bool { return k == kindInt || k == kindFloat }

func (v jsonValue) float() float64 {
	if v.kind == kindInt {
		return float64(v.i)
	}
	return v.f
}
