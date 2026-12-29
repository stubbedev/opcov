package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// included lets the code of a file do to the variables here what it does. A file that is
// known writes the variables that it names, and any other one may write all of them. It gives
// the value of the expression.
func (a *Analyzer) included(e ast.Include, s *scope) types.Type {
	does, known := a.cb.Included(a, a.file.Path(), e.Span())
	a.notesIncluded(does, known)
	if !known {
		a.unknownRan(s)
		return types.Type{}
	}
	read := a.readIncluded(does.File)
	s.ended = s.ended || read.ends && includesAgain(e.Token())
	if does.Effects {
		s.dropPath(bufferKey)
		a.anythingRan(s)
		for _, names := range does.Names {
			for _, name := range names {
				a.reachedWritten(name, s)
			}
		}
	}
	leave := func(use codex.NameUse, unknown func(name string)) {
		for _, name := range does.Names[use] {
			left := a.variableOfInclude(read, name, e.Token(), s)
			if use == codex.NameWritten && !a.holdsNoObject(left.typ) {
				a.noteMark(includedObjects)
			}
			if !left.typ.IsNil() {
				a.includedLeft(name, left, s)
			} else {
				unknown(name)
			}
		}
	}
	leave(codex.NameLent, func(name string) { a.mayBeWritten(name, a.anyWritten(), s) })
	leave(codex.NameWritten, func(name string) { a.includedWrote(name, s) })
	return a.valueOfInclude(read, e.Token())
}

// notesIncluded notes which file is included, and which variables its code may write.
func (a *Analyzer) notesIncluded(does codex.Included, known bool) {
	if does.File == nil {
		a.noteUnknown(UseInclude, doubt{why: UnknownFile})
	} else {
		a.noteUse(UseInclude, token.TextNone, does.File.Path())
	}
	if !known {
		a.noteMark(includedWrites)
		a.noteMark(includedObjects)
		return
	}
	if does.Effects {
		a.noteMark(includedRuns)
	}
	for _, use := range [...]codex.NameUse{codex.NameWritten, codex.NameLent} {
		for _, name := range does.Names[use] {
			a.noteUse(includedWrites, token.TextNone, name)
		}
	}
}

// includedLeft sets a variable to what included code surely leaves in it.
func (a *Analyzer) includedLeft(name string, left valued, s *scope) {
	if name == token.TextThis || superglobals[name] {
		return
	}
	s.set(name, left)
	s.holderWritten(name)
}

// includedWrote leaves nothing known of a variable that included code writes. It is not
// certain to have run, nor to have written it on each path, which nobody is told of.
func (a *Analyzer) includedWrote(name string, s *scope) {
	if name == token.TextThis || superglobals[name] {
		return
	}
	if !s.surelyHolds(name) {
		a.unsetName(name, s)
		s.maySet(name)
		return
	}
	written := valued{}
	if a.strict&StrictCallees != 0 {
		written = a.anyWritten()
	}
	s.set(name, written)
	s.holderWritten(name)
}

// unknownRan lets code of which nothing is known run with the variables here.
func (a *Analyzer) unknownRan(s *scope) {
	s.dropPath(bufferKey)
	a.anythingRan(s)
	a.anyMayBeWritten(a.anyWritten(), everyName, s)
	a.reachedWritten(token.TextThis, s)
	s.extract()
}

func everyName(string) bool { return true }

// anyMayBeWritten lets the variables of some names be written.
func (a *Analyzer) anyMayBeWritten(written valued, reached func(name string) bool, s *scope) {
	for _, name := range s.names() {
		if reached(name) {
			a.mayBeWritten(name, written, s)
		}
	}
}

// mayBeWritten joins what a variable holds with what code may have written to it. Without
// StrictCallees it is only doubted.
func (a *Analyzer) mayBeWritten(name string, written valued, s *scope) {
	held, ok := s.get(name)
	if !ok || name == token.TextThis || superglobals[name] {
		return
	}
	if a.strict&StrictCallees == 0 {
		s.doubt(name)
		a.reachedWritten(name, s)
		return
	}
	s.set(name, held.with(written, a.unionOf))
	s.holderWritten(name)
	if held.maybe {
		s.possibly(name)
	}
}

// reachedWritten lets code write to what a variable leads to. Without StrictAliases that is
// only doubted.
func (a *Analyzer) reachedWritten(name string, s *scope) {
	if a.strict&StrictAliases != 0 {
		s.forget(name)
		return
	}
	s.vars.undoubtedUnder(name, func(at int) { s.vars.doubt(at) })
	a.flow.doubts = true
}
