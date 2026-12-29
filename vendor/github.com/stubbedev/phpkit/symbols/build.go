package symbols

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/internal/intern"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"
)

const (
	pairArgs   = 2
	callBuffer = 64
)

var calls = map[string]func(*builder, ast.Call){
	token.TextDefine:     (*builder).define,
	token.TextClassAlias: (*builder).classAlias,
}

var functionScopes = [ast.NumKinds]bool{ast.KindFunctionDecl: true, ast.KindMethod: true, ast.KindClosure: true, ast.KindArrowFunction: true}

// ClassDecl is the head of a class, interface, trait or enum, whichever it is.
type ClassDecl struct {
	Kind       ClassKind
	Name       ast.Identifier
	Span       ast.Span
	Doc        ast.Span
	Modifiers  ast.Nodes[ast.Modifier]
	Parent     ast.Name
	Extends    ast.Nodes[ast.Name]
	Implements ast.Nodes[ast.Name]
	Members    ast.Nodes[ast.Member]
	Backing    ast.Type
	Attrs      ast.Nodes[ast.AttributeGroup]
}

// ClassDeclOf reads the declaration of a class, an anonymous class, an interface, a trait or
// an enum in one form.
func ClassDeclOf(n ast.Node) (ClassDecl, bool) {
	read := classDecls[n.Kind()]
	if read == nil {
		return ClassDecl{}, false
	}
	return read(n), true
}

var classDecls = [ast.NumKinds]func(ast.Node) ClassDecl{
	ast.KindClassDecl: func(n ast.Node) ClassDecl {
		c := ast.Narrow[ast.ClassDecl](n)
		return ClassDecl{Kind: Class, Name: c.Name(), Span: c.Span(), Doc: c.Doc(), Modifiers: c.Modifiers(), Parent: c.Extends(), Implements: c.Implements(), Members: c.Members(), Attrs: c.Attrs()}
	},
	ast.KindInterfaceDecl: func(n ast.Node) ClassDecl {
		i := ast.Narrow[ast.InterfaceDecl](n)
		return ClassDecl{Kind: Interface, Name: i.Name(), Span: i.Span(), Doc: i.Doc(), Extends: i.Extends(), Members: i.Members(), Attrs: i.Attrs()}
	},
	ast.KindTraitDecl: func(n ast.Node) ClassDecl {
		t := ast.Narrow[ast.TraitDecl](n)
		return ClassDecl{Kind: Trait, Name: t.Name(), Span: t.Span(), Doc: t.Doc(), Members: t.Members(), Attrs: t.Attrs()}
	},
	ast.KindEnumDecl: func(n ast.Node) ClassDecl {
		e := ast.Narrow[ast.EnumDecl](n)
		return ClassDecl{Kind: Enum, Name: e.Name(), Span: e.Span(), Doc: e.Doc(), Implements: e.Implements(), Members: e.Members(), Backing: e.BackingType(), Attrs: e.Attrs()}
	},
}

type builder struct {
	src        string
	names      *names.Table
	top        consteval.Evaluator
	local      consteval.Evaluator
	scope      *consteval.Evaluator
	symbolic   consteval.Options
	unresolved bool
	enterTop   func(ast.Node) bool
	enter      func(ast.Node) bool
	enterCall  func(ast.Node) bool
	t          records
	text       []byte
	scratch    []consteval.Part
	guards     []guard
	asked      []string
	chained    ast.NodeID
	interned   intern.Set
	classFlags Flags
}

type guard struct {
	body ast.Span
	sym  names.Symbol
	name string
}

var builders = sync.Pool{New: func() any {
	b := &builder{interned: intern.New()}
	b.enterTop, b.enter, b.enterCall = b.visitTop, b.visit, b.visitCall
	return b
}}

// Parse builds the table of a source. Build does it for a tree that is there.
func Parse(src string, version token.Version) (*Table, error) {
	var table *Table
	err := parser.Inspect(src, version, func(tree *ast.File) {
		names.Inspect(tree, src, func(resolved *names.Table) { table = Build(tree, src, resolved) })
	})
	return table, err
}

// Build lists what a file declares and includes. The table keeps nothing of the tree.
func Build(tree *ast.File, src string, table *names.Table) *Table {
	return BuildFor(tree.Version, tree, src, table)
}

// BuildFor is Build for source that declares what a version of PHP has in the
// syntax of another.
func BuildFor(version token.Version, tree *ast.File, src string, table *names.Table) *Table {
	b := builders.Get().(*builder)
	defer b.release()
	b.src, b.names, b.symbolic = src, table, consteval.Symbolic(consteval.IndexRuleFor(tree.Version))
	b.top, b.local = consteval.New(src, table, b.symbolic), consteval.New(src, table, b.symbolic)
	b.walk(tree.Program())
	l := b.t.layout(b.text)
	return l.table(l.pack(b.t.sections(), b.text), version, tree.Mode)
}

func (b *builder) release() {
	b.interned.Reset()
	b.src, b.names, b.scope, b.symbolic = token.TextNone, nil, nil, consteval.Options{}
	b.chained = 0
	b.top, b.local = consteval.Evaluator{}, consteval.Evaluator{}
	b.t = records{
		classes: b.t.classes[:0], members: b.t.members[:0], params: b.t.params[:0], functions: b.t.functions[:0],
		constants: b.t.constants[:0], includes: b.t.includes[:0], aliases: b.t.aliases[:0], parts: b.t.parts[:0], names: b.t.names[:0],
	}
	clear(b.scratch[:cap(b.scratch)])
	clear(b.guards[:cap(b.guards)])
	clear(b.asked[:cap(b.asked)])
	b.text, b.scratch, b.guards, b.asked = b.text[:0], b.scratch[:0], b.guards[:0], b.asked[:0]
	builders.Put(b)
}

func (b *builder) walk(program ast.Program) {
	for s := range program.TopLevel() {
		b.scope = &b.top
		ast.Walk(s, b.enterTop)
		b.top.Exec(s)
	}
}

func (b *builder) visitTop(n ast.Node) bool {
	if !functionScopes[n.Kind()] {
		return b.visit(n)
	}
	b.functionScope(n)
	return false
}

func (b *builder) functionScope(n ast.Node) {
	b.local, b.scope, b.unresolved = consteval.New(b.src, b.names, b.symbolic), &b.local, false
	start := b.t.mark(len(b.guards))
	ast.Walk(n, b.enter)
	if body, ok := functionBody(n); ok && b.unresolved {
		b.guards = b.guards[:min(len(b.guards), start.guards)]
		b.t.rollback(start)
		b.local = consteval.New(b.src, b.names, b.symbolic)
		ast.Walk(n, func(c ast.Node) bool { return c.ID() != body.ID() && b.enter(c) })
		for _, st := range body.Stmts().All() {
			ast.Walk(st, b.enter)
			b.local.Exec(st)
		}
	}
	b.scope = &b.top
}

func functionBody(n ast.Node) (ast.Block, bool) {
	var body ast.Block
	switch n.Kind() {
	case ast.KindFunctionDecl:
		body = ast.Narrow[ast.FunctionDecl](n).Body()
	case ast.KindMethod:
		body = ast.Narrow[ast.Method](n).Body()
	case ast.KindClosure:
		body = ast.Narrow[ast.Closure](n).Body()
	}
	return body, !body.IsNil()
}

func (b *builder) visit(n ast.Node) bool {
	kind := n.Kind()
	switch kind {
	case ast.KindInclude:
		b.include(ast.Narrow[ast.Include](n))
	case ast.KindFunctionDecl:
		b.function(ast.Narrow[ast.FunctionDecl](n))
	case ast.KindConst:
		b.constants(ast.Narrow[ast.Const](n))
	case ast.KindForeach:
		b.loop(ast.Narrow[ast.Foreach](n))
		return false
	default:
		if read := classDecls[kind]; read != nil {
			b.class(read(n))
			return true
		}
		b.runs(n)
	}
	return true
}

func (b *builder) loop(loop ast.Foreach) {
	outer := b.scope
	walker := b.enter
	if outer == &b.top {
		walker = b.enterTop
	}
	for _, part := range [...]ast.Expr{loop.Subject(), loop.Key(), loop.Value()} {
		if !part.IsNil() {
			ast.Walk(part, walker)
		}
	}
	iterations, unrolled := outer.Iterations(loop)
	for i := range iterations {
		b.scope = &iterations[i]
		ast.Walk(loop.Body(), b.enterCall)
	}
	b.scope = outer
	outer.EnterLoop(loop)
	if unrolled {
		ast.Walk(loop.Body(), func(n ast.Node) bool { return n.Kind() == ast.KindCall || walker(n) })
	} else {
		ast.Walk(loop.Body(), walker)
	}
}

func (b *builder) visitCall(n ast.Node) bool {
	if functionScopes[n.Kind()] {
		return false
	}
	b.runs(n)
	return true
}

func (b *builder) runs(n ast.Node) {
	switch n.Kind() {
	case ast.KindCall:
		b.call(ast.Narrow[ast.Call](n))
	case ast.KindIf:
		i := ast.Narrow[ast.If](n)
		b.guardWhenUndefined(i.Cond(), i.Then().Span())
		if g, ok := b.checked(i.Cond()); ok && !i.Else().IsNil() {
			g.body = i.Else().Span()
			b.guards = append(b.guards, g)
		}
		b.ask(i.Cond())
	case ast.KindElseIf:
		e := ast.Narrow[ast.ElseIf](n)
		b.guardWhenUndefined(e.Cond(), e.Body().Span())
	case ast.KindBinary:
		bin := ast.Narrow[ast.Binary](n)
		switch bin.Op() {
		case token.BooleanAnd, token.And:
			b.guardChain(bin)
		case token.BooleanOr, token.Or:
			if g, ok := b.checked(bin.Left()); ok {
				g.body = bin.Right().Span()
				b.guards = append(b.guards, g)
			}
		}
	}
}

// guardChain guards what follows each operand of a chain of && by it, when the
// outermost && is visited, which comes first.
func (b *builder) guardChain(outer ast.Binary) {
	visited := outer.ID() == b.chained
	b.chained = 0
	if left, ok := conjunction(outer.Left()); ok {
		b.chained = left.ID()
	}
	if visited {
		return
	}
	end := outer.Span().End
	for bin := outer; ; {
		follows := ast.Span{Start: bin.Right().Span().Start, End: end}
		left, ok := conjunction(bin.Left())
		if !ok {
			b.guardWhenUndefined(bin.Left(), follows)
			return
		}
		b.guardWhenUndefined(left.Right(), follows)
		bin = left
	}
}

func conjunction(e ast.Expr) (ast.Binary, bool) {
	bin, ok := ast.As[ast.Binary](e)
	return bin, ok && (bin.Op() == token.BooleanAnd || bin.Op() == token.And)
}

func (b *builder) guardWhenUndefined(cond ast.Expr, body ast.Span) {
	switch cond.Kind() {
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](cond.Node())
		if g, ok := b.checked(u.Operand()); ok && u.Op() == token.Bang {
			g.body = body
			b.guards = append(b.guards, g)
		}
	case ast.KindBinary:
		if bin, ok := conjunction(cond); ok {
			b.guardWhenUndefined(bin.Left(), body)
			b.guardWhenUndefined(bin.Right(), body)
		}
	}
}

// ask notes the constants without which code does not run. Where one is defined after it,
// other code may have given it another value.
func (b *builder) ask(cond ast.Expr) {
	if bin, ok := conjunction(cond); ok {
		b.ask(bin.Left())
		b.ask(bin.Right())
		return
	}
	if g, ok := b.checked(cond); ok && g.sym == names.Constant {
		b.asked = append(b.asked, g.name)
	}
}

func (b *builder) checked(e ast.Expr) (guard, bool) {
	c, ok := ast.As[ast.Call](e)
	if !ok || c.Args().Args().Len() == 0 {
		return guard{}, false
	}
	callee, ok := b.callee(c)
	if !ok {
		return guard{}, false
	}
	sym, ok := ExistenceCheck(callee)
	if !ok {
		return guard{}, false
	}
	name, ok := b.nameArg(c, 0)
	return guard{sym: sym, name: name}, ok
}

func (b *builder) guarded(at ast.Span, sym names.Symbol, name string) bool {
	found := false
	b.guards = slices.DeleteFunc(b.guards, func(g guard) bool {
		found = found || g.body.Start <= at.Start && at.End <= g.body.End && g.sym == sym && names.SameName(sym, g.name, name)
		return g.body.End <= at.Start
	})
	return found
}

func (b *builder) internString(s string) text {
	return b.internFrom(len(b.text), append(packed.Reserve(b.text, len(s)), s...))
}

func (b *builder) internFrom(start int, appended []byte) text {
	length := uint32(len(appended) - start)
	var at uint32
	b.text, at = b.interned.Dedupe(appended, start)
	return text{at: at, length: length}
}

func (b *builder) addName(n ast.Name) {
	if !n.IsNil() {
		b.t.names = append(packed.Reserve(b.t.names, 1), b.internString(names.NameOf(b.names, n, b.src)))
	}
}

func (b *builder) nameList(ns ast.Nodes[ast.Name]) list {
	first := len(b.t.names)
	for _, n := range ns.All() {
		b.addName(n)
	}
	return b.since(first, len(b.t.names))
}

func (b *builder) since(first, end int) list {
	return list{first: uint32(first), count: uint32(end - first)}
}

func (b *builder) class(p ClassDecl) {
	if p.Name.IsNil() {
		return
	}
	name := names.NameOf(b.names, p.Name, b.src)
	r := classRecord{kind: p.Kind, name: b.internString(name), span: p.Span, nameSpan: p.Name.Span(), doc: p.Doc, backing: b.typeText(p.Backing)}
	_, _, r.flags = Modifiers(p.Modifiers)
	if b.guarded(p.Span, names.Class, name) {
		r.flags |= Guarded
	}
	first := len(b.t.names)
	b.addName(p.Parent)
	b.nameList(p.Extends)
	r.extends = b.since(first, len(b.t.names))
	r.implements = b.nameList(p.Implements)
	b.classFlags = r.flags
	r.members, r.traits = b.members(p.Members)
	b.t.classes = append(packed.Reserve(b.t.classes, 1), r)
}

var visibilities = [token.NumKinds]Visibility{token.Public: Public + 1, token.Protected: Protected + 1, token.Private: Private + 1}

func VisibilityOf(k token.Kind) (Visibility, bool) {
	v := visibilities[k]
	return v - 1, v != 0
}

// Modifiers gives the visibility, that for writing, as SetVisibility tells, and the flags.
func Modifiers(ms ast.Nodes[ast.Modifier]) (Visibility, Visibility, Flags) {
	return PropertyModifiers(ms, 0)
}

// PropertyModifiers is Modifiers for a property, which is readonly when the flags of its
// class say so.
func PropertyModifiers(ms ast.Nodes[ast.Modifier], class Flags) (Visibility, Visibility, Flags) {
	vis, set := Public, Public
	flags := class & Readonly
	for _, m := range ms.All() {
		if v, ok := VisibilityOf(m.Token()); ok {
			vis = v
			continue
		}
		switch m.Token() {
		case token.PublicSet:
			set, flags = Public, flags|ExplicitSet
		case token.ProtectedSet:
			set, flags = Protected, flags|ExplicitSet
		case token.PrivateSet:
			set, flags = Private, flags|ExplicitSet
		case token.Abstract:
			flags |= Abstract
		case token.Final:
			flags |= Final
		case token.Readonly:
			flags |= Readonly
		case token.Static:
			flags |= Static
		}
	}
	switch {
	case flags&ExplicitSet != 0:
	case flags&Readonly != 0 && vis == Public:
		set = Protected
	default:
		set = vis
	}
	return vis, set, flags
}

func (b *builder) members(ms ast.Nodes[ast.Member]) (list, list) {
	first, traits := len(b.t.members), len(b.t.names)
	for _, m := range ms.All() {
		switch m.Kind() {
		case ast.KindMethod:
			b.method(ast.Narrow[ast.Method](m))
		case ast.KindProperty:
			b.property(ast.Narrow[ast.Property](m))
		case ast.KindClassConst:
			b.classConst(ast.Narrow[ast.ClassConst](m))
		case ast.KindEnumCase:
			c := ast.Narrow[ast.EnumCase](m)
			b.t.members = append(packed.Reserve(b.t.members, 1), memberRecord{kind: Case, name: b.identifier(c.Name()), span: c.Span(), nameSpan: c.Name().Span(), doc: c.Doc(), value: spanOf(c.Value())})
		case ast.KindTraitUse:
			b.nameList(ast.Narrow[ast.TraitUse](m).Traits())
		}
	}
	return b.since(first, len(b.t.members)), b.since(traits, len(b.t.names))
}

func spanOf(e ast.Expr) ast.Span {
	if e.IsNil() {
		return ast.Span{}
	}
	return e.Span()
}

func (b *builder) identifier(id ast.Identifier) text {
	if id.IsNil() {
		return text{}
	}
	return b.internString(id.Span().Text(b.src))
}

func (b *builder) variable(v ast.Variable) text {
	if v.IsNil() {
		return text{}
	}
	return b.internString(ast.VariableName(b.src, v))
}

func (b *builder) method(m ast.Method) {
	vis, set, flags := Modifiers(m.Modifiers())
	if m.ByRef() {
		flags |= ByRef
	}
	params := b.params(m.Params())
	b.t.members = append(packed.Reserve(b.t.members, 1), memberRecord{
		kind: Method, name: b.identifier(m.Name()), typ: b.typeText(m.ReturnType()), params: params,
		span: m.Span(), nameSpan: m.Name().Span(), doc: m.Doc(), visibility: vis, setVisibility: set, flags: flags,
	})
	if m.Name().IsNil() || !strings.EqualFold(m.Name().Span().Text(b.src), token.TextConstructor) {
		return
	}
	for _, p := range m.Params().All() {
		if p.Modifiers().Len() == 0 {
			continue
		}
		vis, set, flags := PropertyModifiers(p.Modifiers(), b.classFlags)
		b.t.members = append(packed.Reserve(b.t.members, 1), memberRecord{
			kind: Property, name: b.variable(p.Var()), typ: b.typeText(p.Type()), span: p.Span(), nameSpan: spanOf(p.Var().Expr()),
			doc: p.Doc(), value: spanOf(p.Default()), visibility: vis, setVisibility: set, flags: flags | Promoted,
		})
	}
}

func (b *builder) params(ps ast.Nodes[ast.Param]) list {
	first := len(b.t.params)
	for _, p := range ps.All() {
		vis, _, flags := Modifiers(p.Modifiers())
		if p.Modifiers().Len() > 0 {
			flags |= Promoted
		}
		if p.ByRef() {
			flags |= ByRef
		}
		if p.Variadic() {
			flags |= Variadic
		}
		if !p.Default().IsNil() {
			flags |= Optional
		}
		b.t.params = append(packed.Reserve(b.t.params, 1), paramRecord{name: b.variable(p.Var()), typ: b.typeText(p.Type()), span: p.Span(), value: spanOf(p.Default()), visibility: vis, flags: flags})
	}
	return b.since(first, len(b.t.params))
}

func (b *builder) property(p ast.Property) {
	vis, set, flags := PropertyModifiers(p.Modifiers(), b.classFlags)
	typ := b.typeText(p.Type())
	for _, item := range p.Items().All() {
		b.t.members = append(packed.Reserve(b.t.members, 1), memberRecord{
			kind: Property, name: b.variable(item.Var()), typ: typ, span: p.Span(), nameSpan: spanOf(item.Var().Expr()),
			doc: p.Doc(), value: spanOf(item.Default()), visibility: vis, setVisibility: set, flags: flags,
		})
	}
}

func (b *builder) classConst(c ast.ClassConst) {
	vis, set, flags := Modifiers(c.Modifiers())
	typ := b.typeText(c.Type())
	for _, item := range c.Items().All() {
		b.t.members = append(packed.Reserve(b.t.members, 1), memberRecord{
			kind: Constant, name: b.identifier(item.Name()), typ: typ, span: c.Span(), nameSpan: item.Name().Span(),
			doc: c.Doc(), value: spanOf(item.Value()), visibility: vis, setVisibility: set, flags: flags,
		})
	}
}

func (b *builder) function(f ast.FunctionDecl) {
	if f.Name().IsNil() {
		return
	}
	name := names.NameOf(b.names, f.Name(), b.src)
	var flags Flags
	if f.ByRef() {
		flags |= ByRef
	}
	if b.guarded(f.Span(), names.Function, name) {
		flags |= Guarded
	}
	params := b.params(f.Params())
	b.t.functions = append(packed.Reserve(b.t.functions, 1), functionRecord{
		name: b.internString(name), typ: b.typeText(f.ReturnType()), params: params,
		span: f.Span(), nameSpan: f.Name().Span(), doc: f.Doc(), flags: flags,
	})
}

func (b *builder) constants(c ast.Const) {
	for _, item := range c.Items().All() {
		if item.IsNil() || item.Name().IsNil() {
			continue
		}
		b.t.constants = append(packed.Reserve(b.t.constants, 1), constantRecord{
			name: b.internString(names.NameOf(b.names, item.Name(), b.src)), span: c.Span(), nameSpan: item.Name().Span(), doc: c.Doc(), value: spanOf(item.Value()), parts: b.valueParts(item.Value()),
		})
	}
}

func (b *builder) callee(c ast.Call) (string, bool) {
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return token.TextNone, false
	}
	r, ok := b.names.Lookup(fetch.Name().ID())
	return r.Effective(), ok
}

func (b *builder) call(c ast.Call) {
	name, ok := b.callee(c)
	if !ok {
		return
	}
	var buf [callBuffer]byte
	if decl := calls[string(token.AppendLowerASCII(buf[:0], name))]; decl != nil && c.Args().Args().Len() >= pairArgs {
		decl(b, c)
	}
}

func (b *builder) nameArg(c ast.Call, i int) (string, bool) {
	v := b.scope.Eval(c.Args().Args().At(i).Value())
	if !v.Known() {
		return token.TextNone, false
	}
	s, ok := v.Text()
	return lexer.TrimLeadingSeparator(s), ok
}

func (b *builder) define(c ast.Call) {
	name, ok := b.declaredName(c, 0)
	if !ok {
		return
	}
	args := c.Args().Args()
	var flags Flags
	if b.guarded(c.Span(), names.Constant, name) {
		flags |= Guarded
	}
	if slices.ContainsFunc(b.asked, func(asked string) bool { return names.SameName(names.Constant, asked, name) }) {
		flags |= Asked
	}
	b.t.constants = append(packed.Reserve(b.t.constants, 1), constantRecord{
		name: b.internString(name), span: c.Span(), nameSpan: args.At(0).Value().Span(), value: spanOf(args.At(1).Value()),
		parts: b.valueParts(args.At(1).Value()), flags: flags,
	})
}

func (b *builder) declaredName(c ast.Call, i int) (string, bool) {
	name, ok := b.nameArg(c, i)
	b.unresolved = b.unresolved || !ok && b.scope != &b.top
	return name, ok
}

func (b *builder) classAlias(c ast.Call) {
	original, ok := b.declaredName(c, 0)
	if !ok {
		return
	}
	alias, ok := b.declaredName(c, 1)
	if !ok {
		return
	}
	b.t.aliases = append(packed.Reserve(b.t.aliases, 1), aliasRecord{name: b.internString(alias), original: b.internString(original), span: c.Span()})
}

func (b *builder) include(inc ast.Include) {
	r := includeRecord{kind: inc.Token(), span: inc.Span(), local: b.scope == &b.local}
	if v := b.scope.Eval(inc.Operand()); v.Known() {
		var p string
		r.base, p = includePath(v)
		r.path = b.internString(p)
		r.parts = b.parts(v)
	}
	b.t.includes = append(packed.Reserve(b.t.includes, 1), r)
}

func (b *builder) valueParts(e ast.Expr) list {
	v := b.scope.Eval(e)
	if !v.Known() {
		return list{}
	}
	return b.parts(v)
}

func (b *builder) parts(v consteval.Value) list {
	parts, ok := v.AppendParts(b.scratch[:0])
	b.scratch = parts
	if !ok {
		return list{}
	}
	first := len(b.t.parts)
	for _, p := range parts {
		b.t.parts = append(packed.Reserve(b.t.parts, 1), partRecord{text: b.internString(p.Text), kind: p.Kind})
	}
	return b.since(first, len(b.t.parts))
}

func includePath(v consteval.Value) (PathBase, string) {
	if v.Kind() == consteval.Composite {
		return Composite, token.TextNone
	}
	if p, ok := v.Path(); ok {
		return FromFile, filepath.Clean(p)
	}
	s, ok := v.Text()
	if !ok {
		return Dynamic, token.TextNone
	}
	return PathBaseOf(s), filepath.Clean(s)
}

// PathBaseOf tells what PHP takes the path of an include as relative to.
func PathBaseOf(s string) PathBase {
	switch {
	case s == token.TextNone:
		return FromIncludePath
	case filepath.IsAbs(s) || os.IsPathSeparator(s[0]):
		return Absolute
	case under(s, token.TextCurrentDir) || under(s, token.TextParentDir):
		return FromWorkingDir
	}
	return FromIncludePath
}

func under(s, dir string) bool {
	rest, ok := strings.CutPrefix(s, dir)
	return ok && rest != token.TextNone && os.IsPathSeparator(rest[0])
}

func (b *builder) typeText(t ast.Type) text {
	if t.IsNil() {
		return text{}
	}
	return b.internFrom(len(b.text), b.writeType(b.text, t))
}

func (b *builder) writeType(dst []byte, t ast.Type) []byte {
	switch t.Kind() {
	case ast.KindNamedType:
		name := ast.Narrow[ast.NamedType](t).Name()
		if r, ok := b.names.Lookup(name.ID()); ok {
			return append(append(dst, token.CharBackslash), r.Name...)
		}
		return token.AppendLowerASCII(dst, name.Span().Text(b.src))
	case ast.KindNullableType:
		return b.writeType(append(dst, token.CharQuestion), ast.Narrow[ast.NullableType](t).Inner())
	case ast.KindUnionType:
		return b.writeTypes(dst, ast.Narrow[ast.UnionType](t).Types(), token.CharVerticalBar)
	case ast.KindIntersectionType:
		return b.writeTypes(dst, ast.Narrow[ast.IntersectionType](t).Types(), token.CharAmpersand)
	}
	return dst
}

func (b *builder) writeTypes(dst []byte, types ast.Nodes[ast.Type], sep byte) []byte {
	for i, t := range types.All() {
		if i > 0 {
			dst = append(dst, sep)
		}
		if t.Kind() == ast.KindIntersectionType {
			dst = b.writeType(append(dst, token.CharLeftParen), t)
			dst = append(dst, token.CharRightParen)
			continue
		}
		dst = b.writeType(dst, t)
	}
	return dst
}
