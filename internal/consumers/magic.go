package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const methodJSONSerialize = "jsonSerialize"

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

func (m magic) method() string { return magicMethods[m] }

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

var impliedMethods = append([]string{token.TextInvoke, conversionMethods[toText], conversionMethods[toJSON]}, magicMethods[:]...)

type MagicUse struct {
	Magic     magic
	Member    string
	Named     bool
	Receivers Classes
	Dispatch  Dispatch
}

func (r MagicUse) appendWords(words []string) []string {
	return append(words, strings.ToLower(r.Magic.method()))
}

func (r MagicUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	return r
}

const forwardedWord = "\x00forwarded"

type ForwardedUse struct {
	Member    string
	Calling   calling
	Receivers Classes
}

func (r ForwardedUse) appendWords(words []string) []string {
	return append(words, strings.ToLower(r.Member), forwardedWord)
}

func (r ForwardedUse) forCopy(user, parent string) Reference {
	r.Receivers = r.Receivers.forCopy(user, parent)
	return r
}

func (r ForwardedUse) forwarded(h *index.Hierarchy, scope index.Scope) forwarded {
	unserved := slices.DeleteFunc(slices.Clone(r.Receivers.Known), func(class string) bool {
		return h.Serves(target.Method, class, r.Member, index.Reading, scope)
	})
	return forwarded{member: r.Member, calling: r.Calling, receivers: Classes{Known: unserved, Open: r.Receivers.Open}}
}

func (c *collector) forwards(n ast.Node, member string, on calling, receivers Classes) {
	use := ForwardedUse{Member: member, Calling: on, Receivers: receivers}
	if at := use.forwarded(c.h, c.frame().scope); at.receivers.Open || len(at.receivers.Known) > 0 {
		c.push(n, use)
	}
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
		if assign.Op() == token.Equals {
			c.destructured(assign.Target())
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

func (c *collector) convert(e ast.Expr, conv conversion) {
	if !holdsObject(e) {
		return
	}
	t := c.typeOf(e.ID())
	switch conv {
	case toText:
		if !mayBeObject(e) {
			return
		}
		c.called(e.Node(), conversionMethods[conv], c.types(e.ID()))
		c.collected(e.Node(), t, conversionMethods[conv])
	case toJSON:
		c.called(e.Node(), conversionMethods[conv], flattenedClasses(t, c.this()))
		c.pushAll(e.Node(), c.serializedValue(t))
		if !t.IsNil() {
			c.collected(e.Node(), c.dst.Union(flattenedAtoms(t)...), conversionMethods[conv])
		}
	}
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
	for _, atom := range flattenedAtoms(t) {
		found.atom(atom, this, readObjects)
	}
}

func flattenedAtoms(t types.Type) []types.Type {
	var atoms []types.Type
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindShape, types.KindList, types.KindArray:
			for _, item := range arrayValues(atom) {
				atoms = append(atoms, flattenedAtoms(item)...)
			}
		default:
			atoms = append(atoms, atom)
		}
	}
	return atoms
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
		found = append(found, match{target: d.named, resolution: reached})
	}
	return found
}
