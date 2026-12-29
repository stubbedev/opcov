package analyzer

import (
	"bytes"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	// givenParts and givenDepth are how much of what a call passes a body is read with.
	givenParts = 8
	givenDepth = 2
	// givenNesting is how many calls that each hand on what they are given are followed.
	givenNesting = 3
	givenBytes   = 1 << 12
	// privateBytes is less, as the class tells of a private method what all calls make of it.
	privateBytes = 1 << 10
)

// looseReturn is a body that returns something of which more is known once the parameters are
// known that it follows from.
type looseReturn struct {
	body    declared
	follows []string
	// joined is what the parameters of a private method hold for all calls, which it says nothing
	// to pass again.
	joined []givenParam
}

func (l *looseReturn) tells(name string, passed types.Type) bool {
	return !slices.ContainsFunc(l.joined, func(p givenParam) bool { return p.name == name && !p.typ.IsNil() && types.Equal(p.typ, passed) })
}

type givenParam struct {
	name string
	typ  types.Type
}

// givenParams are what the body of a member is read with for the calls that pass just that.
// Nothing else of the member has the key.
type givenParams struct {
	member codex.Member
	key    string
	params []givenParam
	nested int
}

func (g *givenParams) named() string {
	if g == nil {
		return token.TextNone
	}
	return g.key
}

func (g *givenParams) of(m codex.Member) bool { return g != nil && g.member == m }

func (g *givenParams) depth() int {
	if g == nil {
		return 0
	}
	return g.nested
}

// looseIn gives a body to be read again with what a call passes. A class is read until its
// properties settle, and bodies that call each other until all of them do: what they pass
// changes meanwhile, and following that costs more than it tells.
func (a *Analyzer) looseIn(d declared, follows []string) *looseReturn {
	if len(follows) == 0 || a.inferred.reader != nil {
		return nil
	}
	if given := a.inferred.given; !given.of(d.member) && (given.depth() >= givenNesting || a.inferred.reading.uncertain()) {
		a.inferred.withheld = true
		return nil
	}
	return &looseReturn{body: d, follows: follows}
}

// returnedGiven reads a body with what a call passes, and gives what it then returns.
func (a *Analyzer) returnedGiven(loose *looseReturn, c callee, args []argument, matched []pairing) types.Type {
	if loose == nil || len(args) == 0 {
		return types.Type{}
	}
	var few [fewTargets]givenParam
	params, passed := few[:0], slotValue{}
	for _, p := range c.params {
		if !undeclaredParam(p) || !slices.Contains(loose.follows, p.name) {
			continue
		}
		v := a.passedFor(p, args, matched)
		if t := a.keptGiven(a.namingClass(p, v.typ, matched)); !t.IsNil() && loose.tells(p.name, t) {
			params = append(params, givenParam{name: p.name, typ: t})
			passed.overflows |= v.overflows & overflowsTyped
			passed.doubted, passed.missable = passed.doubted || v.doubted, passed.missable || v.missable
		}
	}
	if len(params) == 0 {
		return types.Type{}
	}
	d := loose.body
	if d.given = a.keepGiven(d.member, params); d.given.depth() > givenNesting {
		return types.Type{}
	}
	found := a.inferenceOf(d)
	if found == nil || found.typ.IsNil() {
		return types.Type{}
	}
	passed.overflows |= found.overflows & overflowsTyped
	passed.doubted, passed.missable = passed.doubted || found.doubted, passed.missable || found.missable
	a.inferredSource(passed)
	return a.provenUnions(a.arena.Import(found.typ))
}

// namingClass keeps which class a string names that a call passes.
func (a *Analyzer) namingClass(p parameter, passed types.Type, matched []pairing) types.Type {
	at := slices.IndexFunc(matched, func(m pairing) bool { return m.param.name == p.name })
	if at < 0 || passed.IsNil() || matched[at].arg.typ.Kind() != types.KindStringLit {
		return passed
	}
	name := matched[at].arg.typ.Literal()
	if k, ok := a.classNamed(name); !ok || k.Name() != name {
		return passed
	}
	return a.arena.ClassStringLit(name)
}

// keptGiven leaves out what says nothing, and what says so much that few calls pass the same.
func (a *Analyzer) keptGiven(t types.Type) types.Type {
	if isUnknown(t) || holdsStandIn(t) || holdsClosureMarker(t) || t.WiderThan(givenParts) || types.ArrayDepth(t) > givenDepth {
		return types.Type{}
	}
	return t
}

// keepGiven gives what a body is read with. One that passes itself what it was given is not
// nested any deeper by that.
func (a *Analyzer) keepGiven(m codex.Member, params []givenParam) *givenParams {
	outer := a.inferred.given
	if outer.of(m) && slices.EqualFunc(outer.params, params, func(held, passed givenParam) bool {
		return held.name == passed.name && bytes.Equal(appendGivenKey(nil, held.typ), appendGivenKey(nil, passed.typ))
	}) {
		return outer
	}
	arena := types.NewArena()
	kept := &givenParams{member: m, params: slices.Clone(params), nested: outer.depth() + 1}
	key := []byte{byte(kept.nested)}
	for i, p := range params {
		kept.params[i].typ = arena.Import(p.typ)
		key = append(appendGivenKey(append(append(key, p.name...), 0), p.typ), 0)
	}
	arena.Freeze()
	kept.key = string(key)
	return kept
}

// appendGivenKey appends what tells a type from all others: the way it is written leaves out
// how exactly the class of an object is known and whether a union is lenient.
func appendGivenKey(key []byte, t types.Type) []byte {
	key = t.AppendTo(key)
	t.Walk(func(atom types.Type) bool {
		key = append(key, byte(atom.Kind()))
		if atom.Kind() == types.KindNamed {
			key = append(key, byte(atom.Late()))
		}
		if atom.Instance() || atom.Benevolent() {
			key = append(key, 0)
		}
		return true
	})
	return key
}

// setGiven has the parameters hold what the call passes.
func (a *Analyzer) setGiven(d declared, s *scope) {
	if d.given == nil {
		return
	}
	for _, p := range d.given.params {
		s.set(p.name, documented(a.arena.Import(p.typ)))
	}
}

// followsParams gives the undeclared parameters from which it follows what a body returns,
// where more may be known of that than what was found.
func (a *Analyzer) followsParams(d declared, said telling) []string {
	if d.left != (leftParam{}) || d.included != nil || a.inferred.reader != nil {
		return nil
	}
	if said == toldAll {
		return nil
	}
	if span := d.member.Span(); span.End-span.Start > givenBytes {
		return nil
	}
	params := slices.DeleteFunc(slices.Clone(a.declaredParams(d)), func(p parameter) bool { return !undeclaredParam(p) })
	if len(params) == 0 {
		return nil
	}
	body := a.followedBody(d)
	if body.IsNil() {
		return nil
	}
	if holdsStatics(body.Node()) {
		return nil
	}
	r := returnSources{a: a, body: d, pastCalls: said == toldLittle}
	ast.WalkOwnCode(body.Node(), r.returned)
	for known := -1; known < len(r.names.names); {
		known = len(r.names.names)
		ast.WalkOwnCode(body.Node(), r.assigned)
	}
	var follows []string
	for _, p := range params {
		if r.names.has(p.name) {
			follows = append(follows, p.name)
		}
	}
	return follows
}

// followsKey is a method, and how much is known of what it returns.
type followsKey struct {
	member codex.Member
	said   telling
}

// followsPrivately is followsParams for a private method, which many calls may ask for.
func (a *Analyzer) followsPrivately(d declared, said telling) []string {
	key := followsKey{member: d.member, said: said}
	follows, known := a.privateFollows[key]
	if !known {
		follows = a.followsParams(d, said)
		a.privateFollows[key] = follows
	}
	return follows
}

// telling is how much is known of what a body returns whatever it is given.
type telling uint8

const (
	toldAll telling = iota
	// toldKinds is a union that was worked out, of which the call may give one member only.
	toldKinds
	toldLittle
)

func told(t types.Type) telling {
	if isUnknown(t) {
		return toldLittle
	}
	said := toldAll
	t.Walk(func(atom types.Type) bool {
		switch {
		case isStandIn(atom):
			return false
		case atom.Kind() == types.KindMixed, atom.Kind() == types.KindObject:
			said = toldLittle
		case atom.Benevolent():
			said = max(said, toldKinds)
		}
		return said != toldLittle
	})
	return said
}

// holdsStatics tells whether a body keeps something from one call to the next, which another
// call may have passed.
func holdsStatics(body ast.Node) bool {
	found := false
	ast.WalkOwnCode(body, func(n ast.Node) bool {
		found = found || n.Kind() == ast.KindStatic
		return !found
	})
	return found
}

func (a *Analyzer) followedBody(d declared) ast.Block {
	if d.kind == FunctionCall {
		return declarationAt[ast.FunctionDecl](a.tree, d.member.Span()).Body()
	}
	return declarationAt[ast.Method](a.tree, d.member.Span()).Body()
}

// returnSources are the variables that what a body returns is made of.
type returnSources struct {
	a     *Analyzer
	body  declared
	names aliasedNames
	// pastCalls tells that what a call is given matters too, not only what is used as it is.
	pastCalls bool
}

func (r *returnSources) returned(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindReturn:
		r.from(ast.Narrow[ast.Return](n).Value())
	case ast.KindYield:
		r.from(ast.Narrow[ast.Yield](n).Key())
		r.from(ast.Narrow[ast.Yield](n).Value())
	}
	return true
}

func (r *returnSources) assigned(n ast.Node) bool {
	var value ast.Expr
	switch n.Kind() {
	case ast.KindAssign:
		value = ast.Narrow[ast.Assign](n).Value()
	case ast.KindForeach:
		value = ast.Narrow[ast.Foreach](n).Subject()
	default:
		return true
	}
	codex.WriteTargets(n, func(target ast.Expr) {
		if v, ok := root(target); ok && r.names.has(ast.VariableName(r.a.src.Text, v)) {
			r.from(value)
		}
	})
	return true
}

func (r *returnSources) from(e ast.Expr) {
	if e.IsNil() {
		return
	}
	ast.Walk(e.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindVariable:
			r.names.add(ast.VariableName(r.a.src.Text, ast.Narrow[ast.Variable](n)))
		case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall:
			return r.pastCalls && !r.again(n)
		}
		return true
	})
}

// again tells whether a call seems to run the same body. What it is given tells no more there
// than what the first call was.
func (r *returnSources) again(n ast.Node) bool {
	name := lexer.LastSegment(r.body.member.Name())
	switch n.Kind() {
	case ast.KindCall:
		fetch, named := ast.As[ast.ConstFetch](ast.Narrow[ast.Call](n).Callee())
		return named && r.body.kind == FunctionCall && strings.EqualFold(lexer.LastSegment(fetch.Name().Span().Text(r.a.src.Text)), name)
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](n)
		called, named := codex.MemberName(call.Name(), r.a.src.Text)
		return named && codex.IsThis(call.Object(), r.a.src.Text) && strings.EqualFold(called, name)
	}
	return false
}
