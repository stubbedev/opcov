package analyzer

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const functionGetObjectVars = "get_object_vars"

const (
	msgUnusedMethod          = "private method %s::%s() is never called"
	msgUnusedConstant        = "private constant %s::%s is never used"
	msgUninitializedReadonly = "readonly property %s::$%s is never initialized"
)

var memberUseCodes = codes(UnreadProperty, UnwrittenProperty, UnusedMethod, UnusedConstructor, UnusedClassConstant, UninitializedReadonlyProperty)

type usedProperty struct {
	name     string
	at       ast.Span
	write    Code
	array    bool
	promoted bool
	private  bool
	fixed    bool
	readable bool
	writable bool
	read     bool
	written  bool
}

type usedMember struct {
	name string
	at   ast.Span
	used bool
}

type ownHook struct {
	property string
	set      bool
}

type useKind uint8

const (
	readUse useKind = iota
	writeUse
	offsetUse
)

type dynamicUse struct {
	name ast.NodeID
	kind useKind
}

type memberUses struct {
	a           *Analyzer
	class       codex.Class
	constructor ast.Block
	constructed bool
	properties  []usedProperty
	methods     []usedMember
	constants   []usedMember
	method      string
	written     []ast.NodeID
	offsets     []ast.NodeID
	dynamic     []dynamicUse
	hook        ownHook
	untracked   bool
}

func (a *Analyzer) memberUses(k codex.Class, decl symbols.ClassDecl) memberUses {
	uses := a.freshUses(k)
	if !a.reports(memberUseCodes) || k.Decl().Kind() != symbols.Class && k.Decl().Kind() != symbols.Enum {
		return uses
	}
	uses.untracked = false
	uses.constructor, uses.constructed = a.ownConstructor(k, decl.Members)
	shapes := a.propertyShapes(decl.Members)
	for m := range k.Decl().Members() {
		if m.Origin() != codex.Declared {
			continue
		}
		switch m.Kind() {
		case symbols.Property:
			uses.declared(m, shapes[m.Name()])
		case symbols.Method:
			if m.Visibility() == symbols.Private && !uses.prevents(m) && !strings.EqualFold(m.Name(), token.TextCloneMethod) && !uses.fromTrait(codex.Class.Method, m.Name()) {
				uses.methods = append(uses.methods, usedMember{name: m.Name(), at: ast.Span{Start: m.Span().Start, End: memberHead(m).End}})
			}
		case symbols.Constant:
			if m.Visibility() == symbols.Private && !uses.fromTrait(codex.Class.Constant, m.Name()) {
				uses.constants = append(uses.constants, usedMember{name: m.Name(), at: memberHead(m)})
			}
		}
	}
	if !uses.open() {
		return uses
	}
	uses.attributes(decl.Attrs)
	for _, m := range decl.Members.All() {
		if m.Kind() == ast.KindTraitUse {
			if !a.traitsFollowed(k) {
				uses.untracked = true
				return uses
			}
			continue
		}
		uses.member(m)
	}
	for name := range k.Decl().Traits() {
		uses.trait(name, decl.Members)
	}
	return uses
}

func (a *Analyzer) freshUses(k codex.Class) memberUses {
	uses := memberUses{a: a, class: k, untracked: true}
	if n := len(a.spareUses); n > 0 {
		spare := a.spareUses[n-1]
		a.spareUses = a.spareUses[:n-1]
		uses.properties, uses.methods, uses.constants = spare.properties[:0], spare.methods[:0], spare.constants[:0]
		uses.written, uses.offsets, uses.dynamic = spare.written[:0], spare.offsets[:0], spare.dynamic[:0]
	}
	return uses
}

func (u *memberUses) declared(m codex.Member, shape propertyShape) {
	look, ok := u.class.Property(m.Name())
	if !ok || look.Member() != m {
		return
	}
	a, static := u.a, m.Flags()&symbols.Static != 0
	promoted, private := m.Flags()&symbols.Promoted != 0, m.Visibility() == symbols.Private
	fixed := readonlyMember(look) && !static && !promoted && !shape.defaulted && m.Flags()&symbols.Abstract == 0 && !m.Native().IsNil()
	if !private && !fixed {
		return
	}
	readable, writable := shape.access(a.src.Text, m.Name(), static)
	u.properties = append(u.properties, usedProperty{
		name: m.Name(), at: memberHead(m), write: readonlyCode(look), promoted: promoted, private: private, fixed: fixed && writable, readable: readable, writable: writable,
		array: a.allOf(a.expand(look.Type(a.arena)), func(atom types.Type) bool { return isArray(atom) || isNull(atom) }),
		read:  !readable || !private, written: !writable || shape.defaulted || promoted,
	})
}

func (u *memberUses) fromTrait(find func(codex.Class, string) (codex.Lookup, bool), name string) bool {
	for used := range u.class.Decl().Traits() {
		trait, ok := u.a.cb.Class(used)
		if !ok {
			continue
		}
		if look, ok := find(trait, name); ok && look.Member().Visibility() == symbols.Private {
			return true
		}
	}
	return false
}

func (u *memberUses) prevents(m codex.Member) bool {
	return constructor(m) && (!u.a.enabled.has(UnusedConstructor) || m.NumParams() == 0 && u.constructor.Stmts().Len() == 0)
}

func (u *memberUses) report() {
	if u.untracked {
		return
	}
	for _, m := range u.methods {
		if !m.used {
			u.a.breach(unusedMethodCode(m.name), m.at, msgUnusedMethod, u.class.Name(), m.name)
		}
	}
	for _, m := range u.constants {
		if !m.used {
			u.a.breach(UnusedClassConstant, m.at, msgUnusedConstant, u.class.Name(), m.name)
		}
	}
	u.promotedAssigned()
	_, constructible := u.class.Method(token.TextConstructor)
	for _, p := range u.properties {
		if p.fixed && (u.unsetByConstructor(p) || !p.written || !constructible) {
			u.a.breach(UninitializedReadonlyProperty, p.at, msgUninitializedReadonly, u.class.Name(), p.name)
		}
		if code, ok := p.unused(); ok {
			u.a.report(member(code, p.at, u.class.Name(), p.name))
		}
	}
}

func unusedMethodCode(name string) Code {
	if strings.EqualFold(name, token.TextConstructor) {
		return UnusedConstructor
	}
	return UnusedMethod
}

func (u *memberUses) awaitsNames() bool { return !u.untracked && len(u.dynamic) > 0 }

func (u *memberUses) resolve(uses []dynamicUse, names map[ast.NodeID]types.Type) {
	for _, use := range uses {
		name, evaluated := names[use.name]
		if !evaluated {
			u.untracked = true
			return
		}
		constant := u.a.allOf(name, constantText)
		u.mark(func(p *usedProperty) bool {
			return u.a.check.Intersect(u.a.arena, name, u.a.arena.StringLit(p.name)).Kind() != types.KindNever
		}, func(p *usedProperty) {
			p.read = p.read || !constant || use.kind == readUse || use.kind == offsetUse && !p.array
			p.written = p.written || !constant || use.kind == writeUse
		})
	}
}

func (u *memberUses) unnamed(name ast.Expr, kind useKind) {
	u.dynamic = append(u.dynamic, dynamicUse{name.ID(), kind})
}

func dynamicProperty(e ast.Expr, src string) (ast.Expr, bool) {
	switch e.Kind() {
	case ast.KindPropertyFetch:
		name := ast.Narrow[ast.PropertyFetch](e).Name()
		_, named := codex.MemberName(name, src)
		return name, !named
	case ast.KindStaticPropertyFetch:
		if v, ok := ast.As[ast.VariableVariable](ast.Narrow[ast.StaticPropertyFetch](e).Name()); ok {
			return v.Name(), true
		}
	}
	return ast.Expr{}, false
}

func (m usedMember) unused() bool { return !m.used }

func use(members []usedMember, which func(name string) bool) {
	for i := range members {
		members[i].used = members[i].used || which(members[i].name)
	}
}

func everyMember(string) bool { return true }

func (p usedProperty) unused() (Code, bool) {
	switch {
	case !p.private:
	case !p.read:
		return UnreadProperty, true
	case !p.written:
		return UnwrittenProperty, true
	}
	return 0, false
}

type propertyShape struct {
	defaulted bool
	hooks     ast.Nodes[ast.PropertyHook]
}

func (a *Analyzer) propertyShapes(members ast.Nodes[ast.Member]) map[string]propertyShape {
	shapes, src := a.shapes, a.src.Text
	clear(shapes)
	for _, m := range members.All() {
		switch m.Kind() {
		case ast.KindProperty:
			p := ast.Narrow[ast.Property](m)
			for _, item := range p.Items().All() {
				shapes[ast.VariableName(src, item.Var())] = propertyShape{defaulted: !item.Default().IsNil(), hooks: p.Hooks()}
			}
		case ast.KindMethod:
			method := ast.Narrow[ast.Method](m)
			if !strings.EqualFold(method.Name().Span().Text(src), token.TextConstructor) {
				continue
			}
			for _, p := range method.Params().All() {
				shapes[ast.VariableName(src, p.Var())] = propertyShape{hooks: p.Hooks()}
			}
		}
	}
	return shapes
}

func (s propertyShape) access(src, name string, static bool) (readable, writable bool) {
	if static || s.hooks.Len() == 0 || s.backed(src, name) {
		return true, true
	}
	for _, h := range s.hooks.All() {
		switch strings.ToLower(h.Name().Span().Text(src)) {
		case token.TextHookGet:
			readable = true
		case token.TextHookSet:
			writable = true
		}
	}
	return readable, writable
}

func (s propertyShape) backed(src, name string) bool {
	for _, h := range s.hooks.All() {
		body := h.Body()
		if body.IsNil() {
			continue
		}
		if body.Kind() != ast.KindBlock && codex.IsHook(h, token.TextHookSet, src) {
			return true
		}
		fetched := false
		ast.Walk(body, func(n ast.Node) bool {
			if f, ok := ast.As[ast.PropertyFetch](n); ok && codex.IsThis(f.Object(), src) {
				fetchedName, named := codex.MemberName(f.Name(), src)
				fetched = fetched || named && fetchedName == name
			}
			return !fetched
		})
		if fetched {
			return true
		}
	}
	return false
}

func (u *memberUses) open() bool {
	return !u.untracked && (slices.ContainsFunc(u.properties, func(p usedProperty) bool { return !p.read || !p.written }) ||
		slices.ContainsFunc(u.methods, usedMember.unused) || slices.ContainsFunc(u.constants, usedMember.unused))
}

func (u *memberUses) trait(name string, members ast.Nodes[ast.Member]) {
	trait, ok := u.a.cb.Class(name)
	if !ok || !u.open() {
		return
	}
	mark := len(u.dynamic)
	naming := u.traitMembers(trait)
	if len(naming) > 0 && !u.untracked {
		u.nameTraitUses(naming, u.dynamic[mark:], members)
	}
	u.dynamic = u.dynamic[:mark]
}

func (u *memberUses) traitMembers(trait codex.Class) []*scannedMethod {
	file := trait.Decl().File()
	defer u.a.enterFile(file)()
	var naming []*scannedMethod
	for _, m := range classDeclAt(u.a.tree, trait.Decl().Span()).Members.All() {
		before := len(u.dynamic)
		u.member(m)
		if len(u.dynamic) == before {
			continue
		}
		method, ok := ast.As[ast.Method](m)
		if !ok {
			u.untracked = true
			return nil
		}
		naming = append(naming, &scannedMethod{method: method, name: method.Name().Span().Text(u.src()), trait: trait, file: file})
	}
	return naming
}

func (u *memberUses) nameTraitUses(naming []*scannedMethod, uses []dynamicUse, members ast.Nodes[ast.Member]) {
	a := u.a
	outer, outerNames := a.walking, a.memberNames
	defer func() {
		a.leaveWalk(outer)
		a.memberNames = outerNames
	}()
	a.walking = walking{class: u.class, members: members}
	a.classScan()
	defer a.enterFile(naming[0].file)()
	a.memberNames = map[ast.NodeID]types.Type{}
	for _, m := range naming {
		a.walkCalled(m)
	}
	u.resolve(uses, a.memberNames)
}

func (u *memberUses) src() string { return u.a.src.Text }

func (u *memberUses) member(m ast.Member) {
	if !u.open() {
		return
	}
	method, isMethod := ast.As[ast.Method](m)
	u.method = token.TextNone
	if isMethod {
		u.method = method.Name().Span().Text(u.src())
	}
	if isMethod && strings.EqualFold(u.method, token.TextConstructor) {
		u.attributes(method.Attrs())
		ast.Walk(method.Body(), func(n ast.Node) bool {
			if n.Kind() == ast.KindVariable && !u.isWritten(n) {
				name := ast.VariableName(u.src(), ast.Narrow[ast.Variable](n))
				u.mark(func(p *usedProperty) bool { return p.promoted && p.name == name }, func(p *usedProperty) { p.read = true })
			}
			return u.enter(n)
		})
		for _, p := range method.Params().All() {
			u.param(p)
		}
		return
	}
	ast.Walk(m, u.enter)
}

func (u *memberUses) mark(which func(*usedProperty) bool, use func(*usedProperty)) {
	for i := range u.properties {
		if which(&u.properties[i]) {
			use(&u.properties[i])
		}
	}
}

func (u *memberUses) isWritten(n ast.Node) bool { return slices.Contains(u.written, n.ID()) }

func (u *memberUses) enter(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		if as.Op() == token.Equals && !as.ByRef() {
			u.plainWrite(as.Target())
		}
		u.stores(as.Target())
		if as.ByRef() {
			u.stores(as.Value())
		}
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		u.plainWrite(loop.Key())
		if !loop.ByRef() {
			u.plainWrite(loop.Value())
		}
		u.stores(loop.Key())
		u.stores(loop.Value())
		if loop.ByRef() {
			u.stores(loop.Subject())
		}
	case ast.KindPostfix:
		u.stores(ast.Narrow[ast.Postfix](n).Operand())
	case ast.KindUnary:
		if op := ast.Narrow[ast.Unary](n); op.Op() == token.Increment || op.Op() == token.Decrement {
			u.stores(op.Operand())
		}
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			u.stores(item.Value())
		}
	case ast.KindCall:
		u.call(ast.Narrow[ast.Call](n))
	case ast.KindMethodCall:
		c := ast.Narrow[ast.MethodCall](n)
		u.called(c.Name(), codex.IsThis(c.Object(), u.src()))
		u.passed(c.Args(), nil)
	case ast.KindStaticCall:
		c := ast.Narrow[ast.StaticCall](n)
		if related, own := u.related(c.Class()); related {
			u.called(c.Name(), own)
		}
		u.passed(c.Args(), nil)
	case ast.KindClassConstFetch:
		u.constant(ast.Narrow[ast.ClassConstFetch](n))
	case ast.KindArray:
		u.pair(ast.Narrow[ast.Array](n).Items())
	case ast.KindNew:
		created := ast.Narrow[ast.New](n)
		u.instantiated(created)
		u.passed(created.Args(), nil)
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		u.fetched(ast.Narrow[ast.Expr](n))
	case ast.KindProperty:
		p := ast.Narrow[ast.Property](n)
		u.attributes(p.Attrs())
		for _, item := range p.Items().All() {
			ast.Walk(item.Default(), u.enter)
			u.hooks(ast.VariableName(u.src(), item.Var()), p.Hooks())
		}
		return false
	case ast.KindParam:
		u.param(ast.Narrow[ast.Param](n))
		return false
	}
	return u.open()
}

func (u *memberUses) param(p ast.Param) {
	u.attributes(p.Attrs())
	ast.Walk(p.Default(), u.enter)
	u.hooks(ast.VariableName(u.src(), p.Var()), p.Hooks())
}

func (u *memberUses) attributes(groups ast.Nodes[ast.AttributeGroup]) {
	for _, group := range groups.All() {
		ast.Walk(group, u.enter)
	}
}

func (u *memberUses) related(ref ast.Expr) (related, own bool) {
	r, ok := codex.ClassOf(ref, u.a.src)
	if !ok {
		return true, false
	}
	k, known := u.a.classNamed(r.Name)
	return !known || k.Extends(u.class.Name()) || u.class.Extends(k.Name()), known && k.Name() == u.class.Name()
}

func (u *memberUses) called(name ast.Expr, own bool) {
	text, named := codex.MemberName(name, u.src())
	use(u.methods, func(method string) bool {
		return !named || strings.EqualFold(method, text) && (!own || !strings.EqualFold(u.method, text))
	})
}

func (u *memberUses) instantiated(n ast.New) {
	if !u.a.enabled.has(UnusedConstructor) || !n.Anonymous().IsNil() {
		return
	}
	if related, _ := u.related(n.Class()); related {
		use(u.methods, func(method string) bool { return strings.EqualFold(method, token.TextConstructor) })
	}
}

func (u *memberUses) constant(c ast.ClassConstFetch) {
	if related, _ := u.related(c.Class()); !related {
		return
	}
	text, named := codex.MemberName(c.Name(), u.src())
	use(u.constants, func(constant string) bool { return !named || constant == text })
}

func (u *memberUses) pair(items ast.Nodes[ast.ArrayItem]) {
	if items.Len() != callableArrayLen || items.At(0).IsNil() || items.At(1).IsNil() || len(u.methods) == 0 {
		return
	}
	if name, literal := ast.StringValue(items.At(1).Value(), u.src()); literal {
		use(u.methods, func(method string) bool { return strings.EqualFold(method, name) })
		return
	}
	target := items.At(0).Value()
	if _, class := ast.As[ast.ClassConstFetch](target); class || codex.IsThis(target, u.src()) {
		use(u.methods, everyMember)
	}
}

func (u *memberUses) hooks(property string, hooks ast.Nodes[ast.PropertyHook]) {
	outer := u.hook
	defer func() { u.hook = outer }()
	for _, h := range hooks.All() {
		u.hook = ownHook{property: property, set: codex.IsHook(h, token.TextHookSet, u.src())}
		ast.Walk(h.Body(), u.enter)
	}
}

func (u *memberUses) call(c ast.Call) {
	callee := lexer.TrimLeadingSeparator(c.Callee().Span().Text(u.src()))
	if strings.EqualFold(callee, functionGetObjectVars) || strings.EqualFold(callee, functionArrayWalk) {
		u.untracked = true
		return
	}
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		u.passed(c.Args(), nil)
		return
	}
	fn, _, found := u.a.function(fetch.Name())
	if !found {
		u.passed(c.Args(), nil)
		return
	}
	u.passed(c.Args(), &fn)
}

func (u *memberUses) passed(args ast.ArgList, fn *codex.Member) {
	for i, arg := range args.Args().All() {
		if fn == nil || arg.Unpack() || !arg.Name().IsNil() || byRefParam(*fn, i) {
			u.stores(arg.Value())
		}
	}
}

func byRefParam(fn codex.Member, i int) bool {
	n := fn.NumParams()
	if n == 0 {
		return false
	}
	if i >= n {
		last := fn.Param(n - 1)
		return last.Flags()&symbols.Variadic != 0 && last.Flags()&symbols.ByRef != 0
	}
	return fn.Param(i).Flags()&symbols.ByRef != 0
}

func (u *memberUses) fetched(e ast.Expr) {
	if u.isWritten(e.Node()) {
		return
	}
	if name, dynamic := dynamicProperty(e, u.src()); dynamic {
		kind := readUse
		if slices.Contains(u.offsets, e.ID()) {
			kind = offsetUse
		}
		u.unnamed(name, kind)
		return
	}
	name, onThis := u.property(e)
	if onThis && u.hook.property == name {
		return
	}
	u.mark(func(p *usedProperty) bool { return p.name == name }, func(p *usedProperty) { p.read = true })
}

func (u *memberUses) property(e ast.Expr) (name string, onThis bool) {
	if f, ok := ast.As[ast.PropertyFetch](e); ok {
		name, _ = codex.MemberName(f.Name(), u.src())
		return name, codex.IsThis(f.Object(), u.src())
	}
	return ast.VariableName(u.src(), ast.Narrow[ast.Variable](ast.Narrow[ast.StaticPropertyFetch](e).Name())), false
}

func (u *memberUses) stores(target ast.Expr) {
	switch target.Kind() {
	case ast.KindArray:
		u.storesItems(ast.Narrow[ast.Array](target).Items())
		return
	case ast.KindList:
		u.storesItems(ast.Narrow[ast.List](target).Items())
		return
	}
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	if !isPropertyFetch(target) {
		return
	}
	if name, dynamic := dynamicProperty(target, u.src()); dynamic {
		u.unnamed(name, writeUse)
		return
	}
	name, onThis := u.property(target)
	if onThis && u.hook.set && u.hook.property == name {
		return
	}
	u.mark(func(p *usedProperty) bool { return p.name == name }, func(p *usedProperty) { p.written = true })
}

func (u *memberUses) storesItems(items ast.Nodes[ast.ArrayItem]) {
	for _, item := range items.All() {
		if !item.IsNil() {
			u.stores(item.Value())
		}
	}
}

func (u *memberUses) plainWrite(target ast.Expr) {
	switch target.Kind() {
	case ast.KindArray:
		u.plainWriteItems(ast.Narrow[ast.Array](target).Items())
	case ast.KindList:
		u.plainWriteItems(ast.Narrow[ast.List](target).Items())
	case ast.KindArrayDimFetch:
		container := target
		for container.Kind() == ast.KindArrayDimFetch {
			container = ast.Narrow[ast.ArrayDimFetch](container).Array()
		}
		if _, dynamic := dynamicProperty(container, u.src()); dynamic {
			u.offsets = append(u.offsets, container.ID())
		} else if u.holdsArray(container) {
			u.written = append(u.written, container.ID())
		}
	case ast.KindVariable, ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		u.written = append(u.written, target.ID())
	}
}

func (u *memberUses) plainWriteItems(items ast.Nodes[ast.ArrayItem]) {
	for _, item := range items.All() {
		if !item.IsNil() && !item.ByRef() {
			u.plainWrite(item.Value())
		}
	}
}

func (u *memberUses) holdsArray(container ast.Expr) bool {
	if !isPropertyFetch(container) {
		return false
	}
	name, _ := u.property(container)
	return slices.ContainsFunc(u.properties, func(p usedProperty) bool { return p.name == name && p.array })
}

func (a *Analyzer) dynamicProperty(name ast.Expr, s *scope) types.Type {
	t := a.dynamicName(name, accessedProperty, s)
	if a.memberNames == nil {
		return t
	}
	seen := t
	if before, ok := a.memberNames[name.ID()]; ok {
		seen = a.arena.Union(before, t)
	}
	a.memberNames[name.ID()] = seen
	return t
}

func (a *Analyzer) staticNames(p ast.StaticPropertyFetch, s *scope) iter.Seq[string] {
	return func(yield func(string) bool) {
		if v, ok := ast.As[ast.Variable](p.Name()); ok {
			yield(ast.VariableName(a.src.Text, v))
			return
		}
		if a.infersFromValidParts() {
			return
		}
		a.quiet++
		names := a.dynamicStaticNames(p, s)
		a.quiet--
		for name := range names.Atoms() {
			if !yield(name.Literal()) {
				return
			}
		}
	}
}

// dynamicStaticNames gives the names a dynamic static property may have, or nil
// where they are unknown.
func (a *Analyzer) dynamicStaticNames(p ast.StaticPropertyFetch, s *scope) types.Type {
	v, ok := ast.As[ast.VariableVariable](p.Name())
	if !ok {
		return types.Type{}
	}
	return constantNames(a.dynamicProperty(v.Name(), s))
}
