package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// keptKey names a variable that code elsewhere still refers to. It holds what
// that code may write to it.
const keptKey = "\\kept\\"

func isKeptKey(name string) bool { return strings.HasPrefix(name, keptKey) }

// referencesKept marks the variables given by reference to a function that keeps
// referring to them.
func (a *Analyzer) referencesKept(d declared, args []argument, s *scope) {
	if a.strict&StrictAliases == 0 || !d.ok {
		return
	}
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if !ok || p.Doc()&codex.KeptByReference == 0 {
			continue
		}
		v, ok := ast.As[ast.Variable](arg.value)
		if !ok {
			continue
		}
		written := a.arena.Mixed(types.MixedAny)
		if native := p.Native(); p.Doc()&codex.KeptUntyped == 0 && !native.IsNil() {
			written = a.boundNative(native, nil, callee{receiver: d.receiver, class: d.class})
		}
		s.put(variable{name: s.arena.Text(keptKey, ast.VariableName(a.src.Text, v)), valued: documented(written), path: true})
	}
}

// keptWritten adds to each variable that code elsewhere refers to what that code
// may have written.
func (a *Analyzer) keptWritten(s *scope) {
	var keptBuf [aliasBuffer]variable
	kept := keptBuf[:0]
	for _, v := range s.vars {
		if isKeptKey(v.name) {
			kept = append(kept, v)
		}
	}
	for _, v := range kept {
		name := v.name[len(keptKey):]
		held, ok := s.get(name)
		if !ok {
			continue
		}
		s.set(name, documented(a.unionOf(held.typ, v.typ)))
		if held.maybe {
			s.possibly(name)
		}
	}
}

// letGo ends what code elsewhere can write to a variable that refers to
// something else from here on.
func (s *scope) letGo(name string) {
	s.vars = slices.DeleteFunc(s.vars, func(v variable) bool { return isKeptKey(v.name) && v.name[len(keptKey):] == name })
}

// referencesLent forgets what the variables hold that an array given to a call
// refers to: a copy of the array still refers to them.
func (a *Analyzer) referencesLent(d declared, args []argument, s *scope) {
	if len(s.references) == 0 || a.strict&StrictAliases == 0 || a.keepsState(d, args) {
		return
	}
	var nameBuf [aliasBuffer]string
	lent := nameBuf[:0]
	for _, arg := range args {
		lent = a.appendLent(lent, arg.value, s)
	}
	for _, name := range lent {
		s.assignCell(name, documented(a.arena.Mixed(types.MixedAny)))
	}
}

func (a *Analyzer) appendLent(names []string, given ast.Expr, s *scope) []string {
	a.quiet++
	defer func() { a.quiet-- }()
	for _, slots := range a.referencedSlots(token.TextNone, given, s) {
		for _, r := range s.references {
			if slots.covers(r.slot, false) != absent {
				names = append(names, r.name)
			}
		}
	}
	return names
}

func (a *Analyzer) lendsReferences(args ast.ArgList, s *scope) bool {
	if len(s.references) == 0 {
		return false
	}
	var nameBuf [aliasBuffer]string
	for _, arg := range args.Args().All() {
		if len(a.appendLent(nameBuf[:0], arg.Value(), s)) > 0 {
			return true
		}
	}
	return false
}

// globalAssigned follows a write through $GLOBALS to the variables that a global
// statement bound.
func (a *Analyzer) globalAssigned(target ast.Expr, value valued, s *scope) {
	if len(a.fn.globals) == 0 || a.strict&StrictAliases == 0 {
		return
	}
	d, ok := ast.As[ast.ArrayDimFetch](target)
	if !ok {
		return
	}
	for inner, nested := ast.As[ast.ArrayDimFetch](d.Array()); nested; inner, nested = ast.As[ast.ArrayDimFetch](d.Array()) {
		d, value = inner, documented(a.arena.Mixed(types.MixedAny))
	}
	if v, ok := ast.As[ast.Variable](d.Array()); !ok || ast.VariableName(a.src.Text, v) != token.TextGlobals {
		return
	}
	written, literal := ast.StringValue(d.Dim(), a.src.Text)
	for _, name := range a.fn.globals {
		switch {
		case !literal:
			s.set(name, documented(a.arena.Mixed(types.MixedAny)))
		case name == written:
			s.set(name, value)
		}
	}
}
