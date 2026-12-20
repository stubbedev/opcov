package codecoverage

import "github.com/stubbedev/opcov/internal/codecoverage/analysis"

type lineStatus int8

const (
	notExecutable lineStatus = -2
	notExecuted   lineStatus = -1
	executed      lineStatus = 1
)

type rawLines struct {
	order  []int
	status map[int]lineStatus
}

func newRawLines(lines []int, status lineStatus) *rawLines {
	raw := &rawLines{status: make(map[int]lineStatus, len(lines))}
	for _, line := range lines {
		raw.set(line, status)
	}
	return raw
}

func (r *rawLines) set(line int, status lineStatus) {
	if _, present := r.status[line]; !present {
		r.order = append(r.order, line)
	}
	r.status[line] = status
}

func (r *rawLines) keep(admitted func(int) bool) {
	kept := r.order[:0]
	for _, line := range r.order {
		if admitted(line) {
			kept = append(kept, line)
			continue
		}
		delete(r.status, line)
	}
	r.order = kept
}

type lineFilter struct {
	blank    map[int]bool
	ignored  Ignored
	found    *analysis.Result
	branchOf map[int]int
}

func newLineFilter(source string, ignored Ignored, found *analysis.Result) lineFilter {
	branchOf := make(map[int]int, len(found.ExecutableLines))
	for _, each := range found.ExecutableLines {
		branchOf[each.Line] = each.Branch
	}
	return lineFilter{blank: blankLines(source), ignored: ignored, found: found, branchOf: branchOf}
}

func (f lineFilter) apply(raw *rawLines) {
	raw.keep(func(line int) bool { return !f.blank[line] })
	raw.keep(func(line int) bool {
		_, executable := f.branchOf[line]
		return executable
	})
	for _, line := range f.found.BranchOperatorLines {
		if _, present := raw.status[line]; !present {
			raw.set(line, notExecuted)
		}
	}
	f.markByBranch(raw)
	for _, line := range f.found.DeadLines {
		raw.set(line, notExecutable)
	}
	raw.keep(func(line int) bool { return !f.ignored[line] })
}

func (f lineFilter) markByBranch(raw *rawLines) {
	byBranch := make(map[int]lineStatus)
	for _, line := range raw.order {
		branch, mapped := f.branchOf[line]
		if !mapped {
			continue
		}
		if status, found := byBranch[branch]; found && status >= executed {
			continue
		}
		byBranch[branch] = raw.status[line]
	}
	for _, each := range f.found.ExecutableLines {
		status, found := byBranch[each.Branch]
		if !found {
			continue
		}
		if own, present := raw.status[each.Line]; present && own >= executed {
			continue
		}
		raw.set(each.Line, status)
	}
}
