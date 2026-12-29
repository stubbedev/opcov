package analyzer

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

// Reach is whether control may get to a statement.
type Reach uint8

const (
	// Unreached is of a statement after a return, a throw, a break, an exit or a call that
	// never returns, and of a branch whose condition PHP's own types show to never hold.
	Unreached Reach = iota
	// ReachedAgainstTags is of one that only runs where a value or a callee is not what a
	// tag of a docblock says.
	ReachedAgainstTags
	Reached
	reaches
)

const (
	textUnreached          = "unreached"
	textReachedAgainstTags = "reached against tags"
	textReached            = "reached"
)

var reachTexts = [reaches]string{Unreached: textUnreached, ReachedAgainstTags: textReachedAgainstTags, Reached: textReached}

func (r Reach) String() string { return reachTexts[r] }

// Reach tells whether control may get to a statement of a body. Code that a function or a
// closure declares counts by itself, also where its declaration is not reached. A
// declaration, and the block that is the whole body of a function, are no statements that
// control gets to, and the code of a trait is reached only where an analysed class uses it.
func (r Result) Reach(stmt ast.NodeID) Reach {
	if r.inspection == nil {
		return Unreached
	}
	ruled := r.inspection.ruled
	if _, seen := r.scope(stmt); seen {
		if i, ok := slices.BinarySearchFunc(ruled, stmt, func(s ruledStatement, id ast.NodeID) int { return cmp.Compare(s.stmt, id) }); ok {
			return ruled[i].reach
		}
		return Reached
	}
	at := r.inspection.tree.Node(stmt).Span()
	for _, s := range ruled {
		if skipped := r.inspection.tree.Node(s.stmt).Span(); s.skipped && skipped.Start <= at.Start && at.End <= skipped.End {
			return s.reach
		}
	}
	return Unreached
}

// ruledStatement is a statement that is not simply reached. Skipped is of one that was not
// analysed, with all in it, as a tag says that what is before it never ends.
type ruledStatement struct {
	stmt    ast.NodeID
	reach   Reach
	skipped bool
}

func reachUnder(truth types.Truth, natively bool) Reach {
	switch {
	case truth != types.AlwaysFalsy:
		return Reached
	case natively:
		return Unreached
	}
	return ReachedAgainstTags
}

func (s *scope) reach() Reach {
	switch {
	case s.exited || s.nativeDead > 0 || s.ended:
		return Unreached
	case s.dead > 0:
		return ReachedAgainstTags
	}
	return Reached
}

// leaves ends the scope: control gets no further, or only where a tag is wrong.
func (s *scope) leaves(natively bool) {
	s.exited, s.byTag = true, !natively
}

// reachesWithin limits the reach of the statements that are analysed until leavesReach.
func (a *Analyzer) reachesWithin(r Reach) (outer Reach) {
	if a.rec == nil {
		return Reached
	}
	outer, a.rec.reach = a.rec.reach, min(a.rec.reach, r)
	return outer
}

// entersBody gives a body its own reach, whatever that of the closure or class it is of.
func (a *Analyzer) entersBody() (outer Reach) {
	if a.rec == nil {
		return Reached
	}
	outer, a.rec.reach = a.rec.reach, Reached
	return outer
}

func (a *Analyzer) leavesReach(outer Reach) {
	if a.rec != nil {
		a.rec.reach = outer
	}
}

func (in *recorder) rule(st ast.Stmt, reach Reach) {
	if reach != Reached {
		in.ruled = append(in.ruled, ruledStatement{stmt: st.ID(), reach: reach})
	}
}

func (in *recorder) skip(st ast.Stmt, s *scope) {
	if s.byTag {
		in.ruled = append(in.ruled, ruledStatement{stmt: st.ID(), reach: ReachedAgainstTags, skipped: true})
	}
}

// finishRuled keeps the statements that no pass over their code reached.
func (in *recorder) finishRuled() {
	if len(in.ruled) == 0 {
		return
	}
	slices.SortFunc(in.ruled, func(x, y ruledStatement) int {
		return cmp.Or(cmp.Compare(x.stmt, y.stmt), cmp.Compare(y.reach, x.reach))
	})
	analysed := make(map[ast.NodeID]int, len(in.ruled))
	for _, s := range in.ruled {
		n := analysed[s.stmt]
		if !s.skipped {
			n--
		}
		analysed[s.stmt] = n
	}
	for _, s := range in.scopes {
		if n, ok := analysed[s.stmt]; ok {
			analysed[s.stmt] = n + 1
		}
	}
	in.ruled = slices.DeleteFunc(slices.CompactFunc(in.ruled, func(x, y ruledStatement) bool { return x.stmt == y.stmt }), func(s ruledStatement) bool {
		return analysed[s.stmt] > 0
	})
}
