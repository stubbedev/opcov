package analysis

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const errUnexpectedNode = "unexpected %s node at offset %d"

type syntaxTree struct {
	nodes    []*node
	comments comments
}

type builder struct {
	src   source
	notes *annotator
	docs  map[ast.NodeID]int
	err   error
}

func buildTree(file *ast.File, src source) (syntaxTree, error) {
	b := &builder{src: src, notes: newAnnotator(src), docs: map[ast.NodeID]int{}}
	var shebang []*node
	if file.Shebang.End > file.Shebang.Start {
		shebang = append(shebang, b.open(kindOther, b.src.firstToken(file.Shebang), b.src.lastToken(file.Shebang)))
	}
	stmts, terminator := b.statements(file.Program().Stmts(), 0)
	stmts = append(shebang, b.withZeroLengthNop(stmts, terminator)...)
	if b.err != nil {
		return syntaxTree{}, b.err
	}
	return syntaxTree{nodes: groupNamespaces(stmts), comments: comments{attached: b.notes.attached, docs: b.docs}}, nil
}

func (b *builder) fail(n ast.Node) *node {
	if b.err == nil {
		b.err = fmt.Errorf(errUnexpectedNode, n.Kind(), n.Span().Start)
	}
	return nil
}

func (b *builder) open(kind nodeKind, first, last int) *node {
	n := &node{
		kind:  kind,
		start: position{line: b.src.tokenLine(first), offset: int(b.src.tokens[first].Start)},
		end:   position{line: b.src.lineAfter(last), offset: int(b.src.tokens[last].End) - 1},
	}
	n.comments = b.notes.enter(first)
	return n
}

func (b *builder) from(kind nodeKind, origin ast.Node) *node {
	span := origin.Span()
	n := b.open(kind, b.src.firstToken(span), b.src.lastToken(span))
	if doc, ok := b.notes.doc(n.comments); ok {
		b.docs[origin.ID()] = doc
	}
	return n
}

func (b *builder) inert(origin ast.Node) *node {
	if origin.IsNil() {
		return nil
	}
	return b.from(kindInert, origin)
}

func (b *builder) statements(list ast.Nodes[ast.Stmt], from int) ([]*node, int) {
	var out []*node
	cursor := from
	for _, stmt := range list.All() {
		first := b.src.firstToken(stmt.Span())
		out = b.closeTagNops(out, cursor, first)
		if n := b.statement(stmt); n != nil {
			out = append(out, n)
		}
		cursor = b.src.lastToken(stmt.Span()) + 1
	}
	for ; cursor < b.src.sentinel(); cursor++ {
		if b.src.kind(cursor) == token.CloseTag {
			out = b.nopBefore(out, cursor)
			continue
		}
		if !b.src.dropped(cursor) {
			break
		}
	}
	return out, cursor
}

func (b *builder) closeTagNops(out []*node, from, to int) []*node {
	for t := from; t < to; t++ {
		if b.src.kind(t) == token.CloseTag {
			out = b.nopBefore(out, t)
		}
	}
	return out
}

func (b *builder) nopBefore(out []*node, t int) []*node {
	if _, ok := b.src.commentBefore(t); !ok {
		return out
	}
	return append(out, b.open(kindNop, t, t))
}

func (b *builder) withZeroLengthNop(stmts []*node, terminator int) []*node {
	c, ok := b.src.commentBefore(terminator)
	if !ok {
		return stmts
	}
	end := position{line: b.src.tokenEndLine(c), offset: int(b.src.tokens[c].End) - 1}
	nop := &node{kind: kindNop, start: position{line: end.line, offset: end.offset + 1}, end: end}
	nop.comments = b.notes.enter(c + 1)
	return append(stmts, nop)
}

func (b *builder) block(block ast.Block) []*node {
	stmts, terminator := b.statements(block.Stmts(), b.src.firstToken(block.Span())+1)
	return b.withZeroLengthNop(stmts, terminator)
}

func (b *builder) body(stmt ast.Stmt) []*node {
	if stmt.IsNil() {
		return nil
	}
	if block, ok := ast.As[ast.Block](stmt); ok {
		return b.block(block)
	}
	if n := b.statement(stmt); n != nil {
		return []*node{n}
	}
	return nil
}

func (b *builder) alternative(stmt ast.Stmt) bool {
	return stmt.Kind() == ast.KindBlock && b.src.kind(b.src.firstToken(stmt.Span())) == token.Colon
}

func fixupAlternative(n *node) {
	if len(n.stmts) > 0 && n.stmts[len(n.stmts)-1].kind == kindNop {
		n.end = n.stmts[len(n.stmts)-1].end
	}
}

func (b *builder) statement(stmt ast.Stmt) *node {
	switch stmt.Kind() {
	case ast.KindNop:
		if _, ok := b.src.commentBefore(b.src.firstToken(stmt.Span())); !ok {
			return nil
		}
		return b.from(kindNop, stmt.Node())
	case ast.KindBlock:
		n := b.from(kindBlock, stmt.Node())
		n.stmts = n.addAll(b.block(ast.Narrow[ast.Block](stmt)))
		return n
	case ast.KindIf:
		return b.ifStatement(ast.Narrow[ast.If](stmt))
	case ast.KindTry:
		return b.tryStatement(ast.Narrow[ast.Try](stmt))
	case ast.KindDeclare:
		return b.declare(ast.Narrow[ast.Declare](stmt))
	case ast.KindNamespace:
		return b.namespace(ast.Narrow[ast.Namespace](stmt))
	case ast.KindUse:
		return b.use(ast.Narrow[ast.Use](stmt))
	}
	return b.visit(stmt.Node())
}

func (b *builder) ifStatement(stmt ast.If) *node {
	n := b.from(kindIf, stmt.Node())
	n.cond = n.add(b.expr(stmt.Cond()))
	n.stmts = n.addAll(b.body(stmt.Then()))
	for _, elseIf := range stmt.ElseIfs().All() {
		branch := b.from(kindElseIf, elseIf.Node())
		branch.cond = branch.add(b.expr(elseIf.Cond()))
		branch.stmts = branch.addAll(b.body(elseIf.Body()))
		if b.alternative(elseIf.Body()) {
			fixupAlternative(branch)
		}
		n.branches = append(n.branches, n.add(branch))
	}
	otherwise := stmt.Else()
	if otherwise.IsNil() {
		return n
	}
	keyword := b.src.previousSignificant(b.src.firstToken(otherwise.Span()))
	branch := b.open(kindElse, keyword, b.src.lastToken(otherwise.Span()))
	branch.stmts = branch.addAll(b.body(otherwise))
	if b.alternative(otherwise) {
		fixupAlternative(branch)
	}
	n.otherwise = n.add(branch)
	return n
}

func (b *builder) tryStatement(stmt ast.Try) *node {
	n := b.from(kindTryCatch, stmt.Node())
	n.stmts = n.addAll(b.block(stmt.Body()))
	for _, c := range stmt.Catches().All() {
		n.add(b.visit(c.Node()))
	}
	finally := stmt.Finally()
	if finally.IsNil() {
		return n
	}
	keyword := b.src.previousSignificant(b.src.firstToken(finally.Span()))
	branch := b.open(kindFinally, keyword, b.src.lastToken(finally.Span()))
	branch.stmts = branch.addAll(b.block(finally))
	n.add(branch)
	return n
}

func (b *builder) declare(stmt ast.Declare) *node {
	n := b.from(kindDeclare, stmt.Node())
	for _, directive := range stmt.Directives().All() {
		item := n.add(b.from(kindInert, directive.Node()))
		item.add(b.inert(directive.Name().Node()))
		item.add(b.expr(directive.Value()))
	}
	n.stmts = n.addAll(b.body(stmt.Body()))
	return n
}

func (b *builder) namespace(stmt ast.Namespace) *node {
	n := b.from(kindNamespace, stmt.Node())
	name := stmt.Name()
	n.add(b.inert(name.Node()))
	if !stmt.Braced() {
		n.unbraced = true
		return n
	}
	keyword := b.src.firstToken(stmt.Span())
	if !name.IsNil() {
		keyword = b.src.lastToken(name.Span())
	}
	stmts, terminator := b.statements(stmt.Stmts(), b.src.nextSignificant(keyword+1)+1)
	n.stmts = n.addAll(b.withZeroLengthNop(stmts, terminator))
	return n
}

func groupNamespaces(stmts []*node) []*node {
	if !semicolonNamespaced(stmts) {
		return stmts
	}
	var out []*node
	var current *node
	for _, stmt := range stmts {
		switch {
		case stmt.kind == kindNamespace:
			current = stmt
			out = append(out, stmt)
		case stmt.kind == kindHaltCompiler || current == nil:
			out = append(out, stmt)
		default:
			current.stmts = append(current.stmts, current.add(stmt))
			current.end = stmt.end
		}
	}
	return out
}

func semicolonNamespaced(stmts []*node) bool {
	for _, stmt := range stmts {
		if stmt.kind == kindNamespace {
			return stmt.unbraced
		}
	}
	return false
}

func (b *builder) use(stmt ast.Use) *node {
	n := b.from(kindInert, stmt.Node())
	n.add(b.inert(stmt.Prefix().Node()))
	for _, item := range stmt.Items().All() {
		use := n.add(b.from(kindInert, item.Node()))
		use.add(b.inert(item.Name().Node()))
		use.add(b.inert(item.Alias().Node()))
	}
	return n
}

func (b *builder) members(n *node, decl ast.Node, members ast.Nodes[ast.Member]) {
	var stmts []*node
	for _, member := range members.All() {
		stmts = append(stmts, b.visit(member.Node()))
	}
	n.stmts = n.addAll(b.withZeroLengthNop(stmts, b.src.lastToken(decl.Span())))
}

func (b *builder) attributes(n *node, groups ast.Nodes[ast.AttributeGroup]) {
	for _, group := range groups.All() {
		g := n.add(b.from(kindOther, group.Node()))
		for _, attr := range group.Attrs().All() {
			a := g.add(b.from(kindAttribute, attr.Node()))
			a.add(b.inert(attr.Name().Node()))
			b.arguments(a, attr.Args())
		}
	}
}

func (b *builder) arguments(n *node, args ast.ArgList) {
	if args.IsNil() {
		return
	}
	for _, arg := range args.Args().All() {
		a := n.add(b.from(kindOther, arg.Node()))
		a.add(b.inert(arg.Name().Node()))
		a.add(b.expr(arg.Value()))
	}
	if args.RestPlaceholder() {
		ellipsis := b.src.previousSignificant(b.src.lastToken(args.Span()))
		n.add(b.open(kindOther, ellipsis, ellipsis))
	}
}

func (b *builder) params(n *node, params ast.Nodes[ast.Param]) {
	for _, param := range params.All() {
		p := b.from(kindParam, param.Node())
		b.attributes(p, param.Attrs())
		p.add(b.typ(param.Type()))
		p.add(b.expr(param.Var().Expr()))
		p.add(b.expr(param.Default()))
		for _, hook := range param.Hooks().All() {
			p.add(b.visit(hook.Node()))
		}
		n.params = append(n.params, n.add(p))
	}
}

func (b *builder) typ(t ast.Type) *node {
	if t.IsNil() {
		return nil
	}
	switch t.Kind() {
	case ast.KindNamedType:
		return b.from(kindInert, t.Node())
	case ast.KindNullableType:
		n := b.from(kindInert, t.Node())
		n.add(b.typ(ast.Narrow[ast.NullableType](t).Inner()))
		return n
	case ast.KindUnionType:
		return b.types(b.from(kindInert, t.Node()), ast.Narrow[ast.UnionType](t).Types())
	case ast.KindIntersectionType:
		return b.types(b.intersection(t), ast.Narrow[ast.IntersectionType](t).Types())
	}
	return b.fail(t.Node())
}

func (b *builder) intersection(t ast.Type) *node {
	first, last := b.src.firstToken(t.Span()), b.src.lastToken(t.Span())
	if b.src.kind(first) != token.LeftParen {
		return b.from(kindInert, t.Node())
	}
	return b.open(kindInert, b.src.nextSignificant(first+1), b.src.previousSignificant(last))
}

func (b *builder) types(n *node, types ast.Nodes[ast.Type]) *node {
	for _, t := range types.All() {
		n.add(b.typ(t))
	}
	return n
}

func (b *builder) names(n *node, names ast.Nodes[ast.Name]) []*node {
	var out []*node
	for _, name := range names.All() {
		out = append(out, n.add(b.from(kindInert, name.Node())))
	}
	return out
}

func (b *builder) exprs(n *node, exprs ast.Nodes[ast.Expr]) []*node {
	var out []*node
	for _, e := range exprs.All() {
		out = append(out, n.add(b.expr(e)))
	}
	return out
}

func (b *builder) expr(e ast.Expr) *node {
	if e.IsNil() {
		return nil
	}
	return b.visit(e.Node())
}

func (b *builder) classRef(e ast.Expr) *node {
	if e.Kind() == ast.KindConstFetch && !e.Parenthesized() {
		return b.from(kindInert, e.Node())
	}
	return b.expr(e)
}

func (b *builder) memberName(e ast.Expr) *node {
	if e.Kind() == ast.KindIdentifierExpr {
		return b.from(kindInert, e.Node())
	}
	return b.expr(e)
}

func (b *builder) staticPropertyName(e ast.Expr) *node {
	switch e.Kind() {
	case ast.KindVariable:
		return b.from(kindInert, e.Node())
	case ast.KindVariableVariable:
		return b.expr(ast.Narrow[ast.VariableVariable](e).Name())
	}
	return b.expr(e)
}

func (b *builder) classLike(kind nodeKind, origin ast.Node, attrs ast.Nodes[ast.AttributeGroup], name ast.Identifier) *node {
	n := b.from(kind, origin)
	b.attributes(n, attrs)
	n.add(b.inert(name.Node()))
	return n
}

func (b *builder) class(decl ast.ClassDecl) *node {
	n := b.classLike(kindClass, decl.Node(), decl.Attrs(), decl.Name())
	n.add(b.inert(decl.Extends().Node()))
	b.names(n, decl.Implements())
	b.members(n, decl.Node(), decl.Members())
	return n
}

func (b *builder) function(kind nodeKind, origin ast.Node, f functionLike) *node {
	n := b.from(kind, origin)
	b.attributes(n, f.attrs)
	n.add(b.inert(f.name.Node()))
	b.params(n, f.params)
	n.add(b.typ(f.returns))
	if f.body.IsNil() {
		return n
	}
	n.stmts = n.addAll(b.block(f.body))
	return n
}

type functionLike struct {
	attrs   ast.Nodes[ast.AttributeGroup]
	name    ast.Identifier
	params  ast.Nodes[ast.Param]
	returns ast.Type
	body    ast.Block
}

func (b *builder) visit(n ast.Node) *node {
	switch n.Kind() {
	case ast.KindExprStmt:
		out := b.from(kindExpression, n)
		out.operand = out.add(b.expr(ast.Narrow[ast.ExprStmt](n).Expr()))
		return out
	case ast.KindEcho:
		out := b.from(kindOther, n)
		b.exprs(out, ast.Narrow[ast.Echo](n).Exprs())
		return out
	case ast.KindInlineHTML:
		return b.from(kindOther, n)
	case ast.KindHaltCompiler:
		return b.from(kindHaltCompiler, n)
	case ast.KindWhile:
		stmt := ast.Narrow[ast.While](n)
		out := b.from(kindWhile, n)
		out.cond = out.add(b.expr(stmt.Cond()))
		out.stmts = out.addAll(b.body(stmt.Body()))
		return out
	case ast.KindDoWhile:
		stmt := ast.Narrow[ast.DoWhile](n)
		out := b.from(kindDo, n)
		out.stmts = out.addAll(b.body(stmt.Body()))
		out.cond = out.add(b.expr(stmt.Cond()))
		return out
	case ast.KindFor:
		stmt := ast.Narrow[ast.For](n)
		out := b.from(kindFor, n)
		out.init = b.exprs(out, stmt.Init())
		out.conds = b.exprs(out, stmt.Cond())
		out.loop = b.exprs(out, stmt.Loop())
		out.stmts = out.addAll(b.body(stmt.Body()))
		return out
	case ast.KindForeach:
		stmt := ast.Narrow[ast.Foreach](n)
		out := b.from(kindForeach, n)
		out.operand = out.add(b.expr(stmt.Subject()))
		out.add(b.expr(stmt.Key()))
		out.target = out.add(b.expr(stmt.Value()))
		out.stmts = out.addAll(b.body(stmt.Body()))
		return out
	case ast.KindSwitch:
		stmt := ast.Narrow[ast.Switch](n)
		out := b.from(kindSwitch, n)
		out.cond = out.add(b.expr(stmt.Subject()))
		for _, c := range stmt.Cases().All() {
			out.branches = append(out.branches, out.add(b.switchCase(c)))
		}
		return out
	case ast.KindBreak:
		out := b.from(kindBreak, n)
		out.add(b.expr(ast.Narrow[ast.Break](n).Levels()))
		return out
	case ast.KindContinue:
		out := b.from(kindContinue, n)
		out.add(b.expr(ast.Narrow[ast.Continue](n).Levels()))
		return out
	case ast.KindReturn:
		out := b.from(kindReturn, n)
		out.add(b.expr(ast.Narrow[ast.Return](n).Value()))
		return out
	case ast.KindGlobal:
		out := b.from(kindOther, n)
		b.exprs(out, ast.Narrow[ast.Global](n).Vars())
		return out
	case ast.KindStatic:
		out := b.from(kindOther, n)
		for _, v := range ast.Narrow[ast.Static](n).Vars().All() {
			item := out.add(b.from(kindOther, v.Node()))
			item.add(b.expr(v.Var().Expr()))
			item.add(b.expr(v.Default()))
		}
		return out
	case ast.KindUnset:
		out := b.from(kindOther, n)
		b.exprs(out, ast.Narrow[ast.Unset](n).Vars())
		return out
	case ast.KindCatch:
		c := ast.Narrow[ast.Catch](n)
		out := b.from(kindCatch, n)
		out.conds = b.names(out, c.Types())
		out.add(b.expr(c.Var().Expr()))
		out.stmts = out.addAll(b.block(c.Body()))
		return out
	case ast.KindGoto:
		out := b.from(kindGoto, n)
		out.add(b.inert(ast.Narrow[ast.Goto](n).Label().Node()))
		return out
	case ast.KindLabel:
		out := b.from(kindLabel, n)
		out.add(b.inert(ast.Narrow[ast.Label](n).Name().Node()))
		return out
	case ast.KindConst:
		stmt := ast.Narrow[ast.Const](n)
		out := b.from(kindOther, n)
		b.attributes(out, stmt.Attrs())
		b.constItems(out, stmt.Items())
		return out
	case ast.KindFunctionDecl:
		f := ast.Narrow[ast.FunctionDecl](n)
		return b.function(kindFunction, n, functionLike{f.Attrs(), f.Name(), f.Params(), f.ReturnType(), f.Body()})
	case ast.KindMethod:
		m := ast.Narrow[ast.Method](n)
		out := b.function(kindClassMethod, n, functionLike{m.Attrs(), m.Name(), m.Params(), m.ReturnType(), m.Body()})
		for _, modifier := range m.Modifiers().All() {
			out.abstract = out.abstract || modifier.Token() == token.Abstract
		}
		return out
	case ast.KindClassDecl:
		return b.class(ast.Narrow[ast.ClassDecl](n))
	case ast.KindInterfaceDecl:
		decl := ast.Narrow[ast.InterfaceDecl](n)
		out := b.classLike(kindInterface, n, decl.Attrs(), decl.Name())
		b.names(out, decl.Extends())
		b.members(out, n, decl.Members())
		return out
	case ast.KindTraitDecl:
		decl := ast.Narrow[ast.TraitDecl](n)
		out := b.classLike(kindTrait, n, decl.Attrs(), decl.Name())
		b.members(out, n, decl.Members())
		return out
	case ast.KindEnumDecl:
		decl := ast.Narrow[ast.EnumDecl](n)
		out := b.classLike(kindEnum, n, decl.Attrs(), decl.Name())
		out.add(b.typ(decl.BackingType()))
		b.names(out, decl.Implements())
		b.members(out, n, decl.Members())
		return out
	case ast.KindClassConst:
		member := ast.Narrow[ast.ClassConst](n)
		out := b.from(kindOther, n)
		b.attributes(out, member.Attrs())
		out.add(b.typ(member.Type()))
		b.constItems(out, member.Items())
		return out
	case ast.KindProperty:
		return b.property(ast.Narrow[ast.Property](n))
	case ast.KindPropertyHook:
		return b.propertyHook(ast.Narrow[ast.PropertyHook](n))
	case ast.KindTraitUse:
		use := ast.Narrow[ast.TraitUse](n)
		out := b.from(kindOther, n)
		b.names(out, use.Traits())
		for _, adaptation := range use.Adaptations().All() {
			a := out.add(b.from(kindOther, adaptation.Node()))
			a.add(b.inert(adaptation.Trait().Node()))
			a.add(b.inert(adaptation.Method().Node()))
			a.add(b.inert(adaptation.Alias().Node()))
			b.names(a, adaptation.InsteadOf())
		}
		return out
	case ast.KindEnumCase:
		c := ast.Narrow[ast.EnumCase](n)
		out := b.from(kindInert, n)
		b.attributes(out, c.Attrs())
		out.add(b.inert(c.Name().Node()))
		out.add(b.expr(c.Value()))
		return out
	}
	return b.expression(n)
}

func (b *builder) switchCase(c ast.Case) *node {
	n := b.from(kindCase, c.Node())
	head := b.src.firstToken(c.Span())
	if cond := c.Cond(); !cond.IsNil() {
		n.cond = n.add(b.expr(cond))
		head = b.src.lastToken(cond.Span())
	}
	stmts, _ := b.statements(c.Stmts(), b.src.nextSignificant(head+1)+1)
	n.stmts = n.addAll(stmts)
	return n
}

func (b *builder) constItems(n *node, items ast.Nodes[ast.ConstItem]) {
	for _, item := range items.All() {
		c := n.add(b.from(kindInert, item.Node()))
		c.add(b.inert(item.Name().Node()))
		c.add(b.expr(item.Value()))
	}
}

func (b *builder) property(member ast.Property) *node {
	n := b.from(kindProperty, member.Node())
	b.attributes(n, member.Attrs())
	n.add(b.typ(member.Type()))
	for _, item := range member.Items().All() {
		p := n.add(b.from(kindOther, item.Node()))
		p.add(b.from(kindInert, item.Var().Node()))
		p.add(b.expr(item.Default()))
	}
	for _, hook := range member.Hooks().All() {
		n.hooks = append(n.hooks, n.add(b.propertyHook(hook)))
	}
	return n
}

func (b *builder) propertyHook(hook ast.PropertyHook) *node {
	n := b.from(kindPropertyHook, hook.Node())
	b.attributes(n, hook.Attrs())
	n.add(b.inert(hook.Name().Node()))
	b.params(n, hook.Params())
	body := hook.Body()
	switch {
	case body.IsNil():
	case body.Kind() == ast.KindBlock:
		n.stmts = n.addAll(b.block(ast.Narrow[ast.Block](body)))
	default:
		n.add(b.visit(body))
	}
	return n
}

func (b *builder) expression(n ast.Node) *node {
	switch n.Kind() {
	case ast.KindVariable:
		out := b.from(kindVariable, n)
		out.name = strings.TrimPrefix(n.Span().Text(b.src.text), token.TextVariablePrefix)
		return out
	case ast.KindVariableVariable:
		return b.variableVariable(ast.Narrow[ast.VariableVariable](n))
	case ast.KindIdentifierExpr, ast.KindMagicConst:
		return b.from(kindInert, n)
	case ast.KindLiteral:
		return b.from(literalKind(ast.Narrow[ast.Literal](n).Token()), n)
	case ast.KindInterpolatedString:
		return b.interpolated(ast.Narrow[ast.InterpolatedString](n))
	case ast.KindStringPart:
		return b.from(kindStringPart, n)
	case ast.KindConstFetch:
		out := b.from(kindConstFetch, n)
		name := ast.Narrow[ast.ConstFetch](n).Name()
		out.name = strings.ToLower(strings.TrimPrefix(name.Span().Text(b.src.text), namespaceSeparator))
		out.add(b.from(kindInert, name.Node()))
		return out
	case ast.KindArray:
		return b.items(n, ast.Narrow[ast.Array](n).Items())
	case ast.KindList:
		return b.items(n, ast.Narrow[ast.List](n).Items())
	case ast.KindBinary:
		e := ast.Narrow[ast.Binary](n)
		kind := kindOther
		if e.Op() == token.Coalesce {
			kind = kindCoalesce
		}
		out := b.from(kind, n)
		out.add(b.expr(e.Left()))
		out.operand = out.add(b.expr(e.Right()))
		return out
	case ast.KindUnary:
		e := ast.Narrow[ast.Unary](n)
		out := b.from(unaryKind(e.Op()), n)
		out.operand = out.add(b.expr(e.Operand()))
		return out
	case ast.KindPostfix:
		return b.wrap(kindOther, n, ast.Narrow[ast.Postfix](n).Operand())
	case ast.KindAssign:
		e := ast.Narrow[ast.Assign](n)
		out := b.from(kindOther, n)
		out.add(b.expr(e.Target()))
		out.add(b.expr(e.Value()))
		return out
	case ast.KindTernary:
		e := ast.Narrow[ast.Ternary](n)
		out := b.from(kindTernary, n)
		out.cond = out.add(b.expr(e.Cond()))
		out.then = out.add(b.expr(e.Then()))
		out.otherwise = out.add(b.expr(e.Else()))
		return out
	case ast.KindCast:
		return b.wrap(kindOther, n, ast.Narrow[ast.Cast](n).Operand())
	case ast.KindInstanceOf:
		e := ast.Narrow[ast.InstanceOf](n)
		out := b.from(kindOther, n)
		out.add(b.expr(e.Operand()))
		out.add(b.classRef(e.Class()))
		return out
	case ast.KindIsset:
		out := b.from(kindOther, n)
		b.exprs(out, ast.Narrow[ast.Isset](n).Vars())
		return out
	case ast.KindEmpty:
		return b.wrap(kindOther, n, ast.Narrow[ast.Empty](n).Operand())
	case ast.KindInclude:
		return b.wrap(kindOther, n, ast.Narrow[ast.Include](n).Operand())
	case ast.KindEval:
		return b.wrap(kindOther, n, ast.Narrow[ast.Eval](n).Operand())
	case ast.KindPrint:
		return b.wrap(kindOther, n, ast.Narrow[ast.Print](n).Operand())
	case ast.KindClone:
		e := ast.Narrow[ast.Clone](n)
		if e.Args().IsNil() {
			return b.wrap(kindOther, n, e.Operand())
		}
		out := b.from(kindCall, n)
		keyword := b.src.firstToken(n.Span())
		out.add(b.open(kindInert, keyword, keyword))
		b.arguments(out, e.Args())
		return out
	case ast.KindThrow:
		return b.wrap(kindThrow, n, ast.Narrow[ast.Throw](n).Operand())
	case ast.KindYield:
		e := ast.Narrow[ast.Yield](n)
		out := b.from(kindOther, n)
		out.add(b.expr(e.Key()))
		out.add(b.expr(e.Value()))
		return out
	case ast.KindYieldFrom:
		return b.wrap(kindOther, n, ast.Narrow[ast.YieldFrom](n).Operand())
	case ast.KindExit:
		out := b.from(kindExit, n)
		if args := ast.Narrow[ast.Exit](n).Args(); !args.IsNil() && args.Args().Len() > 0 {
			out.add(b.expr(args.Args().At(0).Value()))
		}
		return out
	case ast.KindCall:
		e := ast.Narrow[ast.Call](n)
		out := b.from(kindCall, n)
		out.add(b.classRef(e.Callee()))
		b.arguments(out, e.Args())
		return out
	case ast.KindNew:
		return b.newExpression(ast.Narrow[ast.New](n))
	case ast.KindMethodCall:
		e := ast.Narrow[ast.MethodCall](n)
		out := b.from(kindCall, n)
		out.add(b.expr(e.Object()))
		out.add(b.memberName(e.Name()))
		b.arguments(out, e.Args())
		return out
	case ast.KindStaticCall:
		e := ast.Narrow[ast.StaticCall](n)
		out := b.from(kindCall, n)
		out.add(b.classRef(e.Class()))
		out.add(b.memberName(e.Name()))
		b.arguments(out, e.Args())
		return out
	case ast.KindPropertyFetch:
		e := ast.Narrow[ast.PropertyFetch](n)
		out := b.from(kindOther, n)
		out.add(b.expr(e.Object()))
		out.add(b.memberName(e.Name()))
		return out
	case ast.KindStaticPropertyFetch:
		e := ast.Narrow[ast.StaticPropertyFetch](n)
		out := b.from(kindOther, n)
		out.add(b.classRef(e.Class()))
		out.add(b.staticPropertyName(e.Name()))
		return out
	case ast.KindClassConstFetch:
		e := ast.Narrow[ast.ClassConstFetch](n)
		out := b.from(kindClassConstFetch, n)
		out.add(b.classRef(e.Class()))
		out.add(b.memberName(e.Name()))
		return out
	case ast.KindArrayDimFetch:
		e := ast.Narrow[ast.ArrayDimFetch](n)
		out := b.from(kindOther, n)
		out.add(b.expr(e.Array()))
		out.add(b.expr(e.Dim()))
		return out
	case ast.KindClosure:
		return b.closure(ast.Narrow[ast.Closure](n))
	case ast.KindArrowFunction:
		e := ast.Narrow[ast.ArrowFunction](n)
		out := b.from(kindArrowFunction, n)
		b.attributes(out, e.Attrs())
		b.params(out, e.Params())
		out.add(b.typ(e.ReturnType()))
		out.operand = out.add(b.expr(e.Body()))
		return out
	case ast.KindMatch:
		return b.match(ast.Narrow[ast.Match](n))
	}
	return b.fail(n)
}

func (b *builder) wrap(kind nodeKind, origin ast.Node, operand ast.Expr) *node {
	n := b.from(kind, origin)
	n.operand = n.add(b.expr(operand))
	return n
}

func literalKind(t token.Kind) nodeKind {
	switch t {
	case token.IntegerLiteral, token.NumString:
		return kindInt
	case token.FloatLiteral:
		return kindFloat
	}
	return kindString
}

func unaryKind(op token.Kind) nodeKind {
	switch op {
	case token.Minus:
		return kindUnaryMinus
	case token.Plus:
		return kindUnaryPlus
	}
	return kindOther
}

func (b *builder) variableVariable(e ast.VariableVariable) *node {
	name := e.Name()
	if literal, ok := ast.As[ast.Literal](name); ok && literal.Token() == token.StringVarname {
		out := b.from(kindVariable, e.Node())
		out.name = name.Span().Text(b.src.text)
		return out
	}
	out := b.from(kindVariable, e.Node())
	out.dynamic = true
	out.add(b.expr(name))
	return out
}

func (b *builder) items(origin ast.Node, items ast.Nodes[ast.ArrayItem]) *node {
	n := b.from(kindOther, origin)
	for _, item := range items.All() {
		if item.Value().IsNil() {
			continue
		}
		i := n.add(b.from(kindArrayItem, item.Node()))
		i.unpack = item.Unpack()
		i.add(b.expr(item.Key()))
		i.operand = i.add(b.expr(item.Value()))
	}
	return n
}

func (b *builder) interpolated(e ast.InterpolatedString) *node {
	if e.Token() != token.StartHeredoc {
		kind := kindInert
		if e.Token() == token.Backtick {
			kind = kindOther
		}
		n := b.from(kind, e.Node())
		b.exprs(n, e.Parts())
		return n
	}
	opener := b.src.firstToken(e.Span())
	parts := e.Parts()
	if strings.ContainsRune(b.src.tokenText(opener), token.CharSingleQuote) || !interpolates(parts) {
		return b.from(kindString, e.Node())
	}
	closer := b.src.tokenText(b.src.lastToken(e.Span()))
	indent := len(closer) - len(strings.TrimLeft(closer, token.TextBlanks))
	n := b.from(kindInert, e.Node())
	last := parts.Len() - 1
	for i, part := range parts.All() {
		if part.Kind() == ast.KindStringPart && stripHeredocIndent(part.Span().Text(b.src.text), indent, i == 0, i == last) == "" {
			continue
		}
		n.add(b.expr(part))
	}
	return n
}

func interpolates(parts ast.Nodes[ast.Expr]) bool {
	for _, part := range parts.All() {
		if part.Kind() != ast.KindStringPart {
			return true
		}
	}
	return false
}

func stripHeredocIndent(text string, indent int, atStart, atEnd bool) string {
	var out strings.Builder
	lineStart := atStart
	for i := 0; i < len(text); {
		if lineStart {
			n := 0
			for n < indent && i+n < len(text) && strings.IndexByte(token.TextBlanks, text[i+n]) >= 0 {
				n++
			}
			i += n
			lineStart = false
			continue
		}
		out.WriteByte(text[i])
		lineStart = text[i] == token.CharNewline
		i++
	}
	stripped := out.String()
	if atEnd {
		stripped = trimFinalNewline(stripped)
	}
	return stripped
}

func trimFinalNewline(s string) string {
	switch {
	case strings.HasSuffix(s, token.TextCRLF):
		return s[:len(s)-2]
	case strings.HasSuffix(s, newline), strings.HasSuffix(s, carriageReturn):
		return s[:len(s)-1]
	}
	return s
}

func (b *builder) newExpression(e ast.New) *node {
	n := b.from(kindCall, e.Node())
	class := e.Anonymous()
	if class.IsNil() {
		n.add(b.classRef(e.Class()))
		b.arguments(n, e.Args())
		return n
	}
	n.add(b.class(class))
	b.arguments(n, class.Args())
	return n
}

func (b *builder) closure(e ast.Closure) *node {
	n := b.from(kindClosure, e.Node())
	b.attributes(n, e.Attrs())
	b.params(n, e.Params())
	for _, use := range e.Uses().All() {
		u := n.add(b.from(kindOther, use.Node()))
		u.add(b.expr(use.Var().Expr()))
	}
	n.add(b.typ(e.ReturnType()))
	n.stmts = n.addAll(b.block(e.Body()))
	return n
}

func (b *builder) match(e ast.Match) *node {
	n := b.from(kindMatch, e.Node())
	n.cond = n.add(b.expr(e.Subject()))
	for _, arm := range e.Arms().All() {
		a := b.from(kindMatchArm, arm.Node())
		a.conds = b.exprs(a, arm.Conds())
		a.operand = a.add(b.expr(arm.Body()))
		n.branches = append(n.branches, n.add(a))
	}
	return n
}
