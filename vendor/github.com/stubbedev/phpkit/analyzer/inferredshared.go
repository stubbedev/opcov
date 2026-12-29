package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// sharesItems tells whether an array of the value holds references as items,
// which whoever else holds them can write, and which of them count.
func (a *Analyzer) sharesItems(value ast.Expr, held types.Type, s *scope, counts func(slotReference) bool) bool {
	if !a.infersUndeclared() || !a.inferred.refers && s.references.live() == 0 || !held.IsNil() && !a.anyOf(held, mayHoldItems) {
		return false
	}
	shares := false
	ast.Walk(value.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindClassDecl:
			return false
		case ast.KindArrayItem:
			shares = shares || ast.Narrow[ast.ArrayItem](n).ByRef()
		case ast.KindVariable, ast.KindPropertyFetch, ast.KindStaticPropertyFetch:
			shares = shares || a.shares(ast.Narrow[ast.Expr](n), s, counts)
		}
		return !shares
	})
	return shares
}

func mayHoldItems(t types.Type) bool { return isArray(t) || !cannotHoldObject(t) }

// shares tells whether references that count are to items of what a variable or
// a property holds.
func (a *Analyzer) shares(root ast.Expr, s *scope, counts func(slotReference) bool) bool {
	container, ok := a.stateKey(root)
	if !ok {
		return false
	}
	for _, r := range s.references.within(s.vars.names.find(container)) {
		if counts(*r) {
			return true
		}
	}
	return false
}

func anyReference(slotReference) bool { return true }

// outlasts tells whether something besides a property still shares the item when
// the body has ended: of what a foreach left behind nothing does, as only its
// variable refers to the item.
func (a *Analyzer) outlasts(r slotReference, s *scope) bool {
	if !r.existing {
		return true
	}
	a.capturedWrites()
	if slices.Contains(a.fn.capturedByReference, r.name) {
		return true
	}
	for _, o := range s.references.named(s.vars.names.find(r.name)) {
		if !o.property.IsNil() && !o.equal(r.slot) {
			return true
		}
	}
	return false
}

// lendsItems is sharesItems for a value that code out of sight gets: it can
// write the properties too that share an item with anything.
func (a *Analyzer) lendsItems(value ast.Expr, held types.Type, s *scope, counts func(slotReference) bool) bool {
	if !a.sharesItems(value, held, s, counts) {
		return false
	}
	if r := a.inferred.reader; r != nil && !unreached(s) {
		for _, shared := range s.references.toProperties() {
			r.lends(shared.property)
		}
	}
	return true
}

// returnedApart gives the type of what a body returns as its callers see it.
func (a *Analyzer) returnedApart(value ast.Expr, held types.Type, s *scope) types.Type {
	if a.inferred.reading != nil && !a.inClosure() && a.lendsItems(value, held, s, func(r slotReference) bool { return !r.property.IsNil() || a.outlasts(r, s) }) {
		return a.arena.Mixed(types.MixedAny)
	}
	return held
}

// inferredStored gives up the properties whose arrays share items with what
// outlasts the method.
func (a *Analyzer) inferredStored(as ast.Assign, stored types.Type, s *scope) {
	r := a.inferred.reader
	if r == nil || unreached(s) || a.observesClosures() {
		return
	}
	if !a.placesReferences(as) && a.sharesItems(as.Value(), stored, s, anyReference) {
		codex.WriteTargets(as.Node(), r.lends)
	}
	for _, shared := range s.references.toProperties() {
		if a.outlasts(*shared, s) {
			r.lends(shared.property)
		}
	}
}

// placesReferences tells whether storeReferences follows what the assignment
// copies to where it puts it.
func (a *Analyzer) placesReferences(as ast.Assign) bool {
	if as.Op() != token.Equals || destructures(as.Target()) {
		return false
	}
	switch as.Value().Kind() {
	case ast.KindVariable, ast.KindPropertyFetch, ast.KindStaticPropertyFetch, ast.KindArrayDimFetch:
		return true
	}
	return false
}

// walksProperties tells whether a function takes a reference to each property of
// an object it is given.
func walksProperties(fn codex.Member) bool {
	name := token.ToLowerASCII(fn.Name())
	return name == functionArrayWalk || name == functionArrayWalkRecursive
}

// inferredSwept looks at code that takes a reference to each property of an
// object.
func (a *Analyzer) inferredSwept(object types.Type, at ast.Span, s *scope) {
	r := a.inferred.reader
	if r == nil || unreached(s) || a.observesClosures() {
		return
	}
	if a.mayBeOwn(object) {
		r.openAll(symbols.Property)
	}
	r.saw(missing, at)
}
