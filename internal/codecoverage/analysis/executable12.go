package analysis

import "strings"

type executableFinder12 struct {
	*executableFinder
}

func findExecutableLines12(nodes []*node, src source) executable {
	f := executableFinder12{newExecutableFinder(src)}
	walkTree(nodes, f.enter, func(*node) {})
	f.stripBlankAndCommentOnlyLines()
	f.unsetMarked()
	return executable{lines: f.lines}
}

func (f executableFinder12) enter(n *node) {
	f.collectComments(n)
	switch {
	case n.is(kindString, kindStringPart):
		f.stripMultilineStringInterior(n)
	case n.is(kindInterface, kindAttribute):
		f.unsets.addRange(n.start.line, n.end.line)
	case n.is(alwaysIgnoredKinds[:]...):
	case n.kind == kindMatch:
		f.enterMatchArms(n)
	case n.is(kindEnum, kindFunction, kindClass, kindClassMethod, kindClosure, kindTrait):
		f.enterCallableOrClassLike(n)
	case n.kind == kindTernary:
		f.enterTernaryBranches(n)
	case n.kind == kindCoalesce:
		if n.start.line != n.end.line {
			f.setLineBranch(n.end.line, n.end.line, f.branch())
		}
	default:
		f.enterStatement(n)
	}
}

func (f executableFinder12) enterCallableOrClassLike(n *node) {
	if n.kind == kindClassMethod && n.abstract {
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
		for line := stmt.start.line; line <= stmt.end.line; line++ {
			f.lines.unset(line)
			if concrete && stmt.kind != kindClassMethod {
				f.unsets.add(line)
			}
		}
	}
	if !concrete {
		f.enterEmptyBody(n)
	}
}

func (f executableFinder12) stripBlankAndCommentOnlyLines() {
	for i, line := range strings.Split(f.src.text, newline) {
		number := i + 1
		text := strings.Trim(line, phpSpace)
		comment, commented := f.commentsToCheck[number]
		if text == "" || commented && text == strings.Trim(comment, phpSpace) {
			f.lines.unset(number)
		}
	}
}
