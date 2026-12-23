package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const referenceWrittenKey = "\\written\\"

var referenceCodes = codes(InvalidReferenceAssignment, TooWideReferenceType, TooWideBool)

type reference struct {
	name     string
	declared types.Type
	left     []types.Type
	out      bool
	variadic bool
	unknown  bool
}

type references struct {
	params []reference
	ends   []ast.NodeID
}

func (a *Analyzer) referencesOf(params []parameter, body ast.Block) *references {
	if body.IsNil() || !a.reports(referenceCodes) || !slices.ContainsFunc(params, isReference) {
		return nil
	}
	refs := &references{ends: endsOf(body.Stmts(), nil)}
	for _, p := range params {
		if !isReference(p) {
			continue
		}
		next := reference{name: p.name, declared: p.typ, out: !p.out.IsNil(), variadic: p.flags&symbols.Variadic != 0}
		if next.out {
			next.declared = p.out
		}
		next.declared = a.expand(a.orMixed(next.declared))
		refs.params = append(refs.params, next)
	}
	return refs
}

func isReference(p parameter) bool { return p.flags&symbols.ByRef != 0 }

func endsOf(stmts ast.Nodes[ast.Stmt], ends []ast.NodeID) []ast.NodeID {
	if stmts.Len() == 0 {
		return ends
	}
	last := stmts.At(stmts.Len() - 1)
	branched, ok := ast.As[ast.If](last)
	if !ok {
		return append(ends, last.ID())
	}
	mark := len(ends)
	ends, whole := branchEnds(branched.Then(), ends)
	for _, other := range branched.ElseIfs().All() {
		var ended bool
		ends, ended = branchEnds(other.Body(), ends)
		whole = whole && ended
	}
	ends, ended := branchEnds(branched.Else(), ends)
	switch {
	case !whole:
		return append(ends[:mark], last.ID())
	case !ended:
		return append(ends, last.ID())
	}
	return ends
}

func branchEnds(branch ast.Stmt, ends []ast.NodeID) ([]ast.NodeID, bool) {
	block, ok := ast.As[ast.Block](branch)
	if !ok || block.Stmts().Len() == 0 {
		return ends, false
	}
	return endsOf(block.Stmts(), ends), true
}

func (a *Analyzer) heldReferences() *references {
	if a.fn.closure {
		return nil
	}
	return a.fn.references
}

func (a *Analyzer) referenceAssigned(target ast.Expr, s *scope) {
	if a.heldReferences() == nil {
		return
	}
	if v, ok := dimRoot(target); ok {
		a.referenceWritten(ast.VariableName(a.src.Text, v), target.Span(), s)
	}
}

func (a *Analyzer) referenceWritten(name string, at ast.Span, s *scope) {
	refs := a.heldReferences()
	if refs == nil {
		return
	}
	i := slices.IndexFunc(refs.params, func(r reference) bool { return r.name == name })
	if i < 0 {
		return
	}
	if refs.params[i].out {
		s.put(variable{name: referenceWrittenKey + name, path: true})
	}
	a.checkReference(refs.params[i], at, s)
}

func (a *Analyzer) checkReference(r reference, at ast.Span, s *scope) {
	held, ok := a.referenceHeld(r, s)
	if !ok || a.uncheckedMixed(held) || a.check.Contains(r.declared, held) {
		return
	}
	a.reportFormatted(InvalidReferenceAssignment, at, []any{r.name, a.fn.subject.String(), r.declared.String(), held.String()})
}

func (a *Analyzer) referenceHeld(r reference, s *scope) (types.Type, bool) {
	held, ok := s.get(r.name)
	if !ok || held.maybe || held.typ.IsNil() {
		return types.Type{}, false
	}
	t := a.expand(held.typ)
	if !r.variadic {
		return t, true
	}
	if !a.allOf(t, isArray) {
		return types.Type{}, false
	}
	_, item := a.keyValue(t)
	return item, true
}

func (a *Analyzer) stmtEnded(st ast.Stmt, s *scope) {
	refs := a.heldReferences()
	if refs == nil || !slices.Contains(refs.ends, st.ID()) {
		return
	}
	a.referencesLeft(s)
	if !s.exited || st.Kind() == ast.KindReturn {
		a.checkUnwritten(st.Span(), s)
	}
}

func (a *Analyzer) checkUnwritten(at ast.Span, s *scope) {
	for _, r := range a.fn.references.params {
		if r.out && s.find(referenceWrittenKey+r.name) < 0 {
			a.checkReference(r, at, s)
		}
	}
}

func (a *Analyzer) referencesLeft(s *scope) {
	refs := a.heldReferences()
	if refs == nil {
		return
	}
	for i := range refs.params {
		r := &refs.params[i]
		held, ok := a.referenceHeld(*r, s)
		if !ok {
			r.unknown = true
			continue
		}
		r.left = append(r.left, held)
	}
}

func (a *Analyzer) resetReferences() {
	if refs := a.heldReferences(); refs != nil {
		for i := range refs.params {
			refs.params[i].left, refs.params[i].unknown = refs.params[i].left[:0], false
		}
	}
}

func (a *Analyzer) endReferences(s *scope) {
	refs := a.heldReferences()
	if refs == nil {
		return
	}
	at := a.fn.memberStart()
	if len(refs.ends) == 0 {
		a.checkUnwritten(at, s)
		a.referencesLeft(s)
	}
	if a.openMember() {
		return
	}
	for _, r := range refs.params {
		if r.unknown || len(r.left) == 0 {
			continue
		}
		left := a.arena.Union(r.left...)
		a.tooWideBool(r.declared, left, at, subject{name: token.TextVariablePrefix + r.name})
		for atom := range a.unusedAtoms(r.declared, left) {
			a.reportFormatted(TooWideReferenceType, at, []any{a.fn.subject.String(), atom.String(), r.name})
		}
	}
}
