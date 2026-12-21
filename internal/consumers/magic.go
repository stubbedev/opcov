package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodJSONSerialize = "jsonSerialize"
	convertedArgument   = "value"
)

type magic uint8

const (
	magicGet magic = iota
	magicSet
	magicIsset
	magicUnset
	magicCall
	magicCallStatic
	magicCount
)

var magicMethods = [magicCount]string{
	magicGet:        token.TextGet,
	magicSet:        token.TextSet,
	magicIsset:      token.TextIssetMethod,
	magicUnset:      token.TextUnsetMethod,
	magicCall:       token.TextCall,
	magicCallStatic: token.TextCallStatic,
}

var offsetMethods = [magicCount]string{
	magicGet:   "offsetGet",
	magicSet:   "offsetSet",
	magicIsset: "offsetExists",
	magicUnset: "offsetUnset",
}

func (m magic) method() string { return magicMethods[m] }

func (m magic) offset() (string, bool) { return offsetMethods[m], offsetMethods[m] != "" }

func (m magic) kind() target.Kind {
	if m == magicCall || m == magicCallStatic {
		return target.Method
	}
	return target.Property
}

func (m magic) access() index.Access {
	if m == magicSet || m == magicUnset {
		return index.Writing
	}
	return index.Reading
}

type usage uint8

const (
	usageRead usage = iota
	usageWrite
	usageUpdate
	usageCheck
	usageProbe
	usageFill
	usageRemove
	usageCount
)

var usageMagics = [usageCount][]magic{
	usageRead:   {magicGet},
	usageWrite:  {magicSet},
	usageUpdate: {magicGet, magicSet},
	usageCheck:  {magicIsset},
	usageProbe:  {magicIsset, magicGet},
	usageFill:   {magicIsset, magicGet, magicSet},
	usageRemove: {magicUnset},
}

type conversion uint8

const (
	toText conversion = iota
	toJSON
)

var conversionMethods = [...]string{toText: token.TextToString, toJSON: methodJSONSerialize}

var convertingFunctions = map[string]conversion{"strval": toText, "json_encode": toJSON}

var impliedMethods = slices.Concat(
	[]string{token.TextInvoke, conversionMethods[toText], conversionMethods[toJSON]},
	magicMethods[:],
	slices.DeleteFunc(slices.Clone(offsetMethods[:]), func(method string) bool { return method == "" }),
)

type MagicUse struct {
	Magic     magic
	Member    string
	Named     bool
	Receivers Classes
	Dispatch  Dispatch
}

func (r MagicUse) word() string { return strings.ToLower(r.Magic.method()) }

func (r MagicUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	return r
}

func (c *collector) magic(n ast.Node, m magic, member string, named bool, receivers Classes, dispatch Dispatch) {
	c.push(n, MagicUse{Magic: m, Member: member, Named: named, Receivers: receivers, Dispatch: dispatch})
}

func (c *collector) staticMagic(class ast.Expr, receivers Classes) magic {
	if c.enclosing().static {
		return magicCallStatic
	}
	if c.relative(class) {
		return magicCall
	}
	this := c.frame().class
	if this != "" && slices.ContainsFunc(receivers.Known, func(receiver string) bool { return c.h.Is(this, receiver) }) {
		return magicCall
	}
	return magicCallStatic
}

func (c *collector) relative(class ast.Expr) bool {
	if class.Kind() != ast.KindConstFetch && class.Kind() != ast.KindName {
		return false
	}
	switch strings.ToLower(c.text(class.Node())) {
	case token.TextSelf, token.TextStatic, token.TextParent:
		return true
	}
	return false
}

func (c *collector) mark(e ast.Expr, u usage) {
	switch e.Kind() {
	case ast.KindPropertyFetch, ast.KindArrayDimFetch:
		c.usages[e.ID()] = u
	case ast.KindArray:
		c.markItems(ast.Narrow[ast.Array](e).Items(), u)
	case ast.KindList:
		c.markItems(ast.Narrow[ast.List](e).Items(), u)
	}
}

func (c *collector) markItems(items ast.Nodes[ast.ArrayItem], u usage) {
	for _, item := range items.All() {
		if !item.IsNil() {
			c.mark(item.Value(), u)
		}
	}
}

func (c *collector) accessed(n ast.Node) {
	switch n.Kind() {
	case ast.KindAssign:
		assign := ast.Narrow[ast.Assign](n)
		c.mark(assign.Target(), assignedUsage(assign.Op()))
		if destructures(assign) {
			c.offsets(assign.Value().Node(), assign.Value(), usageRead)
		}
	case ast.KindUnary:
		unary := ast.Narrow[ast.Unary](n)
		if unary.Op() == token.Increment || unary.Op() == token.Decrement {
			c.mark(unary.Operand(), usageUpdate)
		}
	case ast.KindPostfix:
		c.mark(ast.Narrow[ast.Postfix](n).Operand(), usageUpdate)
	case ast.KindIsset:
		for _, value := range ast.Narrow[ast.Isset](n).Vars().All() {
			c.mark(value, usageCheck)
		}
	case ast.KindEmpty:
		c.mark(ast.Narrow[ast.Empty](n).Operand(), usageProbe)
	case ast.KindUnset:
		for _, value := range ast.Narrow[ast.Unset](n).Vars().All() {
			c.mark(value, usageRemove)
		}
	case ast.KindBinary:
		if binary := ast.Narrow[ast.Binary](n); binary.Op() == token.Coalesce {
			c.mark(binary.Left(), usageProbe)
		}
	}
}

func destructures(assign ast.Assign) bool {
	kind := assign.Target().Kind()
	return assign.Op() == token.Equals && (kind == ast.KindArray || kind == ast.KindList)
}

func (c *collector) offsets(n ast.Node, container ast.Expr, u usage) {
	receivers := c.types(container.ID())
	if len(receivers.Known) == 0 && !receivers.Open {
		return
	}
	for _, m := range usageMagics[u] {
		if method, ok := m.offset(); ok {
			c.push(n, MethodUse{Member: method, Receivers: receivers, Dispatch: Late})
		}
	}
}

func assignedUsage(op token.Kind) usage {
	switch op {
	case token.Equals:
		return usageWrite
	case token.CoalesceEqual:
		return usageFill
	}
	return usageUpdate
}

func (c *collector) converts(n ast.Node) {
	switch n.Kind() {
	case ast.KindEcho:
		for _, value := range ast.Narrow[ast.Echo](n).Exprs().All() {
			c.convert(value, toText)
		}
	case ast.KindPrint:
		c.convert(ast.Narrow[ast.Print](n).Operand(), toText)
	case ast.KindInterpolatedString:
		for _, part := range ast.Narrow[ast.InterpolatedString](n).Parts().All() {
			if part.Kind() != ast.KindStringPart {
				c.convert(part, toText)
			}
		}
	case ast.KindCast:
		if cast := ast.Narrow[ast.Cast](n); cast.Token() == token.StringCast {
			c.convert(cast.Operand(), toText)
		}
	case ast.KindBinary:
		if binary := ast.Narrow[ast.Binary](n); binary.Op() == token.Dot {
			c.convert(binary.Left(), toText)
			c.convert(binary.Right(), toText)
		}
	case ast.KindAssign:
		if assign := ast.Narrow[ast.Assign](n); assign.Op() == token.ConcatEqual {
			c.convert(assign.Target(), toText)
			c.convert(assign.Value(), toText)
		}
	}
}

func (c *collector) convertedArgument(candidates []string, args ast.ArgList) {
	for _, candidate := range candidates {
		if _, declared := c.h.Codebase().Function(candidate); !declared {
			continue
		}
		if conv, ok := convertingFunctions[strings.ToLower(candidate)]; ok {
			if value, given := scripts.Argument(args, c.source.Src, 0, convertedArgument); given {
				c.convert(value, conv)
			}
		}
		return
	}
}

func (c *collector) convert(e ast.Expr, conv conversion) {
	if !holdsObject(e) {
		return
	}
	var receivers Classes
	switch conv {
	case toText:
		if !mayBeObject(e) {
			return
		}
		receivers = c.types(e.ID())
	case toJSON:
		receivers = flattenedClasses(c.typeOf(e.ID()), c.this())
	}
	if len(receivers.Known) == 0 && !receivers.Open {
		return
	}
	c.push(e.Node(), MethodUse{Member: conversionMethods[conv], Receivers: receivers, Dispatch: Late})
}

func holdsObject(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindLiteral, ast.KindInterpolatedString, ast.KindMagicConst:
		return false
	case ast.KindBinary:
		return ast.Narrow[ast.Binary](e).Op() != token.Dot
	}
	return true
}

func mayBeObject(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindArray, ast.KindList, ast.KindClosure, ast.KindArrowFunction:
		return false
	}
	return true
}

func flattenedClasses(t types.Type, this string) Classes {
	if t.IsNil() {
		return unknownClasses()
	}
	var found collected
	flatten(&found, t, this)
	return Classes{Known: sortedSet(found.classes), Open: found.unknown}
}

func flatten(found *collected, t types.Type, this string) {
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindShape:
			for item := range atom.Elems() {
				flatten(found, item.Value(), this)
			}
		case types.KindList, types.KindArray:
			flatten(found, atom.Value(), this)
		default:
			found.atom(atom, this, readObjects)
		}
	}
}

func (m *matcher) magicUse(r MagicUse, scope index.Scope) []match {
	method := r.Magic.method()
	var found []match
	for _, d := range m.members[memberKey{target.Method, target.Method.MemberKey(method)}] {
		if !m.h.Sees(scope, d.audience) {
			continue
		}
		reached, ok := r.Receivers.matching(func(receiver string) bool {
			if !m.reaches(r.Dispatch, target.Method, receiver, d.target.Class, method) {
				return false
			}
			runtime := receiver
			if m.h.Is(d.target.Class, receiver) {
				runtime = d.target.Class
			}
			return !r.Named || !m.h.Serves(r.Magic.kind(), runtime, r.Member, r.Magic.access(), scope)
		})
		if !ok {
			continue
		}
		if !r.Named {
			reached = reached.Max(target.Unresolved(target.UnknownName))
		}
		found = append(found, match{target: d.target.String(), resolution: reached})
	}
	return found
}
