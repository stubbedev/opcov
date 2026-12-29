package parser

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const zeroDigits = "0_xXbBoO"

type functionNames struct {
	captured int
	statics  []ast.Span
	labels   []ast.Span
	loops    regions
	finals   regions
	jumps    []jump
	first    map[string]ast.Span
}

// jump is a goto, or a break or continue and how many loops it ends.
type jump struct {
	at      ast.Span
	toLabel bool
	levels  int
}

func (n functionNames) emptied() functionNames {
	return functionNames{statics: n.statics[:0], labels: n.labels[:0], loops: n.loops[:0], finals: n.finals[:0], jumps: n.jumps[:0], first: n.first}
}

func (n *functionNames) enter(node ast.Node, src string) bool {
	switch node.Kind() {
	case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl, ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		return false
	case ast.KindStaticVar:
		n.statics = append(n.statics, ast.Narrow[ast.StaticVar](node).Var().Span())
	case ast.KindLabel:
		n.labels = append(n.labels, ast.Narrow[ast.Label](node).Name().Span())
	case ast.KindGoto:
		n.jumps = append(n.jumps, jump{at: ast.Narrow[ast.Goto](node).Label().Span(), toLabel: true})
	case ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindForeach, ast.KindSwitch:
		n.loops = n.loops.with(node.Span())
	case ast.KindTry:
		if finally := ast.Narrow[ast.Try](node).Finally(); !finally.IsNil() {
			n.finals = n.finals.with(finally.Span())
		}
	case ast.KindBreak:
		n.jumps = append(n.jumps, jump{at: node.Span(), levels: jumpedLevels(ast.Narrow[ast.Break](node).Levels(), src)})
	case ast.KindContinue:
		n.jumps = append(n.jumps, jump{at: node.Span(), levels: jumpedLevels(ast.Narrow[ast.Continue](node).Levels(), src)})
	}
	return true
}

func (p *parser) jumpLevels(jump token.Kind, levels ast.Expr) {
	if levels.IsNil() {
		return
	}
	literal, ok := ast.As[ast.Literal](levels)
	switch {
	case !ok:
		p.errorAt(levels.Span(), fmt.Sprintf(msgJumpOperand, jump.Text()))
	case literal.Token() != token.IntegerLiteral || strings.Trim(levels.Span().Text(p.src), zeroDigits) == token.TextNone:
		p.errorAt(levels.Span(), fmt.Sprintf(msgJumpLevels, jump.Text()))
	}
}

// functionBody parses the body of a function, which may capture variables.
func (p *parser) functionBody(captured ast.Nodes[ast.ClosureUse]) ast.Block {
	named := p.named
	body := p.block()
	if p.named > named || p.from != nil {
		p.inFunction = p.inFunction.emptied()
		for _, use := range captured.All() {
			p.inFunction.statics = append(p.inFunction.statics, use.Var().Span())
		}
		p.inFunction.captured = captured.Len()
		ast.Walk(body, p.enterNamed)
		p.checkNames()
	}
	return body
}

func (p *parser) fileNames() {
	if p.named == 0 && p.from == nil {
		return
	}
	p.inFunction = p.inFunction.emptied()
	for _, s := range p.stmts {
		ast.Walk(s, p.enterNamed)
	}
	p.checkNames()
}

func (p *parser) checkNames() {
	n := &p.inFunction
	if n.first == nil {
		n.first = map[string]ast.Span{}
	}
	defer clear(n.first)
	if p.version >= token.PHP83 {
		for i, v := range n.statics {
			if n.repeats(v, p.src) && i >= n.captured {
				p.errorAt(v, fmt.Sprintf(msgRepeatedStatic, v.Text(p.src)))
			}
		}
		clear(n.first)
	}
	for _, label := range n.labels {
		if n.repeats(label, p.src) {
			p.errorAt(label, fmt.Sprintf(msgRepeatedLabel, quoted(label.Text(p.src))))
		}
	}
	n.loops.nest()
	n.finals.nest()
	for _, j := range n.jumps {
		switch {
		case j.toLabel:
			p.checkGoto(j.at)
		case n.leavesFinally(j):
			p.errorAt(j.at, msgLeavesFinally)
		}
	}
}

func (n *functionNames) repeats(name ast.Span, src string) bool {
	_, repeated := n.first[name.Text(src)]
	if !repeated {
		n.first[name.Text(src)] = name
	}
	return repeated
}

func (p *parser) enterNamed(n ast.Node) bool { return p.inFunction.enter(n, p.src) }

func jumpedLevels(levels ast.Expr, src string) int {
	if levels.IsNil() {
		return 1
	}
	n, err := strconv.Atoi(levels.Span().Text(src))
	if err != nil {
		return 1
	}
	return n
}

// checkGoto reports a goto into a loop, or one that leaves or enters a finally
// block. PHP tells of the first try whose finally block is around only one end.
func (p *parser) checkGoto(at ast.Span) {
	n := &p.inFunction
	label, ok := n.first[at.Text(p.src)]
	if !ok {
		return
	}
	if loop := n.loops.around(label); loop != outside && !surrounds(n.loops[loop].at, at) {
		p.errorAt(at, msgGotoIntoLoop)
		return
	}
	finals := n.finals
	from, to := finals.around(at), finals.around(label)
	left, entered := outside, outside
	for from != to {
		if finals.depth(from) >= finals.depth(to) {
			left, from = from, finals[from].outer
		} else {
			entered, to = to, finals[to].outer
		}
	}
	switch {
	case left != outside && (entered == outside || finals[left].order < finals[entered].order):
		p.errorAt(at, msgLeavesFinally)
	case entered != outside:
		p.errorAt(at, msgGotoIntoFinally)
	}
}

func (n *functionNames) leavesFinally(j jump) bool {
	ended := n.loops.depth(n.loops.around(j.at)) - j.levels
	for i := n.finals.around(j.at); i != outside; i = n.finals[i].outer {
		if loops := n.loops.depth(n.loops.around(n.finals[i].at)); loops > 0 && ended < loops {
			return true
		}
	}
	return false
}

func (p *parser) nestedClasses(body ast.Block) {
	ast.Walk(body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindFunctionDecl:
			return false
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			if class, ok := ast.As[ast.ClassDecl](n); !ok || !class.Name().IsNil() {
				p.errorAt(n.Span(), msgNestedClass)
			}
			return false
		}
		return true
	})
}
