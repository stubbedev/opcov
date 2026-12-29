package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

// lastNamed tells how far into the source a body may name each of its variables. What runs
// again names them to its end.
type lastNamed struct {
	names numbering
	until []uint32
	// open tells that the body may read variables it does not name, or run any of its code again.
	open bool
}

func (l *lastNamed) after(name string, at uint32) bool {
	n := l.names.find(name)
	return n != missing && l.until[n] > at
}

func (a *Analyzer) namedLast() *lastNamed {
	if a.fn.found.last != nil {
		return a.fn.found.last
	}
	l := a.freshLast()
	a.fn.found.last = l
	if l.open = a.fn.body.IsNil(); l.open {
		return l
	}
	again := uint32(0)
	ast.Walk(a.fn.body.Node(), func(n ast.Node) bool {
		l.open = l.open || a.opensScope(n)
		switch n.Kind() {
		case ast.KindGoto:
			l.open = true
		case ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindForeach:
			again = max(again, n.Span().End)
		case ast.KindVariable:
			at := l.names.number(ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](n)))
			if at == len(l.until) {
				l.until = append(l.until, 0)
			}
			l.until[at] = max(l.until[at], n.Span().End, again)
		}
		return !l.open
	})
	return l
}

func (a *Analyzer) freshLast() *lastNamed {
	n := len(a.spareLast)
	if n == 0 {
		return &lastNamed{names: newNumbering()}
	}
	l := a.spareLast[n-1]
	a.spareLast = a.spareLast[:n-1]
	return l
}

// leaveLast gives back what was found of the names in a body.
func (a *Analyzer) leaveLast() {
	if l := a.fn.found.last; l != nil {
		l.names.reset()
		l.until = l.until[:0]
		a.spareLast = append(a.spareLast, l)
	}
}

// letGoOfCopies drops the links of the variables that the rest of the body does not name, which
// would otherwise follow whatever is learned of what they are copies of. Those stay that lead
// from one that is still named to another. It looks at them once they are twice as many as
// were left the last time, and not where what is known of each variable is recorded.
func (a *Analyzer) letGoOfCopies(s *scope, at uint32) {
	left := &a.fn.found.linksLeft
	if a.rec != nil || s.exited || s.vars.count(linkedVariable) <= max(scannedPaths, 2**left) {
		return
	}
	if l := a.namedLast(); !l.open {
		a.lead(s, l, at)
		for i, v := range s.vars.of(linkedVariable) {
			if l.neverAgain(s, v.name, at) && a.leading.find(v.name) == missing {
				s.vars.relink(i, noLinks)
			}
		}
	}
	*left = s.vars.count(linkedVariable)
}

// neverAgain tells whether nothing after a place in the body names a variable or what it holds.
func (l *lastNamed) neverAgain(s *scope, name string, at uint32) bool {
	root := variableOf(name)
	if root == token.TextThis || isMarked(name) || l.after(root, at) {
		return false
	}
	held, ok := s.get(root)
	return ok && !held.exposed && !held.escaped && held.alias == 0
}

// lead finds the variables among those never named again that something else is known by, or
// that tell of others: what is learned of a copy may reach these by them.
func (a *Analyzer) lead(s *scope, l *lastNamed, at uint32) {
	a.leading.reset()
	lead := func(name string) {
		if l.neverAgain(s, name, at) {
			a.leading.number(name)
		}
	}
	for _, f := range s.facts {
		lead(f.subject)
		lead(f.variable)
	}
	for _, v := range s.vars.of(linkedVariable) {
		if !l.neverAgain(s, v.name, at) {
			s.eachSource(v.links, lead)
		}
	}
	next := 0
	for next < len(a.leading.names) {
		if i := s.find(a.leading.names[next]); i >= 0 {
			s.eachSource(s.vars.at(i).links, lead)
		}
		next++
	}
}

func (s *scope) eachSource(links uint32, visit func(name string)) {
	for at := links; at != noLinks; at = s.links.at(at).next {
		visit(s.links.at(at).source())
	}
}
