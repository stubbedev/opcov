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

const (
	inferredRounds = 6
	preciseRounds  = 2
	inferredBytes  = 1 << 16
	receiversRead  = 16
)

func (a *Analyzer) infersUndeclared() bool { return a.features&FeatureInferUndeclared != 0 }

// returnedBy gives the type a function or method returns: the declared one, or
// what its body gives when it is certain that this body runs, which may follow from the arguments.
func (a *Analyzer) returnedBy(d declared) (types.Type, *looseReturn) {
	t := a.returnType(d)
	switch {
	case !a.infersUndeclared():
		return t, nil
	case d.kind != FunctionCall && a.leavesItemsUntold(d.look, t):
		return a.withItemsTold(d, t), nil
	case !t.IsNil():
		return t, nil
	}
	if !a.runsReadably(d) {
		a.inferred.late = a.inferred.late || !d.exact && ofOwnObject(d)
		return types.Type{}, nil
	}
	if d.kind != FunctionCall {
		if held, told := a.returnedInClass(d); told {
			return a.returnedPrivately(d, held)
		}
	}
	found := a.inferenceOf(d)
	runs := d
	if found != nil && found.late {
		if own, received := a.returnedAsReceived(d); own != nil {
			found, runs = own, received
		}
	}
	if found == nil {
		return types.Type{}, nil
	}
	return a.returnedFound(runs, found)
}

func (a *Analyzer) returnedFound(runs declared, found *inference) (types.Type, *looseReturn) {
	loose := a.looseIn(runs, found.follows)
	if found.typ.IsNil() {
		return types.Type{}, loose
	}
	a.inferredSource(slotValue{overflows: found.overflows & overflowsTyped, doubted: found.doubted, missable: found.missable})
	return a.provenUnions(a.arena.Import(found.typ)), loose
}

// returnedAsReceived gives what the method returns that the object runs of which the very class is
// known, if that tells more. Where only the object of the code around the call is, it notes that.
func (a *Analyzer) returnedAsReceived(d declared) (*inference, declared) {
	received, ok := a.asReceived(d)
	if !ok {
		a.inferred.late = a.inferred.late || ofOwnObject(d)
		return nil, d
	}
	if own := a.inferenceOf(received); own != nil && (!own.typ.IsNil() || len(own.follows) > 0) {
		return own, received
	}
	return nil, d
}

// returnedPrivately gives what a private method returns of which the class tells what all calls
// make of it: more, where the class of the object is known or the arguments decide.
func (a *Analyzer) returnedPrivately(d declared, held slotValue) (types.Type, *looseReturn) {
	var loose *looseReturn
	if a.inferred.reader == nil && told(held.typ) != toldAll {
		if heirs, known := a.cb.Heirs(d.look.Declaring().Name()); known && heirs > 0 && heirs <= receiversRead && a.asksObject(d) {
			if own, received := a.returnedAsReceived(d); own != nil && !own.typ.IsNil() {
				return a.returnedFound(received, own)
			} else if own != nil {
				loose = a.looseIn(received, own.follows)
			}
		}
		if loose == nil {
			loose = a.loosePrivately(d, held.typ)
		}
	}
	a.inferredSource(held)
	return a.provenUnions(held.typ), loose
}

// asksObject tells whether it matters to a method of which class the object is, as it does more
// with it than to reach its properties.
func (a *Analyzer) asksObject(d declared) bool {
	asks, known := a.askingObject[d.member]
	if known || d.member.File() != a.file {
		return asks || !known
	}
	ast.Walk(a.followedBody(d).Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindPropertyFetch:
			fetch := ast.Narrow[ast.PropertyFetch](n)
			return asks || !codex.IsThis(fetch.Object(), a.src.Text) || fetch.Name().Kind() != ast.KindIdentifierExpr
		case ast.KindVariable:
			asks = asks || codex.IsThis(ast.Narrow[ast.Variable](n).Expr(), a.src.Text)
		case ast.KindName:
			asks = asks || strings.EqualFold(n.Span().Text(a.src.Text), token.TextStatic)
		}
		return !asks
	})
	a.askingObject[d.member] = asks
	return asks
}

// loosePrivately gives a private method to be read again for a call that may pass a parameter
// something that says more than its class knows of it, which joins what all calls pass. Bodies
// that are read for one call follow no others.
func (a *Analyzer) loosePrivately(d declared, returned types.Type) *looseReturn {
	if span := d.member.Span(); a.inferred.given != nil || d.member.File() != a.file || span.End-span.Start > privateBytes {
		return nil
	}
	params, joined := a.declaredParams(d), []givenParam(nil)
	for i, p := range params {
		if !undeclaredParam(p) {
			continue
		}
		if held, _ := a.inferredIn(a.fn.class, memberSlot{d.look.Member(), firstParamSlot + i}); held.typ.IsNil() || told(held.typ) != toldAll {
			joined = append(joined, givenParam{name: p.name, typ: held.typ})
		}
	}
	if len(joined) == 0 {
		return nil
	}
	loose := a.looseIn(d, a.followsPrivately(d, told(returned)))
	if loose != nil {
		loose.joined = joined
	}
	return loose
}

// leavesItemsUntold tells whether a private method says of what it returns only that it is an
// array, so that its class tells what the array holds.
func (a *Analyzer) leavesItemsUntold(look codex.Lookup, returned types.Type) bool {
	if returned.Kind() != types.KindArray || !takesInferred(look) {
		return false
	}
	return isUnknown(returned.Value()) && !returned.Value().Explicit()
}

func (a *Analyzer) withItemsTold(d declared, returned types.Type) types.Type {
	if !a.runsReadably(d) {
		return returned
	}
	held, told := a.returnedInClass(d)
	if !told || !a.tellsItems(held.typ) {
		return returned
	}
	a.inferredSource(held)
	return a.provenUnions(held.typ)
}

// tellsItems tells whether every item of the arrays is one of what they are found to hold. An
// array that holds arrays beside other values has a few keys for each, which its type does not
// tell apart.
func (a *Analyzer) tellsItems(arrays types.Type) bool {
	return a.allOf(arrays, func(atom types.Type) bool {
		if !isArray(atom) {
			return false
		}
		if atom.Kind() == types.KindShape {
			return true
		}
		item := atom.Value()
		return !isUnknown(item) && (a.allOf(item, isArray) || !a.anyOf(item, isArray))
	})
}

// provenUnions takes the leniency from what inference found where the proof rules ask for
// every member of a union.
func (a *Analyzer) provenUnions(t types.Type) types.Type {
	if a.strict&StrictBuiltins == 0 || a.inferred.reading != nil {
		return t
	}
	return a.arena.Strict(t)
}

func (a *Analyzer) runsReadably(d declared) bool {
	m := d.member
	if m.Origin() != codex.Declared || m.Flags()&symbols.Abstract != 0 {
		return false
	}
	if d.kind == FunctionCall {
		return a.cb.OnlyFunction(m.Name()) && a.readsShort(m)
	}
	return d.exact && !constructor(m) && d.look.Declaring().Kind() != symbols.Interface && a.inheritsCertainly(d) &&
		a.visible(d.class, d.look, d.look.Visibility()) &&
		a.readsShort(m)
}

// inheritsCertainly tells whether no other declaration of a class can give the object
// another method.
func (a *Analyzer) inheritsCertainly(d declared) bool {
	declaring := d.look.Declaring()
	if !a.cb.OnlyClass(d.class.Name()) || !a.cb.OnlyClass(declaring.Name()) {
		return false
	}
	for above := range d.class.Ancestors() {
		if above.Kind() == symbols.Class && !a.cb.OnlyClass(above.Name()) && a.cb.Extends(above.Name(), declaring.Name()) {
			return false
		}
	}
	return true
}

// ofOwnObject tells whether a method is called on the object that the code around
// the call runs on.
func ofOwnObject(d declared) bool {
	return d.kind != FunctionCall && d.receiver.Kind() == types.KindNamed && d.receiver.Late() != types.Exact
}

// asReceived gives a method as an object runs it of which the very class is known. What
// many classes inherit is read once for all of them.
func (a *Analyzer) asReceived(d declared) (declared, bool) {
	if d.kind == FunctionCall {
		return declared{}, false
	}
	declaring := d.look.Declaring()
	if d.received || declaring.Kind() != symbols.Class || d.member.Flags()&symbols.Static != 0 || d.receiver.Kind() != types.KindNamed {
		return declared{}, false
	}
	k, ok := a.classNamed(d.receiver.Class())
	if !ok || !d.receiver.Instance() && !final(k.Decl()) || k.Decl().NumTemplates() > 0 {
		return declared{}, false
	}
	if heirs, known := a.cb.Heirs(declaring.Name()); !known || heirs > receiversRead {
		return declared{}, false
	}
	d.class, d.received = k, true
	return d, a.inheritsCertainly(d)
}

// readsShort asks for the file before it looks at the size, which changes with the
// body.
func (a *Analyzer) readsShort(m codex.Member) bool {
	return a.readable(m.File()) && m.Span().End-m.Span().Start <= inferredBytes
}

// file gives where the body is.
func (d declared) file() *codex.File {
	if d.included != nil {
		return d.included
	}
	return d.member.File()
}

func inferredKeyOf(d declared) inferredKey {
	if d.included != nil {
		return inferredKey{included: d.included}
	}
	if d.kind == FunctionCall {
		return inferredKey{member: d.member, left: d.left, given: d.given.named()}
	}
	declaring := d.look.Declaring()
	if d.received || declaring.Kind() == symbols.Trait {
		return inferredKey{class: d.class.Name(), member: d.member, received: d.received, left: d.left, given: d.given.named()}
	}
	return inferredKey{class: declaring.Name(), member: d.member, left: d.left, given: d.given.named()}
}

func (a *Analyzer) inferenceOf(d declared) *inference {
	return a.inferenceFor(neededInference{body: bodyRun(d)})
}

// bodyRun leaves of a call what tells which body runs.
func bodyRun(d declared) declared {
	return declared{member: d.member, look: d.look, class: d.class, name: d.name, kind: d.kind, exact: d.exact, received: d.received, given: d.given, ok: true}
}

// inferBody reads the body, and adds what it returns to what is known before the change.
// That it returns something unknown it holds back while that may be for want of what others
// give. The only bool that a body returns stays that one, but doubted, so that no condition
// is called decided by it.
func (a *Analyzer) inferBody(d declared, in Input, before *inference, change int) (gives *inference, holdsBack bool) {
	a.arena.Reset()
	a.begin(in)
	a.inferred.late = false
	a.inferred.shared.visited.Add(1)
	returned, ok := a.returnedFrom(d)
	gives = &inference{late: before.late || a.inferred.late}
	if !ok || a.inferred.stopped() {
		return gives, false
	}
	gives.follows = a.followsParams(d, told(returned.typ))
	was := a.arena.Import(before.typ)
	t := a.grown(was, returned.typ, change)
	if a.inferred.strict || strictUnion(was) {
		t = a.withoutLeniency(t)
	}
	if onlyBool(before.typ, returned.typ) {
		t, returned.doubted = returned.typ, true
	}
	if (isUnknown(t) || a.inferred.withheld && told(t) == toldLittle) && a.inferred.reading.uncertain() {
		return before, true
	}
	if !settles(was, t, change) {
		return gives, false
	}
	gives.typ, gives.overflows, gives.doubted, gives.missable = t, before.overflows|returned.overflows, before.doubted || returned.doubted, before.missable || returned.missable
	if types.Equal(was, t) && gives.overflows == before.overflows && gives.doubted == before.doubted && gives.missable == before.missable && gives.late == before.late && slices.Equal(gives.follows, before.follows) {
		return before, false
	}
	gives.typ = keptApart(t)
	return gives, false
}

// onlyBool tells whether what is found is a bool of one value, and nothing else was before.
func onlyBool(before, found types.Type) bool {
	return isBoolLit(found) && (before.Kind() == types.KindNever || types.Equal(before, found))
}

// settles tells whether something is known of what changed so often. Nothing is of what
// goes on changing.
func settles(before, t types.Type, change int) bool {
	return !isUnknown(t) && (change < inferredRounds || types.Equal(before, t))
}

// grown adds what is found in a round to what was known before. After the first
// rounds it gives up what goes on growing: arrays that hold what they are in get no
// deeper.
func (a *Analyzer) grown(before, found types.Type, round int) types.Type {
	t := a.arena.Inferred(a.arena.Widen(before, found))
	if round <= preciseRounds {
		return t
	}
	t = a.arena.Inferred(a.widened(before, t))
	if depth, deeper := deepened(before, t); deeper {
		return a.arena.Flattened(t, depth)
	}
	return t
}

// deepened tells whether a type holds arrays deeper than the one before, and how deep
// that one does.
func deepened(before, t types.Type) (depth int, deeper bool) {
	if types.Equal(before, t) {
		return 0, false
	}
	depth = max(1, types.ArrayDepth(before))
	return depth, types.ArrayDepth(t) > depth
}

func keptApart(t types.Type) types.Type {
	arena := types.NewArena()
	kept := arena.Import(t)
	arena.Freeze()
	return kept
}

func (a *Analyzer) returnedFrom(d declared) (valued, bool) {
	if d.included != nil {
		return a.leftByFile()
	}
	f, body, s, ok := a.followedEntry(d)
	if !ok {
		return valued{}, false
	}
	defer a.release(s)
	if d.received {
		s.set(token.TextThis, certain(a.arena.Instance(d.class.Name())))
	}
	a.inferred.shared.bodies.Add(1)
	a.inferred.shared.bytes.Add(int64(body.Span().End - body.Span().Start))
	f.followed, f.received = true, d.received
	a.inferred.declared, a.inferred.strict = a.inferred.declared[:0], false
	if d.left != (leftParam{}) {
		return a.leftFrom(f, body, d.left, s)
	}
	if a.inferred.reader == nil {
		a.setGiven(d, s)
		for _, p := range a.declaredParams(d) {
			if held, _ := s.get(p.name); strictUnion(held.typ) {
				a.inferred.declared = append(a.inferred.declared, held.typ)
			}
		}
		a.bindStandIns(d, body.Node(), s)
	}
	a.body(f, body, s)
	returned := a.flow.result
	if isVoid(returned.typ) {
		returned = certain(a.arena.Null())
	}
	return returned, true
}

// inferredParams are the types to keep of what a closure is called with.
func (a *Analyzer) inferredParams(given []types.Type) []types.Type {
	if !a.infersUndeclared() {
		return given
	}
	kept := make([]types.Type, len(given))
	for i, t := range given {
		if !t.IsNil() {
			kept[i] = a.arena.Inferred(t)
		}
	}
	return kept
}

// noteDeclared notes the union that an expression gives which somebody declared.
func (a *Analyzer) noteDeclared(e ast.Expr, t types.Type, undeclared bool) {
	if a.inferred.reading == nil || undeclared || !strictUnion(t) {
		return
	}
	switch e.Kind() {
	case ast.KindCall, ast.KindMethodCall, ast.KindStaticCall, ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
		a.inferred.declared = append(a.inferred.declared, t)
	}
}

// noteReturned tells the inference when a body returns a union that somebody declared, on its
// own or joined with others. What a call passes is found in what is made of it too.
func (a *Analyzer) noteReturned(t types.Type) {
	if a.inferred.reading == nil || a.inClosure() || a.inferred.strict {
		return
	}
	if a.inferred.given == nil {
		a.inferred.strict = a.joinsDeclared(t)
		return
	}
	t.Walk(func(part types.Type) bool {
		a.inferred.strict = a.inferred.strict || a.joinsDeclared(part)
		return !a.inferred.strict
	})
}

func (a *Analyzer) joinsDeclared(t types.Type) bool {
	return t.IsUnion() && slices.ContainsFunc(a.inferred.declared, func(declared types.Type) bool {
		return a.allOf(declared, func(atom types.Type) bool {
			return a.anyOf(t, func(given types.Type) bool { return types.Equal(given, atom) })
		})
	})
}

func strictUnion(t types.Type) bool { return t.IsUnion() && !t.Benevolent() }

// leftOpen makes the union lenient that a builtin gives when it depends on an unknown value
// which of its members it returns.
func (a *Analyzer) leftOpen(result types.Type, args []argument) types.Type {
	if !slices.ContainsFunc(args, func(arg argument) bool { return isUnknown(arg.typ) }) {
		return result
	}
	return a.workedOut(result)
}

// workedOut makes a union lenient in an inference that follows from what a call passes and not
// from what a builtin declares.
func (a *Analyzer) workedOut(result types.Type) types.Type {
	if a.inferred.reading == nil || !strictUnion(result) {
		return result
	}
	return a.arena.Benevolent(result)
}
