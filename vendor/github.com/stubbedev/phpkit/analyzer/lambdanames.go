package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// bodyNames are the names that the body of a lambda mentions, so that the lambda takes from
// the scope it is made in only what it may use.
type bodyNames struct {
	variables []string
	// whole holds the variables that are used for more than to name a member of them.
	whole []string
	// properties and methods hold the members that are named, of any object.
	properties []string
	methods    []string
	// written holds the properties that are written, or a part of them.
	written []string
	// open tells that the body may read variables it does not name.
	open bool
	// unnamed tells that the body reads a member that it does not name, and writesUnnamed
	// that it writes one.
	unnamed       bool
	writesUnnamed bool
	// callsClass tells that the body calls a method by a class, which may say something of $this.
	callsClass bool
	// object is the one that the last member was named of, and visit collects from a node.
	object ast.Expr
	visit  func(ast.Node) bool
}

// namesTaken collects the names in the body of a lambda, unless nothing is known that it
// may take besides its variables. The caller gives them back with leaveNames.
func (a *Analyzer) namesTaken(body ast.Node, s *scope) *bodyNames {
	b := a.takeNames()
	b.variables, b.whole, b.properties, b.methods = b.variables[:0], b.whole[:0], b.properties[:0], append(b.methods[:0], token.TextNone)
	b.written = b.written[:0]
	b.open, b.unnamed, b.writesUnnamed, b.callsClass = false, false, false, false
	if s.vars.count(pathVariable) == 0 && s.references.live() == 0 {
		return b
	}
	ast.Walk(body, b.visit)
	b.variables, b.whole, b.properties = sortedNames(b.variables), sortedNames(b.whole), sortedNames(b.properties)
	b.methods, b.written = sortedNames(b.methods), sortedNames(b.written)
	return b
}

func sortedNames(names []string) []string {
	slices.Sort(names)
	return slices.Compact(names)
}

func (a *Analyzer) takeNames() *bodyNames {
	if n := len(a.namesLeft); n > 0 {
		b := a.namesLeft[n-1]
		a.namesLeft = a.namesLeft[:n-1]
		return b
	}
	b := &bodyNames{}
	write := func(target ast.Expr) { b.writes(target, a) }
	b.visit = func(n ast.Node) bool {
		codex.WriteTargets(n, write)
		b.mentions(n, a)
		return true
	}
	return b
}

func (a *Analyzer) leaveNames(b *bodyNames) {
	b.object = ast.Expr{}
	a.namesLeft = append(a.namesLeft, b)
}

func (b *bodyNames) mentions(n ast.Node, a *Analyzer) {
	b.open = b.open || a.opensScope(n)
	switch n.Kind() {
	case ast.KindVariable:
		v := ast.Narrow[ast.Variable](n)
		name := ast.VariableName(a.src.Text, v)
		b.variables = append(b.variables, name)
		if v.Expr() != b.object {
			b.whole = append(b.whole, name)
		}
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](n)
		name, known := codex.PropertyName(fetch, a.src.Text)
		b.properties, b.object, b.unnamed = append(b.properties, name), fetch.Object(), b.unnamed || !known
	case ast.KindStaticCall:
		b.callsClass = true
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		name, known := codex.MemberName(call.Name(), a.src.Text)
		b.methods, b.object, b.unnamed = append(b.methods, name), call.Object(), b.unnamed || !known
	}
}

func (b *bodyNames) writes(target ast.Expr, a *Analyzer) {
	if name, known, ok := a.writtenProperty(target); ok {
		b.written, b.writesUnnamed = append(b.written, name), b.writesUnnamed || !known
	}
}

func among(names []string, name string) bool {
	_, found := slices.BinarySearch(names, name)
	return found
}

// anyMember tells whether the body may use a member of a variable that it does not name.
func (b *bodyNames) anyMember(variable string) bool {
	return b.open || b.unnamed || among(b.whole, variable)
}

// anyMembers tells whether the body may use members that it does not name, or names so many
// that all are looked at sooner.
func (b *bodyNames) anyMembers() bool {
	return b.open || b.unnamed || b.callsClass || len(b.methods) > 1 || len(b.properties) > scannedPaths
}

// keepThis gives a lambda what is known of $this where it is made: of a property that may
// change only where it runs at once and does not write the property itself.
func (a *Analyzer) keepThis(s, from *scope, b *bodyNames, atOnce bool) {
	outer, _ := from.get(token.TextThis)
	inner, _ := s.get(token.TextThis)
	if !types.Equal(outer.typ, inner.typ) {
		return
	}
	a.keepGuards(s, from, token.TextThis, b)
	if !a.fn.inClass {
		return
	}
	atOnce = atOnce && a.leavesMembers(b)
	kept := func(v variable, property string) {
		if a.settledProperty(a.fn.class, v) || atOnce && !v.maybe && (b.unnamed || among(b.properties, property)) && !among(b.written, property) {
			s.put(v)
		}
	}
	if !from.vars.manyPaths() || b.anyMember(token.TextThis) {
		for _, v := range from.vars.of(pathVariable) {
			if property, own := strings.CutPrefix(v.name, thisMember); own {
				kept(*v, property)
			}
		}
		return
	}
	for _, property := range b.properties {
		a.keyBuf = append(append(a.keyBuf[:0], thisMember...), property...)
		if at := from.findKey(a.keyBuf); at >= 0 && from.vars.at(at).path {
			kept(*from.vars.at(at), property)
		}
	}
}

// leavesMembers tells whether a lambda that runs at once finds the members that its body does
// not write as they are where it is made.
func (a *Analyzer) leavesMembers(b *bodyNames) bool {
	return a.strict&StrictCallees == 0 && !a.infersAsPsalm() && !b.writesUnnamed
}

// staysAtOnce tells whether a path leads to the same object when a lambda runs at once.
func (a *Analyzer) staysAtOnce(b *bodyNames, path string) bool {
	return a.leavesMembers(b) && !slices.ContainsFunc(b.written, func(property string) bool { return readsProperty(path, property) })
}

// setThis gives $this of a lambda that holds all of the scope it is made in. The other names
// of what $this was stay linked where the body can tell.
func (s *scope) setThis(t valued, b *bodyNames) {
	if b.open || !s.vars.manyPaths() || s.vars.count(markedVariable) == 0 {
		s.set(token.TextThis, t)
		return
	}
	s.variableWritten(token.TextThis)
	s.doubtItems(token.TextThis)
	s.replacingAmong(s.pushAliasesReaching(token.TextThis, b.variables), token.TextThis, func() { s.setVariable(token.TextThis, t) })
}

// keepAliases gives a lambda which of the names it may use are of one object where it is made.
// Variables stay so when it runs, but a property may hold another object by then, unless the
// lambda runs at once and leaves it alone.
func (a *Analyzer) keepAliases(s, from *scope, b *bodyNames, atOnce bool) {
	if from.vars.count(markedVariable) == 0 {
		return
	}
	outer, _ := from.get(token.TextThis)
	inner, bound := s.get(token.TextThis)
	bound = bound && types.Equal(outer.typ, inner.typ)
	var takenBuf [aliasBuffer]string
	taken := takenBuf[:0]
	for _, name := range b.variables {
		if s.find(name) >= 0 && (bound || name != token.TextThis) {
			taken = append(taken, name)
		}
	}
	if bound && len(taken) > 0 && !slices.Contains(taken, token.TextThis) {
		taken = append(taken, token.TextThis)
	}
	usable := func(path string) bool {
		root := aliasRoot(path)
		return slices.Contains(taken, root) && b.mayRead(root, path[len(root):])
	}
	edges := a.pushAliasesTaken(from, taken, b.properties)
	defer from.popAliases(edges)
	var keyBuf [aliasBuffer]string
	keys := keyBuf[:0]
	for _, e := range edges {
		for _, side := range [...]string{e.side, e.other} {
			if usable(side) && !slices.Contains(keys, side) {
				keys = append(keys, side)
			}
		}
	}
	stays := func(path string) bool { return !readsMember(path) || atOnce && a.staysAtOnce(b, path) }
	for _, key := range keys {
		held := s.pushAliasesJoined(key)
		linked := s.pushAliasClass(key, held)
		class := s.pushAliasClass(key, edges)
		for _, same := range class[1:] {
			if !usable(same.key) || slices.ContainsFunc(linked, func(o aliasedObject) bool { return o.key == same.key }) {
				continue
			}
			trust := same.aliasTrust
			if !stays(key) || !stays(same.key) {
				trust = trust.through(aliasTrust{partly: true})
			}
			s.linkObjects(key, same.key, trust)
		}
		s.popAliasClass(class)
		s.popAliasClass(linked)
		s.popAliases(held)
	}
}

// mayRead tells whether the body may read what is behind a variable.
func (b *bodyNames) mayRead(variable, rest string) bool {
	if b.anyMember(variable) || strings.Contains(rest, token.TextLeftParen) {
		return true
	}
	for property, behind, more := nextProperty(rest); more; property, behind, more = nextProperty(behind) {
		if !among(b.properties, property) {
			return false
		}
	}
	return true
}

// keepGuards gives a lambda which methods an object is known to have, of those it may call.
func (a *Analyzer) keepGuards(s, from *scope, object string, b *bodyNames) {
	if b.anyMember(object) {
		s.copyMethodGuards(from, object, object)
		return
	}
	for _, method := range b.methods {
		a.keyBuf = appendMethodGuard(a.keyBuf[:0], object, method)
		if at := from.findKey(a.keyBuf); at >= 0 && from.vars.at(at).path {
			s.narrowPath(from.vars.at(at).name, valued{})
		}
	}
}
