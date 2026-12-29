package codex

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

// fileScope is what the code of a file outside of its functions does to the variables it
// runs with, which are those of the code that includes the file. The last body names are
// those it names, by their use.
type fileScope struct {
	flags BodyFlags
	_     uint16
	uses  [numNameUses]uint32
}

// NameUse is what included code does to a variable that it names.
type NameUse uint8

const (
	// NameWritten is of a variable that it writes, or unsets.
	NameWritten NameUse = iota
	// NameLent is of one that it passes to a call, which may take it by reference.
	NameLent
	// NameRead is of one whose object it may change.
	NameRead
	numNameUses
)

func (f fileScope) named() uint32 { return f.uses[NameWritten] + f.uses[NameLent] + f.uses[NameRead] }

func (f *File) scopeNames() []bodyName {
	names := f.bodyNames()
	return names[len(names)-int(f.scope.named()):]
}

func (f *File) scopeDoesAs(other *File) bool {
	return f.scope == other.scope && slices.EqualFunc(f.scopeNames(), other.scopeNames(), func(x, y bodyName) bool {
		return f.str(text(x)) == other.str(text(y))
	})
}

type scopeName struct {
	name text
	use  NameUse
}

func (s *scanner) runsInScope(program ast.Program) {
	s.scopeNames = s.scopeNames[:0]
	name := func(target ast.Expr, use NameUse) {
		for target.Kind() == ast.KindArrayDimFetch {
			target = ast.Narrow[ast.ArrayDimFetch](target).Array()
		}
		if v, ok := ast.As[ast.Variable](target); ok {
			s.scopeNames = append(s.scopeNames, scopeName{s.intern(ast.VariableName(s.src, v)), use})
		}
	}
	for st := range program.TopLevel() {
		ast.WalkOwnCode(st.Node(), func(n ast.Node) bool { return s.runInScope(n, name) })
	}
	s.keepScopeNames()
}

func (s *scanner) runInScope(n ast.Node, name func(ast.Expr, NameUse)) bool {
	if n.Kind() == ast.KindFunctionDecl {
		return false
	}
	if n.Kind() != ast.KindInclude && changesState(n, s.src) {
		s.f.scope.flags |= RunsOutside
	}
	if asksValue(n, s.src) {
		s.f.scope.flags |= AsksValues
	}
	WriteTargets(n, func(target ast.Expr) { name(target, NameWritten) })
	for _, arg := range ast.ArgsOf(n).Args().All() {
		name(arg.Value(), NameLent)
	}
	switch n.Kind() {
	case ast.KindVariableVariable, ast.KindEval:
		s.f.scope.flags |= WritesUnnamed
	case ast.KindCall:
		if call := ast.Narrow[ast.Call](n); CallsByName(call, s.src) || readsByName(call, s.src) {
			s.f.scope.flags |= WritesUnnamed
		}
	case ast.KindVariable:
		v := ast.Narrow[ast.Variable](n)
		if ast.VariableName(s.src, v) == token.TextGlobals {
			s.f.scope.flags |= WritesUnnamed
		}
		name(v.Expr(), NameRead)
	case ast.KindCatch:
		if caught := ast.Narrow[ast.Catch](n).Var(); !caught.IsNil() {
			name(caught.Expr(), NameWritten)
		}
	case ast.KindGlobal:
		for _, v := range ast.Narrow[ast.Global](n).Vars().All() {
			name(v, NameWritten)
		}
	case ast.KindStatic:
		for _, v := range ast.Narrow[ast.Static](n).Vars().All() {
			name(v.Var().Expr(), NameWritten)
		}
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
			if use.ByRef() {
				name(use.Var().Expr(), NameWritten)
			} else {
				name(use.Var().Expr(), NameRead)
			}
		}
		return false
	}
	return true
}

// keepScopeNames keeps each name once, for the use that does the most to it.
func (s *scanner) keepScopeNames() {
	slices.SortFunc(s.scopeNames, func(x, y scopeName) int {
		return cmp.Or(cmp.Compare(x.name.at, y.name.at), cmp.Compare(x.use, y.use))
	})
	named := slices.CompactFunc(s.scopeNames, func(x, y scopeName) bool { return x.name == y.name })
	slices.SortStableFunc(named, func(x, y scopeName) int { return cmp.Compare(x.use, y.use) })
	for _, n := range named {
		s.f.bodyNames = append(s.f.bodyNames, bodyName(n.name))
		s.f.scope.uses[n.use]++
	}
}

// Included is what including a file does to the code that includes it. A file has effects
// if it may change more than the variables that it names.
type Included struct {
	File    *File
	Names   [numNameUses][]string
	Effects bool
}

// Included gives what the include at a place of a file does, with that of the files that
// file includes in turn, or tells that any of it is not known. File is there wherever it is
// known which one is included.
func (c *Codebase) Included(by BodyReader, file string, at ast.Span) (Included, bool) {
	path, ok := c.d.index.IncludedAt(file, at)
	if !ok {
		return Included{}, false
	}
	var found Included
	seen := map[string]struct{}{hostfs.Key(path): {}}
	for paths := []string{path}; len(paths) > 0; {
		path, paths = paths[len(paths)-1], paths[:len(paths)-1]
		f, ok := c.d.file(path)
		if !ok {
			return Included{File: found.File}, false
		}
		if found.File == nil {
			found.File = f
		}
		by.ReadsBodies(f)
		if f.scope.flags&WritesUnnamed != 0 {
			return Included{File: found.File}, false
		}
		found.add(f)
		table, _ := c.d.index.Table(path)
		for inc := range table.Includes() {
			if inc.Local() {
				continue
			}
			to, ok := c.d.index.IncludedAt(path, inc.Span())
			if !ok {
				return Included{File: found.File}, false
			}
			if _, known := seen[hostfs.Key(to)]; !known {
				seen[hostfs.Key(to)] = struct{}{}
				paths = append(paths, to)
			}
		}
	}
	return found, true
}

func (i *Included) add(f *File) {
	i.Effects = i.Effects || f.scope.flags != 0
	names := f.scopeNames()
	for use := range numNameUses {
		for _, name := range names[:f.scope.uses[use]] {
			i.Names[use] = append(i.Names[use], f.str(text(name)))
		}
		names = names[f.scope.uses[use]:]
	}
}

// readsByName tells whether a call may hand out variables that it does not name.
func readsByName(c ast.Call, src string) bool {
	function := calledAs(c, src)
	return strings.EqualFold(function, token.TextCompact) || strings.EqualFold(function, token.TextGetDefinedVars)
}
