package analysis

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
)

const (
	namespaceSeparator = string(rune(token.CharBackslash))
	byReference        = string(rune(token.CharAmpersand))
	relativePrefix     = token.TextNamespace + namespaceSeparator
	nullable           = string(rune(token.CharQuestion))
	unionSeparator     = string(rune(token.CharVerticalBar))
	intersectionJoin   = string(rune(token.CharAmpersand))
	groupOpen          = string(rune(token.CharLeftParen))
	groupClose         = string(rune(token.CharRightParen))
	parameterSeparator = ", "
	returnTypePrefix   = ": "
	typeSeparator      = " "
	errUnresolvedName  = "name %q at offset %d was not resolved"
)

type codeUnits struct {
	classes    keyed[Unit]
	traits     keyed[Unit]
	functions  keyed[Function]
	interfaces []string
}

type keyed[T any] struct {
	order  []string
	values map[string]T
}

func (k *keyed[T]) set(key string, value T) {
	if k.values == nil {
		k.values = map[string]T{}
	}
	if _, seen := k.values[key]; !seen {
		k.order = append(k.order, key)
	}
	k.values[key] = value
}

func (k keyed[T]) list() []T {
	list := make([]T, len(k.order))
	for i, key := range k.order {
		list[i] = k.values[key]
	}
	return list
}

type unitFinder struct {
	src      source
	resolved *names.Table
	units    codeUnits
	err      error
}

func findUnits(tree *ast.File, src source, resolved *names.Table) (codeUnits, error) {
	f := &unitFinder{src: src, resolved: resolved}
	ast.Walk(tree.Program(), f.enter)
	return f.units, f.err
}

func (f *unitFinder) enter(n ast.Node) bool {
	if f.err != nil {
		return false
	}
	switch n.Kind() {
	case ast.KindClassDecl:
		class := ast.Narrow[ast.ClassDecl](n)
		if !class.Name().IsNil() {
			f.err = f.unit(&f.units.classes, classLike{node: n, name: class.Name(), members: class.Members(), parent: class.Extends(), interfaces: class.Implements()})
		}
	case ast.KindEnumDecl:
		enum := ast.Narrow[ast.EnumDecl](n)
		f.err = f.unit(&f.units.classes, classLike{node: n, name: enum.Name(), members: enum.Members()})
	case ast.KindTraitDecl:
		trait := ast.Narrow[ast.TraitDecl](n)
		f.err = f.unit(&f.units.traits, classLike{node: n, name: trait.Name(), members: trait.Members()})
	case ast.KindInterfaceDecl:
		f.err = f.interfaceName(n)
	case ast.KindFunctionDecl:
		f.err = f.function(ast.Narrow[ast.FunctionDecl](n))
	}
	return true
}

type declaration struct {
	name           string
	namespacedName string
	namespace      string
	startLine      int
	endLine        int
}

func (f *unitFinder) declaration(n ast.Node, name ast.Identifier) (declaration, error) {
	text := name.Span().Text(f.src.text)
	resolved, ok := f.resolved.Lookup(name.ID())
	if !ok {
		return declaration{}, fmt.Errorf(errUnresolvedName, text, name.Span().Start)
	}
	namespace := ""
	if resolved.Name != text {
		namespace = strings.TrimSuffix(resolved.Name, namespaceSeparator+text)
	}
	return declaration{
		name:           text,
		namespacedName: resolved.Name,
		namespace:      namespace,
		startLine:      f.src.startLine(name.Span()),
		endLine:        f.src.endLine(n.Span()),
	}, nil
}

type classLike struct {
	node       ast.Node
	name       ast.Identifier
	members    ast.Nodes[ast.Member]
	parent     ast.Name
	interfaces ast.Nodes[ast.Name]
}

func (f *unitFinder) interfaceName(n ast.Node) error {
	d, err := f.declaration(n, ast.Narrow[ast.InterfaceDecl](n).Name())
	if err != nil {
		return err
	}
	f.units.interfaces = append(f.units.interfaces, d.namespacedName)
	return nil
}

func (f *unitFinder) className(name ast.Name) (string, error) {
	resolved, err := f.resolvedName(name)
	return resolved.text, err
}

func (f *unitFinder) classNames(names ast.Nodes[ast.Name]) ([]string, error) {
	var resolved []string
	for _, name := range names.All() {
		class, err := f.className(name)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, class)
	}
	return resolved, nil
}

func (f *unitFinder) unit(into *keyed[Unit], class classLike) error {
	d, err := f.declaration(class.node, class.name)
	if err != nil {
		return err
	}
	unit := Unit{Name: d.name, NamespacedName: d.namespacedName, Namespace: d.namespace, StartLine: d.startLine, EndLine: d.endLine}
	if !class.parent.IsNil() {
		if unit.Parent, err = f.className(class.parent); err != nil {
			return err
		}
	}
	if unit.Interfaces, err = f.classNames(class.interfaces); err != nil {
		return err
	}
	var methods keyed[Method]
	for _, member := range class.members.All() {
		if use, ok := ast.As[ast.TraitUse](member); ok {
			traits, err := f.classNames(use.Traits())
			if err != nil {
				return err
			}
			unit.Traits = append(unit.Traits, traits...)
			continue
		}
		method, ok := ast.As[ast.Method](member)
		if !ok {
			continue
		}
		m, err := f.method(method)
		if err != nil {
			return err
		}
		methods.set(m.Name, m)
	}
	unit.Methods = methods.list()
	into.set(d.namespacedName, unit)
	return nil
}

func (f *unitFinder) method(m ast.Method) (Method, error) {
	signature, err := f.signature(callable{byRef: m.ByRef(), name: m.Name(), params: m.Params(), returnType: m.ReturnType()}, f.writtenName)
	if err != nil {
		return Method{}, err
	}
	return Method{
		Name:       m.Name().Span().Text(f.src.text),
		StartLine:  f.src.startLine(m.Name().Span()),
		EndLine:    f.src.endLine(m.Span()),
		Signature:  signature,
		Visibility: visibility(m.Modifiers()),
		Complexity: complexity(m.Body()),
	}, nil
}

func (f *unitFinder) function(fn ast.FunctionDecl) error {
	d, err := f.declaration(fn.Node(), fn.Name())
	if err != nil {
		return err
	}
	signature, err := f.signature(callable{byRef: fn.ByRef(), name: fn.Name(), params: fn.Params(), returnType: fn.ReturnType()}, f.resolvedName)
	if err != nil {
		return err
	}
	f.units.functions.set(d.namespacedName, Function{
		Name:           d.name,
		NamespacedName: d.namespacedName,
		Namespace:      d.namespace,
		StartLine:      d.startLine,
		EndLine:        d.endLine,
		Signature:      signature,
		Complexity:     complexity(fn.Body()),
	})
	return nil
}

func visibility(modifiers ast.Nodes[ast.Modifier]) Visibility {
	for _, m := range modifiers.All() {
		switch m.Token() {
		case token.Private:
			return Private
		case token.Protected:
			return Protected
		}
	}
	return Public
}

type callable struct {
	byRef      bool
	name       ast.Identifier
	params     ast.Nodes[ast.Param]
	returnType ast.Type
}

func (f *unitFinder) signature(c callable, name namer) (string, error) {
	var b strings.Builder
	if c.byRef {
		b.WriteString(byReference)
	}
	b.WriteString(c.name.Span().Text(f.src.text))
	b.WriteString(groupOpen)
	for i, param := range c.params.All() {
		if i > 0 {
			b.WriteString(parameterSeparator)
		}
		if t := param.Type(); !t.IsNil() {
			text, err := f.typeString(t, name)
			if err != nil {
				return "", err
			}
			b.WriteString(text)
			b.WriteString(typeSeparator)
		}
		b.WriteString(param.Var().Span().Text(f.src.text))
	}
	b.WriteString(groupClose)
	if t := c.returnType; !t.IsNil() {
		text, err := f.typeString(t, name)
		if err != nil {
			return "", err
		}
		b.WriteString(returnTypePrefix)
		b.WriteString(text)
	}
	return b.String(), nil
}

type nameForm uint8

const (
	plainName nameForm = iota
	fullyQualifiedName
	relativeName
)

type typeName struct {
	text string
	form nameForm
}

func (t typeName) code() string {
	switch t.form {
	case fullyQualifiedName:
		return namespaceSeparator + t.text
	case relativeName:
		return relativePrefix + t.text
	}
	return t.text
}

type namer func(ast.Name) (typeName, error)

func (f *unitFinder) typeString(t ast.Type, name namer) (string, error) {
	switch t.Kind() {
	case ast.KindNullableType:
		inner, err := name(ast.Narrow[ast.NamedType](ast.Narrow[ast.NullableType](t).Inner()).Name())
		return nullable + inner.text, err
	case ast.KindUnionType:
		return f.joined(ast.Narrow[ast.UnionType](t).Types(), unionSeparator, name)
	case ast.KindIntersectionType:
		return f.joined(ast.Narrow[ast.IntersectionType](t).Types(), intersectionJoin, name)
	}
	named, err := name(ast.Narrow[ast.NamedType](t).Name())
	return named.text, err
}

func (f *unitFinder) joined(types ast.Nodes[ast.Type], separator string, name namer) (string, error) {
	parts := make([]string, 0, types.Len())
	for _, t := range types.All() {
		if t.Kind() == ast.KindIntersectionType {
			text, err := f.joined(ast.Narrow[ast.IntersectionType](t).Types(), intersectionJoin, name)
			if err != nil {
				return "", err
			}
			parts = append(parts, groupOpen+text+groupClose)
			continue
		}
		named, err := name(ast.Narrow[ast.NamedType](t).Name())
		if err != nil {
			return "", err
		}
		parts = append(parts, named.code())
	}
	return strings.Join(parts, separator), nil
}

func (f *unitFinder) resolvedName(name ast.Name) (typeName, error) {
	if resolved, ok := f.resolved.Lookup(name.ID()); ok {
		return typeName{text: resolved.Name, form: fullyQualifiedName}, nil
	}
	return f.reservedName(name)
}

func (f *unitFinder) writtenName(name ast.Name) (typeName, error) {
	text := name.Span().Text(f.src.text)
	switch name.Token() {
	case token.NameFullyQualified:
		return typeName{text: strings.TrimPrefix(text, namespaceSeparator), form: fullyQualifiedName}, nil
	case token.NameRelative:
		return typeName{text: text[len(relativePrefix):], form: relativeName}, nil
	case token.NameQualified:
		return typeName{text: text}, nil
	}
	if _, isClass := f.resolved.Lookup(name.ID()); isClass {
		return typeName{text: text}, nil
	}
	return f.reservedName(name)
}

func (f *unitFinder) reservedName(name ast.Name) (typeName, error) {
	text := name.Span().Text(f.src.text)
	switch name.Token() {
	case token.Identifier, token.Array, token.Callable, token.Static:
	default:
		return typeName{}, fmt.Errorf(errUnresolvedName, text, name.Span().Start)
	}
	lower := token.ToLowerASCII(text)
	if lower == token.TextSelf || lower == token.TextParent {
		return typeName{text: text}, nil
	}
	return typeName{text: lower}, nil
}
