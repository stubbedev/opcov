package codex

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// moving holds the members that code names which may run in another class.
type moving struct {
	classes []enclosingClass
	named   []namedMember
	end     uint32
}

type enclosingClass struct {
	end   uint32
	class int
}

// namedMember is named by code in a class of the file, or in none that is known
// to be the one it runs in.
type namedMember struct {
	name  text
	class int
}

// CallablePairItems are the items of an array that names a method: a class or an
// object and the name.
const CallablePairItems = 2

const unknownClass = -1

func (m *moving) enter(class int, end uint32) {
	m.classes = append(m.classes, enclosingClass{end: end, class: class})
}

func (m *moving) classAt(at uint32) int {
	for len(m.classes) > 0 && m.classes[len(m.classes)-1].end <= at {
		m.classes = m.classes[:len(m.classes)-1]
	}
	if len(m.classes) == 0 {
		return unknownClass
	}
	return m.classes[len(m.classes)-1].class
}

func (s *scanner) callableArray(array ast.Array) {
	items := array.Items()
	if items.Len() != CallablePairItems || items.At(0).IsNil() || items.At(1).IsNil() {
		return
	}
	if name, ok := ast.StringValue(items.At(1).Value(), s.src); ok {
		s.callableNamed(name, array.Span().Start)
	}
}

func (s *scanner) callableString(literal ast.Literal) {
	if literal.Token() != token.ConstantString || !strings.Contains(literal.Span().Text(s.src), token.TextDoubleColon) {
		return
	}
	if callable, ok := ast.StringValue(literal.Expr(), s.src); ok {
		_, name, _ := strings.CutLast(callable, token.TextDoubleColon)
		s.callableNamed(name, literal.Span().Start)
	}
}

func (s *scanner) callableNamed(method string, at uint32) {
	s.moving.named = append(s.moving.named, namedMember{name: s.intern(method), class: s.moving.classAt(at)})
}

func (s *scanner) movedNames() uint32 {
	slices.SortFunc(s.moving.named, func(x, y namedMember) int {
		return cmp.Or(cmp.Compare(x.class, y.class), cmp.Compare(x.name.at, y.name.at))
	})
	first, class := len(s.f.names), unknownClass
	for _, m := range slices.Compact(s.moving.named) {
		if m.class != class {
			class = m.class
			s.indexMembers(class)
		}
		if declared, ok := s.declared(class, m.name); ok {
			declared.stated |= NamedByMoved
			continue
		}
		s.f.names = append(s.f.names, m.name)
	}
	return s.distinctNames(first)
}

// distinctNames drops the names since the first that are there twice, and counts the rest.
func (s *scanner) distinctNames(first int) uint32 {
	names := s.f.names[first:]
	slices.SortFunc(names, func(x, y text) int { return cmp.Compare(x.at, y.at) })
	names = slices.Compact(names)
	s.f.names = s.f.names[:first+len(names)]
	return uint32(len(names))
}

// unsets notes the properties that are unset, without a name where the code computes it.
func (s *scanner) unsets(n ast.Unset) {
	for _, target := range n.Vars().All() {
		fetch, ok := ast.As[ast.PropertyFetch](target)
		if !ok {
			continue
		}
		var unset text
		if name, named := PropertyName(fetch, s.src); named {
			unset = s.intern(name)
		}
		s.unset = append(s.unset, unset)
	}
}

func (s *scanner) unsetNames() uint32 {
	first := len(s.f.names)
	s.f.names = append(s.f.names, s.unset...)
	return s.distinctNames(first)
}

func (s *scanner) membersOf(class int) []memberRecord {
	return cut(s.f.members, s.f.classes[class].members)
}

func (s *scanner) indexMembers(class int) {
	clear(s.methods)
	for i, m := range s.membersOf(class) {
		if m.kind == symbols.Method || m.kind == symbols.Property {
			s.methods[s.hash(s.nameOf(m))] = i
		}
	}
}

// declared gives the member of the name that the class that is indexed has itself.
func (s *scanner) declared(class int, name text) (*memberRecord, bool) {
	if class == unknownClass {
		return nil, false
	}
	member := packed.Text(s.bytes(name))
	i, ok := s.methods[s.hash(member)]
	if !ok || !strings.EqualFold(s.nameOf(s.membersOf(class)[i]), member) {
		return nil, false
	}
	return &s.membersOf(class)[i], true
}

// movedName notes the member that a node writes, calls or hands to a call when it
// is in a closure.
func (s *scanner) movedName(n ast.Node) {
	if n.Span().Start >= s.moving.end {
		return
	}
	switch n.Kind() {
	case ast.KindMethodCall:
		s.movedMember(ast.Narrow[ast.MethodCall](n).Name())
	case ast.KindStaticCall:
		s.movedMember(ast.Narrow[ast.StaticCall](n).Name())
	case ast.KindArg:
		s.movedProperty(ast.Narrow[ast.Arg](n).Value())
	default:
		WriteTargets(n, s.moveProperty)
	}
}

func (s *scanner) movedProperty(target ast.Expr) {
	switch target = OffsetsRemoved(target); target.Kind() {
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](target)
		if name, ok := PropertyName(fetch, s.src); ok {
			s.moves(name, fetch.Name().Span().Start)
		}
	case ast.KindStaticPropertyFetch:
		if v, ok := ast.As[ast.Variable](ast.Narrow[ast.StaticPropertyFetch](target).Name()); ok {
			s.moves(ast.VariableName(s.src, v), v.Span().Start)
		}
	}
}

func (s *scanner) movedMember(name ast.Expr) {
	if text, ok := MemberName(name, s.src); ok {
		s.moves(text, name.Span().Start)
	}
}

func (s *scanner) moves(member string, at uint32) {
	s.moving.named = append(s.moving.named, namedMember{name: s.intern(member), class: s.moving.classAt(at)})
}

// OffsetsRemoved gives what the offsets of an expression are taken of.
func OffsetsRemoved(e ast.Expr) ast.Expr {
	for e.Kind() == ast.KindArrayDimFetch {
		e = ast.Narrow[ast.ArrayDimFetch](e).Array()
	}
	return e
}
