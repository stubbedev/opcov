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

type rawLine struct {
	number int
	status lineStatus
}

func (r *rawLines) snapshot() []rawLine {
	lines := make([]rawLine, len(r.order))
	for index, line := range r.order {
		lines[index] = rawLine{number: line, status: r.status[line]}
	}
	return lines
}

type lineFilter struct {
	blank    map[int]bool
	ignored  Ignored
	found    *analysis.Result
	branchOf map[int]int
	release  analysis.Release
}

func newLineFilter(source string, ignored Ignored, found *analysis.Result, release analysis.Release) lineFilter {
	branchOf := make(map[int]int, len(found.ExecutableLines))
	for _, each := range found.ExecutableLines {
		branchOf[each.Line] = each.Branch
	}
	return lineFilter{blank: blankLines(source), ignored: ignored, found: found, branchOf: branchOf, release: release}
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
	if f.release == analysis.Release12 {
		f.markByBranch12(raw)
	} else {
		f.markByBranch(raw)
	}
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

func (f lineFilter) markByBranch12(raw *rawLines) {
	linesOf := make(map[int][]int)
	for _, each := range f.found.ExecutableLines {
		linesOf[each.Branch] = append(linesOf[each.Branch], each.Line)
	}
	for _, line := range raw.snapshot() {
		branch, mapped := f.branchOf[line.number]
		if !mapped {
			continue
		}
		for _, sibling := range linesOf[branch] {
			raw.set(sibling, line.status)
		}
		if line.status == executed {
			delete(linesOf, branch)
		}
	}
}
