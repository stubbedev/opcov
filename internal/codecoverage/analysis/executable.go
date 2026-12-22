package analysis

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const phpSpace = " \t\n\r\v\f"

var alwaysIgnoredKinds = [...]nodeKind{
	kindInert, kindDeclare, kindElse, kindFinally, kindLabel, kindNamespace, kindNop, kindSwitch,
	kindTryCatch, kindConstFetch, kindVariable, kindThrow, kindParam, kindInt, kindFloat,
}

type boundary struct {
	line   int
	offset int
}

type executableFinder struct {
	src             source
	nextBranch      int
	lines           *orderedLines[int]
	operators       *orderedLines[struct{}]
	unsets          lineSet
	matchStarts     []boundary
	matchEnds       []boundary
	rightmostStart  map[int]int
	leftmostEnd     map[int]int
	withoutOpcode   map[*node]bool
	commentsToCheck map[int]string
	spreadDepth     int
	hookDepth       int
	arrayItemValues map[*node]bool
}

type executable struct {
	lines     *orderedLines[int]
	operators *orderedLines[struct{}]
}

func (e executable) list() []ExecutableLine {
	lines := make([]ExecutableLine, 0, len(e.lines.index))
	e.lines.each(func(line, branch int) { lines = append(lines, ExecutableLine{Line: line, Branch: branch}) })
	return lines
}

func (e executable) branchOperatorLines() []int { return e.operators.keys() }

func (e executable) restrict(lines lineSet) []int {
	kept := make([]int, 0, len(lines))
	for _, line := range lines.sorted() {
		if e.lines.has(line) {
			kept = append(kept, line)
		}
	}
	return kept
}

func newExecutableFinder(src source) *executableFinder {
	return &executableFinder{
		src:             src,
		lines:           newOrderedLines[int](),
		operators:       newOrderedLines[struct{}](),
		unsets:          lineSet{},
		rightmostStart:  map[int]int{},
		leftmostEnd:     map[int]int{},
		withoutOpcode:   map[*node]bool{},
		commentsToCheck: map[int]string{},
		arrayItemValues: map[*node]bool{},
	}
}

func findExecutableLines(nodes []*node, src source) executable {
	f := newExecutableFinder(src)
	walkTree(nodes, f.enter, f.leave)
	f.stripBlankAndCommentOnlyLines()
	f.markMatchBoundaryLinesWithoutOtherCode()
	f.unsetMarked()
	f.operators.each(func(line int, _ struct{}) {
		if !f.lines.has(line) {
			f.operators.unset(line)
		}
	})
	return executable{lines: f.lines, operators: f.operators}
}

func (f *executableFinder) unsetMarked() {
	for line := range f.unsets {
		f.lines.unset(line)
	}
}

func (f *executableFinder) enter(n *node) {
	f.rememberPosition(n)
	if n.kind == kindArrayItem {
		if n.unpack {
			f.spreadDepth++
		}
		f.arrayItemValues[n.operand] = true
	}
	if n.kind == kindPropertyHook {
		f.hookDepth++
	}
	f.collectComments(n)
	switch {
	case n.is(kindString, kindStringPart):
		f.stripMultilineStringInterior(n)
	case n.is(kindInterface, kindAttribute):
		f.unsets.addRange(n.start.line, n.end.line)
	case n.is(alwaysIgnoredKinds[:]...):
	case n.kind == kindMatch:
		f.enterMatch(n)
	case n.kind == kindExpression && sideEffectFree(n.operand):
	case n.is(kindEnum, kindFunction, kindClass, kindClassMethod, kindClosure, kindTrait):
		f.enterCallableOrClassLike(n)
	case n.kind == kindPropertyHook:
		f.enterPropertyHook(n)
	case n.kind == kindTernary:
		f.enterTernary(n)
	case n.kind == kindCoalesce:
		f.enterCoalesce(n)
	default:
		f.enterStatement(n)
	}
}

func (f *executableFinder) enterStatement(n *node) {
	switch {
	case n.kind == kindExpression && n.operand.kind == kindThrow:
		line := n.operand.operand.end.line
		f.setLineBranch(line, line, f.branch())
	case n.kind == kindArrowFunction:
		start := max(n.start.line+1, n.operand.start.line)
		if n.operand.end.line >= start {
			f.setLineBranch(start, n.operand.end.line, f.branch())
		}
	case n.is(kindIf, kindElseIf):
		f.setLineBranch(n.cond.start.line, n.cond.start.line, f.branch())
	case n.kind == kindCase:
		if n.cond != nil {
			f.lines.set(max(1, n.cond.start.line), f.branch())
		}
	case n.kind == kindFor:
		f.enterFor(n)
	case n.kind == kindForeach:
		f.setLineBranch(n.operand.start.line, n.target.end.line, f.branch())
	case n.is(kindWhile, kindDo):
		f.setLineBranch(n.cond.start.line, n.cond.end.line, f.branch())
	case n.kind == kindCatch:
		f.setLineBranch(n.conds[0].start.line, n.conds[len(n.conds)-1].end.line, f.branch())
	case n.kind == kindCall:
		branch, ok := f.lines.get(n.start.line)
		if !ok {
			branch = f.branch()
		}
		f.setLineBranch(n.start.line, n.end.line, branch)
	default:
		f.enterDefault(n)
	}
}

func (f *executableFinder) leave(n *node) {
	if n.kind == kindArrayItem && n.unpack {
		f.spreadDepth--
	}
	if n.kind == kindPropertyHook {
		f.hookDepth--
	}
}

func (f *executableFinder) branch() int {
	f.nextBranch++
	return f.nextBranch
}

func (f *executableFinder) rememberPosition(n *node) {
	if n.kind == kindNop || f.withoutOpcode[n] {
		return
	}
	if start, ok := f.rightmostStart[n.start.line]; !ok || n.start.offset > start {
		f.rightmostStart[n.start.line] = n.start.offset
	}
	if end, ok := f.leftmostEnd[n.end.line]; !ok || n.end.offset < end {
		f.leftmostEnd[n.end.line] = n.end.offset
	}
}

func (f *executableFinder) collectComments(n *node) {
	for _, c := range n.comments {
		line := f.src.tokenLine(c)
		if !f.lines.has(line) {
			continue
		}
		for text := range strings.SplitSeq(f.src.tokenText(c), newline) {
			f.commentsToCheck[line] = text
			line++
		}
	}
}

func (f *executableFinder) stripMultilineStringInterior(n *node) {
	for line := n.start.line + 1; line < n.end.line; line++ {
		f.lines.unset(line)
	}
}

func (f *executableFinder) enterMatchArms(n *node) {
	for _, arm := range n.branches {
		f.setLineBranch(arm.operand.start.line, arm.operand.end.line, f.branch())
	}
}

func (f *executableFinder) enterMatch(n *node) {
	f.enterMatchArms(n)
	if len(n.branches) == 0 {
		return
	}
	jumpTable := usesJumpTable(n)
	if jumpTable {
		for _, arm := range n.branches {
			for _, cond := range arm.conds {
				f.withoutOpcode[cond] = true
				if cond.is(kindUnaryMinus, kindUnaryPlus) {
					f.withoutOpcode[cond.operand] = true
				}
			}
		}
	}
	firstArm := n.branches[0].start.line
	lastArm := n.branches[len(n.branches)-1].end.line
	if n.start.line < firstArm && subjectMayHaveNoOpcode(n.cond) && !jumpTable {
		f.matchStarts = append(f.matchStarts, boundary{line: n.start.line, offset: n.start.offset})
		f.unsets.addRange(n.start.line+1, firstArm-1)
	}
	if n.end.line > lastArm {
		f.matchEnds = append(f.matchEnds, boundary{line: n.end.line, offset: n.end.offset})
		f.unsets.addRange(lastArm+1, n.end.line-1)
	}
}

func usesJumpTable(n *node) bool {
	conditions := 0
	for _, arm := range n.branches {
		for _, cond := range arm.conds {
			if !intOrStringConstant(cond) {
				return false
			}
			conditions++
		}
	}
	return conditions >= 2
}

func intOrStringConstant(n *node) bool {
	if n.is(kindUnaryMinus, kindUnaryPlus) {
		return n.operand.kind == kindInt
	}
	return n.is(kindInt, kindString)
}

func subjectMayHaveNoOpcode(n *node) bool {
	if n.kind == kindVariable {
		return !n.dynamic && n.name != token.TextThis
	}
	return n.is(kindConstFetch, kindClassConstFetch, kindInt, kindFloat, kindString)
}

func sideEffectFree(n *node) bool {
	if n.is(kindString, kindInt, kindFloat) {
		return true
	}
	return n.kind == kindConstFetch && (n.name == token.TextTrue || n.name == token.TextFalse || n.name == token.TextNull)
}

func (f *executableFinder) enterCallableOrClassLike(n *node) {
	if n.kind == kindClassMethod && n.abstract {
		f.unsets.addRange(n.start.line, n.end.line)
		return
	}
	if n.is(kindFunction, kindClassMethod) {
		f.unsetParameterLines(n)
	}
	concrete := n.isConcreteClassLike()
	for _, stmt := range n.stmts {
		if stmt.kind == kindNop {
			continue
		}
		protected := hookBodyLines(stmt)
		for line := stmt.start.line; line <= stmt.end.line; line++ {
			if _, ok := protected[line]; ok {
				continue
			}
			f.lines.unset(line)
			f.operators.unset(line)
			if concrete && stmt.kind != kindClassMethod {
				f.unsets.add(line)
			}
		}
	}
	if !concrete {
		f.enterEmptyBody(n)
	}
}

func (f *executableFinder) enterEmptyBody(n *node) {
	if !emptyBody(n) {
		return
	}
	if n.end.line == n.start.line && f.lines.has(n.start.line) {
		return
	}
	f.setLineBranch(n.end.line, n.end.line, f.branch())
}

func emptyBody(n *node) bool {
	return len(n.stmts) == 0 || len(n.stmts) == 1 && n.stmts[0].kind == kindNop
}

func hookBodyLines(stmt *node) lineSet {
	protected := lineSet{}
	for _, hook := range stmt.hooks {
		for _, s := range hook.stmts {
			if s.kind != kindNop {
				protected.addRange(s.start.line, s.end.line)
			}
		}
	}
	return protected
}

func (f *executableFinder) enterPropertyHook(n *node) {
	f.unsetParameterLines(n)
	for _, stmt := range n.stmts {
		for line := stmt.start.line; line <= stmt.end.line; line++ {
			f.lines.unset(line)
		}
	}
}

func (f *executableFinder) unsetParameterLines(n *node) {
	lines := lineSet{}
	for _, param := range n.params {
		lines.addRange(param.start.line, param.end.line)
	}
	delete(lines, n.end.line)
	for line := range lines {
		f.unsets.add(line)
	}
}

func (f *executableFinder) enterTernary(n *node) {
	if f.spreadDepth > 0 {
		return
	}
	if f.arrayItemValues[n] {
		if n.then != nil {
			f.arrayItemValues[n.then] = true
		}
		f.arrayItemValues[n.otherwise] = true
		return
	}
	f.enterTernaryBranches(n)
}

func (f *executableFinder) enterTernaryBranches(n *node) {
	if n.then != nil && n.start.line != n.then.end.line {
		f.setLineBranch(n.then.start.line, n.then.end.line, f.branch())
	}
	if n.start.line != n.otherwise.end.line {
		f.setLineBranch(n.otherwise.start.line, n.otherwise.end.line, f.branch())
	}
}

func (f *executableFinder) enterCoalesce(n *node) {
	if n.start.line == n.end.line {
		return
	}
	if f.arrayItemValues[n] {
		f.arrayItemValues[n.operand] = true
		return
	}
	f.setLineBranch(n.end.line, n.end.line, f.branch())
}

func (f *executableFinder) enterFor(n *node) {
	var start, end *node
	for _, group := range [...][]*node{n.init, n.conds, n.loop} {
		if len(group) == 0 {
			continue
		}
		if start == nil {
			start = group[0]
		}
		end = group[len(group)-1]
	}
	if start == nil {
		return
	}
	f.setLineBranch(start.start.line, end.end.line, f.branch())
}

func (f *executableFinder) enterDefault(n *node) {
	if f.lines.has(n.start.line) {
		return
	}
	branch := f.branch()
	for line := max(1, n.start.line); line <= n.end.line; line++ {
		f.lines.set(line, branch)
	}
}

func (f *executableFinder) setLineBranch(start, end, branch int) {
	for line := max(1, start); line <= end; line++ {
		f.lines.set(line, branch)
		if f.hookDepth == 0 {
			f.operators.set(line, struct{}{})
		}
	}
}

func (f *executableFinder) stripBlankAndCommentOnlyLines() {
	text := strings.ReplaceAll(f.src.text, token.TextCRLF, newline)
	for i, line := range strings.Split(text, newline) {
		number := i + 1
		if strings.Trim(line, phpSpace) == "" {
			f.lines.unset(number)
			continue
		}
		if comment, ok := f.commentsToCheck[number]; ok && strings.Trim(line, phpTrimmed) == strings.Trim(comment, phpTrimmed) {
			f.lines.unset(number)
		}
	}
}

func (f *executableFinder) markMatchBoundaryLinesWithoutOtherCode() {
	for _, start := range f.matchStarts {
		if end, ok := f.leftmostEnd[start.line]; ok && end < start.offset {
			continue
		}
		f.unsets.add(start.line)
	}
	for _, end := range f.matchEnds {
		if start, ok := f.rightmostStart[end.line]; ok && start > end.offset {
			continue
		}
		f.unsets.add(end.line)
	}
}
