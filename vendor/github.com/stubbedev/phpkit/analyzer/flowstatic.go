package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const staticPasses = 4

// staticVar is a static variable of a function. A call finds in it what any call wrote
// there, also one that threw or that is still running. An open one may be written by code
// that does not name it, and one that shares its items may have those written so. Nothing
// writes to a constant one.
type staticVar struct {
	name     string
	declared types.Type
	held     valued
	written  []valued
	open     bool
	shares   bool
	constant bool
}

func (v *staticVar) unsettled() bool { return !v.open && !v.constant }

func (a *Analyzer) staticsFromUsages() bool {
	return a.features&(FeatureStaticVariablesFromUsages|FeatureInferUndeclared) != 0
}

// staticSites gives the static variables of a body. It leaves out those of a body that
// writes the keyword in capitals only, of which nothing is known then.
func (a *Analyzer) staticSites(body ast.Block) []staticVar {
	if !a.staticsFromUsages() || a.infersAsPsalm() || !strings.Contains(body.Span().Text(a.src.Text), token.TextStatic) {
		return nil
	}
	var sites []staticVar
	ast.Walk(body.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindStatic:
			for _, v := range ast.Narrow[ast.Static](n).Vars().All() {
				name := ast.VariableName(a.src.Text, v.Var())
				if !slices.ContainsFunc(sites, func(held staticVar) bool { return held.name == name }) {
					sites = append(sites, staticVar{name: name})
				}
			}
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		}
		return !isDeclaration(n)
	})
	if len(sites) == 0 || a.generatorKind() == generatorYes {
		return nil
	}
	l := staticLeaks{a: a, sites: sites}
	u := a.variableUses(nil)
	ast.Walk(body.Node(), u.visit)
	if u.opaque || a.fn.head.returnsRef {
		openStatics(sites)
		return sites
	}
	ast.WalkOwnCode(body.Node(), l.visit)
	written := a.variablesWritten(body)
	for i := range sites {
		sites[i].constant = !sites[i].open && !written[sites[i].name]
	}
	return sites
}

// staticLeaks finds the static variables to which a reference may be left. A reference to
// an item of any array may get into each of them, as the array may be written to it.
type staticLeaks struct {
	a      *Analyzer
	sites  []staticVar
	filled []filledParam
}

// filledParam tells of a parameter taken by reference whether the callee only fills the
// array in it.
type filledParam struct {
	callee codex.Member
	at     int
	fills  bool
}

func (l *staticLeaks) shareItems() {
	for i := range l.sites {
		l.sites[i].shares = true
	}
}

// lends notes that something else may write to the target from now on. A reference to an
// item makes an array of what was nothing.
func (l *staticLeaks) lends(target ast.Expr) {
	item := target.Kind() == ast.KindArrayDimFetch
	if item {
		l.shareItems()
	}
	v, ok := ast.As[ast.Variable](codex.OffsetsRemoved(target))
	if !ok {
		return
	}
	if site := l.site(v); site != nil && item {
		site.written = append(site.written, certain(l.a.arena.MixedArray(types.MaybeEmpty)))
	} else if site != nil {
		site.open = true
	}
}

func (l *staticLeaks) site(v ast.Variable) *staticVar {
	name := ast.VariableName(l.a.src.Text, v)
	for i := range l.sites {
		if l.sites[i].name == name {
			return &l.sites[i]
		}
	}
	return nil
}

func (l *staticLeaks) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindArrowFunction, ast.KindFunctionDecl:
		return false
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
			if use.ByRef() {
				l.lends(use.Var().Expr())
			}
		}
		return false
	case ast.KindAssign:
		if as := ast.Narrow[ast.Assign](n); as.ByRef() {
			l.lends(as.Target())
			l.lends(as.Value())
		}
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			l.shareItems()
			l.lends(item.Value())
		}
	case ast.KindForeach:
		if ast.Narrow[ast.Foreach](n).ByRef() {
			l.shareItems()
		}
	}
	l.a.argumentsLent(n, func(arg ast.Expr) {
		if !l.onlyFills(n, arg) {
			l.lends(arg)
		}
	}, func(ast.Expr) {})
	return true
}

// onlyFills tells whether a call takes a static variable for an array and does nothing
// with the reference but write items, so that it is an array whenever another call sees it.
func (l *staticLeaks) onlyFills(call ast.Node, arg ast.Expr) bool {
	v, ok := ast.As[ast.Variable](arg)
	if !ok || l.site(v) == nil || call.Kind() != ast.KindCall && call.Kind() != ast.KindStaticCall {
		return false
	}
	var few [fewTargets]declared
	targets, resolved := l.a.siteTargets(bodySite{src: l.a.src}, call, few[:0])
	if !resolved || targets[0].member.File() != l.a.file || targets[0].kind != FunctionCall && !runsExactly(targets[0]) {
		return false
	}
	at := -1
	for i, given := range handedArgs(call).All() {
		if given.Unpack() || !given.Name().IsNil() {
			return false
		}
		if given.Value().ID() == arg.ID() {
			at = i
		}
	}
	callee := targets[0].member
	if at < 0 || at >= callee.NumParams() {
		return false
	}
	for _, known := range l.filled {
		if known.callee == callee && known.at == at {
			return known.fills
		}
	}
	fills := l.a.fillsParam(targets[0], callee.Param(at))
	l.filled = append(l.filled, filledParam{callee: callee, at: at, fills: fills})
	return fills
}

func (a *Analyzer) fillsParam(d declared, p codex.Param) bool {
	if p.Native().Kind() != types.KindArray || p.Flags()&(symbols.Variadic|symbols.Promoted) != 0 {
		return false
	}
	var body ast.Block
	var returnsRef bool
	if d.kind == FunctionCall {
		decl := declarationAt[ast.FunctionDecl](a.tree, d.member.Span())
		body, returnsRef = decl.Body(), decl.ByRef()
	} else {
		decl := declarationAt[ast.Method](a.tree, d.member.Span())
		body, returnsRef = decl.Body(), decl.ByRef()
	}
	if body.IsNil() || returnsRef {
		return false
	}
	u := a.variableUses(nil)
	ast.Walk(body.Node(), u.visit)
	if u.opaque || !a.usesOnlyItems(body, p.Name()) {
		return false
	}
	param := [1]staticVar{{name: p.Name()}}
	l := staticLeaks{a: a, sites: param[:]}
	ast.WalkOwnCode(body.Node(), l.visit)
	return !param[0].open && !param[0].shares && len(param[0].written) == 0
}

func (a *Analyzer) usesOnlyItems(body ast.Block, name string) bool {
	var base ast.NodeID
	only := true
	ast.Walk(body.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindArrayDimFetch:
			if v, ok := ast.As[ast.Variable](ast.Narrow[ast.ArrayDimFetch](n).Array()); ok {
				base = v.ID()
			}
		case ast.KindVariable:
			only = only && (n.ID() == base || ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n)) != name)
		}
		return only
	})
	return only
}

// inferStatics reads the body until what a call may find in its static variables covers all
// that is written to them. Where the body is read for one class nothing is known of them, as
// PHP 8.1 has the classes that inherit a method share its variables. Nor does inference read
// again what is read for what it leaves in the properties of its caller, which rarely depends
// on them.
func (a *Analyzer) inferStatics(body ast.Block, s *scope, sites []staticVar) {
	if !slices.ContainsFunc(sites, func(v staticVar) bool { return v.unsettled() }) {
		return
	}
	if a.fn.received || a.fn.exit != nil && a.features&FeatureStaticVariablesFromUsages == 0 {
		openStatics(sites)
		return
	}
	defer a.observing()()
	f := a.fn
	for range staticPasses {
		a.fn.exit = nil
		pass := a.clone(s)
		pass.watched.statics = sites
		a.walkBody(body, pass)
		a.release(pass)
		f.found = a.fn.found
		a.fn = f
		if !a.staticsGrow(sites) {
			for i := range sites {
				sites[i].held = a.inferredStatic(sites[i].held)
			}
			return
		}
	}
	openStatics(sites)
}

func openStatics(sites []staticVar) {
	for i := range sites {
		sites[i].open = !sites[i].constant
	}
}

// inferredStatic keeps of a static variable what inference does, unless another feature
// asks for all that is known.
func (a *Analyzer) inferredStatic(held valued) valued {
	if a.features&FeatureStaticVariablesFromUsages != 0 {
		return held
	}
	return held.each(func(t types.Type) types.Type {
		if t.IsNil() {
			return t
		}
		return a.arena.Inferred(t)
	})
}

// withAnyItems leaves of an array only that it is one.
func (a *Analyzer) withAnyItems(t types.Type) types.Type {
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if !isArray(atom) {
			return types.Type{}, false
		}
		return a.arena.MixedArray(types.MaybeEmpty), true
	})
}

func (a *Analyzer) staticsGrow(sites []staticVar) (grown bool) {
	for i := range sites {
		v := &sites[i]
		if !v.unsettled() || len(v.written) == 0 {
			continue
		}
		next := v.written[0]
		for _, w := range v.written[1:] {
			next = next.with(w, a.join)
		}
		next, v.written = next.each(a.arena.WithoutPrefix).each(a.ofAnyCall), v.written[:0]
		if v.shares {
			next = next.each(a.withAnyItems)
		}
		switch {
		case isUnknown(next.typ) || types.HasTemplate(next.typ):
			v.open, grown = true, true
		case v.held.typ.IsNil():
			v.held, grown = next, grown || !next.alike(certain(v.declared))
		case !next.alike(v.held):
			v.held, grown = v.held.with(next, func(x, y types.Type) types.Type { return a.widened(x, a.join(x, y)) }), true
		}
	}
	return grown
}

func (a *Analyzer) observing() func() {
	rec, outs, overwritten, writes := a.rec, a.outs, a.overwritten, len(a.writes)
	a.rec, a.outs, a.overwritten = nil, nil, nil
	a.quiet++
	return func() {
		a.quiet--
		a.rec, a.outs, a.overwritten, a.writes = rec, outs, overwritten, a.writes[:writes]
	}
}

// staticHeld gives what a static variable may hold when a call reaches its declaration.
func (a *Analyzer) staticHeld(name string, declared types.Type) valued {
	for i := range a.fn.statics {
		v := &a.fn.statics[i]
		if v.name != name {
			continue
		}
		v.declared = declared
		switch {
		case v.open:
			return certain(a.arena.Mixed(types.MixedAny))
		case v.constant:
			return a.inferredStatic(certain(declared))
		case v.held.typ.IsNil():
			return certain(declared)
		}
		a.flow.doubts = a.flow.doubts || v.held.doubted
		return v.held
	}
	typesUnwritten := a.infersAsPsalm() || a.fn.closure && a.staticsFromUsages()
	switch {
	case !typesUnwritten || !a.keepsInitializer(name):
		return certain(a.arena.Mixed(types.MixedAny))
	case a.infersAsPsalm():
		return certain(declared)
	}
	return a.inferredStatic(certain(declared))
}

func (a *Analyzer) keepsInitializer(name string) bool {
	if a.fn.body.IsNil() || a.fn.head.returnsRef {
		return false
	}
	if a.fn.found.written == nil {
		u := a.variableUses(nil)
		ast.Walk(a.fn.body.Node(), u.visit)
		a.fn.found.written = &writtenIn{opaque: u.opaque}
		if !u.opaque {
			a.fn.found.written.names = a.variablesWritten(a.fn.body)
		}
	}
	return !a.fn.found.written.opaque && !a.fn.found.written.names[name]
}

// writtenIn is what a body writes itself. Opaque tells that it may write any variable.
type writtenIn struct {
	names  map[string]bool
	opaque bool
}

// searches counts code that is walked for one question.
func (a *Analyzer) searches(code ast.Node) {
	span := code.Span()
	a.codeSearched += int(span.End - span.Start)
}

// variablesWritten gives the names of the variables that a body may write.
func (a *Analyzer) variablesWritten(body ast.Block) map[string]bool {
	a.searches(body.Node())
	w := writtenNames{a: a, names: map[string]bool{}}
	ast.Walk(body.Node(), w.visit)
	return w.names
}

// refersToParts tells whether what is assigned to takes a reference to a part of the value.
func refersToParts(target ast.Expr) bool {
	return codex.AssignTargets(target, func(ast.Expr) {})
}

type writtenNames struct {
	a     *Analyzer
	names map[string]bool
}

func (w *writtenNames) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindArrowFunction, ast.KindFunctionDecl:
		return false
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
			if use.ByRef() {
				w.names[ast.VariableName(w.a.src.Text, use.Var())] = true
			}
		}
		return false
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		w.writes(as.Target().Node())
		if as.ByRef() || refersToParts(as.Target()) {
			w.writes(as.Value().Node())
		}
	case ast.KindUnary, ast.KindPostfix:
		if operand, _, steps := stepped(ast.Narrow[ast.Expr](n)); steps {
			w.writes(operand.Node())
		}
	case ast.KindArg:
		w.writes(ast.Narrow[ast.Arg](n).Value().Node())
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.ByRef() {
			w.writes(item.Value().Node())
		}
	case ast.KindForeach:
		f := ast.Narrow[ast.Foreach](n)
		w.writes(f.Key().Node())
		w.writes(f.Value().Node())
		if f.ByRef() || refersToParts(f.Value()) {
			w.writes(f.Subject().Node())
		}
	case ast.KindCatch:
		w.writes(ast.Narrow[ast.Catch](n).Var().Node())
	case ast.KindUnset, ast.KindGlobal:
		w.writes(n)
	}
	return !isDeclaration(n)
}

func (w *writtenNames) writes(target ast.Node) {
	if target.IsNil() {
		return
	}
	ast.Walk(target, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction:
			return false
		case ast.KindVariable:
			w.names[ast.VariableName(w.a.src.Text, ast.Narrow[ast.Variable](n))] = true
		}
		return !isDeclaration(n)
	})
}
