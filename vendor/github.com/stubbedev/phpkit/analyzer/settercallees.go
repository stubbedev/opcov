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

const setterCalleesUnresolved = codex.CallsNamedClass | codex.LendsToCalls

type setterCalleeKey struct {
	class  string
	member codex.Member
}

type setterSite struct {
	class     codex.Class
	declaring codex.Class
	member    codex.Member
	body      ast.Node
	src       codex.Source
}

type setterCallees struct {
	lent    []string
	unknown bool
}

func (c setterCallees) writes(property string) bool {
	return c.unknown || slices.Contains(c.lent, property)
}

func (a *Analyzer) setterCalleesOf(k codex.Class, look codex.Lookup) setterCallees {
	a.readsTwin(look.Member().File())
	m := look.Member()
	if m.Body()&setterCalleesUnresolved == 0 {
		return setterCallees{}
	}
	key := setterCalleeKey{class: k.Name(), member: m}
	if c, ok := a.setterCallees[key]; ok {
		return c
	}
	c := a.walkSetterCallees(k, look)
	a.setterCallees[key] = c
	return c
}

func (a *Analyzer) walkSetterCallees(k codex.Class, look codex.Lookup) setterCallees {
	m := look.Member()
	declaring, ok := a.cb.Class(look.Declaring().Name())
	if !ok || !a.readable(m.File()) {
		return setterCallees{unknown: true}
	}
	in := a.fileInput(m.File())
	src := codex.Source{Text: in.Src, Names: in.Names, In: enclosing(declaring)}
	site := setterSite{class: k, declaring: declaring, member: m, body: declarationAt[ast.Method](in.Tree, m.Span()).Body().Node(), src: src}
	var c setterCallees
	codex.WalkOwnCode(site.body, func(n ast.Node) bool {
		if call, ok := ast.As[ast.StaticCall](n); ok && a.callsAncestorMethod(site, call) {
			c.unknown = true
		}
		if !c.unknown && m.Body()&codex.LendsToCalls != 0 {
			c = a.lentToCall(site, n, c)
		}
		return !c.unknown
	})
	return c
}

func (a *Analyzer) lentToCall(site setterSite, n ast.Node, c setterCallees) setterCallees {
	args, targets, resolved := a.setterCallTargets(site, n)
	unpacked := false
	for i, arg := range args.Args().All() {
		unpacked = unpacked || arg.Unpack()
		property, written := codex.OwnState(arg.Value(), site.src.Text)
		if written == 0 || resolved && !unpacked && !takesByRef(targets, i, arg, site.src.Text) {
			continue
		}
		if written != codex.WritesThis {
			return setterCallees{unknown: true}
		}
		if !slices.Contains(c.lent, property) {
			c.lent = append(c.lent, property)
		}
	}
	return c
}

func takesByRef(targets []codex.Lookup, i int, arg ast.Arg, src string) bool {
	name := token.TextNone
	if !arg.Name().IsNil() {
		name = arg.Name().Span().Text(src)
	}
	for _, target := range targets {
		if p, ok := memberParam(target.Member(), i, name); ok && p.Flags()&symbols.ByRef != 0 {
			return true
		}
	}
	return false
}

func (a *Analyzer) setterCallTargets(site setterSite, n ast.Node) (ast.ArgList, []codex.Lookup, bool) {
	switch n.Kind() {
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		classes, ok := a.setterReceiverClasses(site, call.Object())
		if !ok {
			return call.Args(), nil, false
		}
		targets, found := methodsNamed(classes, call.Name(), site.src.Text)
		return call.Args(), targets, found
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](n)
		class, ok := a.setterClassOf(site, call.Class())
		if !ok {
			return call.Args(), nil, false
		}
		targets, found := methodsNamed([]codex.Class{class}, call.Name(), site.src.Text)
		return call.Args(), targets, found
	case ast.KindNew:
		created := ast.Narrow[ast.New](n)
		class, ok := a.setterCreated(site, created)
		if !ok {
			return codex.ConstructorArgs(created), nil, false
		}
		constructor, found := class.Method(token.TextConstructor)
		if !found {
			return codex.ConstructorArgs(created), nil, true
		}
		return codex.ConstructorArgs(created), []codex.Lookup{constructor}, true
	}
	return ast.ArgList{}, nil, false
}

func methodsNamed(classes []codex.Class, name ast.Expr, src string) ([]codex.Lookup, bool) {
	id, ok := ast.As[ast.IdentifierExpr](name)
	if !ok {
		return nil, false
	}
	targets := make([]codex.Lookup, 0, len(classes))
	for _, k := range classes {
		look, found := k.Method(id.Span().Text(src))
		if !found {
			return nil, false
		}
		targets = append(targets, look)
	}
	return targets, true
}

func (a *Analyzer) setterClassOf(site setterSite, e ast.Expr) (codex.Class, bool) {
	if codex.IsThis(e, site.src.Text) {
		return site.class, true
	}
	ref, ok := codex.ClassOf(e, site.src)
	switch {
	case !ok:
		return codex.Class{}, false
	case strings.EqualFold(ref.Name, site.declaring.Name()):
		return site.class, true
	}
	return a.cb.Class(ref.Name)
}

func (a *Analyzer) setterCreated(site setterSite, created ast.New) (codex.Class, bool) {
	if !created.Anonymous().IsNil() {
		return codex.Class{}, false
	}
	return a.setterClassOf(site, created.Class())
}

func (a *Analyzer) setterReceiverClasses(site setterSite, object ast.Expr) ([]codex.Class, bool) {
	if codex.IsThis(object, site.src.Text) {
		return []codex.Class{site.class}, true
	}
	var declared types.Type
	switch object.Kind() {
	case ast.KindVariable:
		name := ast.VariableName(site.src.Text, ast.Narrow[ast.Variable](object))
		uses, kept := site.receiverUses(name)
		param, isParam := parameterNamed(site.member, name)
		switch {
		case !kept:
			return nil, false
		case !isParam && uses.assignments == 1:
			return a.setterReceiverClasses(site, uses.value)
		case isParam && uses.assignments == 0 && param.Flags()&(symbols.ByRef|symbols.Variadic) == 0:
			declared = param.Type()
		}
	case ast.KindNew:
		class, ok := a.setterCreated(site, ast.Narrow[ast.New](object))
		return []codex.Class{class}, ok
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](object)
		name, named := ast.As[ast.IdentifierExpr](fetch.Name())
		if !named || !codex.IsThis(fetch.Object(), site.src.Text) {
			return nil, false
		}
		look, ok := site.class.Property(name.Span().Text(site.src.Text))
		if !ok {
			return nil, false
		}
		declared = look.Member().Type()
	}
	if declared.IsNil() {
		return nil, false
	}
	classes := make([]codex.Class, 0, declared.NumAtoms())
	for atom := range declared.Atoms() {
		if atom.Kind() == types.KindNull {
			continue
		}
		if atom.Kind() != types.KindNamed {
			return nil, false
		}
		k, ok := a.cb.Class(atom.Class())
		if !ok {
			return nil, false
		}
		classes = append(classes, k)
	}
	return classes, true
}

type setterReceiverUses struct {
	value       ast.Expr
	assignments int
}

func parameterNamed(m codex.Member, name string) (codex.Param, bool) {
	for p := range m.Params() {
		if p.Name() == name {
			return p, true
		}
	}
	return codex.Param{}, false
}

func (site setterSite) receiverUses(variable string) (setterReceiverUses, bool) {
	var held []ast.NodeID
	var uses setterReceiverUses
	kept := true
	ast.Walk(site.body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindAssign:
			as := ast.Narrow[ast.Assign](n)
			if v, ok := ast.As[ast.Variable](as.Target()); ok && ast.VariableName(site.src.Text, v) == variable && as.Op() == token.Equals && !as.ByRef() {
				held = append(held, v.ID())
				uses = setterReceiverUses{value: as.Value(), assignments: uses.assignments + 1}
			}
		case ast.KindMethodCall:
			held = append(held, ast.Narrow[ast.MethodCall](n).Object().ID())
		case ast.KindPropertyFetch:
			held = append(held, ast.Narrow[ast.PropertyFetch](n).Object().ID())
		case ast.KindVariableVariable:
			kept = false
		case ast.KindVariable:
			kept = kept && (ast.VariableName(site.src.Text, ast.Narrow[ast.Variable](n)) != variable || slices.Contains(held, n.ID()))
		case ast.KindCall:
			callee := ast.Narrow[ast.Call](n).Callee().Span().Text(site.src.Text)
			kept = kept && !strings.EqualFold(callee[strings.LastIndexByte(callee, token.CharBackslash)+1:], token.TextExtract)
		}
		return kept
	})
	return uses, kept
}

func (a *Analyzer) callsAncestorMethod(site setterSite, call ast.StaticCall) bool {
	class, ok := a.setterClassOf(site, call.Class())
	if !ok || strings.EqualFold(class.Name(), site.class.Name()) || !site.class.Extends(class.Name()) {
		return false
	}
	targets, found := methodsNamed([]codex.Class{class}, call.Name(), site.src.Text)
	return !found || targets[0].Member().Flags()&symbols.Static == 0
}

func declarationAt[T ast.View[T]](tree *ast.File, at ast.Span) T {
	var found T
	ast.Walk(tree.Program(), func(n ast.Node) bool {
		if decl, ok := ast.As[T](n); ok && decl.Span() == at {
			found = decl
		}
		span := n.Span()
		return found.IsNil() && span.Start <= at.Start && at.End <= span.End
	})
	return found
}
