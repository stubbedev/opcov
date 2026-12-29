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
}

func (a *Analyzer) referencesOf(params []parameter, body ast.Block) *references {
	if body.IsNil() || !a.reports(referenceCodes) || !slices.ContainsFunc(params, isReference) {
		return nil
	}
	refs := &references{}
	for _, p := range params {
		if !isReference(p) {
			continue
		}
		next := reference{name: p.name, declared: p.typ, out: !p.out.IsNil(), variadic: p.flags&symbols.Variadic != 0}
		if next.out {
			next.declared = p.out
		}
		next.declared = a.branches(a.expand(a.orMixed(next.declared)))
		refs.params = append(refs.params, next)
	}
	return refs
}

func (r *references) unassigned() *references {
	if r == nil {
		return nil
	}
	params := slices.Clone(r.params)
	for i := range params {
		params[i].left, params[i].unknown = nil, false
	}
	return &references{params: params}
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
	ends = append(ends, branchEnd(branched.Then()))
	for _, other := range branched.ElseIfs().All() {
		ends = append(ends, branchEnd(other.Body()))
	}
	if branched.Else().IsNil() {
		return append(ends, last.ID())
	}
	return append(ends, branchEnd(branched.Else()))
}

func branchEnd(branch ast.Stmt) ast.NodeID {
	if block, ok := ast.As[ast.Block](branch); ok && block.Stmts().Len() > 0 {
		return block.Stmts().At(block.Stmts().Len() - 1).ID()
	}
	return branch.ID()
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
	r, ok := a.heldReference(name)
	if !ok {
		return
	}
	if r.out {
		s.put(variable{name: referenceWrittenKey + name, path: true})
	}
	a.checkReference(r, at, s)
}

func (a *Analyzer) heldReference(name string) (reference, bool) {
	refs := a.heldReferences()
	if refs == nil {
		return reference{}, false
	}
	i := slices.IndexFunc(refs.params, func(r reference) bool { return r.name == name })
	if i < 0 {
		return reference{}, false
	}
	return refs.params[i], true
}

func (a *Analyzer) annotatedReferenceAssigned(target ast.Expr, value valued) {
	v, ok := ast.As[ast.Variable](target)
	if !ok || value.typ.IsNil() {
		return
	}
	if r, ok := a.heldReference(ast.VariableName(a.src.Text, v)); ok {
		a.checkReferenceHolds(r, target.Span(), value.typ)
	}
}

func (a *Analyzer) checkReference(r reference, at ast.Span, s *scope) {
	held, ok := s.get(r.name)
	if !ok || held.maybe || held.typ.IsNil() {
		return
	}
	a.checkReferenceHolds(r, at, held.typ)
}

func (a *Analyzer) checkReferenceHolds(r reference, at ast.Span, t types.Type) {
	held, ok := a.referenceType(r, t)
	if !ok || a.unknownWritten(held) || a.check.Contains(r.declared, held) || a.strict&StrictMaybes == 0 && held.Kind() == types.KindObject && a.accepts(r.declared, held) != acceptsNone {
		return
	}
	a.reportFormatted(InvalidReferenceAssignment, at, []any{r.name, a.fn.subject.String(), r.declared.String(), held.String()})
}

func (a *Analyzer) referenceHeld(r reference, s *scope) (types.Type, bool) {
	held, ok := s.get(r.name)
	if !ok || held.maybe || held.typ.IsNil() {
		return types.Type{}, false
	}
	return a.referenceType(r, held.typ)
}

func (a *Analyzer) referenceType(r reference, held types.Type) (types.Type, bool) {
	t := a.expand(held)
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
	if s.dead > 0 || !slices.Contains(a.flow.ends[a.flow.endsFrom:], st.ID()) {
		return
	}
	if !s.exited {
		a.flow.unreturned = append(a.flow.unreturned, st.Span())
	}
	if a.heldReferences() == nil {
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
	if len(a.flow.ends) == a.flow.endsFrom {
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
