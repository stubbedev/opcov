package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type loweredName uint32

type callableKey struct {
	class, name loweredName
}

func (a *Analyzer) functionCallable(name string) callableKey {
	return callableKey{name: a.lowered(lexer.TrimLeadingSeparator(name))}
}

func (a *Analyzer) methodCallable(class, name string) callableKey {
	return callableKey{class: a.lowered(lexer.TrimLeadingSeparator(class)), name: a.lowered(name)}
}

func (a *Analyzer) lowered(name string) loweredName {
	id, ok := a.lowerNames[name]
	if ok {
		return id
	}
	var buf [foldBuffer]byte
	lower := token.AppendLowerASCII(buf[:0], name)
	id, ok = a.lowerNames[string(lower)]
	if !ok {
		a.numLowerNames++
		id = a.numLowerNames
		a.lowerNames[string(lower)] = id
	}
	if name != string(lower) {
		a.lowerNames[strings.Clone(name)] = id
	}
	return id
}

type declaration struct {
	key          callableKey
	from, to     uint32
	possiblyPure bool
	writesItems  bool
}

type unusedCall struct {
	at          ast.Span
	name        string
	lends       bool
	user        codex.Class
	first, last uint32
}

type collectedFile struct {
	declarations []declaration
	dependencies []callableKey
	calls        []unusedCall
	callees      []callableKey
}

func (f *collectedFile) empty() {
	f.declarations, f.dependencies, f.calls, f.callees = f.declarations[:0], f.dependencies[:0], f.calls[:0], f.callees[:0]
}

func (f *collectedFile) calleesOf(c unusedCall) []callableKey { return f.callees[c.first:c.last] }

func (f *collectedFile) dependsOnly(d declaration, on map[callableKey]bool) bool {
	return !slices.ContainsFunc(f.dependencies[d.from:d.to], func(k callableKey) bool { return !on[k] })
}

func (f *collectedFile) dependsOnAny(d declaration, of map[callableKey]bool) bool {
	return slices.ContainsFunc(f.dependencies[d.from:d.to], func(k callableKey) bool { return of[k] })
}

type effects struct {
	calls        int
	accepted     []ast.NodeID
	dependencies []callableKey
	impure       bool
	threw        bool
	writesItems  bool
}

func (e *effects) accept(call ast.NodeID) {
	if !slices.Contains(e.accepted, call) {
		e.accepted = append(e.accepted, call)
	}
}

func (e *effects) depend(call ast.NodeID, dependencies []callableKey) {
	e.accept(call)
	for _, k := range dependencies {
		if !slices.Contains(e.dependencies, k) {
			e.dependencies = append(e.dependencies, k)
		}
	}
}

// Collected gives the issues of a file that only the whole project shows, such as an unused
// public member. Ask once all files have been analysed.
func (a *Analyzer) Collected(file *codex.File) []Issue {
	f := a.collected[file.Path()]
	if f == nil {
		return nil
	}
	pure := a.pureCallables()
	var issues []Issue
	for _, c := range f.calls {
		if !slices.ContainsFunc(f.calleesOf(c), func(k callableKey) bool { return !pure[k] || c.lends && a.itemWriters()[k] }) {
			issue := named(UnusedPureResult, c.at, c.name)
			issue.Severity = a.severities[UnusedPureResult]
			issues = append(issues, issue)
		}
	}
	return issues
}

func (a *Analyzer) pureCallables() map[callableKey]bool {
	if a.pure != nil {
		return a.pure
	}
	declared := map[callableKey]int{}
	for _, f := range a.collected {
		for _, d := range f.declarations {
			declared[d.key]++
		}
	}
	a.pure = map[callableKey]bool{}
	for changed := true; changed; {
		changed = false
		for _, f := range a.collected {
			for _, d := range f.declarations {
				if a.pure[d.key] || !d.possiblyPure || declared[d.key] > 1 {
					continue
				}
				if f.dependsOnly(d, a.pure) {
					a.pure[d.key] = true
					changed = true
				}
			}
		}
	}
	return a.pure
}

func (a *Analyzer) itemWriters() map[callableKey]bool {
	if a.writers != nil {
		return a.writers
	}
	a.writers = map[callableKey]bool{}
	for changed := true; changed; {
		changed = false
		for _, f := range a.collected {
			for _, d := range f.declarations {
				if !a.writers[d.key] && (d.writesItems || f.dependsOnAny(d, a.writers)) {
					a.writers[d.key] = true
					changed = true
				}
			}
		}
	}
	return a.writers
}

func (a *Analyzer) collectedFile() *collectedFile {
	path := a.file.Path()
	f := a.collected[path]
	if f == nil {
		f = &collectedFile{}
		a.collected[path] = f
	}
	return f
}

func (a *Analyzer) declare(key callableKey, e *effects) {
	d := declaration{key: key}
	if e != nil && !e.impure && len(e.accepted) == e.calls {
		d.from = uint32(len(a.dependencyBuf))
		a.dependencyBuf = append(a.dependencyBuf, e.dependencies...)
		d.to, d.possiblyPure, d.writesItems = uint32(len(a.dependencyBuf)), true, e.writesItems
	}
	a.dropEffects(e)
	a.declarationBuf = append(a.declarationBuf, d)
}

func (a *Analyzer) keepDeclarations() {
	if len(a.declarationBuf) == 0 {
		return
	}
	f := a.collectedFile()
	f.declarations, f.dependencies = append(f.declarations, a.declarationBuf...), append(f.dependencies, a.dependencyBuf...)
}

func (a *Analyzer) freshEffects() *effects {
	n := len(a.spareEffects)
	if n == 0 {
		return &effects{}
	}
	e := a.spareEffects[n-1]
	a.spareEffects = a.spareEffects[:n-1]
	*e = effects{accepted: e.accepted[:0], dependencies: e.dependencies[:0]}
	return e
}

func (a *Analyzer) dropEffects(e *effects) {
	if e != nil {
		a.spareEffects = append(a.spareEffects, e)
	}
}

func (a *Analyzer) functionEffects(fn codex.Member, body ast.Block) *effects {
	if !possiblyPure(fn) || !mayHaveSideEffects(fn) {
		return nil
	}
	return a.bodyEffects(body, a.localTarget)
}

func (a *Analyzer) methodEffects(k codex.Class, m codex.Member, body ast.Block) *effects {
	if k.Decl().Doc()&(codex.AllMethodsPure|codex.AllMethodsImpure) != 0 || !possiblyPure(m) || inheritsPurity(k, m.Name()) {
		return nil
	}
	if !constructor(m) {
		if !mayHaveSideEffects(m) {
			return nil
		}
		return a.bodyEffects(body, a.localTarget)
	}
	return a.bodyEffects(body, a.constructorTarget)
}

func constructor(m codex.Member) bool { return strings.EqualFold(m.Name(), token.TextConstructor) }

func takesReference(m codex.Member) bool {
	for p := range m.Params() {
		if p.Flags()&symbols.ByRef != 0 {
			return true
		}
	}
	return false
}

func passesReference(m codex.Member, args []argument) bool {
	if !takesReference(m) {
		return false
	}
	for i, arg := range args {
		if p, ok := memberParam(m, i, arg.name); arg.unpack || ok && p.Flags()&symbols.ByRef != 0 {
			return true
		}
	}
	return false
}

// argumentsLent gives the arguments of a call to which the callee may be given a reference:
// those that code may keep one to, and those a builtin function writes. What the few of
// these that keep one write later is what they are declared to write.
func (a *Analyzer) argumentsLent(call ast.Node, lends, writes func(ast.Expr)) {
	lendsAll := func(args ast.ArgList) {
		for _, arg := range args.Args().All() {
			lends(arg.Value())
		}
	}
	byName := func(name ast.Expr, args ast.ArgList) {
		if text, named := codex.MemberName(name, a.src.Text); !named || a.cb.TakesReferences(text) {
			lendsAll(args)
		}
	}
	switch call.Kind() {
	case ast.KindMethodCall:
		c := ast.Narrow[ast.MethodCall](call)
		byName(c.Name(), c.Args())
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](call)
		byName(c.Name(), c.Args())
	case ast.KindNew:
		if n := ast.Narrow[ast.New](call); a.constructorMayRefer(n) {
			lendsAll(codex.ConstructorArgs(n))
		}
	case ast.KindCall:
		c := ast.Narrow[ast.Call](call)
		fetch, ok := ast.As[ast.ConstFetch](c.Callee())
		if !ok {
			lendsAll(c.Args())
			return
		}
		fn, _, found := a.function(fetch.Name())
		if !found {
			lendsAll(c.Args())
			return
		}
		a.functionLent(fn, c.Args(), lends, writes)
	}
}

func (a *Analyzer) constructorMayRefer(n ast.New) bool {
	ref, named := codex.ClassOf(n.Class(), a.src)
	if !named {
		return true
	}
	k, ok := a.classNamed(ref.Name)
	if !ok {
		return true
	}
	look, ok := k.Method(token.TextConstructor)
	return ok && takesReference(look.Member())
}

func (a *Analyzer) functionLent(fn codex.Member, args ast.ArgList, lends, writes func(ast.Expr)) {
	if !takesReference(fn) {
		return
	}
	for i, arg := range args.Args().All() {
		switch {
		case arg.Unpack() || !arg.Name().IsNil():
			lends(arg.Value())
		case !byRefParam(fn, i):
		case a.cb.Builtin(fn.File()):
			writes(arg.Value())
		default:
			lends(arg.Value())
		}
	}
}

func possiblyPure(m codex.Member) bool {
	return m.Doc()&(codex.Pure|codex.Impure) == 0 && m.NumAssertions() == 0 && !takesReference(m) && !declaresThrows(m)
}

func declaresThrows(m codex.Member) bool {
	for t := range m.Throws() {
		if t.Kind() != types.KindVoid {
			return true
		}
	}
	return false
}

func mayHaveSideEffects(m codex.Member) bool {
	returns := m.Type()
	if returns.Kind() == types.KindVoid {
		return anyParam(m, callablePure)
	}
	return !isThisType(returns)
}

func isThisType(t types.Type) bool { return t.Kind() == types.KindNamed && t.Late() == types.This }

func inheritsPurity(k codex.Class, name string) bool {
	for ancestor, m := range k.DeclaredAbove(name) {
		if ancestor.Doc()&(codex.AllMethodsPure|codex.AllMethodsImpure) != 0 || !possiblyPure(m) || !constructor(m) && !mayHaveSideEffects(m) {
			return true
		}
	}
	return false
}

func (a *Analyzer) bodyEffects(body ast.Block, assignable func(ast.Expr) bool) *effects {
	if body.IsNil() || strings.Contains(body.Span().Text(a.src.Text), phpdoc.TextThrowsTag) {
		return nil
	}
	e := a.freshEffects()
	ast.Walk(body, func(n ast.Node) bool {
		if !e.impure {
			e.impure = !a.possiblyPureNode(n, assignable)
			e.writesItems = e.writesItems || writesItem(n)
		}
		switch n.Kind() {
		case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
			e.calls++
		case ast.KindClosure, ast.KindArrowFunction:
			return false
		}
		return !e.impure
	})
	if e.impure {
		a.dropEffects(e)
		return nil
	}
	return e
}

// mayWriteItems tells whether a body may write items of an array that it holds a copy of,
// also through another variable or a function that it calls.
func (a *Analyzer) mayWriteItems(body ast.Node) bool {
	writes := false
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			writes = ast.Narrow[ast.Assign](n).ByRef()
		case ast.KindArrayItem:
			writes = ast.Narrow[ast.ArrayItem](n).ByRef()
		case ast.KindParam:
			writes = ast.Narrow[ast.Param](n).ByRef()
		case ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
			writes = true
		case ast.KindCall:
			writes = !a.leavesGivenItems(ast.Narrow[ast.Call](n))
		}
		writes = writes || writesItem(n)
		return !writes
	})
	return writes
}

// leavesGivenItems tells whether a builtin function is called that is given no code to run
// and no reference to write to.
func (a *Analyzer) leavesGivenItems(c ast.Call) bool {
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return false
	}
	fn, _, found := a.function(fetch.Name())
	if !found || !a.cb.Builtin(fn.File()) || takesReference(fn) {
		return false
	}
	for p := range fn.Params() {
		if a.anyOf(a.arena.Import(p.Type()), isCallable) {
			return false
		}
	}
	return true
}

func isWrittenLambda(e ast.Expr) bool {
	return e.Kind() == ast.KindClosure || e.Kind() == ast.KindArrowFunction
}

func writesItem(n ast.Node) bool {
	if loop, ok := ast.As[ast.Foreach](n); ok && loop.ByRef() {
		return true
	}
	writes := false
	codex.WriteTargets(n, func(target ast.Expr) { writes = writes || target.Kind() == ast.KindArrayDimFetch })
	return writes
}

func (a *Analyzer) possiblyPureNode(n ast.Node, assignable func(ast.Expr) bool) bool {
	switch n.Kind() {
	case ast.KindBlock, ast.KindExprStmt, ast.KindReturn, ast.KindIf, ast.KindElseIf, ast.KindWhile, ast.KindDoWhile, ast.KindFor,
		ast.KindSwitch, ast.KindCase, ast.KindBreak, ast.KindContinue, ast.KindNop, ast.KindTry, ast.KindCatch,
		ast.KindLiteral, ast.KindMagicConst, ast.KindConstFetch, ast.KindClassConstFetch, ast.KindArray, ast.KindArrayItem, ast.KindList,
		ast.KindTernary, ast.KindCast, ast.KindInstanceOf, ast.KindIsset, ast.KindEmpty, ast.KindPropertyFetch, ast.KindArrayDimFetch,
		ast.KindArg, ast.KindArgList, ast.KindName, ast.KindIdentifier, ast.KindIdentifierExpr, ast.KindStringPart, ast.KindMatchArm,
		ast.KindClosure, ast.KindArrowFunction:
		return true
	case ast.KindClone:
		return ast.Narrow[ast.Clone](n).Args().IsNil()
	case ast.KindInterpolatedString:
		return ast.Narrow[ast.InterpolatedString](n).Token() != token.Backtick
	case ast.KindVariable:
		return !superglobals[ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n))]
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		return !as.ByRef() && assignable(as.Target()) && a.safeDivision(compoundOps[as.Op()], as.Value())
	case ast.KindUnset:
		for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
			if !assignable(v) {
				return false
			}
		}
		return true
	case ast.KindUnary:
		u := ast.Narrow[ast.Unary](n)
		return u.Op() != token.Increment && u.Op() != token.Decrement || assignable(u.Operand())
	case ast.KindPostfix:
		return assignable(ast.Narrow[ast.Postfix](n).Operand())
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](n)
		return b.Op() != token.Pipe && a.safeDivision(b.Op().Canonical(), b.Right())
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](n)
		return (f.Key().IsNil() || assignable(f.Key())) && assignable(f.Value())
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](n).Arms().All() {
			if arm.Conds().Len() == 0 {
				return true
			}
		}
		return false
	case ast.KindCall:
		c := ast.Narrow[ast.Call](n)
		return !c.Args().CreatesClosure()
	case ast.KindMethodCall:
		m := ast.Narrow[ast.MethodCall](n)
		return m.Name().Kind() == ast.KindIdentifierExpr && !m.Args().CreatesClosure()
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](n)
		return a.namedClass(c.Class()) && c.Name().Kind() == ast.KindIdentifierExpr && !c.Args().CreatesClosure()
	case ast.KindNew:
		nw := ast.Narrow[ast.New](n)
		_, named := codex.ClassOf(nw.Class(), a.src)
		return nw.Anonymous().IsNil() && named && !codex.ClassKeyword(nw.Class(), a.src.Text)
	}
	return false
}

func (a *Analyzer) safeDivision(op token.Kind, divisor ast.Expr) bool {
	if op != token.Slash && op != token.Percent {
		return true
	}
	l, ok := ast.As[ast.Literal](divisor)
	return ok && (l.Token() == token.IntegerLiteral || l.Token() == token.FloatLiteral) && types.Truthiness(codex.LiteralType(a.arena, l, a.src.Text)) == types.AlwaysTruthy
}

func (a *Analyzer) namedClass(ref ast.Expr) bool {
	_, named := codex.ClassOf(ref, a.src)
	return named || codex.ClassKeyword(ref, a.src.Text)
}

func (a *Analyzer) localTarget(e ast.Expr) bool {
	for e.Kind() == ast.KindArrayDimFetch {
		e = ast.Narrow[ast.ArrayDimFetch](e).Array()
	}
	switch e.Kind() {
	case ast.KindVariable:
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e))
		return !superglobals[name] && name != token.TextThis
	case ast.KindList, ast.KindArray:
		return a.destructures(e)
	}
	return false
}

func (a *Analyzer) destructures(e ast.Expr) bool {
	free := true
	for _, item := range codex.Destructured(e).All() {
		if item.IsNil() {
			continue
		}
		i := ast.Narrow[ast.ArrayItem](item)
		free = free && !i.ByRef() && a.localTarget(i.Value())
	}
	return free
}

func (a *Analyzer) thisProperty(e ast.Expr) bool {
	for e.Kind() == ast.KindArrayDimFetch {
		e = ast.Narrow[ast.ArrayDimFetch](e).Array()
	}
	p, ok := ast.As[ast.PropertyFetch](e)
	return ok && !p.Nullsafe() && codex.IsThis(p.Object(), a.src.Text) && p.Name().Kind() == ast.KindIdentifierExpr
}

func (a *Analyzer) readHook(p codex.Member, at ast.Span) {
	if p.Stated()&codex.ImpureGetHook != 0 {
		a.impurity |= effectful
		a.impureAt()
	}
	a.hookThrows(p, getHook, at)
}

type hookKind struct {
	declared codex.StatedFlags
	accessor codex.Accessor
}

var (
	getHook = hookKind{codex.GetHook, codex.Getter}
	setHook = hookKind{codex.SetHook, codex.Setter}
)

func (h hookKind) of(p codex.Member) codex.Code { return codex.Code{Member: p, Accessor: h.accessor} }

func (a *Analyzer) hookThrows(p codex.Member, hook hookKind, at ast.Span) {
	if p.Stated()&hook.declared != 0 && a.fn.hooked != p.Name() {
		a.knownThrows(hook.of(p), at)
	}
}

func (a *Analyzer) mayRunHook(look codex.Lookup, hook hookKind) bool {
	if a.cb.Version() < token.PHP84 {
		return false
	}
	m := look.Member()
	if m.Stated()&hook.declared != 0 {
		return !declaresVoidThrows(hook.of(m))
	}
	return overridable(look)
}

func overridable(look codex.Lookup) bool {
	m := look.Member()
	return m.Visibility() != symbols.Private && m.Flags()&symbols.Final == 0 && !final(look.Declaring())
}

func (a *Analyzer) throwingEffect() {
	if a.fn.effects != nil {
		a.fn.effects.threw = true
	}
}

func (a *Analyzer) impureAt() {
	if a.fn.effects != nil {
		a.fn.effects.impure = true
	}
}

func (a *Analyzer) collectCall(e ast.Expr, targets []declared, args []argument, s *scope) {
	if a.fn.effects != nil && !a.fn.effects.impure {
		a.dependOn(e, targets, args)
	}
	a.possiblyUnused(e, targets, s)
}

func (a *Analyzer) dependOn(e ast.Expr, targets []declared, args []argument) {
	eff := a.fn.effects
	if len(targets) == 0 || slices.ContainsFunc(targets, func(d declared) bool { return a.opaque(d, args) }) {
		eff.impure = true
		return
	}
	if !slices.ContainsFunc(targets, func(d declared) bool { return !a.noImpurePoint(d, args) }) {
		eff.accept(e.ID())
		return
	}
	keys, ok := a.callTargets(e, targets)
	if !ok {
		eff.impure = true
		return
	}
	eff.depend(e.ID(), keys)
}

func undeclared(d declared) bool { return !d.ok }

func (a *Analyzer) opaque(d declared, args []argument) bool {
	return undeclared(d) || d.kind != FunctionCall && a.cb.Builtin(d.member.File()) || passesReference(d.member, args)
}

func (a *Analyzer) callTargets(e ast.Expr, targets []declared) ([]callableKey, bool) {
	a.targetKeys = a.targetKeys[:0]
	for _, d := range targets {
		key, ok := a.callTarget(e, d)
		if !ok {
			return nil, false
		}
		a.targetKeys = append(a.targetKeys, key)
	}
	return a.targetKeys, true
}

func (a *Analyzer) invokedPure(c ast.Call) {
	if a.fn.effects != nil {
		a.fn.effects.accept(c.Expr().ID())
	}
}

func (a *Analyzer) constructed(n ast.New, k codex.Class, s *scope) {
	if destructs(k) {
		a.impurity |= effectful
		a.impureAt()
		return
	}
	ctor, hasCtor := k.Method(token.TextConstructor)
	if !hasCtor {
		if a.fn.effects != nil && !a.cb.Builtin(k.Decl().File()) {
			a.fn.effects.accept(n.ID())
		}
		return
	}
	targets := []declared{{member: ctor.Member(), look: ctor, class: k, name: k.Name(), kind: MethodCall, ok: true}}
	if a.fn.effects != nil && !a.fn.effects.impure {
		a.dependOn(n.Expr(), targets, nil)
	}
	if !codex.ClassKeyword(n.Class(), a.src.Text) {
		a.possiblyUnused(n.Expr(), targets, s)
	}
}

func (a *Analyzer) noImpurePoint(d declared, args []argument) bool {
	m := d.member
	if !constructor(m) && m.Type().Kind() == types.KindVoid {
		return false
	}
	if d.kind == FunctionCall && a.cb.Builtin(m.File()) {
		return a.callImpurity(m, args) == effectless
	}
	return m.Doc()&codex.Pure != 0
}

func (a *Analyzer) callTarget(e ast.Expr, d declared) (callableKey, bool) {
	if a.cb.Builtin(d.member.File()) {
		return callableKey{}, false
	}
	if d.kind == FunctionCall {
		return a.functionCallable(d.member.Name()), true
	}
	declaring := d.look.Declaring()
	if declaring.Kind() == symbols.Trait {
		user, ok := traitUser(d.class, a.analysedUsers(declaring.Name()))
		if !ok {
			return callableKey{}, false
		}
		declaring = user
	}
	key := a.methodCallable(declaring.Name(), d.member.Name())
	switch e.Kind() {
	case ast.KindMethodCall:
		return key, exactTarget(d.member, declaring) || final(d.class.Decl())
	case ast.KindNew:
		return key, constructor(d.member)
	}
	return key, true
}

func (a *Analyzer) analysedUsers(trait string) []codex.TraitUser {
	users, ok := a.usersOf[trait]
	if !ok {
		users = a.cb.TraitUsersWithin(trait, a.analysed)
		a.usersOf[trait] = users
	}
	return users
}

func traitUser(k codex.Class, users []codex.TraitUser) (codex.ClassLike, bool) {
	brings := func(c codex.ClassLike) bool {
		return slices.ContainsFunc(users, func(u codex.TraitUser) bool { return u.Class == c })
	}
	if brings(k.Decl()) {
		return k.Decl(), true
	}
	for ancestor := range k.Ancestors() {
		if brings(ancestor) {
			return ancestor, true
		}
	}
	return codex.ClassLike{}, false
}

func exactTarget(m codex.Member, declaring codex.ClassLike) bool {
	return m.Visibility() == symbols.Private || m.Flags()&symbols.Final != 0 || final(declaring)
}

func final(c codex.ClassLike) bool {
	return c.Flags()&symbols.Final != 0 || c.Kind() == symbols.Enum
}

func (a *Analyzer) possiblyUnused(e ast.Expr, targets []declared, s *scope) {
	if len(targets) == 0 || slices.ContainsFunc(targets, undeclared) || e.ID() != a.flow.statement || a.inTrait() || !a.reportable(Issue{Code: UnusedPureResult, Span: e.Span()}) {
		return
	}
	d := targets[len(targets)-1]
	if e.Kind() != ast.KindNew && (callArgs(e).CreatesClosure() || constructor(d.member)) {
		return
	}
	if c, ok := ast.As[ast.StaticCall](e); ok && (!a.namedClass(c.Class()) || a.lateOverridable(c, d)) {
		return
	}
	keys, ok := a.callTargets(e, targets)
	if !ok {
		return
	}
	args := callArgs(e)
	if n, ok := ast.As[ast.New](e); ok {
		args = n.Args()
	}
	f := a.collectedFile()
	if slices.ContainsFunc(f.calls, func(c unusedCall) bool {
		return c.at == e.Span() && c.user == a.declaring && slices.Equal(f.calleesOf(c), keys)
	}) {
		return
	}
	first := uint32(len(f.callees))
	f.callees = append(f.callees, keys...)
	f.calls = append(f.calls, unusedCall{at: e.Span(), name: d.name, lends: a.lendsReferences(args, s), user: a.declaring, first: first, last: uint32(len(f.callees))})
}

func (a *Analyzer) lateOverridable(c ast.StaticCall, d declared) bool {
	return namesLateClass(c, a.src.Text) && !exactTarget(d.member, d.look.Declaring()) && !final(d.class.Decl())
}
