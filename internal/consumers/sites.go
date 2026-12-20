package consumers

import (
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

type located struct {
	offset    uint32
	class     string
	inTrait   bool
	reference Reference
}

type frame struct {
	class   string
	parent  string
	inTrait bool
}

type collector struct {
	source  *index.Source
	types   func(ast.NodeID) Classes
	classes func(ast.NodeID) Classes
	scanned map[uint32]codex.ClassLike
	frames  []frame
	keys    map[ast.NodeID]EntryKey
	found   []located
}

func collectSites(source *index.Source, result *analyzer.Result) []located {
	c := &collector{source: source, scanned: map[uint32]codex.ClassLike{}, keys: map[ast.NodeID]EntryKey{}}
	for class := range source.Scan.Classes() {
		c.scanned[class.Span().Start] = class
	}
	c.types = func(id ast.NodeID) Classes {
		if result == nil {
			return unknownClasses()
		}
		return classesOf(result.TypeOf(id), c.this(), readObjects)
	}
	c.classes = func(id ast.NodeID) Classes {
		if result == nil {
			return unknownClasses()
		}
		return classesOf(result.TypeOf(id), c.this(), readClassNames)
	}
	c.frames = []frame{{}}
	c.walk(source.Tree.Program().Node())
	return c.found
}

func (c *collector) frame() frame { return c.frames[len(c.frames)-1] }

func (c *collector) this() string {
	if f := c.frame(); f.inTrait {
		return usingClass
	}
	return c.frame().class
}

func (c *collector) push(n ast.Node, reference Reference) {
	f := c.frame()
	c.found = append(c.found, located{offset: n.Span().Start, class: f.class, inTrait: f.inTrait, reference: reference})
}

func (c *collector) text(n ast.Node) string { return n.Span().Text(c.source.Src) }

func (c *collector) walk(root ast.Node) {
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			c.classLike(n)
			return false
		case ast.KindMethodCall:
			c.methodCall(ast.Narrow[ast.MethodCall](n))
		case ast.KindStaticCall:
			c.staticCall(ast.Narrow[ast.StaticCall](n))
		case ast.KindNew:
			c.created(ast.Narrow[ast.New](n))
		case ast.KindCall:
			c.functionCall(ast.Narrow[ast.Call](n))
		case ast.KindConstFetch:
			c.constant(ast.Narrow[ast.ConstFetch](n))
		case ast.KindClassConstFetch:
			c.classConstant(ast.Narrow[ast.ClassConstFetch](n))
		case ast.KindArrayDimFetch:
			c.keyed(ast.Narrow[ast.ArrayDimFetch](n))
		case ast.KindPropertyFetch:
			c.property(ast.Narrow[ast.PropertyFetch](n))
		case ast.KindStaticPropertyFetch:
			c.staticProperty(ast.Narrow[ast.StaticPropertyFetch](n))
		}
		return true
	})
}

func (c *collector) classLike(n ast.Node) {
	declared, ok := c.scanned[n.Span().Start]
	if !ok {
		ast.Children(n, c.walk)
		return
	}
	c.frames = append(c.frames, frame{class: declared.Name(), parent: declared.Parent(), inTrait: declared.Kind() == symbols.Trait})
	ast.Children(n, c.walk)
	c.frames = c.frames[:len(c.frames)-1]
}

type classReference struct {
	classes  Classes
	dispatch Dispatch
}

func (c *collector) classReference(e ast.Expr) classReference {
	fetch, ok := ast.As[ast.ConstFetch](e)
	if !ok {
		if name, isName := ast.As[ast.Name](e); isName {
			return c.named(name)
		}
		return classReference{classes: c.classes(e.ID()), dispatch: Late}
	}
	return c.named(fetch.Name())
}

func (c *collector) named(name ast.Name) classReference {
	if resolved, ok := c.source.Names.Lookup(name.ID()); ok {
		return classReference{classes: knownClasses(resolved.Name), dispatch: Exact}
	}
	f := c.frame()
	switch strings.ToLower(c.text(name.Node())) {
	case token.TextSelf:
		return classReference{classes: c.own(f), dispatch: Exact}
	case token.TextStatic:
		return classReference{classes: c.own(f), dispatch: Late}
	case token.TextParent:
		if f.inTrait {
			return classReference{classes: knownClasses(usingParent), dispatch: Exact}
		}
		if f.parent == "" {
			return classReference{classes: unknownClasses(), dispatch: Exact}
		}
		return classReference{classes: knownClasses(f.parent), dispatch: Exact}
	}
	return classReference{classes: knownClasses(lexer.TrimLeadingSeparator(c.text(name.Node()))), dispatch: Exact}
}

func (c *collector) own(f frame) Classes {
	switch {
	case f.inTrait:
		return knownClasses(usingClass)
	case f.class == "":
		return unknownClasses()
	}
	return knownClasses(f.class)
}

func (c *collector) receiver(e ast.Expr) (Classes, bool) {
	if codex.IsThis(e, c.source.Src) {
		return c.own(c.frame()), true
	}
	return c.types(e.ID()), false
}

func (c *collector) memberName(name ast.Expr) (string, bool) { return memberName(name, c.source.Src) }

func memberName(name ast.Expr, src string) (string, bool) {
	switch name.Kind() {
	case ast.KindIdentifierExpr:
		return name.Span().Text(src), true
	case ast.KindVariable:
		return "", false
	}
	return ast.StringValue(name, src)
}

func (c *collector) methodCall(call ast.MethodCall) {
	receivers, throughThis := c.receiver(call.Object())
	member, ok := c.memberName(call.Name())
	if !ok {
		c.push(call.Node(), AnyUse{Kind: target.Method, Receivers: receivers, Dispatch: Late})
		return
	}
	c.push(call.Node(), MethodUse{Member: member, Receivers: receivers, Dispatch: Late, ThroughThis: throughThis})
}

func (c *collector) staticCall(call ast.StaticCall) {
	class := c.classReference(call.Class())
	member, ok := c.memberName(call.Name())
	if !ok {
		c.push(call.Node(), AnyUse{Kind: target.Method, Receivers: class.classes, Dispatch: class.dispatch})
		return
	}
	c.push(call.Node(), StaticUse{Member: member, Receivers: class.classes, Dispatch: class.dispatch})
}

func (c *collector) created(created ast.New) {
	if anonymous := created.Anonymous(); !anonymous.IsNil() {
		declared, ok := c.scanned[anonymous.Span().Start]
		if ok {
			c.push(created.Node(), NewUse{Classes: knownClasses(declared.Name()), Dispatch: Exact})
		}
		return
	}
	class := c.classReference(created.Class())
	c.push(created.Node(), NewUse{Classes: class.classes, Dispatch: class.dispatch})
}

func (c *collector) candidates(name ast.Name, symbol names.Symbol) ([]string, bool) {
	resolved, ok := c.source.Names.Lookup(name.ID())
	if !ok || resolved.Symbol != symbol {
		return nil, false
	}
	if resolved.Fallback {
		return []string{resolved.Name, resolved.Global()}, true
	}
	return []string{resolved.Name}, true
}

func (c *collector) functionCall(call ast.Call) {
	name, ok := ast.As[ast.Name](call.Callee())
	if !ok {
		return
	}
	if candidates, ok := c.candidates(name, names.Function); ok {
		c.push(call.Node(), FunctionUse{Candidates: candidates})
	}
}

func (c *collector) constant(fetch ast.ConstFetch) {
	if candidates, ok := c.candidates(fetch.Name(), names.Constant); ok {
		c.push(fetch.Node(), ConstantUse{Candidates: candidates})
	}
}

func (c *collector) classConstant(fetch ast.ClassConstFetch) {
	class := c.classReference(fetch.Class())
	member, ok := c.memberName(fetch.Name())
	if !ok {
		c.push(fetch.Node(), AnyUse{Kind: target.Constant, Receivers: class.classes, Dispatch: class.dispatch})
		return
	}
	if strings.EqualFold(member, token.TextClass) {
		return
	}
	c.push(fetch.Node(), ClassConstantUse{Member: member, Classes: class.classes, Dispatch: class.dispatch})
}

func (c *collector) keyed(fetch ast.ArrayDimFetch) {
	if fetch.Dim().IsNil() {
		return
	}
	if key, ok := index.LiteralKey(fetch.Dim(), c.source.Src); ok {
		c.keys[fetch.Array().ID()] = EntryKey{Name: key, Literal: true}
	}
}

func (c *collector) property(fetch ast.PropertyFetch) {
	receivers, _ := c.receiver(fetch.Object())
	member, ok := c.memberName(fetch.Name())
	if !ok {
		c.push(fetch.Node(), AnyUse{Kind: target.Property, Receivers: receivers, Dispatch: Late})
		return
	}
	c.push(fetch.Node(), PropertyUse{Member: member, Receivers: receivers, Dispatch: Late, Key: c.keys[fetch.ID()]})
}

func (c *collector) staticProperty(fetch ast.StaticPropertyFetch) {
	class := c.classReference(fetch.Class())
	variable, ok := ast.As[ast.Variable](fetch.Name())
	if !ok {
		c.push(fetch.Node(), AnyUse{Kind: target.Property, Receivers: class.classes, Dispatch: class.dispatch})
		return
	}
	c.push(fetch.Node(), PropertyUse{Member: ast.VariableName(c.source.Src, variable), Receivers: class.classes, Dispatch: class.dispatch})
}

func namesDynamically(source *index.Source) bool {
	dynamic := false
	ast.Walk(source.Tree.Program().Node(), func(n ast.Node) bool {
		if dynamic {
			return false
		}
		switch n.Kind() {
		case ast.KindMethodCall, ast.KindPropertyFetch, ast.KindStaticCall, ast.KindClassConstFetch:
			_, name, _ := ast.MemberAccess(n)
			_, literal := memberName(name, source.Src)
			dynamic = !literal
		case ast.KindStaticPropertyFetch:
			_, literal := ast.As[ast.Variable](ast.Narrow[ast.StaticPropertyFetch](n).Name())
			dynamic = !literal
		}
		return true
	})
	return dynamic
}
