package analyzer

import (
	"sync"

	"github.com/stubbedev/phpkit/types"
)

// tracing analyses a file once more for what its code uses when a Result is first asked.
type tracing struct {
	once  sync.Once
	in    Input
	lend  func(in Input, use func(*Analyzer)) bool
	found *inspection
}

// traces tells whether it is recorded what the code uses.
func (a *Analyzer) traces() bool { return a.rec != nil && a.rec.traced }

// traced gives the Result that knows what the code uses, in which types are the same but not
// of the same arena.
func (r Result) traced() Result {
	if r.inspection == nil || r.inspection.later == nil {
		return r
	}
	t := r.inspection.later
	t.once.Do(func() {
		lent := t.lend(t.in, func(a *Analyzer) {
			arena := types.NewArena()
			t.found = a.InspectUses(t.in, arena).inspection
			arena.Freeze()
		})
		if !lent {
			outdated := *r.inspection
			outdated.later, outdated.outdated = nil, true
			t.found = &outdated
		}
		t.in, t.lend = Input{}, nil
	})
	return Result{issues: r.issues, inspection: t.found}
}
