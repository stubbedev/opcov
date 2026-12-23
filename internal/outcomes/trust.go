package outcomes

import (
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	unserializeFunction    = "unserialize"
	igbinaryUnserialize    = "igbinary_unserialize"
	getDefinedVarsFunction = "get_defined_vars"
	compactFunction        = "compact"
	hookValue              = "value"
	anywhere               = math.MaxUint32
)

var (
	poisoningFunctions = map[string]bool{
		token.TextExtract: true, token.TextParseStr: true, getDefinedVarsFunction: true, compactFunction: true,
	}
	untrustedFunctions = map[string]bool{unserializeFunction: true, igbinaryUnserialize: true}
	measures           = map[string]bool{"count": true, "sizeof": true}
	scalarKinds        = map[types.Kind]bool{
		types.KindNull: true, types.KindBool: true, types.KindTrue: true, types.KindFalse: true,
		types.KindInt: true, types.KindIntLit: true, types.KindFloat: true, types.KindFloatLit: true,
		types.KindString: true, types.KindStringLit: true, types.KindEnumCase: true,
	}
	nullableArrayKinds = map[types.Kind]bool{types.KindNull: true, types.KindArray: true, types.KindList: true, types.KindShape: true}
	valueKinds         = map[types.Kind]bool{
		types.KindArray: true, types.KindList: true, types.KindShape: true, types.KindIterable: true, types.KindMixed: true,
	}
	boolKinds      = map[types.Kind]bool{types.KindBool: true, types.KindTrue: true, types.KindFalse: true}
	namedOnly      = map[types.Kind]bool{types.KindNamed: true}
	objectKinds    = map[types.Kind]bool{types.KindNamed: true, types.KindObject: true, types.KindEnumCase: true}
	containerKinds = map[types.Kind]bool{
		types.KindArray: true, types.KindList: true, types.KindShape: true, types.KindNamed: true, types.KindObject: true,
	}
)

type doubt uint8

const (
	missedLookup doubt = 1 << iota
	documentedOnly
	converted
	everyDoubt = missedLookup | documentedOnly | converted
)

const nestedLevels = 4

type nested [nestedLevels]doubt

type taint struct {
	self   doubt
	nested nested
}

var (
	clean   = taint{}
	tainted = taint{self: everyDoubt, nested: everywhere(everyDoubt)}
	opened  = taint{nested: everywhere(everyDoubt)}
)

func everywhere(d doubt) nested {
	var levels nested
	for level := range levels {
		levels[level] = d
	}
	return levels
}

func (t taint) or(other taint) taint {
	t.self |= other.self
	for level, doubted := range other.nested {
		t.nested[level] |= doubted
	}
	return t
}

func (t taint) whole() doubt {
	found := t.self
	for _, doubted := range t.nested {
		found |= doubted
	}
	return found
}

func (t taint) element() taint {
	found := taint{self: t.nested[0], nested: t.nested}
	copy(found.nested[:], t.nested[1:])
	return found
}

func (t taint) held() taint {
	found := taint{}
	found.nested[0] = t.self
	copy(found.nested[1:], t.nested[:])
	found.nested[nestedLevels-1] |= t.nested[nestedLevels-1]
	return found
}

func spread(d doubt) taint { return taint{nested: everywhere(d)} }

type definitionKind uint8

const (
	assigned definitionKind = iota
	element
	arrayKey
	enforced
	safe
	unknown
)

type definition struct {
	kind definitionKind
	expr ast.Expr
}

type scope struct {
	parent     *scope
	arrow      bool
	params     map[string]ast.Param
	captured   map[string]bool
	defs       map[string][]definition
	writes     map[string][]func() taint
	referenced map[string]bool
	escapes    map[string][]uint32
	touches    map[string][]uint32
	statics    map[string]bool
	returns    []ast.Expr
	junctions  []*junction
	function   ast.NodeID
	start      uint32
	poisoned   bool
}

func (s *scope) takes(name string) bool {
	_, isParam := s.params[name]
	return s.arrow && isParam
}

func (s *scope) touch(name string, at uint32) {
	s.touches[name] = append(s.touches[name], at)
}

func newScope(parent *scope) *scope {
	return &scope{
		parent: parent, params: map[string]ast.Param{}, captured: map[string]bool{},
		defs: map[string][]definition{}, writes: map[string][]func() taint{}, referenced: map[string]bool{},
		escapes: map[string][]uint32{}, touches: map[string][]uint32{}, statics: map[string]bool{},
	}
}

type body struct {
	span  ast.Span
	scope *scope
}

type block struct {
	scope *scope
	stmts ast.Block
}

type varKey struct {
	scope *scope
	name  string
}

type file struct {
	x          *index.Index
	source     *index.Source
	result     analyzer.Result
	arena      *types.Arena
	scopes     map[ast.NodeID]*scope
	statement  ast.NodeID
	statements map[ast.NodeID]ast.NodeID
	functions  map[ast.NodeID]*scope
	feeds      map[ast.NodeID]func() taint
	chunks     map[ast.NodeID]chunked
	bodies     []body
	loops      []ast.Span
	joined     []*scope
	blocks     []block
	promises   map[ast.NodeID]promise
	tested     map[ast.NodeID]check
	capturing  map[ast.NodeID]map[string]check
	receivers  map[ast.NodeID]received
	returns    map[ast.NodeID]returnTypes
	assigned   map[varKey]analyzer.Result
	memo       map[varKey]taint
	undefined  map[ast.NodeID]map[string]bool
	visiting   map[varKey]bool
	following  map[varKey]bool
	checking   map[varKey]bool
	retyped    func(analyzer.Extender) analyzer.Result
	declaring  func(codex.Member) (*file, bool)
	facts      func() *facts
}

func newFile(x *index.Index, source *index.Source, result analyzer.Result, retyped func(analyzer.Extender) analyzer.Result, declaring func(codex.Member) (*file, bool), facts func() *facts) *file {
	f := &file{
		x: x, source: source, result: result, retyped: retyped, declaring: declaring, facts: facts, arena: types.NewArena(), scopes: map[ast.NodeID]*scope{},
		functions: map[ast.NodeID]*scope{}, feeds: map[ast.NodeID]func() taint{}, chunks: map[ast.NodeID]chunked{}, memo: map[varKey]taint{}, undefined: map[ast.NodeID]map[string]bool{}, statements: map[ast.NodeID]ast.NodeID{},
		visiting: map[varKey]bool{}, following: map[varKey]bool{}, checking: map[varKey]bool{}, promises: map[ast.NodeID]promise{}, tested: map[ast.NodeID]check{}, capturing: map[ast.NodeID]map[string]check{}, receivers: map[ast.NodeID]received{},
		returns: map[ast.NodeID]returnTypes{}, assigned: map[varKey]analyzer.Result{},
	}
	root := newScope(nil)
	ast.Children(source.Tree().Program().Node(), func(n ast.Node) { f.collect(n, root) })
	for _, body := range f.blocks {
		f.follow(body.scope, body.stmts)
	}
	f.forgetTaints()
	return f
}

func (f *file) forgetTaints() {
	clear(f.memo)
	for _, s := range f.joined {
		for _, j := range s.junctions {
			j.fork = nil
		}
	}
}

func (f *file) name(v ast.Variable) string { return ast.VariableName(f.source.Src, v) }

func (f *file) enter(n ast.Node, parent *scope, params ast.Nodes[ast.Param]) *scope {
	s := newScope(parent)
	s.function, s.start = n.ID(), n.Span().Start
	f.functions[n.ID()] = s
	for _, param := range params.All() {
		s.params[f.name(param.Var())] = param
	}
	return s
}

func (f *file) body(n ast.Node, parent *scope, params ast.Nodes[ast.Param], stmts ast.Block) *scope {
	s := f.enter(n, parent, params)
	f.blocks = append(f.blocks, block{scope: s, stmts: stmts})
	f.bodies = append(f.bodies, body{span: n.Span(), scope: s})
	return s
}

func (f *file) bodyOf(member codex.Member) (*scope, bool) {
	span := member.Span()
	for _, declared := range f.bodies {
		if span.Start <= declared.span.Start && declared.span.End <= span.End {
			return declared.scope, true
		}
	}
	return nil, false
}

func (f *file) collectWithin(n ast.Node, s *scope) {
	ast.Children(n, func(child ast.Node) { f.collect(child, s) })
}

func (f *file) collect(n ast.Node, s *scope) {
	if _, isStatement := ast.As[ast.Stmt](n); isStatement {
		within := f.statement
		f.statement = n.ID()
		defer func() { f.statement = within }()
	}
	switch n.Kind() {
	case ast.KindFunctionDecl:
		function := ast.Narrow[ast.FunctionDecl](n)
		f.collectWithin(n, f.body(n, s, function.Params(), function.Body()))
		return
	case ast.KindMethod:
		method := ast.Narrow[ast.Method](n)
		f.collectWithin(n, f.body(n, s, method.Params(), method.Body()))
		return
	case ast.KindPropertyHook:
		f.collectWithin(n, f.hook(ast.Narrow[ast.PropertyHook](n), s))
		return
	case ast.KindProperty:
		f.property(ast.Narrow[ast.Property](n), s)
		return
	case ast.KindClosure:
		f.closure(ast.Narrow[ast.Closure](n), s)
		return
	case ast.KindArrowFunction:
		arrow := ast.Narrow[ast.ArrowFunction](n)
		inner := f.enter(n, s, arrow.Params())
		inner.arrow = true
		inner.returns = append(inner.returns, arrow.Body())
		f.collectWithin(n, inner)
		return
	case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		f.collectWithin(n, newScope(nil))
		return
	case ast.KindVariable:
		f.scopes[n.ID()] = s
		f.statements[n.ID()] = f.statement
		f.share(ast.Narrow[ast.Variable](n), s)
	case ast.KindUnset:
		for _, target := range ast.Narrow[ast.Unset](n).Vars().All() {
			if v, found := base(target); found {
				s.touch(f.name(v), v.Span().Start)
			}
		}
	case ast.KindVariableVariable, ast.KindGlobal:
		s.poisoned = true
	case ast.KindReturn:
		f.join(n, s)
		if value := ast.Narrow[ast.Return](n).Value(); !value.IsNil() {
			s.returns = append(s.returns, value)
			f.escape(value, s)
		}
	case ast.KindUnary:
		unary := ast.Narrow[ast.Unary](n)
		f.step(unary.Operand(), unary.Op(), s)
	case ast.KindPostfix:
		postfix := ast.Narrow[ast.Postfix](n)
		f.step(postfix.Operand(), postfix.Op(), s)
	case ast.KindYield:
		f.escape(ast.Narrow[ast.Yield](n).Value(), s)
	case ast.KindAssign:
		f.assignment(ast.Narrow[ast.Assign](n), s)
	case ast.KindForeach:
		f.loops = append(f.loops, n.Span())
		f.join(n, s)
		f.foreach(ast.Narrow[ast.Foreach](n), s)
	case ast.KindFor, ast.KindWhile, ast.KindDoWhile:
		f.loops = append(f.loops, n.Span())
		f.join(n, s)
	case ast.KindIf, ast.KindSwitch, ast.KindExprStmt, ast.KindEcho:
		f.join(n, s)
	case ast.KindStaticVar:
		f.static(ast.Narrow[ast.StaticVar](n), s)
	case ast.KindCatch:
		if v := ast.Narrow[ast.Catch](n).Var(); !v.IsNil() {
			name := f.name(v)
			s.defs[name] = append(s.defs[name], definition{kind: safe})
		}
	case ast.KindArrayItem:
		f.item(ast.Narrow[ast.ArrayItem](n), s)
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
		f.call(n, s)
	}
	f.collectWithin(n, s)
}

func (f *file) closure(closure ast.Closure, s *scope) {
	inner := f.enter(closure.Node(), s, closure.Params())
	f.blocks = append(f.blocks, block{scope: inner, stmts: closure.Body()})
	for _, use := range closure.Uses().All() {
		name := f.name(use.Var())
		if use.ByRef() {
			s.referenced[name] = true
			inner.referenced[name] = true
			continue
		}
		inner.captured[name] = true
		s.touch(name, use.Var().Span().Start)
	}
	f.collectWithin(closure.Node(), inner)
}

func (f *file) share(v ast.Variable, s *scope) {
	name := f.name(v)
	for s.arrow {
		if s.takes(name) {
			return
		}
		s = s.parent
		s.touch(name, v.Span().Start)
	}
}

func (f *file) property(property ast.Property, s *scope) {
	enforcedType := !property.Type().IsNil() && property.Doc().Start == property.Doc().End
	for _, hook := range property.Hooks().All() {
		inner := f.hook(hook, s)
		if hook.Params().Len() == 0 && enforcedType {
			inner.defs[hookValue] = append(inner.defs[hookValue], definition{kind: enforced})
		}
		f.collectWithin(hook.Node(), inner)
	}
	for _, item := range property.Items().All() {
		f.collect(item.Node(), s)
	}
}

func (f *file) hook(hook ast.PropertyHook, s *scope) *scope {
	return f.enter(hook.Node(), s, hook.Params())
}

func (f *file) static(static ast.StaticVar, s *scope) {
	name := f.name(static.Var())
	s.statics[name] = true
	if def := static.Default(); !def.IsNil() {
		s.defs[name] = append(s.defs[name], definition{kind: assigned, expr: def})
		return
	}
	s.defs[name] = append(s.defs[name], definition{kind: safe})
}

func (f *file) item(item ast.ArrayItem, s *scope) {
	if item.IsNil() || item.Value().IsNil() {
		return
	}
	if item.ByRef() {
		f.reference(item.Value(), s)
		return
	}
	f.escape(item.Value(), s)
}

func base(e ast.Expr) (ast.Variable, bool) {
	for {
		switch e.Kind() {
		case ast.KindVariable:
			return ast.Narrow[ast.Variable](e), true
		case ast.KindArrayDimFetch:
			e = ast.Narrow[ast.ArrayDimFetch](e).Array()
		case ast.KindPropertyFetch:
			e = ast.Narrow[ast.PropertyFetch](e).Object()
		case ast.KindMethodCall:
			e = ast.Narrow[ast.MethodCall](e).Object()
		default:
			return ast.Variable{}, false
		}
	}
}

func (f *file) reference(e ast.Expr, s *scope) {
	if v, found := base(e); found {
		s.referenced[f.name(v)] = true
	}
}

func (f *file) escape(e ast.Expr, s *scope) {
	if e.IsNil() || f.inert(f.result.TypeOf(e.ID())) {
		return
	}
	switch e.Kind() {
	case ast.KindTernary:
		ternary := ast.Narrow[ast.Ternary](e)
		chosen := ternary.Then()
		if chosen.IsNil() {
			chosen = ternary.Cond()
		}
		f.escape(chosen, s)
		f.escape(ternary.Else(), s)
		return
	case ast.KindBinary:
		if binary := ast.Narrow[ast.Binary](e); binary.Op() == token.Coalesce {
			f.escape(binary.Left(), s)
			f.escape(binary.Right(), s)
		}
		return
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			f.escape(arm.Body(), s)
		}
		return
	}
	if v, found := base(e); found {
		name := f.name(v)
		s.escapes[name] = append(s.escapes[name], e.Span().Start)
		s.touch(name, e.Span().Start)
	}
}

func (f *file) write(target ast.Expr, s *scope, written func() taint) {
	v, found := base(target)
	if !found {
		return
	}
	name := f.name(v)
	s.touch(name, v.Span().Start)
	if target.Kind() == ast.KindVariable {
		s.writes[name] = append(s.writes[name], written)
		return
	}
	depth, plain := dims(target)
	if !plain {
		s.writes[name] = append(s.writes[name], func() taint { return spread(written().whole()) })
		return
	}
	s.writes[name] = append(s.writes[name], func() taint {
		found := written()
		for range depth {
			found = found.held()
		}
		return found
	})
}

func dims(target ast.Expr) (int, bool) {
	depth := 0
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
		depth++
	}
	return depth, target.Kind() == ast.KindVariable
}

func (f *file) destructure(target ast.Expr, s *scope) {
	var items ast.Nodes[ast.ArrayItem]
	switch target.Kind() {
	case ast.KindArray:
		items = ast.Narrow[ast.Array](target).Items()
	case ast.KindList:
		items = ast.Narrow[ast.List](target).Items()
	default:
		f.define(target, definition{kind: unknown}, s)
		return
	}
	for _, item := range items.All() {
		if item.IsNil() || item.Value().IsNil() {
			continue
		}
		if item.ByRef() {
			f.reference(item.Value(), s)
		}
		f.destructure(item.Value(), s)
	}
}

func (f *file) define(target ast.Expr, def definition, s *scope) {
	switch target.Kind() {
	case ast.KindVariable:
		name := f.name(ast.Narrow[ast.Variable](target))
		s.defs[name] = append(s.defs[name], def)
	case ast.KindArrayDimFetch:
		if def.kind != assigned {
			f.write(target, s, func() taint { return tainted })
			return
		}
		f.write(target, s, func() taint { return f.taint(def.expr) })
	case ast.KindArray, ast.KindList:
		f.destructure(target, s)
	}
}

func (f *file) assignment(assign ast.Assign, s *scope) {
	target, value := assign.Target(), assign.Value()
	if assign.ByRef() {
		f.reference(target, s)
		f.reference(value, s)
		return
	}
	f.escape(value, s)
	if target.Kind() == ast.KindArray || target.Kind() == ast.KindList {
		f.destructure(target, s)
		return
	}
	f.define(target, definition{kind: assigned, expr: value}, s)
	if _, plain := dims(target); plain && overflowingOperators[assign.Op()] {
		f.write(target, s, func() taint { return f.assignedTaint(assign) })
	}
}

func (f *file) foreach(loop ast.Foreach, s *scope) {
	if loop.ByRef() {
		f.reference(loop.Value(), s)
		f.reference(loop.Subject(), s)
	}
	if key := loop.Key(); !key.IsNil() {
		f.define(key, definition{kind: arrayKey, expr: loop.Subject()}, s)
	}
	value := loop.Value()
	if value.Kind() == ast.KindVariable {
		f.define(value, definition{kind: element, expr: loop.Subject()}, s)
		return
	}
	f.destructure(value, s)
}

type callee struct {
	members  []codex.Member
	resolved bool
	sealed   bool
}

func (c callee) all(holds func(codex.Member) bool) bool {
	return c.resolved && len(c.members) > 0 && !slices.ContainsFunc(c.members, func(m codex.Member) bool { return !holds(m) })
}

func (c callee) external(f *file) bool {
	return c.all(func(m codex.Member) bool { return !f.project(m) })
}

func (c callee) builtin(f *file) bool {
	return c.all(func(m codex.Member) bool { return f.x.Codebase().Builtin(m.File()) })
}

func (c callee) mutationFree() bool {
	return c.all(func(m codex.Member) bool { return m.Doc()&(codex.Pure|codex.MutationFree) != 0 })
}

func paramAt(member codex.Member, position int, arg ast.Arg, src string) (codex.Param, bool) {
	named := !arg.Name().IsNil()
	index := 0
	for param := range member.Params() {
		matches := index == position || param.Flags()&symbols.Variadic != 0 && index <= position
		if named {
			matches = param.Name() == arg.Name().Span().Text(src)
		}
		if matches {
			return param, true
		}
		index++
	}
	return codex.Param{}, false
}

func (c callee) byRef(position int, arg ast.Arg, src string) bool {
	if !c.resolved {
		return true
	}
	for _, member := range c.members {
		if param, found := paramAt(member, position, arg, src); found && param.Flags()&symbols.ByRef != 0 {
			return true
		}
	}
	return false
}

func sealed(class codex.Class, method codex.Member) bool {
	declared := class.Decl()
	return declared.Kind() == symbols.Enum || declared.Flags()&symbols.Final != 0 || method.Flags()&symbols.Final != 0 || method.Visibility() == symbols.Private
}

func (f *file) call(n ast.Node, s *scope) {
	if n.Kind() == ast.KindCall {
		if name, named := f.functionName(ast.Narrow[ast.Call](n)); named && fold.Get(poisoningFunctions, name) {
			s.poisoned = true
		}
	}
	target := f.callees(n)
	args := ast.ArgsOf(n).Args()
	for position, arg := range args.All() {
		value := arg.Value()
		switch value.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			f.chunking(n, position, arg, value)
			f.feed(n, value, target)
			continue
		}
		if target.byRef(position, arg, f.source.Src) {
			f.byRefArgument(n, value, position, arg, target, s)
			continue
		}
		if !target.builtin(f) && !target.mutationFree() {
			f.escape(value, s)
		}
	}
	if n.Kind() != ast.KindMethodCall || target.mutationFree() {
		return
	}
	call := ast.Narrow[ast.MethodCall](n)
	if f.collectionCall(call) != 0 {
		return
	}
	f.write(call.Object(), s, func() taint { return f.stored(n) })
}

func (f *file) byRefArgument(n ast.Node, value ast.Expr, position int, arg ast.Arg, target callee, s *scope) {
	if target.builtin(f) {
		f.write(value, s, func() taint { return spread(f.stored(n).whole()).or(taint{self: f.sizing(n, target)}) })
		return
	}
	if written, known := f.writtenBack(target, position, arg); known {
		f.write(value, s, written)
		return
	}
	f.reference(value, s)
}

func (f *file) writtenBack(target callee, position int, arg ast.Arg) (func() taint, bool) {
	if !target.resolved || !target.sealed || len(target.members) != 1 || target.members[0].File().Path() != f.source.Abs {
		return nil, false
	}
	param, found := paramAt(target.members[0], position, arg, f.source.Src)
	if !found {
		return nil, false
	}
	return func() taint {
		callee, local := f.bodyOf(target.members[0])
		if !local {
			return tainted
		}
		return f.variable(callee, param.Name())
	}, true
}

func (f *file) stored(n ast.Node) taint {
	found := clean
	for _, arg := range ast.ArgsOf(n).Args().All() {
		found = found.or(f.argument(arg.Value()))
	}
	return found.held()
}

func (f *file) argument(e ast.Expr) taint {
	switch e.Kind() {
	case ast.KindClosure, ast.KindArrowFunction:
		return taint{self: f.returnsOf(f.functions[e.ID()])}
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		if ast.ArgsOf(e.Node()).RestPlaceholder() {
			return taint{self: f.returned(e.Node()).self}
		}
	}
	return f.taint(e)
}

func (f *file) feed(n ast.Node, closure ast.Expr, target callee) {
	if !target.external(f) {
		return
	}
	f.feeds[closure.ID()] = func() taint {
		found := clean
		if receiver, _, static := ast.MemberAccess(n); !receiver.IsNil() && !static {
			found = found.or(f.taint(receiver).element())
		}
		for _, arg := range ast.ArgsOf(n).Args().All() {
			if value := arg.Value(); value.ID() != closure.ID() {
				found = found.or(f.argument(value).element())
			}
		}
		return found
	}
}

func (f *file) functionName(call ast.Call) (string, bool) {
	fetch, isName := ast.As[ast.ConstFetch](call.Callee())
	if !isName {
		return "", false
	}
	resolved, found := f.source.Names().Lookup(fetch.Name().ID())
	if !found {
		return ast.FunctionName(f.source.Src, call), true
	}
	if _, namespaced := f.x.Codebase().Function(resolved.Name); resolved.Fallback && namespaced {
		return resolved.Name, true
	}
	return resolved.Effective(), true
}

func (f *file) enclosingClass(at uint32) (codex.ClassLike, bool) {
	var found codex.ClassLike
	var inside bool
	for class := range f.source.Scan.Classes() {
		if class.Span().Start <= at && at < class.Span().End {
			found, inside = class, true
		}
	}
	return found, inside
}

func (f *file) className(e ast.Expr) (string, bool) {
	fetch, isName := ast.As[ast.ConstFetch](e)
	if !isName {
		return "", false
	}
	switch strings.ToLower(fetch.Name().Span().Text(f.source.Src)) {
	case token.TextSelf, token.TextStatic:
		class, found := f.enclosingClass(e.Span().Start)
		return class.Name(), found
	case token.TextParent:
		class, found := f.enclosingClass(e.Span().Start)
		return class.Parent(), found && class.Parent() != ""
	}
	if resolved, found := f.source.Names().Lookup(fetch.Name().ID()); found {
		return resolved.Name, true
	}
	return "", false
}

func (f *file) methodsOf(classes []string, name string) callee {
	found := callee{members: make([]codex.Member, 0, len(classes)), sealed: true}
	for _, class := range classes {
		declared, exists := f.x.Codebase().Class(class)
		if !exists {
			return callee{}
		}
		method, has := declared.Method(name)
		if !has {
			return callee{}
		}
		found.members = append(found.members, method.Member())
		found.sealed = found.sealed && sealed(declared, method.Member())
	}
	found.resolved = len(found.members) > 0
	return found
}

func (f *file) objectClasses(object ast.Expr) ([]string, bool) {
	found := atoms(f.result.TypeOf(object.ID()))
	classes := make([]string, 0, len(found))
	for _, atom := range found {
		switch atom.Kind() {
		case types.KindNamed, types.KindEnumCase:
			classes = append(classes, atom.Class())
		case types.KindNull:
		default:
			return nil, false
		}
	}
	return classes, len(classes) > 0
}

func (f *file) callees(n ast.Node) callee {
	switch n.Kind() {
	case ast.KindCall:
		name, named := f.functionName(ast.Narrow[ast.Call](n))
		if !named {
			return callee{}
		}
		function, found := f.x.Codebase().Function(name)
		return callee{members: []codex.Member{function}, resolved: found, sealed: true}
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		classes, typed := f.objectClasses(call.Object())
		if !typed {
			return callee{}
		}
		return f.methodsOf(classes, ast.MethodName(f.source.Src, call.Expr()))
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](n)
		class, named := f.className(call.Class())
		if !named {
			return callee{}
		}
		return f.methodsOf([]string{class}, ast.MethodName(f.source.Src, call.Expr()))
	case ast.KindNew:
		class, named := f.className(ast.Narrow[ast.New](n).Class())
		if !named {
			return callee{}
		}
		if constructor := f.methodsOf([]string{class}, token.TextConstructor); constructor.resolved {
			return constructor
		}
		_, exists := f.x.Codebase().Class(class)
		return callee{resolved: exists}
	}
	return callee{}
}

func (f *file) project(member codex.Member) bool {
	file := member.File()
	return !f.x.Codebase().Builtin(file) && !f.x.Project().Vendored(file.Path())
}

func (f *file) trusted(e ast.Expr, asked doubt) bool {
	return f.taint(e).self&asked == 0
}

func kindsOnly(t types.Type, kinds map[types.Kind]bool) bool {
	found := atoms(t)
	for _, atom := range found {
		if !kinds[atom.Kind()] {
			return false
		}
	}
	return len(found) > 0
}

func anyKind(t types.Type, kinds map[types.Kind]bool) bool {
	found := atoms(t)
	for _, atom := range found {
		if kinds[atom.Kind()] {
			return true
		}
	}
	return len(found) == 0
}

func (f *file) immutable(t types.Type) bool {
	found := atoms(t)
	for _, atom := range found {
		if scalarKinds[atom.Kind()] {
			continue
		}
		if _, enum := f.enumCases(atom.Class()); atom.Kind() != types.KindNamed || !enum {
			return false
		}
	}
	return len(found) > 0
}

func (f *file) inert(t types.Type) bool {
	found := atoms(t)
	for _, atom := range found {
		switch atom.Kind() {
		case types.KindArray, types.KindList:
			if !f.inert(atom.Value()) {
				return false
			}
		case types.KindShape:
			for item := range atom.Elems() {
				if !f.inert(item.Value()) {
					return false
				}
			}
			if atom.Unsealed() && !f.inert(atom.Value()) {
				return false
			}
		default:
			if !f.immutable(atom) {
				return false
			}
		}
	}
	return len(found) > 0
}

func (f *file) taint(e ast.Expr) taint {
	found, typed := f.raw(e), f.result.TypeOf(e.ID())
	if kindsOnly(typed, objectKinds) {
		found.self &^= converted
	}
	if f.immutable(typed) {
		return taint{self: found.self}
	}
	return found
}

func (f *file) operand(binary ast.Binary, e, other ast.Expr) doubt {
	comparison := comparisons[binary.Op()]
	if (comparison == Identical || comparison == NotIdentical) && kindsOnly(f.result.TypeOf(other.ID()), scalarKinds) {
		return f.taint(e).self
	}
	return f.compared(e)
}

func (f *file) compared(e ast.Expr) doubt {
	found := f.taint(e)
	if anyKind(f.result.TypeOf(e.ID()), valueKinds) {
		return found.whole()
	}
	return found.self
}

func (f *file) noElements(e ast.Expr) bool {
	array, isArray := ast.As[ast.Array](e)
	return isArray && array.Items().Len() == 0
}

func (f *file) raw(e ast.Expr) taint {
	switch e.Kind() {
	case ast.KindClassConstFetch:
		if f.differsByUser(e, target.Constant) {
			return tainted
		}
		return clean
	case ast.KindLiteral, ast.KindMagicConst, ast.KindConstFetch, ast.KindInterpolatedString,
		ast.KindClosure, ast.KindArrowFunction, ast.KindThrow, ast.KindExit:
		return clean
	case ast.KindIsset:
		var found doubt
		for _, asked := range ast.Narrow[ast.Isset](e).Vars().All() {
			found |= f.presence(asked)
		}
		return taint{self: found}
	case ast.KindEmpty:
		return taint{self: f.presence(ast.Narrow[ast.Empty](e).Operand())}
	case ast.KindNew:
		return f.stored(e.Node())
	case ast.KindArray:
		return f.arrayTaint(ast.Narrow[ast.Array](e))
	case ast.KindVariable:
		v := ast.Narrow[ast.Variable](e)
		if f.mayBeUndefined(v) {
			return tainted
		}
		if f.asDeclared(v) {
			return f.shared(f.scopes[v.ID()], f.name(v), v.Span().Start)
		}
		return f.read(f.scopes[v.ID()], f.name(v), v.Span().Start)
	case ast.KindArrayDimFetch:
		return f.lookup(ast.Narrow[ast.ArrayDimFetch](e))
	case ast.KindPropertyFetch:
		return f.propertyTaint(ast.Narrow[ast.PropertyFetch](e))
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
		return f.returned(e.Node())
	case ast.KindTernary:
		ternary := ast.Narrow[ast.Ternary](e)
		chosen := f.taint(ternary.Else()).or(taint{self: f.taint(ternary.Cond()).self})
		if then := ternary.Then(); !then.IsNil() {
			return chosen.or(f.taint(then))
		}
		return chosen.or(f.taint(ternary.Cond()))
	case ast.KindBinary:
		binary := ast.Narrow[ast.Binary](e)
		switch {
		case binary.Op() == token.Coalesce:
			return f.taint(binary.Left()).or(f.taint(binary.Right()))
		case binary.Op() == token.Plus && kindsOnly(f.result.TypeOf(e.ID()), nonEmptyKinds):
			return f.union(binary.Left(), binary.Right())
		}
		if f.noElements(binary.Left()) || f.noElements(binary.Right()) {
			return taint{self: f.taint(binary.Left()).self | f.taint(binary.Right()).self}
		}
		return taint{self: f.computed(e, binary.Op(), f.operand(binary, binary.Left(), binary.Right())|f.operand(binary, binary.Right(), binary.Left()))}
	case ast.KindUnary:
		unary := ast.Narrow[ast.Unary](e)
		return taint{self: f.computed(e, unary.Op(), f.taint(unary.Operand()).self)}
	case ast.KindCast:
		cast := ast.Narrow[ast.Cast](e)
		return taint{self: f.taint(cast.Operand()).whole().operated(cast.Token())}
	case ast.KindInstanceOf:
		return taint{self: f.taint(ast.Narrow[ast.InstanceOf](e).Operand()).self}
	case ast.KindAssign:
		if assign := ast.Narrow[ast.Assign](e); !assign.ByRef() {
			return f.assignedTaint(assign).or(f.taint(assign.Target()))
		}
	case ast.KindClone:
		return f.taint(ast.Narrow[ast.Clone](e).Operand())
	case ast.KindMatch:
		found := clean
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			found = found.or(f.taint(arm.Body()))
		}
		return found
	}
	return tainted
}

func (f *file) union(left, right ast.Expr) taint {
	first, second := f.taint(left), f.taint(right)
	found := first.or(second)
	if first.self == 0 && nonEmpty(f.result.TypeOf(left.ID())) || second.self == 0 && nonEmpty(f.result.TypeOf(right.ID())) {
		found.self = 0
	}
	return found
}

func (f *file) arrayTaint(array ast.Array) taint {
	found := clean
	var spreadOnly doubt
	holds := false
	for _, item := range array.Items().All() {
		if item.IsNil() || item.Value().IsNil() {
			continue
		}
		if item.ByRef() {
			return tainted
		}
		value := f.taint(item.Value())
		if item.Unpack() {
			spreadOnly |= value.self
			found = found.or(value.element().held())
			continue
		}
		holds = true
		if key := item.Key(); !key.IsNil() {
			found = found.or(spread(f.taint(key).self).held())
		}
		found = found.or(value.held())
	}
	if !holds {
		found.self |= spreadOnly
	}
	return found
}

func (f *file) read(s *scope, name string, at uint32) taint {
	if f.hidden(s, name, at) {
		return tainted
	}
	return f.shared(s, name, at)
}

func (f *file) shared(s *scope, name string, at uint32) taint {
	found := f.variable(s, name)
	if s != nil && f.escapedBefore(s.escapes[name], at) {
		return found.or(opened)
	}
	return found
}

func (f *file) outer(inner *scope, name string) taint {
	if f.hidden(inner.parent, name, inner.start) {
		return tainted
	}
	return f.shared(inner.parent, name, anywhere)
}

func (f *file) escapedBefore(escapes []uint32, at uint32) bool {
	for _, escape := range escapes {
		if escape < at {
			return true
		}
		for _, loop := range f.loops {
			if loop.Start <= escape && escape < loop.End && loop.Start <= at && at < loop.End {
				return true
			}
		}
	}
	return false
}

func (f *file) variable(s *scope, name string) taint {
	if name == token.TextThis {
		return opened
	}
	if s == nil || s.poisoned || s.referenced[name] {
		return tainted
	}
	key := varKey{scope: s, name: name}
	if known, found := f.memo[key]; found {
		return known
	}
	if f.visiting[key] {
		return clean
	}
	f.visiting[key] = true
	found := f.definitions(s, name)
	delete(f.visiting, key)
	f.memo[key] = found
	return found
}

func (f *file) definitions(s *scope, name string) taint {
	found, defined := clean, false
	param, isParam := s.params[name]
	if isParam {
		found, defined = f.param(param, s), true
	}
	for _, def := range s.defs[name] {
		found, defined = found.or(f.definition(def)), true
	}
	for _, written := range s.writes[name] {
		found = found.or(written())
	}
	if !defined && len(s.writes[name]) > 0 {
		found, defined = found.or(taint{self: documentedOnly}), true
	}
	if s.captured[name] || s.arrow && !isParam && len(s.defs[name]) == 0 {
		found, defined = found.or(f.outer(s, name)), true
	}
	if !defined {
		return tainted
	}
	return found
}

func (f *file) definition(def definition) taint {
	switch def.kind {
	case assigned:
		return f.taint(def.expr)
	case element:
		if held := f.promises[def.expr.ID()]; held.typed || held.items {
			return opened
		}
		return f.taint(def.expr).element()
	case arrayKey:
		return f.keyTaint(def.expr)
	case enforced:
		return opened
	case safe:
		return clean
	}
	return tainted
}

func (f *file) param(param ast.Param, s *scope) taint {
	if param.Variadic() {
		return opened
	}
	if param.Type().IsNil() {
		feed, fed := f.feeds[s.function]
		if !fed {
			return tainted
		}
		return feed().or(taint{self: converted})
	}
	if f.result.Enforced(param.ID()) || f.nativeContainer(param.Type()) {
		return opened
	}
	return opened.or(taint{self: documentedOnly})
}

func (f *file) nativeContainer(hint ast.Type) bool {
	native, ok := codex.NativeType(f.arena, hint, codex.Source{Text: f.source.Src, Names: f.source.Names()})
	return ok && kindsOnly(native, containerKinds)
}

func (f *file) lookup(fetch ast.ArrayDimFetch) taint {
	found := f.taint(fetch.Array()).element()
	if !f.result.OffsetExists(fetch.ID()) {
		found.self |= missedLookup
	}
	return found
}

func (f *file) propertyMembers(fetch ast.PropertyFetch) ([]codex.Member, bool) {
	identifier, named := ast.As[ast.IdentifierExpr](fetch.Name())
	if !named {
		return nil, false
	}
	classes, typed := f.objectClasses(fetch.Object())
	if !typed {
		return nil, false
	}
	name := identifier.Span().Text(f.source.Src)
	members := make([]codex.Member, 0, len(classes))
	for _, class := range classes {
		found, exists := f.x.Codebase().Class(class)
		if !exists {
			return nil, false
		}
		property, has := found.Property(name)
		if !has {
			return nil, false
		}
		members = append(members, property.Member())
	}
	return members, true
}

func (f *file) propertyTaint(fetch ast.PropertyFetch) taint {
	object := fetch.Object()
	if f.taint(object).self != 0 || f.differsByUser(fetch.Expr(), target.Property) {
		return tainted
	}
	if f.immutable(f.result.TypeOf(object.ID())) {
		return clean
	}
	if !f.result.Enforced(fetch.ID()) && !f.holds(fetch, nonEmptyKinds) && !f.enumCast(fetch) {
		if f.holds(fetch, nullableArrayKinds) {
			return opened.or(taint{self: documentedOnly})
		}
		return tainted
	}
	return opened
}

func (f *file) holds(fetch ast.PropertyFetch, kinds map[types.Kind]bool) bool {
	members, resolved := f.propertyMembers(fetch)
	return resolved && !slices.ContainsFunc(members, func(member codex.Member) bool { return !kindsOnly(member.Native(), kinds) })
}

func (f *file) enumCast(fetch ast.PropertyFetch) bool {
	identifier, named := ast.As[ast.IdentifierExpr](fetch.Name())
	if !named {
		return false
	}
	classes, typed := f.objectClasses(fetch.Object())
	if !typed {
		return false
	}
	attribute := identifier.Span().Text(f.source.Src)
	enums := make(map[string]bool, len(classes))
	for _, class := range classes {
		enum, cast := consumers.EnumCast(f.x.Hierarchy(), class, attribute)
		if !cast {
			return false
		}
		enums[enum] = true
	}
	nullable := false
	for _, atom := range atoms(f.result.TypeOf(fetch.ID())) {
		switch atom.Kind() {
		case types.KindNull:
			nullable = true
		case types.KindNamed, types.KindEnumCase:
			if !enums[f.x.Hierarchy().Canonical(atom.Class())] {
				return false
			}
		default:
			return false
		}
	}
	return nullable
}

func (f *file) returnsOf(s *scope) doubt {
	var found doubt
	for _, value := range s.returns {
		found |= f.taint(value).whole()
	}
	return found
}

func (f *file) inputs(n ast.Node) doubt {
	var found doubt
	for _, arg := range ast.ArgsOf(n).Args().All() {
		found |= f.argument(arg.Value()).whole()
	}
	if receiver, _, static := ast.MemberAccess(n); !receiver.IsNil() && !static {
		found |= f.taint(receiver).whole()
	}
	return found
}

func (f *file) calledFunction(n ast.Node) string {
	call, isCall := ast.As[ast.Call](n)
	if !isCall {
		return ""
	}
	name, _ := f.functionName(call)
	return strings.ToLower(name)
}

func (f *file) measured(n ast.Node) bool {
	args := ast.ArgsOf(n).Args()
	return measures[f.calledFunction(n)] && args.Len() == 1 && !args.At(0).Unpack() && f.argument(args.At(0).Value()).self == 0
}

func (f *file) answered(n ast.Node) taint {
	if f.calledFunction(n) == chunkFunction {
		return opened.held()
	}
	return opened
}

func (f *file) returned(n ast.Node) taint {
	if f.promisesResult(n) {
		return opened
	}
	if f.differsByUser(ast.Narrow[ast.Expr](n), target.Method) {
		return tainted
	}
	if n.Kind() == ast.KindCall && (untrustedFunctions[f.calledFunction(n)] || f.comparesUnknown(ast.Narrow[ast.Call](n))) {
		return tainted
	}
	called := f.callees(n)
	if !called.resolved {
		return tainted
	}
	returnType := f.result.TypeOf(n.ID())
	found := f.answered(n).or(taint{self: f.convertedResult(n, returnType)})
	if sized(returnType) && !called.nonEmpty(f) {
		found.self |= f.sizing(n, called)
	}
	if f.result.Enforced(n.ID()) {
		return found
	}
	settled := returnType.Kind() == types.KindNever || kindsOnly(returnType, containerKinds) && !f.immutable(returnType)
	for _, member := range called.members {
		switch {
		case f.nativelyOf(member, returnType):
		case f.project(member), member.Type().Kind() == types.KindConditional && !f.x.Codebase().Builtin(member.File()):
			found.self |= documentedOnly
		case settled:
		default:
			if inputs := f.inputs(n); inputs != 0 && !f.measured(n) {
				found.self |= missedLookup | inputs
			}
		}
	}
	return found
}

func (f *file) nativelyOf(member codex.Member, returned types.Type) bool {
	native := member.Native()
	if !kindsOnly(native, namedOnly) || !kindsOnly(returned, namedOnly) {
		return false
	}
	return !slices.ContainsFunc(atoms(returned), func(claimed types.Type) bool {
		return !slices.ContainsFunc(atoms(native), func(declared types.Type) bool { return f.x.Hierarchy().Is(declared.Class(), claimed.Class()) })
	})
}

func (f *file) presence(e ast.Expr) doubt {
	if f.mayBeUnset(e) || f.rebindable(e) {
		return everyDoubt
	}
	if fetch, isLookup := ast.As[ast.ArrayDimFetch](e); isLookup {
		return f.presence(fetch.Array()) | f.taint(fetch.Array()).element().self
	}
	return f.taint(e).self
}

func (f *file) rebindable(e ast.Expr) bool {
	v, isVariable := ast.As[ast.Variable](e)
	if !isVariable || f.name(v) != token.TextThis {
		return false
	}
	s := f.scopes[v.ID()]
	return s != nil && s.parent != nil
}

func (f *file) mayBeUndefined(v ast.Variable) bool {
	name := f.name(v)
	if s := f.scopes[v.ID()]; s != nil && s.takes(name) {
		return false
	}
	return f.undefinedAt(f.statements[v.ID()])[name]
}

func (f *file) undefinedAt(statement ast.NodeID) map[string]bool {
	undefined, known := f.undefined[statement]
	if !known {
		undefined = map[string]bool{}
		held, _ := f.result.Variables(statement)
		for _, variable := range held {
			if variable.Possibly {
				undefined[variable.Name] = true
			}
		}
		f.undefined[statement] = undefined
	}
	return undefined
}

func (f *file) mayBeUnset(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindVariable:
		v := ast.Narrow[ast.Variable](e)
		s := f.scopes[v.ID()]
		return s == nil || s.statics[f.name(v)] || f.mayBeUndefined(v)
	case ast.KindArrayDimFetch:
		return f.mayBeUnset(ast.Narrow[ast.ArrayDimFetch](e).Array())
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		members, resolved := f.propertyMembers(fetch)
		if !resolved || f.mayBeUnset(fetch.Object()) {
			return true
		}
		for _, member := range members {
			if member.Value().IsNil() {
				return true
			}
		}
		return false
	case ast.KindStaticPropertyFetch:
		return true
	}
	return false
}
