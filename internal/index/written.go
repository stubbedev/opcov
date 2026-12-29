package index

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	MethodExchangeArray = "exchangeArray"

	walkedArgument = "array"
)

var (
	ArrayWalkers  = []string{"array_walk", "array_walk_recursive"}
	arrayStorages = []string{"ArrayObject", "ArrayIterator"}

	scopeWriters = []string{token.TextExtract, token.TextParseStr}
)

func Rewrites(n ast.Node, rewritten func(ast.Expr)) {
	switch n.Kind() {
	case ast.KindAssign:
		assign := ast.Narrow[ast.Assign](n)
		if assign.ByRef() {
			rewrittenBy(assign.Value(), rewritten)
		}
		rewrittenBy(assign.Target(), rewritten)
	case ast.KindPostfix:
		rewrittenBy(ast.Narrow[ast.Postfix](n).Operand(), rewritten)
	case ast.KindUnary:
		if unary := ast.Narrow[ast.Unary](n); unary.Op() == token.Increment || unary.Op() == token.Decrement {
			rewrittenBy(unary.Operand(), rewritten)
		}
	case ast.KindUnset:
		for _, removed := range ast.Narrow[ast.Unset](n).Vars().All() {
			rewrittenBy(removed, rewritten)
		}
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		rewrittenBy(loop.Key(), rewritten)
		rewrittenBy(loop.Value(), rewritten)
		if loop.ByRef() {
			rewrittenBy(loop.Subject(), rewritten)
		}
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			rewrittenBy(item.Value(), rewritten)
		}
	case ast.KindMethod:
		if method := ast.Narrow[ast.Method](n); method.ByRef() && !method.Body().IsNil() {
			lentByReturning(method.Body().Node(), rewritten)
		}
	case ast.KindFunctionDecl:
		if function := ast.Narrow[ast.FunctionDecl](n); function.ByRef() {
			lentByReturning(function.Body().Node(), rewritten)
		}
	case ast.KindClosure:
		if closure := ast.Narrow[ast.Closure](n); closure.ByRef() {
			lentByReturning(closure.Body().Node(), rewritten)
		}
	case ast.KindArrowFunction:
		if arrow := ast.Narrow[ast.ArrowFunction](n); arrow.ByRef() {
			rewrittenBy(arrow.Body(), rewritten)
		}
	case ast.KindPropertyHook:
		hook := ast.Narrow[ast.PropertyHook](n)
		if !hook.ByRef() || hook.Body().IsNil() {
			return
		}
		if value, ok := ast.As[ast.Expr](hook.Body()); ok {
			rewrittenBy(value, rewritten)
			return
		}
		lentByReturning(hook.Body(), rewritten)
	}
}

func lentByReturning(body ast.Node, rewritten func(ast.Expr)) {
	codex.WalkOwnCode(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			return false
		case ast.KindReturn:
			rewrittenBy(ast.Narrow[ast.Return](n).Value(), rewritten)
		case ast.KindYield:
			rewrittenBy(ast.Narrow[ast.Yield](n).Value(), rewritten)
		}
		return true
	})
}

func RewritesOrLends(n ast.Node, rewritten func(ast.Expr)) {
	Rewrites(n, rewritten)
	if args := ast.ArgsOf(n); !args.IsNil() {
		for _, arg := range args.Args().All() {
			rewrittenBy(arg.Value(), rewritten)
		}
	}
}

func (s *Source) WalkedByReference(n ast.Node) (ast.Expr, bool) {
	switch n.Kind() {
	case ast.KindForeach:
		loop := ast.Narrow[ast.Foreach](n)
		return loop.Subject(), loop.ByRef()
	case ast.KindCall:
		call := ast.Narrow[ast.Call](n)
		if fetch, ok := ast.As[ast.ConstFetch](call.Callee()); ok && s.namesFunction(fetch.Name(), ArrayWalkers) {
			return call.Args().Find(0, walkedArgument, s.Src)
		}
	}
	return ast.Expr{}, false
}

func (s *Source) namesFunction(name ast.Name, functions []string) bool {
	candidates, _ := s.Candidates(name, names.Function)
	return slices.ContainsFunc(candidates, func(candidate string) bool { return slices.Contains(functions, strings.ToLower(candidate)) })
}

func (h *Hierarchy) StoresArrays(class string) bool {
	return slices.ContainsFunc(arrayStorages, func(storage string) bool { return h.Is(class, storage) })
}

func (h *Hierarchy) MayStoreArrays(class string) bool {
	return !h.Exists(class) || h.StoresArrays(class) || slices.ContainsFunc(arrayStorages, func(storage string) bool {
		return h.Is(storage, class) || slices.ContainsFunc(h.Descendants(storage), func(below string) bool { return h.Is(below, class) })
	})
}

func rewrittenBy(target ast.Expr, rewritten func(ast.Expr)) {
	if target.IsNil() {
		return
	}
	var items ast.Nodes[ast.ArrayItem]
	switch target.Kind() {
	case ast.KindArrayDimFetch:
		rewritten(target)
		rewrittenBy(ast.Narrow[ast.ArrayDimFetch](target).Array(), rewritten)
		return
	case ast.KindArray:
		items = ast.Narrow[ast.Array](target).Items()
	case ast.KindList:
		items = ast.Narrow[ast.List](target).Items()
	default:
		rewritten(target)
		return
	}
	for _, item := range items.All() {
		if !item.IsNil() {
			rewrittenBy(item.Value(), rewritten)
		}
	}
}

type classMember struct{ class, name string }

func memberOf(class, name string) classMember {
	return classMember{class: strings.ToLower(class), name: name}
}

type writtenParameter struct {
	method   string
	position int
}

type written struct {
	parameter writtenParameter
	class     string
	null      bool
}

type propertyWrites struct {
	named   map[classMember][]written
	unnamed map[string]bool
	statics []staticWrite
}

func (x *Index) WrittenType(dst *types.Arena, class, property string) (types.Type, bool) {
	scopes, ok := x.writers(class, property)
	if !ok {
		return types.Type{}, false
	}
	writes := []types.Type{dst.Null()}
	for _, scope := range scopes {
		found, ok := x.scopeWrites(scope)
		if !ok {
			return types.Type{}, false
		}
		for _, w := range found.named[memberOf(scope, property)] {
			t, ok := x.writtenType(dst, scope, w)
			if !ok {
				return types.Type{}, false
			}
			writes = append(writes, t)
		}
	}
	return dst.Union(writes...), len(writes) > 1
}

func (x *Index) scopeWrites(scope string) (*propertyWrites, bool) {
	source, ok := x.Source(x.hierarchy.declaredIn[strings.ToLower(scope)])
	if !ok {
		return nil, false
	}
	found := x.propertyWrites(source)
	return found, !found.unnamed[strings.ToLower(scope)]
}

func (x *Index) writers(class, property string) ([]string, bool) {
	h := x.hierarchy
	found, ok := h.Lookup(target.Property, class, property)
	if !ok || !leavesTypeOpen(found.Member()) {
		return nil, false
	}
	declaring := found.Declaring().Name()
	k, ok := h.Class(declaring)
	if !ok || k.Decl().Kind() != symbols.Class {
		return nil, false
	}
	classes := []string{declaring}
	if found.Member().Visibility() != symbols.Private {
		if inheritsWrites(k, property) {
			return nil, false
		}
		classes = h.Runtimes(declaring)
	}
	var scopes []string
	for _, scope := range classes {
		if scopes, ok = h.withTraits(scopes, scope); !ok {
			return nil, false
		}
	}
	return scopes, true
}

func leavesTypeOpen(m codex.Member) bool {
	if m.Origin() != codex.Declared || !m.Type().IsNil() || m.Visibility() == symbols.Public || m.SetVisibility() == symbols.Public {
		return false
	}
	initial := m.Value()
	return m.Flags()&(symbols.Static|symbols.Promoted) == 0 && m.Stated()&codex.HookedProperty == 0 && (initial.IsNil() || initial.Kind() == types.KindNull)
}

func inheritsWrites(k codex.Class, property string) bool {
	for ancestor := range k.Ancestors() {
		if strings.EqualFold(ancestor.Name(), k.Name()) {
			continue
		}
		for m := range ancestor.Members(codex.Unnoted{}) {
			if m.Kind() == symbols.Method && WritesOrLends(m.Body(codex.Unnoted{}), property) {
				return true
			}
		}
	}
	return false
}

func WritesOrLends(body codex.Body, property string) bool {
	return slices.Contains(slices.Concat(slices.Collect(body.WritesAnywhere()), slices.Collect(body.Lends())), property)
}

func (h *Hierarchy) withTraits(scopes []string, class string) ([]string, bool) {
	if slices.Contains(scopes, class) {
		return scopes, true
	}
	k, ok := h.Class(class)
	if !ok || !h.Declares(class) {
		return nil, false
	}
	scopes = append(scopes, class)
	for trait := range k.Decl().Traits() {
		if scopes, ok = h.withTraits(scopes, h.Canonical(trait)); !ok {
			return nil, false
		}
	}
	return scopes, true
}

func (x *Index) writtenType(dst *types.Arena, scope string, w written) (types.Type, bool) {
	switch {
	case w.null:
		return dst.Null(), true
	case w.class != "":
		return dst.Named(x.hierarchy.Canonical(w.class), types.Exact), x.hierarchy.Exists(w.class)
	case w.parameter.method != "":
		found, ok := x.hierarchy.Lookup(target.Method, scope, w.parameter.method)
		if !ok || w.parameter.position >= found.Member().NumParams() {
			return types.Type{}, false
		}
		t := found.Member().Param(w.parameter.position).Type()
		if t.IsNil() || !Portable(t) {
			return types.Type{}, false
		}
		return dst.Import(t), true
	}
	return types.Type{}, false
}

func Portable(t types.Type) bool {
	portable := true
	t.Walk(func(atom types.Type) bool {
		portable = portable && atom.Kind() != types.KindTemplate && (atom.Kind() != types.KindNamed || atom.Late() == types.Exact)
		return portable
	})
	return portable
}

func (x *Index) propertyWrites(s *Source) *propertyWrites {
	read, _ := x.written.LoadOrStore(s.Path, sync.OnceValue(func() *propertyWrites { return x.readPropertyWrites(s) }))
	return read.(func() *propertyWrites)()
}

type writeScope struct {
	class     string
	in        codex.Enclosing
	method    string
	nested    bool
	positions map[string]int
	rewritten map[string]bool
	anything  bool
	stored    map[classMember][]string
}

type writeReader struct {
	source  *Source
	h       *Hierarchy
	lending func(ast.Node) lending
	scanned map[uint32]codex.ClassLike
	scope   *writeScope
	found   *propertyWrites
}

func (x *Index) writtenTypes(s *Source) map[classMember]string {
	found := x.propertyWrites(s)
	rendered := make(map[classMember]string, len(found.named)+len(found.unnamed))
	dst := types.NewArena()
	for property, writes := range found.named {
		texts := make([]string, len(writes))
		for i, w := range writes {
			if t, ok := x.writtenType(dst, property.class, w); ok {
				texts[i] = t.String()
			}
		}
		rendered[property] = fmt.Sprint(texts)
	}
	for class := range found.unnamed {
		rendered[classMember{class: class}] = ""
	}
	for _, w := range found.statics {
		rendered[memberOf(w.property.Class.Name, w.property.Name)] += fmt.Sprint(w)
	}
	return rendered
}

func (x *Index) writtenOtherwise(before, after map[classMember]string, names Names) {
	for property := range differing(before, after) {
		if property.name != "" {
			names.Add(property.name)
			continue
		}
		for _, name := range x.hierarchy.classes {
			if class, ok := x.hierarchy.Declaration(name); ok {
				for m := range class.Members(codex.Unnoted{}) {
					if m.Kind() == symbols.Property && (leavesTypeOpen(m) || mayKeepDefault(m)) {
						names.Add(m.Name())
					}
				}
			}
		}
	}
}

func (x *Index) readPropertyWrites(s *Source) *propertyWrites {
	r := &writeReader{source: s, h: x.hierarchy, lending: x.lending(s), scanned: map[uint32]codex.ClassLike{}, scope: &writeScope{}, found: &propertyWrites{named: map[classMember][]written{}, unnamed: map[string]bool{}}}
	for class := range s.Scan.Classes() {
		r.scanned[class.Span().Start] = class
	}
	r.visit(s.Tree().Program().Node())
	return r.found
}

type lending uint8

const (
	lendsNothing lending = iota
	mayLend
	lends
)

func (x *Index) lending(s *Source) func(ast.Node) lending {
	return func(n ast.Node) lending {
		if n.Kind() == ast.KindNew {
			return x.hierarchy.methodLends(token.TextConstructor)
		}
		if call, ok := ast.As[ast.Call](n); ok {
			fetch, ok := ast.As[ast.ConstFetch](call.Callee())
			if !ok {
				return lends
			}
			candidates, _ := s.Candidates(fetch.Name(), names.Function)
			for _, name := range candidates {
				if function, ok := x.codebase.Function(name); ok {
					if takesReference(function) {
						return lends
					}
					return lendsNothing
				}
			}
			return lends
		}
		_, name, _ := ast.MemberAccess(n)
		method, ok := codex.MemberName(name, s.Src)
		if !ok {
			return lends
		}
		return x.hierarchy.methodLends(method)
	}
}

func (h *Hierarchy) methodLends(method string) lending {
	switch takes, declared := fold.Lookup(h.lendingMethods(), method); {
	case takes:
		return lends
	case !declared || fold.Get(h.builtinLendingMethods(), method):
		return mayLend
	}
	return lendsNothing
}

func (h *Hierarchy) readLendingMethods(classes []string) map[string]bool {
	lending := map[string]bool{}
	for _, name := range classes {
		class, ok := h.Declaration(name)
		if !ok {
			continue
		}
		for m := range class.Members(codex.Unnoted{}) {
			if m.Kind() != symbols.Method {
				continue
			}
			takes := takesReference(m)
			if known, ok := fold.Lookup(lending, m.Name()); !ok || takes && !known {
				lending[token.ToLowerASCII(m.Name())] = takes
			}
		}
	}
	return lending
}

func (h *Hierarchy) builtinClasses() []string {
	var found []string
	for class := range h.cb.Builtins().Classes() {
		found = append(found, class.Name())
	}
	return found
}

func takesReference(m codex.Member) bool {
	for param := range m.Params() {
		if param.Flags()&symbols.ByRef != 0 {
			return true
		}
	}
	return false
}

func (r *writeReader) src() codex.Source {
	return codex.Source{Text: r.source.Src, Names: r.source.Names(), In: r.scope.in}
}

func (r *writeReader) within(scope *writeScope, n ast.Node) {
	outer := r.scope
	r.scope = scope
	Rewrites(n, r.rewritten)
	ast.Children(n, r.visit)
	r.scope = outer
}

func (r *writeReader) visit(n ast.Node) {
	switch n.Kind() {
	case ast.KindClassDecl, ast.KindTraitDecl, ast.KindEnumDecl, ast.KindInterfaceDecl:
		class := r.scanned[n.Span().Start]
		r.within(&writeScope{class: class.Name(), in: codex.Enclosing{Self: class.Name(), Parent: class.Parent(), Kind: class.Kind()}}, n)
		return
	case ast.KindMethod:
		r.method(ast.Narrow[ast.Method](n))
		return
	case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
		nested := r.scope.nested
		r.scope.nested = true
		r.captured(n)
		Rewrites(n, r.rewritten)
		ast.Children(n, r.visit)
		r.scope.nested = nested
		return
	case ast.KindAssign:
		if r.assigned(ast.Narrow[ast.Assign](n)) {
			ast.Children(n, r.visit)
			return
		}
	case ast.KindCatch:
		r.rewritten(ast.Narrow[ast.Catch](n).Var().Expr())
	case ast.KindStaticVar:
		r.rewritten(ast.Narrow[ast.StaticVar](n).Var().Expr())
	case ast.KindGlobal, ast.KindVariableVariable:
		r.scope.anything = true
	case ast.KindInclude, ast.KindEval:
		r.scope.anything = true
		r.unnamed()
	case ast.KindClone:
		if ast.Narrow[ast.Clone](n).Args().Args().Len() > 1 {
			r.unnamed()
		}
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindNew:
		r.called(n)
	}
	r.exposed(n)
	r.reflectedStatic(n)
	Rewrites(n, r.rewritten)
	ast.Children(n, r.visit)
}

func (r *writeReader) exposed(n ast.Node) {
	if walked, ok := r.source.WalkedByReference(n); ok && codex.IsThis(walked, r.source.Src) || r.storesThis(n) {
		r.unnamed()
	}
}

func (r *writeReader) storesThis(n ast.Node) bool {
	if !passesThis(ast.ArgsOf(n), r.source.Src) {
		return false
	}
	created, ok := ast.As[ast.New](n)
	if !ok {
		return strings.EqualFold(ast.MethodName(r.source.Src, ast.Narrow[ast.Expr](n)), MethodExchangeArray)
	}
	if anonymous := created.Anonymous(); !anonymous.IsNil() {
		return r.h.StoresArrays(r.scanned[anonymous.Span().Start].Name())
	}
	ref, ok := codex.ClassOf(created.Class(), r.src())
	return !ok || r.h.StoresArrays(ref.Name)
}

func passesThis(args ast.ArgList, src string) bool {
	if args.IsNil() {
		return false
	}
	for _, arg := range args.Args().All() {
		if codex.IsThis(arg.Value(), src) {
			return true
		}
	}
	return false
}

func (r *writeReader) method(m ast.Method) {
	scope := &writeScope{class: r.scope.class, in: r.scope.in, method: m.Name().Span().Text(r.source.Src), positions: map[string]int{}, rewritten: map[string]bool{}, stored: map[classMember][]string{}}
	for i, param := range m.Params().All() {
		if !param.ByRef() && !param.Variadic() {
			scope.positions[ast.VariableName(r.source.Src, param.Var())] = i
		}
	}
	r.within(scope, m.Node())
	for property, variables := range scope.stored {
		for _, variable := range variables {
			position, given := scope.positions[variable]
			var w written
			if given && !scope.anything && !scope.rewritten[variable] {
				w.parameter = writtenParameter{method: scope.method, position: position}
			}
			r.found.named[property] = append(r.found.named[property], w)
		}
	}
}

func (r *writeReader) captured(n ast.Node) {
	closure, ok := ast.As[ast.Closure](n)
	if !ok {
		return
	}
	for _, used := range closure.Uses().All() {
		if used.ByRef() {
			r.rewritten(used.Var().Expr())
		}
	}
}

func (r *writeReader) called(n ast.Node) {
	if call, ok := ast.As[ast.Call](n); ok && slices.ContainsFunc(scopeWriters, func(name string) bool {
		return strings.EqualFold(name, ShortName(ast.FunctionName(r.source.Src, call)))
	}) {
		r.scope.anything = true
	}
	var given []ast.Expr
	for _, arg := range ast.ArgsOf(n).Args().All() {
		rewrittenBy(arg.Value(), func(target ast.Expr) {
			if r.follows(target) {
				given = append(given, target)
			}
		})
	}
	if len(given) == 0 {
		return
	}
	written := r.rewritten
	switch r.lending(n) {
	case lendsNothing:
		return
	case mayLend:
		written = r.suspectedStatic
	case lends:
	}
	for _, target := range given {
		written(target)
	}
}

func (r *writeReader) follows(target ast.Expr) bool {
	switch target.Kind() {
	case ast.KindVariable:
		return r.scope.rewritten != nil
	case ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		return true
	}
	return false
}

func (r *writeReader) unnamed() { r.found.unnamed[strings.ToLower(r.scope.class)] = true }

func (r *writeReader) rewritten(target ast.Expr) {
	switch target.Kind() {
	case ast.KindVariable:
		if r.follows(target) {
			r.scope.rewritten[ast.VariableName(r.source.Src, ast.Narrow[ast.Variable](target))] = true
		}
	case ast.KindPropertyFetch:
		r.wrote(ast.Narrow[ast.PropertyFetch](target), written{})
	case ast.KindStaticPropertyFetch:
		r.static(ast.Narrow[ast.StaticPropertyFetch](target), ast.Expr{})
	}
}

func (r *writeReader) wrote(fetch ast.PropertyFetch, w written) {
	name, ok := codex.MemberName(fetch.Name(), r.source.Src)
	if !ok {
		r.unnamed()
		return
	}
	property := memberOf(r.scope.class, name)
	r.found.named[property] = append(r.found.named[property], w)
}

func (r *writeReader) assigned(assign ast.Assign) bool {
	if fetch, ok := ast.As[ast.StaticPropertyFetch](assign.Target()); ok && !assign.ByRef() && assign.Op() == token.Equals {
		r.static(fetch, assign.Value())
		return true
	}
	fetch, ok := ast.As[ast.PropertyFetch](assign.Target())
	if !ok || assign.ByRef() || assign.Op() != token.Equals {
		return false
	}
	name, named := codex.MemberName(fetch.Name(), r.source.Src)
	if v, ok := ast.As[ast.Variable](assign.Value()); ok && named && !r.scope.nested && r.scope.stored != nil {
		property := memberOf(r.scope.class, name)
		r.scope.stored[property] = append(r.scope.stored[property], ast.VariableName(r.source.Src, v))
		return true
	}
	r.wrote(fetch, r.value(assign.Value()))
	return true
}

func (r *writeReader) value(e ast.Expr) written {
	switch e.Kind() {
	case ast.KindNew:
		created := ast.Narrow[ast.New](e)
		if ref, ok := codex.ClassOf(created.Class(), r.src()); ok && created.Anonymous().IsNil() {
			return written{class: strings.Clone(ref.Name)}
		}
	case ast.KindConstFetch:
		return written{null: strings.EqualFold(strings.TrimPrefix(e.Span().Text(r.source.Src), token.TextNamespaceSeparator), token.TextNull)}
	}
	return written{}
}
