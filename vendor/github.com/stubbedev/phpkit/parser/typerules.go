package parser

import (
	"fmt"
	"iter"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const comparedMembers = 32

var (
	valuelessTypes  = [...]string{token.TextVoid, token.TextNever}
	standaloneTypes = [...]string{token.TextVoid, token.TextNever, token.TextMixed}
	storelessTypes  = [...]string{token.TextVoid, token.TextNever, token.TextCallable}
	unitTypes       = [...]string{token.TextNull, token.TextFalse}
	redundantTypes  = [...][2]string{
		{token.TextBool, token.TextFalse},
		{token.TextBool, token.TextTrue},
		{token.TextTrue, token.TextFalse},
		{token.TextIterable, token.TextArray},
	}
)

func (p *parser) typeText(t ast.Type) (text string, builtin bool) {
	named, ok := ast.As[ast.NamedType](t)
	if !ok {
		return token.TextNone, false
	}
	text = named.Span().Text(p.src)
	return text, token.IsBuiltinType(text, p.version)
}

func (p *parser) isType(t ast.Type, word string) bool {
	text, builtin := p.typeText(t)
	return builtin && token.EqualFoldASCII(text, word)
}

func (p *parser) isTypeOf(t ast.Type, words []string) (string, bool) {
	for _, word := range words {
		if p.isType(t, word) {
			return word, true
		}
	}
	return token.TextNone, false
}

func (p *parser) hasType(t ast.Type, word string) bool {
	switch t.Kind() {
	case ast.KindNullableType:
		return p.isType(ast.Narrow[ast.NullableType](t).Inner(), word)
	case ast.KindUnionType:
		for _, member := range ast.Narrow[ast.UnionType](t).Types().All() {
			if p.isType(member, word) {
				return true
			}
		}
		return false
	}
	return p.isType(t, word)
}

func (p *parser) unscopedType(t ast.Type) {
	switch t.Kind() {
	case ast.KindNullableType:
		p.unscopedType(ast.Narrow[ast.NullableType](t).Inner())
	case ast.KindUnionType:
		for _, member := range ast.Narrow[ast.UnionType](t).Types().All() {
			p.unscopedType(member)
		}
	case ast.KindIntersectionType:
		p.contextualMembers(ast.Narrow[ast.IntersectionType](t), p.unscopedType)
	case ast.KindNamedType:
		if text := t.Span().Text(p.src); token.IsClassFetchWord(text) {
			p.errorAt(t.Span(), fmt.Sprintf(msgUnscopedType, text))
		}
	}
}

func (p *parser) reboundType(t ast.Type) {
	switch t.Kind() {
	case ast.KindUnionType:
		for _, member := range ast.Narrow[ast.UnionType](t).Types().All() {
			p.reboundType(member)
		}
	case ast.KindIntersectionType:
		p.contextualMembers(ast.Narrow[ast.IntersectionType](t), func(member ast.Type) {
			p.errorAt(member.Span(), fmt.Sprintf(msgIntersectedType, quoted(member.Span().Text(p.src))))
		})
	}
}

func (p *parser) contextualMembers(t ast.IntersectionType, visit func(ast.Type)) {
	if p.version < token.PHP85 {
		return
	}
	for _, member := range t.Types().All() {
		if text := member.Span().Text(p.src); token.IsClassFetchWord(text) && !token.EqualFoldASCII(text, token.TextStatic) {
			visit(member)
		}
	}
}

// staticType reports static in the type of a parameter or a property, where only a return type has it.
func (p *parser) staticType(t ast.Type) {
	inner := t
	switch t.Kind() {
	case ast.KindUnionType:
		p.staticTypes(ast.Narrow[ast.UnionType](t).Types())
		return
	case ast.KindIntersectionType:
		p.staticTypes(ast.Narrow[ast.IntersectionType](t).Types())
		return
	case ast.KindNullableType:
		inner = ast.Narrow[ast.NullableType](t).Inner()
	default:
	}
	if named, ok := ast.As[ast.NamedType](inner); ok && named.Name().Token() == token.Static {
		p.errorAt(t.Span(), msgStaticType)
	}
}

func (p *parser) staticTypes(all ast.Nodes[ast.Type]) {
	for _, t := range all.All() {
		p.staticType(t)
	}
}

func (p *parser) sameType(a, b ast.Type) bool {
	text, _ := p.typeText(a)
	other, _ := p.typeText(b)
	return text != token.TextNone && token.EqualFoldASCII(text, other)
}

func (p *parser) singleType(t ast.Type) {
	if word, ok := p.isTypeOf(t, unitTypes[:]); ok && p.version < token.PHP82 {
		p.errorAt(t.Span(), fmt.Sprintf(msgNotStandalone, word))
	}
}

func (p *parser) nullableType(inner ast.Type) {
	if p.isType(inner, token.TextNull) {
		p.errorAt(inner.Span(), msgNullableNull)
		return
	}
	p.standaloneType(inner)
	p.singleType(inner)
}

func (p *parser) standaloneType(t ast.Type) {
	if word, ok := p.isTypeOf(t, standaloneTypes[:]); ok {
		p.errorAt(t.Span(), fmt.Sprintf(msgStandaloneType, word))
	}
}

func (p *parser) unionMembers(members ast.Nodes[ast.Type]) {
	units := 0
	earlier := p.earlierMembers(members)
	for i, t := range members.All() {
		p.standaloneType(t)
		if _, ok := p.isTypeOf(t, unitTypes[:]); ok {
			units++
		}
		for other := range earlier.akin(p, i) {
			if p.redundant(t, other) || p.redundant(other, t) {
				p.errorAt(t.Span(), fmt.Sprintf(msgRedundantType, quoted(t.Span().Text(p.src)), quoted(other.Span().Text(p.src))))
				break
			}
		}
	}
	if units == members.Len() && p.version < token.PHP82 {
		p.errorAt(members.At(0).Span(), fmt.Sprintf(msgNotStandalone, members.At(0).Span().Text(p.src)))
	}
}

// earlierMembers finds the members of a type that a later one can be redundant
// with. Two classes are only when they have the same name, so in a long type
// they are found by it.
type earlierMembers struct {
	members ast.Nodes[ast.Type]
	classes map[string]int
	others  []int
}

func (p *parser) earlierMembers(members ast.Nodes[ast.Type]) earlierMembers {
	e := earlierMembers{members: members}
	if members.Len() <= comparedMembers {
		return e
	}
	e.classes = make(map[string]int, members.Len())
	for i, t := range members.All() {
		name, ok := p.className(t)
		if !ok {
			e.others = append(e.others, i)
		} else if _, repeated := e.classes[name]; !repeated {
			e.classes[name] = i
		}
	}
	return e
}

func (p *parser) className(t ast.Type) (string, bool) {
	text, builtin := p.typeText(t)
	return token.ToLowerASCII(text), text != token.TextNone && !builtin
}

func (e earlierMembers) akin(p *parser, i int) iter.Seq[ast.Type] {
	return func(yield func(ast.Type) bool) {
		name, class := token.TextNone, false
		if e.classes != nil {
			name, class = p.className(e.members.At(i))
		}
		if !class {
			for j := range i {
				if !yield(e.members.At(j)) {
					return
				}
			}
			return
		}
		same := e.classes[name]
		for _, j := range e.others {
			if j > same {
				break
			}
			if !yield(e.members.At(j)) {
				return
			}
		}
		if same < i {
			yield(e.members.At(same))
		}
	}
}

func (p *parser) redundant(t, other ast.Type) bool {
	if other.Kind() == ast.KindIntersectionType {
		return p.covers(t, ast.Narrow[ast.IntersectionType](other).Types())
	}
	if t.Kind() == ast.KindIntersectionType {
		return false
	}
	if p.sameType(t, other) {
		return true
	}
	if _, builtin := p.typeText(other); !builtin && p.isType(t, token.TextObject) {
		return true
	}
	for _, pair := range redundantTypes {
		if p.isType(t, pair[0]) && p.isType(other, pair[1]) {
			return true
		}
	}
	return false
}

func (p *parser) covers(t ast.Type, members ast.Nodes[ast.Type]) bool {
	if t.Kind() != ast.KindIntersectionType {
		return p.isType(t, token.TextObject) || p.hasMember(members, t)
	}
	for _, m := range ast.Narrow[ast.IntersectionType](t).Types().All() {
		if !p.hasMember(members, m) {
			return false
		}
	}
	return true
}

func (p *parser) hasMember(members ast.Nodes[ast.Type], t ast.Type) bool {
	for _, m := range members.All() {
		if p.sameType(m, t) {
			return true
		}
	}
	return false
}

func (p *parser) intersectionMembers(members ast.Nodes[ast.Type]) {
	earlier := p.earlierMembers(members)
	for i, t := range members.All() {
		text, builtin := p.typeText(t)
		if builtin || token.EqualFoldASCII(text, token.TextStatic) || p.version < token.PHP85 && token.IsClassFetchWord(text) {
			p.errorAt(t.Span(), fmt.Sprintf(msgIntersectedType, quoted(text)))
		} else if token.IsClassFetchWord(text) {
			p.contextual++
			continue
		}
		for other := range earlier.akin(p, i) {
			if p.sameType(t, other) {
				p.errorAt(t.Span(), fmt.Sprintf(msgRedundantType, quoted(text), quoted(other.Span().Text(p.src))))
				break
			}
		}
	}
}
