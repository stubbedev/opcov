package analyzer

// piled tells what a scope lies on in a pile of the scopes of branches, and how
// often it has been joined with one as large. That way they join pairwise, and
// what many of them make of a variable is not copied for each.
type piled struct {
	under *scope
	joins int
}

// pile puts the scope of a branch on others, if there are any, and gives the
// one on top.
func (a *Analyzer) pile(top, branch *scope) *scope {
	branch.piled = piled{under: top}
	for branch.under != nil && branch.under.joins == branch.joins {
		branch = a.joinTop(branch)
		branch.joins++
	}
	return branch
}

func (a *Analyzer) unpile(top *scope) *scope {
	for top.under != nil {
		top = a.joinTop(top)
	}
	return top
}

func (a *Analyzer) joinTop(top *scope) *scope {
	under := top.under
	top.under = nil
	a.absorb(under, top)
	a.release(top)
	return under
}
