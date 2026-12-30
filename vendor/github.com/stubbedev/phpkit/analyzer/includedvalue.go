package analyzer

import (
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// includedFile is what including a file gives: a shape with the value that the file returns as
// its first item, and those it surely leaves in variables by their names. It is empty where
// that is not known.
type includedFile struct {
	found     types.Type
	overflows overflow
	// ends is of a file whose code never gets to its end nor to a return.
	ends bool
}

// readIncluded reads the code of a known file for what an include of it gives. That is
// doubted, for such a file often is configuration, which is another one elsewhere.
func (a *Analyzer) readIncluded(file *codex.File) includedFile {
	if !a.infersUndeclared() || !a.readable(file) || len(a.fileInput(file).Src) > inferredBytes {
		return includedFile{}
	}
	found := a.inferenceFor(neededInference{body: declared{included: file, ok: true}})
	switch {
	case found == nil:
		return includedFile{}
	case found.typ.Kind() == types.KindNever:
		return includedFile{ends: true}
	case found.typ.Kind() != types.KindShape:
		return includedFile{}
	}
	a.flow.doubts = true
	return includedFile{found: a.provenUnions(a.arena.Import(found.typ)), overflows: found.overflows & besideTyped}
}

func (f includedFile) at(key types.Type) valued {
	if f.found.IsNil() {
		return valued{}
	}
	for item := range f.found.Elems() {
		if types.Equal(item.Key(), key) && !isUnknown(item.Value()) {
			return documented(item.Value()).overflowing(f.overflows).doubting(true)
		}
	}
	return valued{}
}

// valueOfInclude gives the value of the include expression. Including a file only once gives
// true from the second time on.
func (a *Analyzer) valueOfInclude(f includedFile, kind token.Kind) types.Type {
	value := f.at(a.arena.IntLit(0))
	if value.typ.IsNil() {
		return types.Type{}
	}
	if !includesAgain(kind) {
		value.typ = a.arena.Union(value.typ, a.arena.True())
	}
	a.sourced = heldSource(value)
	return value.typ
}

// variableOfInclude gives what a variable holds after an include of the file. Including a file
// only once leaves it as it was from the second time on, which nobody is told of where it was
// not set.
func (a *Analyzer) variableOfInclude(f includedFile, name string, kind token.Kind, s *scope) valued {
	left := f.at(a.arena.StringLit(name))
	if left.typ.IsNil() || includesAgain(kind) {
		return left
	}
	if a.strict&StrictCallees != 0 {
		return valued{}
	}
	if held, ok := s.get(name); ok {
		return held.with(left, a.unionOf).doubting(true)
	}
	return left
}

// includesAgain tells whether a file runs that was included before.
func includesAgain(kind token.Kind) bool { return kind == token.Include || kind == token.Require }

// leftByFile runs the code of the file that is read with variables of which nothing is known.
// It gives never where that code always exits or throws.
func (a *Analyzer) leftByFile() (valued, bool) {
	program := a.tree.Program()
	a.inferred.shared.bodies.Add(1)
	a.inferred.shared.bytes.Add(int64(len(a.src.Text)))
	s := a.enterBody()
	returned, exit := len(a.flow.returned), a.fresh()
	defer a.leaveBody(s)
	defer a.release(exit)
	exit.exited = true
	a.fn = function{exit: exit, followed: true}
	s.extract()
	a.fileCode(program, s)
	if !s.exited {
		a.flow.returned = append(a.flow.returned, a.arena.IntLit(1))
		a.absorb(exit, s)
	}
	defer func() { a.flow.returned = a.flow.returned[:returned] }()
	switch {
	case exit.ended || exit.exited && !s.byTag:
		return certain(a.arena.Never()), true
	case exit.exited:
		return valued{}, false
	}
	items := []types.Type{a.arena.ShapeItem(a.arena.IntLit(0), a.orMixed(a.inferredReturn(a.flow.returned[returned:])), false)}
	var aliased aliasedNames
	for st := range program.TopLevel() {
		a.collectAliased(&aliased, st.Node())
	}
	for _, name := range exit.names() {
		if held, ok := exit.get(name); ok && !held.maybe && !held.typ.IsNil() && !aliased.has(name) {
			items = append(items, a.arena.ShapeItem(a.arena.StringLit(name), held.typ, false))
		}
	}
	return a.gatheredFrom(certain(a.arena.Shape(types.ShapeSpec{Items: items})), a.flow.overflown).doubting(a.flow.doubtful), true
}
