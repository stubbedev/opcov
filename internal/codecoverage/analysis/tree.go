package analysis

import "slices"

type nodeKind uint8

const (
	kindOther nodeKind = iota
	kindInert
	kindExpression
	kindBlock
	kindIf
	kindElseIf
	kindElse
	kindWhile
	kindDo
	kindFor
	kindForeach
	kindSwitch
	kindCase
	kindBreak
	kindContinue
	kindReturn
	kindGoto
	kindLabel
	kindTryCatch
	kindCatch
	kindFinally
	kindDeclare
	kindNop
	kindHaltCompiler
	kindNamespace
	kindFunction
	kindClass
	kindInterface
	kindTrait
	kindEnum
	kindProperty
	kindPropertyHook
	kindClassMethod
	kindAttribute
	kindParam
	kindArrayItem
	kindVariable
	kindConstFetch
	kindClassConstFetch
	kindInt
	kindFloat
	kindString
	kindStringPart
	kindCoalesce
	kindUnaryMinus
	kindUnaryPlus
	kindTernary
	kindThrow
	kindExit
	kindCall
	kindClosure
	kindArrowFunction
	kindMatch
	kindMatchArm
)

type position struct {
	line   int
	offset int
}

type node struct {
	kind     nodeKind
	start    position
	end      position
	comments []int
	children []*node

	stmts     []*node
	cond      *node
	then      *node
	otherwise *node
	operand   *node
	target    *node
	branches  []*node
	conds     []*node
	init      []*node
	loop      []*node
	params    []*node
	hooks     []*node
	name      string
	dynamic   bool
	unpack    bool
	abstract  bool
	unbraced  bool
}

func (n *node) add(child *node) *node {
	if child != nil {
		n.children = append(n.children, child)
	}
	return child
}

func (n *node) addAll(children []*node) []*node {
	n.children = append(n.children, children...)
	return children
}

func (n *node) is(kinds ...nodeKind) bool {
	return slices.Contains(kinds, n.kind)
}

func (n *node) isConcreteClassLike() bool {
	return n.is(kindEnum, kindClass, kindTrait)
}

func walkTree(nodes []*node, enter func(*node), leave func(*node)) {
	for _, n := range nodes {
		enter(n)
		walkTree(n.children, enter, leave)
		leave(n)
	}
}

func findNode(nodes []*node, match func(*node) bool) bool {
	for _, n := range nodes {
		if match(n) || findNode(n.children, match) {
			return true
		}
	}
	return false
}
