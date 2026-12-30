package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const (
	exactRereads  = 128
	fewestRereads = 8
	exactDepth    = 5

	exactQuietReads   = 1 << 13
	exactQuietRereads = 64

	outermost = rereadAt(-1)
)

type rereadAt int

type reread struct {
	reads    int
	exact    int
	head     *scope
	entry    *scope
	resumes  bool
	back     []jumped
	from     *scope
	captures []valued
	settled  []valued
	widened  []string
	closures []closureSite
	lambda   types.Type
	run      uint32
}

type statementRun struct {
	id    uint32
	quiet int
}

type rereadExpr struct {
	run   uint32
	reads int
	evaluation
}

type rereads struct {
	depth int
	at    map[ast.NodeID]rereadAt
	nodes []reread
	run   statementRun
	runs  uint32
	exprs map[ast.NodeID]rereadExpr
}

func (a *Analyzer) enterRereads(n ast.NodeID) rereadAt {
	r := &a.rereads
	r.depth++
	if r.depth == 1 {
		return outermost
	}
	at, ok := r.at[n]
	if !ok {
		if r.at == nil {
			r.at = map[ast.NodeID]rereadAt{}
		}
		at = rereadAt(len(r.nodes))
		r.at[n] = at
		r.nodes = append(r.nodes, reread{exact: max(exactRereads>>max(r.depth-exactDepth, 0), fewestRereads)})
	}
	return at
}

func (a *Analyzer) leaveRereads() {
	r := &a.rereads
	r.depth--
	if r.depth > 0 || len(r.nodes) == 0 {
		return
	}
	for i := range r.nodes {
		a.releaseHead(&r.nodes[i])
		a.releaseKeptJumps(&r.nodes[i])
	}
	clear(r.at)
	clear(r.nodes)
	r.nodes = r.nodes[:0]
}

func (r *rereads) exact(at rereadAt) bool {
	return at == outermost || r.nodes[at].reads < r.nodes[at].exact
}

func (r *rereads) exactAt(n ast.NodeID) bool {
	at, ok := r.at[n]
	return !ok || r.exact(at)
}

func (r *rereads) again(at rereadAt) bool {
	if at == outermost {
		return true
	}
	r.nodes[at].reads++
	return r.nodes[at].reads <= 2*r.nodes[at].exact
}

func (r *rereads) add(at rereadAt, reads int) {
	if at != outermost {
		r.nodes[at].reads += reads
	}
}

func (r *rereads) readInRun(at rereadAt) bool {
	if at == outermost {
		return false
	}
	read := r.nodes[at].run == r.run.id
	r.nodes[at].run = r.run.id
	return read
}

func (r *rereads) keepLambda(at rereadAt, held types.Type) {
	if at != outermost {
		r.nodes[at].lambda = held
	}
}

func (r *rereads) enterRun() (outer statementRun) {
	outer = r.run
	r.runs++
	r.run = statementRun{id: r.runs}
	return outer
}

func (r *rereads) spentExpr(e ast.Expr) (evaluation, bool) {
	r.run.quiet++
	if r.run.quiet < exactQuietReads || writes(e) {
		return evaluation{}, false
	}
	kept, ok := r.exprs[e.ID()]
	return kept.evaluation, ok && kept.run == r.run.id && kept.reads >= exactQuietRereads
}

func (r *rereads) keepExpr(held evaluation) {
	if r.run.quiet < exactQuietReads {
		return
	}
	if r.exprs == nil {
		r.exprs = map[ast.NodeID]rereadExpr{}
	}
	reads := 1
	if kept := r.exprs[held.id]; kept.run == r.run.id {
		reads += kept.reads
	}
	r.exprs[held.id] = rereadExpr{run: r.run.id, reads: reads, evaluation: held}
}

func writes(e ast.Expr) bool {
	_, _, steps := stepped(e)
	return steps || e.Kind() == ast.KindAssign
}

// resumeCaptures lets variables that a closure captures by reference hold what they did when it
// was read before. Where it was read too often that is all they are taken to hold, which it tells.
// Else they hold what the closure alone made of them, where it is made with no less than then.
// Reading a closure for what it may return with any references leaves nothing for the next time.
func (a *Analyzer) resumeCaptures(at rereadAt, refs []written, s *scope) (known bool) {
	if at == outermost {
		return false
	}
	kept := &a.rereads.nodes[at]
	if !a.rereads.exact(at) && kept.captures != nil {
		a.resume(refs, kept.captures)
		return true
	}
	resumed := len(kept.settled) > 0 && a.growsFrom(kept, s)
	if resumed {
		a.resume(refs, kept.settled)
	}
	if a.pricing {
		return false
	}
	if !resumed {
		kept.widened = kept.widened[:0]
	}
	a.releaseHead(kept)
	kept.entry = a.clone(s)
	return false
}

func (a *Analyzer) resume(refs []written, kept []valued) {
	for i, held := range kept {
		refs[i].valued = refs[i].with(held, a.either)
	}
}

// growsFrom tells whether a closure goes on from what it settled on, which it does not where
// anything may refer to what it changes.
func (a *Analyzer) growsFrom(kept *reread, entry *scope) bool {
	return entry.references.live() == 0 && a.resumesFrom(kept, entry)
}

// resumesFrom tells whether a closure or a loop is entered with no less than when it was read
// before, and where a variable was widened with just what that was then or came to be: from other
// values it may stay narrower.
func (a *Analyzer) resumesFrom(kept *reread, entry *scope) bool {
	return !slices.ContainsFunc(kept.widened, func(name string) bool {
		held := entry.surely(name)
		return held != kept.entry.surely(name) && (kept.head == nil || held != kept.head.surely(name))
	}) && a.holdsAll(entry, kept.entry)
}

// widens tells whether what is kept there is wider than what comes of it without widening.
func (r *rereads) widens(at rereadAt) bool {
	return !r.exact(at) || at != outermost && len(r.nodes[at].widened) > 0
}

// forgetWidened lets a loop start over with no variable that was widened.
func (r *rereads) forgetWidened(at rereadAt) {
	if at != outermost {
		r.nodes[at].widened = r.nodes[at].widened[:0]
	}
}

// noteWidened notes that a variable was widened that a closure captures by reference or a loop
// changes.
func (r *rereads) noteWidened(at rereadAt, name string) {
	if at != outermost && !slices.Contains(r.nodes[at].widened, name) {
		r.nodes[at].widened = append(r.nodes[at].widened, name)
	}
}

// keepSettled keeps what a closure alone makes of the variables that it captures by reference,
// where that came to an end.
func (r *rereads) keepSettled(at rereadAt, refs []written, settled bool) {
	if at == outermost {
		return
	}
	if !settled {
		refs = nil
	}
	r.nodes[at].settled = keptValues(r.nodes[at].settled, refs)
}

func (r *rereads) keepCaptures(at rereadAt, refs []written) {
	if !r.exact(at) {
		r.nodes[at].captures = keptValues(r.nodes[at].captures, refs)
	}
}

func keptValues(kept []valued, refs []written) []valued {
	kept = kept[:0]
	for _, ref := range refs {
		kept = append(kept, ref.valued)
	}
	return kept
}

func (r *rereads) keptClosures(at rereadAt) []closureSite {
	if r.exact(at) {
		return nil
	}
	return r.nodes[at].closures
}

func (r *rereads) keepClosures(at rereadAt, sites []closureSite) {
	if at != outermost {
		r.nodes[at].closures = sites
	}
}

// keepHead keeps what a loop within another settled on, what it was entered with, and whether it
// may go on from there when it is entered with more.
func (a *Analyzer) keepHead(at rereadAt, entry, head *scope, resumes bool) {
	if at == outermost {
		a.release(head)
		return
	}
	kept := &a.rereads.nodes[at]
	a.releaseHead(kept)
	kept.head, kept.entry, kept.resumes = head, a.clone(entry), resumes
}

func (a *Analyzer) releaseHead(kept *reread) {
	if kept.head != nil {
		a.release(kept.head)
	}
	if kept.entry != nil {
		a.release(kept.entry)
	}
	kept.head, kept.entry = nil, nil
}

// keptHead gives what a loop settled on when it was read before, with what it is entered with
// now. Where that is no less than it was then, the loop comes to hold no less than it held, so that
// it goes on from there. Else it does so only where it was read too often.
func (a *Analyzer) keptHead(at rereadAt, entry *scope) (*scope, bool) {
	if at == outermost {
		return nil, false
	}
	kept := &a.rereads.nodes[at]
	if kept.head == nil || a.rereads.exact(at) && (!kept.resumes || !a.resumesFrom(kept, entry)) {
		return nil, false
	}
	if !a.rereads.exact(at) && a.holdsAll(kept.head, entry) {
		return a.clone(kept.head), true
	}
	head := a.clone(entry)
	a.absorbEarlier(head, kept.head)
	if !a.rereads.exact(at) {
		head.keepFacts(kept.head)
		head.keepLinks(kept.head)
	}
	return head, true
}

// holdsAll tells whether a scope allows all that another one does: joined with it, it still
// knows what it knew.
func (a *Analyzer) holdsAll(s, less *scope) bool {
	joined := a.clone(s)
	defer a.release(joined)
	a.absorbEarlier(joined, less)
	return a.knowsNoMore(s, joined)
}

// knowsNoMore tells whether two scopes hold the same values, and whatever else is known in the
// first is in the second.
func (a *Analyzer) knowsNoMore(x, y *scope) bool {
	return a.alike(x, y, func(known, left uint32) bool { return x.links.within(known, left, noLinks) })
}

// keepLinks keeps only the links that the other scope knows as well.
func (s *scope) keepLinks(other *scope) {
	for i, v := range s.vars.apart(&other.vars) {
		known := uint32(noLinks)
		if held, ok := other.get(v.name); ok {
			known = held.links
		}
		s.vars.relink(i, s.links.common(v.links, known))
	}
}

// keepJumps keeps the jumps back of a body, and the scope from which it was read for
// them. They hold for what enters the body with no more than that one.
func (a *Analyzer) keepJumps(at rereadAt, from *scope) {
	if a.rereads.exact(at) {
		a.release(from)
		return
	}
	kept := &a.rereads.nodes[at]
	a.releaseKeptJumps(kept)
	kept.back, kept.from = a.copiedJumps(a.fn.back), from
}

func (a *Analyzer) keptJumps(at rereadAt) (from *scope, kept bool) {
	if a.rereads.exact(at) || a.rereads.nodes[at].from == nil {
		return nil, false
	}
	a.fn.back = a.copiedJumps(a.rereads.nodes[at].back)
	return a.rereads.nodes[at].from, true
}

func (a *Analyzer) releaseKeptJumps(kept *reread) {
	a.releaseJumps(kept.back)
	if kept.from != nil {
		a.release(kept.from)
	}
}

func (a *Analyzer) copiedJumps(jumps []jumped) []jumped {
	copied := make([]jumped, len(jumps))
	for i, j := range jumps {
		copied[i] = jumped{label: j.label, scope: a.clone(j.scope)}
	}
	return copied
}

// dropJumps gives back the scopes of the jumps of a body that nothing after
// them lands on.
func (a *Analyzer) dropJumps() {
	a.releaseJumps(a.fn.gotos)
	a.releaseJumps(a.fn.back)
	a.fn.gotos, a.fn.back = nil, nil
}

func (a *Analyzer) releaseJumps(jumps []jumped) {
	for _, j := range jumps {
		a.release(j.scope)
	}
}
