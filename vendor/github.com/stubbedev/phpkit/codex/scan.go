package codex

import (
	"cmp"
	"hash/maphash"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/internal/intern"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type named struct {
	name string
	typ  types.Type
}

type scope struct {
	self, parent string
	kind         symbols.ClassKind
	flags        symbols.Flags
	templates    []named
	fnTemplates  []named
	aliases      []named
	fnAliases    []named
	members      ast.Nodes[ast.Member]
}

type scanner struct {
	path         string
	version      token.Version
	src          string
	names        *names.Table
	arena        *types.Arena
	joining      *types.Arena
	spare        *types.Arena
	joinedKeys   []types.Type
	joinedValues []types.Type
	f            records
	text         []byte
	interned     intern.Set
	scopeNames   []scopeName
	doc          phpdoc.Doc
	classDoc     phpdoc.Doc
	paramDoc     phpdoc.Doc
	owner        []byte
	lower        []byte
	scope        scope
	declaring    declaredTemplates
	visit        func(ast.Node) bool
	base         base
	table        *symbols.Table
	defines      []uint32
	next         int
	written      []text
	beneath      []text
	called       []text
	lambdaWrites []text
	lambdaCalled []text
	parentCalled []text
	lent         []text
	heldThis     []ast.NodeID
	heldParams   []ast.NodeID
	links        []ast.Expr
	inner        innerCall
	unspoiled    []string
	referring    []referringName
	chained      []string
	chainedCalls []string
	chainedBy    []chainedReturn
	methods      map[uint64]int
	seed         maphash.Seed
	redeclared   []redeclared
	spareMembers []memberRecord
	items        []types.Type
	moved        []movedParams
	moving       moving
	moveProperty func(ast.Expr)
	unset        []text
}

var scanners = sync.Pool{New: func() any {
	s := &scanner{interned: intern.New(), arena: types.NewArena(), joining: types.NewArena(), spare: types.NewArena(), methods: map[uint64]int{}, seed: maphash.MakeSeed()}
	s.arena.KeepArraysApart(true)
	s.visit, s.moveProperty = s.node, s.movedProperty
	return s
}}

const (
	anonymousPrefix    = "class@anonymous"
	anonymousSeparator = string(token.CharColon)
	noProperty         = ""
)

// AnonymousClassName makes the name that a class without one has in the codebase.
func AnonymousClassName(path string, start uint32) string {
	return anonymousPrefix + path + anonymousSeparator + strconv.FormatUint(uint64(start), 10)
}

// ParseAnonymousClassName gives the place of a class from its AnonymousClassName.
func ParseAnonymousClassName(name string) (string, uint32, bool) {
	rest, ok := strings.CutPrefix(name, anonymousPrefix)
	if !ok {
		return token.TextNone, 0, false
	}
	path, offset, ok := strings.CutLast(rest, anonymousSeparator)
	if !ok {
		return token.TextNone, 0, false
	}
	start, err := strconv.ParseUint(offset, 10, 32)
	if err != nil {
		return token.TextNone, 0, false
	}
	return path, uint32(start), true
}

// classKey is what a codebase holds a class by: its name in lower case, as PHP does not tell
// names apart by it, but that of an anonymous class as it is, since it has a path in it.
func classKey(name string) string {
	if strings.HasPrefix(name, anonymousPrefix) {
		return name
	}
	return token.ToLowerASCII(name)
}

func appendClassKey(dst []byte, name string) []byte {
	if strings.HasPrefix(name, anonymousPrefix) {
		return append(dst, name...)
	}
	return token.AppendLowerASCII(dst, name)
}

// Scan reads the declarations of a file with their types and docblocks.
func Scan(path string, tree *ast.File, src string, resolved *names.Table, table *symbols.Table) *File {
	s := scanners.Get().(*scanner)
	defer s.release()
	s.path = path
	s.open(src, resolved, table)
	s.f.strictTypes = declaresStrictTypes(tree, src)
	ast.Walk(tree.Program(), s.visit)
	s.runsInScope(tree.Program())
	return s.finish(tree.Version, tree.Mode)
}

const directiveStrictTypes = "strict_types"

func (s *scanner) open(src string, resolved *names.Table, table *symbols.Table) {
	s.src, s.names, s.table = src, resolved, table
	s.f.classes, s.f.members = packed.Reserve(s.f.classes, int(table.NumClasses())), packed.Reserve(s.f.members, int(table.NumMembers()))
	s.f.params, s.f.functions = packed.Reserve(s.f.params, int(table.NumParams())), packed.Reserve(s.f.functions, int(table.NumFunctions()))
	s.f.constants = packed.Reserve(s.f.constants, int(table.NumConstants()))
	s.defines, s.next = packed.Reserve(s.defines[:0], int(table.NumConstants())), 0
	for i := range table.NumConstants() {
		s.defines = append(s.defines, i)
	}
	slices.SortStableFunc(s.defines, func(x, y uint32) int {
		return cmp.Compare(table.ConstantAt(x).Span().Start, table.ConstantAt(y).Span().Start)
	})
}

func declaresStrictTypes(tree *ast.File, src string) bool {
	for _, st := range tree.Program().Stmts().All() {
		d, ok := ast.As[ast.Declare](st)
		if !ok {
			continue
		}
		for _, directive := range d.Directives().All() {
			if !strings.EqualFold(directive.Name().Span().Text(src), directiveStrictTypes) {
				continue
			}
			lit, ok := ast.As[ast.Literal](directive.Value())
			if !ok || lit.Token() != token.IntegerLiteral {
				return false
			}
			v, err := strconv.ParseInt(lit.Span().Text(src), intBase, numberBits)
			return err == nil && v == 1
		}
	}
	return false
}

func (s *scanner) finish(version token.Version, mode lexer.Mode) *File {
	s.f.unsetNames = s.unsetNames()
	s.f.movedNames = s.movedNames()
	l := layoutOf(&s.f, len(s.text), s.arena)
	body := packed.Block(l.size())
	pack(&s.f, s.text, s.arena, body)
	return unpack(l, body, s.path, version, mode)
}

func (s *scanner) release() {
	s.interned.Reset()
	s.arena.Reset()
	s.path, s.src, s.names, s.table, s.defines, s.next = token.TextNone, token.TextNone, nil, nil, s.defines[:0], 0
	s.unset = s.unset[:0]
	s.f = records{
		classes: s.f.classes[:0], members: s.f.members[:0], params: s.f.params[:0], templates: s.f.templates[:0],
		inherits: s.f.inherits[:0], aliases: s.f.aliases[:0], adaptations: s.f.adaptations[:0], attributes: s.f.attributes[:0], asserts: s.f.asserts[:0],
		functions: s.f.functions[:0], constants: s.f.constants[:0], issues: s.f.issues[:0], names: s.f.names[:0], handed: s.f.handed[:0], ids: s.f.ids[:0],
		signatures: s.f.signatures[:0], bodies: s.f.bodies[:0], bodyNames: s.f.bodyNames[:0], fnAliases: s.f.fnAliases[:0],
	}
	s.text = s.text[:0]
	s.moving = moving{classes: s.moving.classes[:0], named: s.moving.named[:0]}
	s.base = base{classOrder: s.base.classOrder[:0], functionOrder: s.base.functionOrder[:0]}
	s.clearScope()
	scanners.Put(s)
}

func (s *scanner) clearScope() {
	s.scope = scope{templates: s.scope.templates[:0], fnTemplates: s.scope.fnTemplates[:0], aliases: s.scope.aliases[:0], fnAliases: s.scope.fnAliases[:0]}
}

func (s *scanner) node(n ast.Node) bool {
	if decl, ok := symbols.ClassDeclOf(n); ok {
		if !decl.Name.IsNil() {
			s.class(decl, names.NameOf(s.names, decl.Name, s.src), decl.Name.Span())
		}
		s.moving.enter(len(s.f.classes)-1, decl.Span.End)
		return true
	}
	switch n.Kind() {
	case ast.KindNew:
		if c := ast.Narrow[ast.New](n).Anonymous(); !c.IsNil() {
			decl, _ := symbols.ClassDeclOf(c.Node())
			s.class(decl, AnonymousClassName(s.path, decl.Span.Start), ast.Span{Start: decl.Span.Start, End: decl.Span.Start})
		}
	case ast.KindFunctionDecl:
		s.function(ast.Narrow[ast.FunctionDecl](n))
	case ast.KindConst:
		s.constants(ast.Narrow[ast.Const](n))
	case ast.KindCall:
		s.define(ast.Narrow[ast.Call](n))
	case ast.KindStaticCall, ast.KindMethodCall, ast.KindAssign, ast.KindForeach, ast.KindPostfix, ast.KindUnary, ast.KindArrayItem, ast.KindArg:
		s.movedName(n)
	case ast.KindUnset:
		s.movedName(n)
		s.unsets(ast.Narrow[ast.Unset](n))
	case ast.KindClosure, ast.KindArrowFunction:
		s.moving.end = max(s.moving.end, n.Span().End)
	case ast.KindArray:
		s.callableArray(ast.Narrow[ast.Array](n))
	case ast.KindLiteral:
		s.callableString(ast.Narrow[ast.Literal](n))
	}
	return true
}

func (s *scanner) intern(v string) text {
	start := len(s.text)
	var at uint32
	s.text, at = s.interned.Dedupe(append(s.text, v...), start)
	return text{at: at, length: uint32(len(v))}
}

func (s *scanner) lowered(name string) []byte {
	s.lower = token.AppendLowerASCII(s.lower[:0], name)
	return s.lower
}

func (s *scanner) since(first, end int) list {
	if first == end {
		return list{}
	}
	return list{first: uint32(first), count: uint32(end - first)}
}

func (s *scanner) issue(at ast.Span, message string) {
	s.f.issues = append(s.f.issues, issueRecord{message: s.intern(message), span: at})
}

func (s *scanner) nameList(ns ast.Nodes[ast.Name]) list {
	first := len(s.f.names)
	for _, n := range ns.All() {
		s.f.names = append(s.f.names, s.intern(names.NameOf(s.names, n, s.src)))
	}
	return s.since(first, len(s.f.names))
}

func (s *scanner) class(d symbols.ClassDecl, name string, nameSpan ast.Span) {
	r := classRecord{kind: d.Kind, name: s.intern(name), span: d.Span, nameSpan: nameSpan}
	_, _, r.flags = symbols.Modifiers(d.Modifiers)
	s.clearScope()
	s.scope.self, s.scope.kind, s.scope.flags = name, d.Kind, r.flags
	if !d.Parent.IsNil() {
		s.scope.parent = names.NameOf(s.names, d.Parent, s.src)
		r.parent = s.intern(s.scope.parent)
	}
	interfaces := d.Implements
	if d.Kind == symbols.Interface {
		interfaces = d.Extends
	}
	r.interfaces = s.nameList(interfaces)
	r.backing = s.native(d.Backing)
	inherits := len(s.f.inherits)
	if d.Kind == symbols.Trait {
		r.docFlags = s.attributeFlags(d.Attrs)
	}
	r.allows = s.attributeCapabilities(d.Attrs)
	doc, hasDoc := s.statementDoc(&s.classDoc, d.Doc)
	if hasDoc {
		r.docFlags |= docFlags(doc)
		if allows := capabilities(doc, s.src); allows != 0 {
			r.allows = allows
		}
		r.templating = templating(doc)
		s.scope.flags |= positional(doc)
		r.templates = s.templates(doc, templateOwner{class: name}, &s.scope.templates)
		r.aliases = s.aliases(doc)
		for _, k := range inheritKinds {
			s.inherit(doc, k)
		}
		s.sealed(doc)
		r.mixins = s.typeTags(doc, phpdoc.TagMixin)
	}
	r.traits, r.adaptations = s.traitUses(d.Members)
	r.attributes = s.attributes(d.Attrs)
	r.inherits = s.since(inherits, len(s.f.inherits))
	first := len(s.f.members)
	s.scope.members = d.Members
	s.chainedBy, s.chainedCalls = s.chainedBy[:0], s.chainedCalls[:0]
	for _, m := range d.Members.All() {
		s.member(m)
	}
	s.returnsThisThrough(s.f.members[first:], first, r.flags&symbols.Final != 0 || d.Kind == symbols.Enum)
	if hasDoc {
		s.pseudoMembers(doc)
	}
	r.members = s.since(first, len(s.f.members))
	s.f.classes = append(s.f.classes, r)
	s.clearScope()
}

func (s *scanner) traitUses(members ast.Nodes[ast.Member]) (list, list) {
	first := len(s.f.names)
	for _, m := range members.All() {
		if use, ok := ast.As[ast.TraitUse](m); ok {
			for _, n := range use.Traits().All() {
				s.f.names = append(s.f.names, s.intern(names.NameOf(s.names, n, s.src)))
			}
			if doc, ok := s.statementDoc(&s.paramDoc, use.Doc()); ok {
				s.inherit(doc, useTag)
			}
		}
	}
	traits := s.since(first, len(s.f.names))
	firstAdaptation := len(s.f.adaptations)
	for _, m := range members.All() {
		use, ok := ast.As[ast.TraitUse](m)
		if !ok {
			continue
		}
		for _, a := range use.Adaptations().All() {
			r := adaptationRecord{method: s.intern(a.Method().Span().Text(s.src)), insteadOf: s.nameList(a.InsteadOf())}
			if !a.Trait().IsNil() {
				r.trait = s.intern(names.NameOf(s.names, a.Trait(), s.src))
			}
			if !a.Alias().IsNil() {
				r.alias = s.intern(a.Alias().Span().Text(s.src))
			}
			if mod := a.Modifier(); !mod.IsNil() {
				r.visibility, r.changes = symbols.VisibilityOf(mod.Token())
				r.final = mod.Token() == token.Final
			}
			s.f.adaptations = append(s.f.adaptations, r)
		}
	}
	return traits, s.since(firstAdaptation, len(s.f.adaptations))
}

func (s *scanner) member(m ast.Member) {
	switch m.Kind() {
	case ast.KindMethod:
		s.method(ast.Narrow[ast.Method](m))
	case ast.KindProperty:
		s.property(ast.Narrow[ast.Property](m))
	case ast.KindClassConst:
		s.classConst(ast.Narrow[ast.ClassConst](m))
	case ast.KindEnumCase:
		c := ast.Narrow[ast.EnumCase](m)
		r := memberRecord{
			kind: symbols.Case, name: s.intern(c.Name().Span().Text(s.src)), span: c.Span(), nameSpan: c.Name().Span(), value: s.value(c.Value()),
			attributes: s.attributes(c.Attrs()), docFlags: s.attributeFlags(c.Attrs()),
		}
		if doc, ok := s.statementDoc(&s.doc, c.Doc()); ok {
			r.docFlags |= docFlags(doc)
		}
		s.f.members = append(s.f.members, r)
	}
}

var argumentReaders = [...]string{token.TextFuncGetArgs, token.TextFuncGetArg, token.TextFuncNumArgs}

func readsArguments(function string) bool {
	for _, reader := range argumentReaders {
		if strings.EqualFold(function, reader) {
			return true
		}
	}
	return false
}

func (s *scanner) holdsThis(id ast.NodeID) bool {
	for _, held := range slices.Backward(s.heldThis) {
		if held == id {
			return true
		}
	}
	return false
}

func (s *scanner) body(body ast.Block) (bodyRecord, BodyFlags, StatedFlags) {
	var flags BodyFlags
	var stated StatedFlags
	s.written, s.beneath, s.called, s.lambdaWrites, s.lambdaCalled, s.parentCalled, s.lent = s.written[:0], s.beneath[:0], s.called[:0], s.lambdaWrites[:0], s.lambdaCalled[:0], s.parentCalled[:0], s.lent[:0]
	addText := func(to []text, t text) []text {
		if slices.Contains(to, t) {
			return to
		}
		return append(to, t)
	}
	add := func(to []text, name string) []text { return addText(to, s.intern(name)) }
	write := func(target ast.Expr) {
		state := StateOf(target, token.TextThis, s.src)
		flags |= state.Written
		switch {
		case state.Written != WritesThis:
		case state.Beneath:
			s.beneath = add(s.beneath, state.Property)
		default:
			s.written = add(s.written, state.Property)
		}
	}
	lambdaWrite := func(target ast.Expr) {
		name, written := OwnState(target, s.src)
		flags |= written & WritesUnnamed
		if written == WritesThis {
			s.lambdaWrites = add(s.lambdaWrites, name)
		}
	}
	lend := func(e ast.Expr) {
		name, written := LentState(e, s.src)
		flags |= written & WritesUnnamed
		if written == WritesThis {
			s.lent = add(s.lent, name)
		}
	}
	s.heldThis, s.inner = s.heldThis[:0], innerCall{}
	src := s.source()
	holdThis := func(e ast.Expr, use ThisUse) {
		s.heldThis = append(s.heldThis, e.ID())
		if use == ThisLetOut {
			flags |= LetsThisOut | HandsThisOut | WritesUnnamed
		}
	}
	var returned ast.Expr
	returnsThis, returnsOther, givesThis := false, false, false
	s.chained = s.chained[:0]
	scanThis := func(n ast.Node) {
		ThisOperands(n, src, holdThis)
		if !IsThis(ast.Narrow[ast.Expr](n), s.src) || s.holdsThis(n.ID()) {
			return
		}
		flags |= WritesThis | LetsThisOut
		if !returned.IsNil() && n.ID() == returned.ID() {
			givesThis = true
			return
		}
		flags |= HandsThisOut | writesUnnamed
	}
	if !body.IsNil() {
		onlyReads, thrown := true, uint32(0)
		ast.WalkOwnCode(body.Node(), func(n ast.Node) bool {
			switch end := n.Span().End; {
			case !changesState(n, s.src):
			case end <= thrown:
				flags |= WritesToThrow
			default:
				onlyReads = false
			}
			if asksValue(n, s.src) {
				flags |= AsksValues
			}
			scanThis(n)
			if runsUnnamed(n) {
				flags |= writesUnnamed
			}
			lentBy(n, lend)
			flags |= lentToCall(n, s.src)
			switch n.Kind() {
			case ast.KindClosure, ast.KindArrowFunction:
				ast.WalkOwnCode(n, func(c ast.Node) bool {
					if c.Kind() == ast.KindFunctionDecl {
						return false
					}
					scanThis(c)
					if runsUnnamed(c) {
						flags |= WritesUnnamed
					}
					lentBy(c, lend)
					flags |= lentToCall(c, s.src)
					WriteTargets(c, lambdaWrite)
					if name, called, ok := s.memberCall(c); ok {
						if name != token.TextNone {
							s.lambdaCalled = add(s.lambdaCalled, name)
						}
						flags |= called & (WritesUnnamed | CallsNamedClass)
					}
					return true
				})
				return false
			case ast.KindFunctionDecl:
				return false
			case ast.KindReturn:
				returned = ast.Narrow[ast.Return](n).Value()
				this := IsThis(returned, s.src) || s.chainedOnThis(returned)
				returnsThis, returnsOther = returnsThis || this, returnsOther || !this
			case ast.KindYield, ast.KindYieldFrom:
				returnsOther = true
			case ast.KindCall:
				flags |= RunsOutside
				if fetch, ok := ast.As[ast.ConstFetch](ast.Narrow[ast.Call](n).Callee()); ok && readsArguments(fetch.Name().Span().Text(s.src)) {
					stated |= ReadsArguments
				}
			case ast.KindNew:
				flags |= RunsOutside
			case ast.KindThrow:
				flags |= Throws
				thrown = max(thrown, n.Span().End)
			case ast.KindTry:
				flags |= Catches
			}
			if name, called, ok := s.memberCall(n); ok {
				if name != token.TextNone {
					s.called = add(s.called, name)
				}
				flags |= called
			}
			if name, ok := s.parentCall(n); ok {
				s.parentCalled = add(s.parentCalled, name)
			}
			WriteTargets(n, write)
			return true
		})
		if onlyReads {
			flags |= OnlyReads
		}
		if givesThis && flags&HandsThisOut != 0 {
			flags |= WritesAnyProperty
		}
	}
	switch {
	case !returnsThis || returnsOther:
		s.chained = s.chained[:0]
	case len(s.chained) == 0:
		flags |= ReturnsThis
	}
	kept := func(names []text) list {
		first := len(s.f.bodyNames)
		for _, name := range names {
			s.f.bodyNames = append(s.f.bodyNames, bodyName(name))
		}
		return s.since(first, len(s.f.bodyNames))
	}
	replaced := len(s.written)
	for _, property := range s.beneath {
		s.written = addText(s.written, property)
	}
	writes := kept(s.written)
	return bodyRecord{writes: writes, replaces: s.since(int(writes.first), int(writes.first)+replaced), calls: kept(s.called), lambdaWrites: kept(s.lambdaWrites), lambdaCalls: kept(s.lambdaCalled), parentCalls: kept(s.parentCalled), lent: kept(s.lent)}, flags, stated
}

func (s *scanner) returnsProperty(body ast.Block) bool {
	if body.IsNil() || body.Stmts().Len() != 1 {
		return false
	}
	returned, ok := ast.As[ast.Return](body.Stmts().At(0))
	if !ok {
		return false
	}
	fetch, ok := ast.As[ast.PropertyFetch](returned.Value())
	return ok && IsThis(fetch.Object(), s.src) && fetch.Name().Kind() == ast.KindIdentifierExpr
}

func (s *scanner) alwaysCallsThis(body ast.Block) bool {
	if body.IsNil() {
		return false
	}
	found := false
	for _, statement := range body.Stmts().All() {
		if statement.Kind() != ast.KindExprStmt {
			continue
		}
		ast.WalkOwnCode(statement.Node(), func(n ast.Node) bool {
			call, ok := ast.As[ast.MethodCall](n)
			found = found || ok && IsThis(call.Object(), s.src)
			return !found
		})
	}
	return found
}

func (s *scanner) keepBody(b bodyRecord) bodyPlace {
	if b == noBody {
		return 0
	}
	s.f.bodies = append(s.f.bodies, b)
	return bodyPlace(len(s.f.bodies))
}

type chainedReturn struct {
	member      int
	calls       list
	settled     bool
	returnsThis bool
}

func (s *scanner) chainedOnThis(e ast.Expr) bool {
	for {
		if call, ok := ast.As[ast.StaticCall](e); ok {
			name, flags := s.ownStaticCall(call)
			s.chained = append(s.chained, name)
			return flags == 0
		}
		call, ok := ast.As[ast.MethodCall](e)
		if !ok || call.Nullsafe() {
			return false
		}
		name, ok := ast.As[ast.IdentifierExpr](call.Name())
		if !ok {
			return false
		}
		s.chained = append(s.chained, name.Span().Text(s.src))
		if IsThis(call.Object(), s.src) {
			return true
		}
		e = call.Object()
	}
}

type chainedMethods struct {
	*scanner
	members []memberRecord
	first   int
	final   bool
}

func (s *scanner) returnsThisThrough(members []memberRecord, first int, final bool) {
	if len(s.chainedBy) == 0 {
		return
	}
	methods := chainedMethods{scanner: s, members: members, first: first, final: final}
	methods.index()
	for i := range s.chainedBy {
		methods.settle(i)
	}
	for _, c := range s.chainedBy {
		if c.returnsThis {
			continue
		}
		start := len(s.f.bodyNames)
		for _, name := range cut(s.chainedCalls, c.calls) {
			s.f.bodyNames = append(s.f.bodyNames, bodyName(s.intern(name)))
		}
		m, chained := &members[c.member-first], s.since(start, len(s.f.bodyNames))
		if m.body == 0 {
			m.body = s.keepBody(bodyRecord{chained: chained})
			continue
		}
		s.f.bodies[m.body-1].chained = chained
	}
}

func (m chainedMethods) index() {
	clear(m.methods)
	for i, r := range slices.Backward(m.members) {
		if r.kind == symbols.Method {
			m.methods[m.hash(m.nameOf(r))] = i
		}
	}
}

func (s *scanner) hash(name string) uint64 { return maphash.Bytes(s.seed, s.lowered(name)) }

func (s *scanner) nameOf(r memberRecord) string { return packed.Text(s.bytes(r.name)) }

func (m chainedMethods) named(name string) (int, bool) {
	i, ok := m.methods[m.hash(name)]
	if !ok || strings.EqualFold(m.nameOf(m.members[i]), name) {
		return i, ok
	}
	i = slices.IndexFunc(m.members, func(r memberRecord) bool {
		return r.kind == symbols.Method && strings.EqualFold(m.nameOf(r), name)
	})
	return i, i >= 0
}

// settle finds out whether the method returns $this. One that comes back to
// itself does not.
func (m chainedMethods) settle(chained int) {
	c := &m.chainedBy[chained]
	if c.settled {
		return
	}
	c.settled = true
	for _, name := range cut(m.chainedCalls, c.calls) {
		if !m.returnsThis(name) {
			return
		}
	}
	c.returnsThis = true
	method := &m.members[c.member-m.first]
	method.bodyFlags |= ReturnsThis
	if method.body > 0 {
		m.ownChained(m.f.bodies[method.body-1].handed)
	}
}

func (m chainedMethods) returnsThis(name string) bool {
	i, ok := m.named(name)
	if !ok {
		return false
	}
	method := &m.members[i]
	if method.flags&symbols.Static != 0 || !m.final && method.flags&symbols.Final == 0 && method.visibility != symbols.Private {
		return false
	}
	if chained, ok := slices.BinarySearchFunc(m.chainedBy, i+m.first, func(c chainedReturn, member int) int { return c.member - member }); ok {
		m.settle(chained)
	}
	return method.bodyFlags&ReturnsThis != 0
}

// OnlyReadsIn tells whether code changes nothing outside of itself and calls nothing.
func OnlyReadsIn(body ast.Node, src string) bool {
	return OnlyReadsBeside(body, src, func(ast.Node) bool { return false })
}

// OnlyReadsBeside is OnlyReadsIn for code that may do more where harmless tells that it
// changes nothing.
func OnlyReadsBeside(body ast.Node, src string, harmless func(ast.Node) bool) bool {
	reads := !body.IsNil()
	ast.WalkOwnCode(body, func(n ast.Node) bool {
		reads = reads && (harmless(n) || !changesState(n, src) && n.Kind() != ast.KindMethodCall)
		return reads
	})
	return reads
}

func changesState(n ast.Node, src string) bool {
	switch n.Kind() {
	case ast.KindCall, ast.KindNew, ast.KindClone, ast.KindInclude, ast.KindEval, ast.KindYield, ast.KindYieldFrom,
		ast.KindForeach, ast.KindGlobal, ast.KindStatic, ast.KindStaticCall:
		return true
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		_, named := ast.As[ast.IdentifierExpr](call.Name())
		return !named || !IsThis(call.Object(), src)
	case ast.KindAssign:
		if ast.Narrow[ast.Assign](n).ByRef() {
			return true
		}
	case ast.KindArrayItem:
		if ast.Narrow[ast.ArrayItem](n).ByRef() {
			return true
		}
	}
	changed := false
	WriteTargets(n, func(target ast.Expr) { changed = changed || target.Kind() != ast.KindVariable })
	return changed
}

// AsksValuesIn tells whether code does something to a value that makes PHP call a method if
// the value is an object.
func AsksValuesIn(body ast.Node, src string) bool {
	asks := false
	ast.WalkOwnCode(body, func(n ast.Node) bool {
		asks = asks || asksValue(n, src)
		return !asks
	})
	return asks
}

// asksValue tells whether code compares, writes out, looks into or converts a value.
func asksValue(n ast.Node, src string) bool {
	switch n.Kind() {
	case ast.KindEcho, ast.KindPrint, ast.KindInterpolatedString, ast.KindSwitch, ast.KindList:
		return true
	case ast.KindArrayDimFetch:
		switch ast.Narrow[ast.ArrayDimFetch](n).Array().Kind() {
		case ast.KindClassConstFetch, ast.KindConstFetch, ast.KindArray:
			return false
		}
		return true
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](n)
		return !IsThis(fetch.Object(), src) || fetch.Name().Kind() != ast.KindIdentifierExpr
	case ast.KindCast:
		return ast.Narrow[ast.Cast](n).Token() == token.StringCast
	case ast.KindBinary:
		return AsksOperands(ast.Narrow[ast.Binary](n).Op())
	case ast.KindAssign:
		assign := ast.Narrow[ast.Assign](n)
		return assign.Op() == token.ConcatEqual || Destructured(assign.Target()).Len() > 0
	}
	return false
}

// AsksOperands tells whether an operator calls a method of an operand that is an object, as
// those of arithmetic do not: they throw.
func AsksOperands(op token.Kind) bool {
	switch op {
	case token.Dot, token.IsEqual, token.IsNotEqual, token.LessThan, token.IsSmallerOrEqual, token.GreaterThan, token.IsGreaterOrEqual, token.Spaceship:
		return true
	}
	return false
}

func namesString(t ast.Type, src string) bool {
	names := false
	if !t.IsNil() {
		ast.Walk(t.Node(), func(n ast.Node) bool {
			names = names || n.Kind() == ast.KindNamedType && strings.EqualFold(n.Span().Text(src), token.TextString)
			return !names
		})
	}
	return names
}

// convertsResult tells whether PHP makes a string of an object that is returned, as it does
// where the file does not declare strict types.
func (s *scanner) convertsResult(returns ast.Type) BodyFlags {
	if s.f.strictTypes || !namesString(returns, s.src) {
		return 0
	}
	return AsksValues
}

// WriteTargets gives each expression that a node writes to by itself, as the target of an
// assignment.
func WriteTargets(n ast.Node, write func(ast.Expr)) {
	switch n.Kind() {
	case ast.KindAssign:
		if assign := ast.Narrow[ast.Assign](n); AssignTargets(assign.Target(), write) || assign.ByRef() {
			write(assign.Value())
		}
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			write(item.Value())
		}
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		if !loop.Key().IsNil() {
			write(loop.Key())
		}
		if AssignTargets(loop.Value(), write) || loop.ByRef() {
			write(loop.Subject())
		}
	case ast.KindPostfix:
		write(ast.Narrow[ast.Postfix](n).Operand())
	case ast.KindUnary:
		if u := ast.Narrow[ast.Unary](n); u.Op() == token.Increment || u.Op() == token.Decrement {
			write(u.Operand())
		}
	case ast.KindUnset:
		for _, v := range ast.Narrow[ast.Unset](n).Vars().All() {
			write(v)
		}
	}
}

// AssignTargets gives each part of what is assigned to and tells whether any takes
// a reference to a part of the value.
func AssignTargets(target ast.Expr, write func(ast.Expr)) bool {
	items := Destructured(target)
	if items.Len() == 0 {
		write(target)
		return false
	}
	refers := false
	for _, item := range items.All() {
		if !item.IsNil() {
			refers = AssignTargets(item.Value(), write) || item.ByRef() || refers
		}
	}
	return refers
}

// Destructured gives the items of a target that takes an array apart, and none for another.
func Destructured(target ast.Expr) ast.Nodes[ast.ArrayItem] {
	switch target.Kind() {
	case ast.KindList:
		return ast.Narrow[ast.List](target).Items()
	case ast.KindArray:
		return ast.Narrow[ast.Array](target).Items()
	}
	return ast.Nodes[ast.ArrayItem]{}
}

func (s *scanner) memberCall(n ast.Node) (name string, flags BodyFlags, ok bool) {
	switch n.Kind() {
	case ast.KindMethodCall:
		name, flags = s.ownCall(ast.Narrow[ast.MethodCall](n))
	case ast.KindStaticCall:
		name, flags = s.ownStaticCall(ast.Narrow[ast.StaticCall](n))
	default:
		return token.TextNone, 0, false
	}
	return name, flags, true
}

func (s *scanner) parentCall(n ast.Node) (string, bool) {
	call, ok := ast.As[ast.StaticCall](n)
	if !ok || call.Class().Kind() != ast.KindConstFetch {
		return token.TextNone, false
	}
	if _, self := SelfNamed(call.Class(), s.source()); self || !ParentNamed(call.Class(), s.source()) {
		return token.TextNone, false
	}
	if ClassKeyword(call.Class(), s.src) && !strings.EqualFold(call.Class().Span().Text(s.src), token.TextParent) {
		return token.TextNone, false
	}
	name, ok := ast.As[ast.IdentifierExpr](call.Name())
	if !ok {
		return token.TextNone, false
	}
	return name.Span().Text(s.src), true
}

func (s *scanner) ownCall(call ast.MethodCall) (string, BodyFlags) {
	name, named := ast.As[ast.IdentifierExpr](call.Name())
	own := !call.Nullsafe() && IsThis(call.Object(), s.src)
	switch {
	case own && !named:
		return token.TextNone, writesUnnamed
	case own:
		return name.Span().Text(s.src), 0
	case !named:
		return token.TextNone, RunsOutside
	}
	rooted := s.inner.rooted
	if call.ID() != s.inner.id {
		s.links, rooted = s.thisChain(call.Object(), s.links[:0])
	}
	s.inner = innerCall{id: call.Object().ID(), rooted: rooted}
	if rooted {
		return name.Span().Text(s.src), RunsOutside
	}
	return token.TextNone, RunsOutside
}

// innerCall is the call that the last one was made on, which is visited next
// and starts from $this when the last one does.
type innerCall struct {
	id     ast.NodeID
	rooted bool
}

func (s *scanner) thisChain(e ast.Expr, links []ast.Expr) ([]ast.Expr, bool) {
	for {
		if IsThis(e, s.src) {
			return links, true
		}
		if call, ok := ast.As[ast.StaticCall](e); ok {
			_, flags := s.ownStaticCall(call)
			return append(links, e), flags == 0
		}
		call, ok := ast.As[ast.MethodCall](e)
		if !ok {
			return links, false
		}
		links = append(links, e)
		e = call.Object()
	}
}

func (s *scanner) ownStaticCall(call ast.StaticCall) (string, BodyFlags) {
	name, ok := ast.As[ast.IdentifierExpr](call.Name())
	switch _, self := SelfNamed(call.Class(), s.source()); {
	case !ok:
		return token.TextNone, writesUnnamed
	case self, IsThis(call.Class(), s.src):
		return name.Span().Text(s.src), 0
	case call.Class().Kind() != ast.KindConstFetch:
		return token.TextNone, writesUnnamed
	case ParentNamed(call.Class(), s.source()):
		return token.TextNone, RunsOutside | WritesUnnamed
	}
	return token.TextNone, RunsOutside | CallsNamedClass
}

func runsUnnamed(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindClosure:
		return ast.Narrow[ast.Closure](n).ByRef()
	case ast.KindArrowFunction:
		return ast.Narrow[ast.ArrowFunction](n).ByRef()
	case ast.KindInclude, ast.KindEval:
		return true
	}
	return false
}

func lentToCall(n ast.Node, src string) BodyFlags {
	var args ast.ArgList
	switch n.Kind() {
	case ast.KindMethodCall, ast.KindStaticCall:
		args = calledWith(ast.Narrow[ast.Expr](n))
	case ast.KindNew:
		args = ConstructorArgs(ast.Narrow[ast.New](n))
	default:
		return 0
	}
	for _, arg := range args.Args().All() {
		if _, written := LentState(arg.Value(), src); written != 0 {
			return LendsToCalls
		}
	}
	return 0
}

func lentBy(n ast.Node, lend func(ast.Expr)) {
	call, ok := ast.As[ast.Call](n)
	if !ok {
		return
	}
	for _, arg := range call.Args().Args().All() {
		lend(arg.Value())
	}
}

func LentState(arg ast.Expr, src string) (string, BodyFlags) {
	if arg.Kind() != ast.KindPropertyFetch && arg.Kind() != ast.KindArrayDimFetch {
		return noProperty, 0
	}
	return OwnState(arg, src)
}

func OwnState(target ast.Expr, src string) (string, BodyFlags) {
	state := StateOf(target, token.TextThis, src)
	return state.Property, state.Written
}

// StateWrite is a write to a property of an object, or to what is Beneath it.
type StateWrite struct {
	Property string
	Written  BodyFlags
	Beneath  bool
}

func StateOf(target ast.Expr, variable, src string) StateWrite {
	beneath := false
	for {
		switch target.Kind() {
		case ast.KindPropertyFetch:
			fetch := ast.Narrow[ast.PropertyFetch](target)
			v, ok := ast.As[ast.Variable](fetch.Object())
			if !ok {
				target, beneath = fetch.Object(), true
				continue
			}
			if ast.VariableName(src, v) != variable {
				return StateWrite{}
			}
			if name, ok := ast.As[ast.IdentifierExpr](fetch.Name()); ok {
				return StateWrite{Property: name.Span().Text(src), Written: WritesThis, Beneath: beneath}
			}
			return StateWrite{Written: WritesThis | writesUnnamed}
		case ast.KindArrayDimFetch:
			target = ast.Narrow[ast.ArrayDimFetch](target).Array()
		case ast.KindStaticPropertyFetch, ast.KindArray, ast.KindList:
			return StateWrite{Written: WritesThis | writesUnnamed}
		default:
			return StateWrite{}
		}
	}
}

type signature struct {
	name    ast.Identifier
	owner   templateOwner
	doc     ast.Span
	attrs   ast.Nodes[ast.AttributeGroup]
	params  ast.Nodes[ast.Param]
	returns ast.Type
	byRef   bool
}

func (s *scanner) callable(sig signature) memberRecord {
	r := memberRecord{
		kind: symbols.Method, name: s.intern(sig.name.Span().Text(s.src)), nameSpan: sig.name.Span(), flags: s.scope.flags & symbols.Positional,
	}
	if sig.byRef {
		r.flags |= symbols.ByRef
	}
	s.scope.fnTemplates, s.scope.fnAliases = s.scope.fnTemplates[:0], s.scope.fnAliases[:0]
	defer func() { s.scope.fnAliases = s.scope.fnAliases[:0] }()
	doc, hasDoc := s.statementDoc(&s.doc, sig.doc)
	var d signatureRecord
	if hasDoc {
		s.functionAliases(doc, sig.name.Span().Start)
		d.templates = s.templates(doc, sig.owner, &s.scope.fnTemplates)
	}
	r.params = s.params(sig.params, doc, hasDoc)
	r.native = s.native(sig.returns)
	r.docFlags = s.attributeFlags(sig.attrs)
	r.attributes = s.attributes(sig.attrs)
	if !hasDoc {
		return r
	}
	var flags DocFlags
	flags, d.throws, d.asserts = docFlags(doc), s.typeTags(doc, phpdoc.TagThrows), s.assertions(doc)
	r.docFlags |= flags | Commented
	r.flags |= positional(doc)
	for range doc.TagsOf(phpdoc.TagWeaklyPure) {
		r.stated |= WeaklyPure
	}
	for range doc.TagsOf(phpdoc.TagWritesThis) {
		r.stated |= StatesWritingThis
	}
	if t, ok := BestTag(doc, phpdoc.TagReturn, s.src, AnyName); ok {
		r.docType = s.docType(t.Type)
	}
	for t := range doc.TagsMatchingGlobals(phpdoc.TagReturn) {
		d.globalReturn = s.docType(t.Type)
	}
	if t, ok := BestTag(doc, phpdoc.TagSelfOut, s.src, AnyName); ok {
		d.selfOut = s.docType(t.Type)
	}
	if t, ok := BestTag(doc, phpdoc.TagIfThisIs, s.src, AnyName); ok {
		d.ifThisIs = s.docType(t.Type)
	}
	d.allows = memberCapabilities(doc, s.src)
	r.signature = s.signed(d)
	return r
}

func (s *scanner) method(m ast.Method) {
	name := m.Name().Span().Text(s.src)
	r := s.callable(signature{
		name: m.Name(), owner: templateOwner{class: s.scope.self, member: name}, doc: m.Doc(), attrs: m.Attrs(),
		params: m.Params(), returns: m.ReturnType(), byRef: m.ByRef(),
	})
	r.span = m.Span()
	body, bodyFlags, stated := s.body(m.Body())
	body.handed = s.handed(m, bodyFlags)
	bodyFlags |= s.convertsResult(m.ReturnType())
	s.keptReferences(m.Params(), s.f.params[r.params.first:], m.Body())
	s.calledParams(m.Params(), s.f.params[r.params.first:], m.Body(), stated)
	if m.Params().Len() == 0 && s.returnsProperty(m.Body()) {
		bodyFlags |= ReturnsProperty
	}
	if strings.EqualFold(name, token.TextConstructor) && s.alwaysCallsThis(m.Body()) {
		bodyFlags |= AlwaysCallsThis
	}
	r.body, r.bodyFlags, r.stated = s.keepBody(body), bodyFlags, r.stated|stated
	if len(s.chained) > 0 {
		s.chainedBy = append(s.chainedBy, chainedReturn{member: len(s.f.members), calls: s.since(len(s.chainedCalls), len(s.chainedCalls)+len(s.chained))})
		s.chainedCalls, s.chained = append(s.chainedCalls, s.chained...), s.chained[:0]
	}
	if magic, ok := magicReturns[string(s.lowered(name))]; ok && (r.native == 0 || !strings.EqualFold(name, token.TextDebugInfo)) {
		r.native = magic(s.arena).ID()
	}
	var flags symbols.Flags
	r.visibility, r.setVisibility, flags = symbols.Modifiers(m.Modifiers())
	r.flags |= flags
	s.f.members = append(s.f.members, r)
	s.scope.fnTemplates = s.scope.fnTemplates[:0]
	if !strings.EqualFold(name, token.TextConstructor) {
		return
	}
	for i, p := range m.Params().All() {
		if p.Modifiers().Len() > 0 {
			s.promoted(p, &s.f.params[r.params.first+uint32(i)])
		}
	}
}

func (s *scanner) promoted(p ast.Param, param *paramRecord) {
	vis, set, flags := symbols.PropertyModifiers(p.Modifiers(), s.scope.flags)
	r := memberRecord{
		kind: symbols.Property, name: param.name, span: p.Span(), nameSpan: p.Var().Span(),
		native: param.native, docType: param.docType, value: param.def,
		visibility: vis, setVisibility: set, flags: flags | symbols.Promoted, stated: s.hooks(p.Hooks()),
		attributes: s.attributes(p.Attrs()), signature: s.hookThrows(p.Hooks()),
	}
	if p.Hooks().Len() > 0 {
		r.params, r.flags = s.setHookParam(p.Hooks()), r.flags|s.hookedAccess(p.Hooks(), ast.VariableName(s.src, p.Var()))
	}
	if doc, ok := s.parse(&s.paramDoc, p.Doc()); ok {
		r.docFlags = docFlags(doc)
		if t, ok := BestTag(doc, phpdoc.TagVar, s.src, AnyName); ok {
			r.docType = s.docType(t.Type)
			param.docType, param.docFlags = r.docType, param.docFlags|TypedByProperty
		}
	}
	s.f.members = append(s.f.members, r)
}

func (s *scanner) function(f ast.FunctionDecl) {
	if f.Name().IsNil() {
		return
	}
	name := names.NameOf(s.names, f.Name(), s.src)
	r := s.callable(signature{name: f.Name(), owner: templateOwner{member: name}, doc: f.Doc(), attrs: f.Attrs(), params: f.Params(), returns: f.ReturnType(), byRef: f.ByRef()})
	r.name, r.span = s.intern(name), f.Span()
	body, flags, stated := s.body(f.Body())
	flags |= s.convertsResult(f.ReturnType())
	s.keptReferences(f.Params(), s.f.params[r.params.first:], f.Body())
	s.calledParams(f.Params(), s.f.params[r.params.first:], f.Body(), stated)
	r.body, r.bodyFlags, r.stated = s.keepBody(body), flags, r.stated|stated
	s.f.functions = append(s.f.functions, r)
	s.scope.fnTemplates = s.scope.fnTemplates[:0]
}

func (s *scanner) params(ps ast.Nodes[ast.Param], doc *phpdoc.Doc, hasDoc bool) list {
	first := len(s.f.params)
	for _, p := range ps.All() {
		name := ast.VariableName(s.src, p.Var())
		_, _, flags := symbols.Modifiers(p.Modifiers())
		r := paramRecord{name: s.intern(name), span: p.Span(), native: ParamNative(s.arena, s.arena.Type(s.native(p.Type())), p.Default(), s.src).ID(), def: s.value(p.Default())}
		if p.Modifiers().Len() > 0 {
			flags |= symbols.Promoted
		}
		if p.ByRef() {
			flags |= symbols.ByRef
		}
		if p.Variadic() {
			flags |= symbols.Variadic | symbols.Optional
		}
		if !p.Default().IsNil() {
			flags |= symbols.Optional
		}
		r.flags = flags &^ (symbols.Readonly | symbols.Final)
		if hasDoc {
			if t, ok := BestTag(doc, phpdoc.TagParam, s.src, name); ok {
				r.docType = s.docType(t.Type)
			}
			if t, ok := BestTag(doc, phpdoc.TagParamOut, s.src, name); ok {
				r.out = s.docType(t.Type)
			}
			if t, ok := BestTag(doc, phpdoc.TagParamClosureThis, s.src, name); ok {
				r.closureThis = s.docType(t.Type)
			}
			r.docFlags = s.paramDocFlags(doc, name)
		}
		s.f.params = append(s.f.params, r)
	}
	return s.since(first, len(s.f.params))
}

func (s *scanner) property(p ast.Property) {
	vis, set, flags := symbols.PropertyModifiers(p.Modifiers(), s.scope.flags)
	native := s.native(p.Type())
	var docType types.ID
	var docs DocFlags
	if doc, ok := s.statementDoc(&s.doc, p.Doc()); ok {
		docs = docFlags(doc)
		if t, ok := BestTag(doc, phpdoc.TagVar, s.src, AnyName); ok {
			docType = s.docType(t.Type)
		}
	}
	hooks, attributes := s.hooks(p.Hooks()), s.attributes(p.Attrs())
	setParam, throws := s.setHookParam(p.Hooks()), s.hookThrows(p.Hooks())
	for _, item := range p.Items().All() {
		name := ast.VariableName(s.src, item.Var())
		s.f.members = append(s.f.members, memberRecord{
			kind: symbols.Property, name: s.intern(name),
			span: p.Span(), nameSpan: item.Var().Span(), native: native, docType: docType, value: s.value(item.Default()),
			visibility: vis, setVisibility: set, flags: flags | s.hookedAccess(p.Hooks(), name), docFlags: docs, stated: hooks, attributes: attributes, params: setParam, signature: throws,
		})
	}
}

func (s *scanner) setHookParam(hooks ast.Nodes[ast.PropertyHook]) list {
	for _, h := range hooks.All() {
		if IsHook(h, token.TextHookSet, s.src) {
			doc, ok := s.parse(&s.paramDoc, h.Doc())
			return s.params(h.Params(), doc, ok)
		}
	}
	return list{}
}

func (s *scanner) hookedAccess(hooks ast.Nodes[ast.PropertyHook], property string) symbols.Flags {
	if hooks.Len() == 0 {
		return 0
	}
	access := symbols.Unreadable | symbols.Unwritable
	for _, h := range hooks.All() {
		set := IsHook(h, token.TextHookSet, s.src)
		if set {
			access &^= symbols.Unwritable
		} else {
			access &^= symbols.Unreadable
		}
		body := h.Body()
		if body.IsNil() {
			continue
		}
		if set && body.Kind() != ast.KindBlock {
			return 0
		}
		backed := false
		ast.Walk(body, func(n ast.Node) bool {
			_, found := BackingFetch(n, property, s.src)
			backed = backed || found
			return !backed
		})
		if backed {
			return 0
		}
	}
	return access
}

func (s *scanner) hooks(hooks ast.Nodes[ast.PropertyHook]) StatedFlags {
	var flags StatedFlags
	if hooks.Len() > 0 {
		flags |= HookedProperty
	}
	for _, h := range hooks.All() {
		get := IsHook(h, token.TextHookGet, s.src)
		flags |= s.hookFlags(h, get)
		if doc, ok := s.parse(&s.paramDoc, h.Doc()); ok && get && docFlags(doc)&Impure != 0 {
			flags |= ImpureGetHook
		}
	}
	return flags
}

func (s *scanner) hookThrows(hooks ast.Nodes[ast.PropertyHook]) uint32 {
	if hooks.Len() == 0 {
		return 0
	}
	first := len(s.f.ids)
	declared := func(name string) {
		for _, h := range hooks.All() {
			if doc, ok := s.parse(&s.paramDoc, h.Doc()); ok && IsHook(h, name, s.src) {
				s.typeTags(doc, phpdoc.TagThrows)
			}
		}
	}
	declared(token.TextHookGet)
	byGetter := len(s.f.ids) - first
	declared(token.TextHookSet)
	return s.signed(signatureRecord{throws: s.since(first, len(s.f.ids)), throwsOfGetter: uint16(byGetter)})
}

func (s *scanner) signed(d signatureRecord) uint32 {
	if d == (signatureRecord{}) {
		return 0
	}
	s.f.signatures = append(s.f.signatures, d)
	return uint32(len(s.f.signatures))
}

func (s *scanner) hookFlags(h ast.PropertyHook, get bool) StatedFlags {
	flags, final, abstract := SetHook, FinalSetHook, AbstractSetHook
	if get {
		flags, final, abstract = GetHook, FinalGetHook, AbstractGetHook
	}
	if h.Body().IsNil() {
		flags |= abstract
	}
	if get && h.ByRef() {
		flags |= RefGetHook
	}
	if _, _, modifiers := symbols.Modifiers(h.Modifiers()); modifiers&symbols.Final != 0 {
		flags |= final
	}
	return flags
}

func (s *scanner) classConst(c ast.ClassConst) {
	vis, set, flags := symbols.Modifiers(c.Modifiers())
	native := s.native(c.Type())
	var docType types.ID
	docs := s.attributeFlags(c.Attrs())
	if doc, ok := s.statementDoc(&s.doc, c.Doc()); ok {
		docs |= docFlags(doc)
		if t, ok := BestTag(doc, phpdoc.TagVar, s.src, AnyName); ok {
			docType = s.docType(t.Type)
		}
	}
	attributes := s.attributes(c.Attrs())
	for _, item := range c.Items().All() {
		s.f.members = append(s.f.members, memberRecord{
			kind: symbols.Constant, name: s.intern(item.Name().Span().Text(s.src)), span: c.Span(), nameSpan: item.Name().Span(),
			native: native, docType: docType, value: s.value(item.Value()), visibility: vis, setVisibility: set, flags: flags, docFlags: docs,
			attributes: attributes,
		})
	}
}

func (s *scanner) constants(c ast.Const) {
	var docType types.ID
	docs := s.attributeFlags(c.Attrs())
	if doc, ok := s.statementDoc(&s.doc, c.Doc()); ok {
		docs |= docFlags(doc)
		if t, ok := BestTag(doc, phpdoc.TagVar, s.src, AnyName); ok {
			docType = s.docType(t.Type)
		}
	}
	for _, item := range c.Items().All() {
		if item.IsNil() || item.Name().IsNil() {
			continue
		}
		s.f.constants = append(s.f.constants, constantRecord{
			name: s.intern(names.NameOf(s.names, item.Name(), s.src)), value: s.value(item.Value()), docType: docType, span: c.Span(), nameSpan: item.Name().Span(), docFlags: docs,
		})
	}
}

func (s *scanner) define(c ast.Call) {
	at := c.Span()
	for s.next < len(s.defines) && s.defined(s.next).Span().Start < at.Start {
		s.next++
	}
	first := s.next
	for s.next < len(s.defines) && s.defined(s.next).Span() == at {
		s.next++
	}
	if first == s.next {
		return
	}
	value := s.value(c.Args().Args().At(1).Value())
	for i := first; i < s.next; i++ {
		k := s.defined(i)
		s.f.constants = append(s.f.constants, constantRecord{name: s.intern(k.Name()), value: value, span: at, nameSpan: k.NameSpan()})
	}
}

func (s *scanner) defined(i int) symbols.ConstantSymbol { return s.table.ConstantAt(s.defines[i]) }

var attributeFlagOf = map[string]DocFlags{
	token.ToLowerASCII(token.TextNoDiscard):        NoDiscard,
	token.ToLowerASCII(token.TextDeprecatedClass):  Deprecated,
	token.ToLowerASCII(token.TextReturnTypeChange): ReturnTypeWillChange,
}

func (s *scanner) attributes(groups ast.Nodes[ast.AttributeGroup]) list {
	first := len(s.f.attributes)
	for _, g := range groups.All() {
		for _, attr := range g.Attrs().All() {
			name := s.attributeName(attr)
			if s.path == builtins.Path && attributeFlagOf[string(s.lowered(name))] != 0 {
				continue
			}
			s.f.attributes = append(s.f.attributes, attributeRecord{name: s.intern(name), args: s.attributeArgs(attr.Args()).ID()})
		}
	}
	return s.since(first, len(s.f.attributes))
}

func (s *scanner) attributeName(attr ast.Attribute) string {
	return lexer.TrimLeadingSeparator(names.NameOf(s.names, attr.Name(), s.src))
}

func (s *scanner) attributeArgs(args ast.ArgList) types.Type {
	a := s.arena
	items := make([]types.Type, 0, args.Args().Len())
	position := int64(0)
	for _, arg := range args.Args().All() {
		key := a.IntLit(position)
		if name := arg.Name(); !name.IsNil() {
			key = a.StringLit(name.Span().Text(s.src))
		} else {
			position++
		}
		items = append(items, a.ShapeItem(key, s.orMixed(s.valueType(arg.Value())), false))
	}
	return a.Shape(types.ShapeSpec{Items: items, List: position == int64(len(items)) && len(items) > 0})
}

func (s *scanner) attributeFlags(groups ast.Nodes[ast.AttributeGroup]) DocFlags {
	var flags DocFlags
	for _, g := range groups.All() {
		for _, attr := range g.Attrs().All() {
			name := s.attributeName(attr)
			if flag := attributeFlagOf[string(s.lowered(name))]; flag != Deprecated || s.deprecates(attr.Args()) {
				flags |= flag
			}
			if s.path == builtins.Path && strings.EqualFold(name, token.TextJetBrainsPure) && s.mayReadGlobalScope(attr.Args()) {
				flags |= ReadsStateOnly
			}
		}
	}
	return flags
}

func (s *scanner) deprecates(args ast.ArgList) bool {
	if s.path != builtins.Path {
		return true
	}
	for _, arg := range args.Args().All() {
		if name := arg.Name(); name.IsNil() || name.Span().Text(s.src) != token.TextSince {
			continue
		}
		text, _ := ast.StringValue(arg.Value(), s.src)
		if since, err := token.ParseVersion(text); err == nil {
			return since <= s.version
		}
	}
	return true
}

func (s *scanner) mayReadGlobalScope(args ast.ArgList) bool {
	list := args.Args()
	return list.Len() > 0 && strings.EqualFold(list.At(0).Value().Span().Text(s.src), token.TextTrue)
}
