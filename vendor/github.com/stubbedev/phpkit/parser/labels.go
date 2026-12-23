package parser

import (
	"fmt"
	"slices"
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
	gotos    []ast.Span
	loops    []ast.Span
	finals   []ast.Span
	leaves   []leave
}

// leave is a break or continue and how many loops it ends.
type leave struct {
	at     ast.Span
	levels int
}

func (n functionNames) emptied() functionNames {
	return functionNames{statics: n.statics[:0], labels: n.labels[:0], gotos: n.gotos[:0], loops: n.loops[:0], finals: n.finals[:0], leaves: n.leaves[:0]}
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
		n.gotos = append(n.gotos, ast.Narrow[ast.Goto](node).Label().Span())
	case ast.KindWhile, ast.KindDoWhile, ast.KindFor, ast.KindForeach, ast.KindSwitch:
		n.loops = append(n.loops, node.Span())
	case ast.KindTry:
		if finally := ast.Narrow[ast.Try](node).Finally(); !finally.IsNil() {
			n.finals = append(n.finals, finally.Span())
		}
	case ast.KindBreak:
		n.leaves = append(n.leaves, leave{at: node.Span(), levels: jumpedLevels(ast.Narrow[ast.Break](node).Levels(), src)})
	case ast.KindContinue:
		n.leaves = append(n.leaves, leave{at: node.Span(), levels: jumpedLevels(ast.Narrow[ast.Continue](node).Levels(), src)})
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
	n := p.inFunction
	if p.version >= token.PHP83 {
		for i, v := range n.statics {
			if i >= n.captured && repeats(n.statics[:i], v, p.src) {
				p.errorAt(v, fmt.Sprintf(msgRepeatedStatic, v.Text(p.src)))
			}
		}
	}
	for i, label := range n.labels {
		if repeats(n.labels[:i], label, p.src) {
			p.errorAt(label, fmt.Sprintf(msgRepeatedLabel, quoted(label.Text(p.src))))
		}
	}
	for _, jump := range n.gotos {
		if n.entersLoop(jump, p.src) {
			p.errorAt(jump, msgGotoIntoLoop)
		}
	}
	for _, finally := range n.finals {
		p.finallyJumps(finally)
	}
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

func (p *parser) finallyJumps(finally ast.Span) {
	n := p.inFunction
	for _, jump := range n.gotos {
		label, ok := n.labelNamed(jump, p.src)
		switch from := surrounds(finally, jump); {
		case !ok || from == surrounds(finally, label):
		case from:
			p.errorAt(jump, msgLeavesFinally)
		default:
			p.errorAt(jump, msgGotoIntoFinally)
		}
	}
	for _, jump := range n.leaves {
		if !surrounds(finally, jump.at) {
			continue
		}
		within := 0
		for _, loop := range n.loops {
			if surrounds(finally, loop) && surrounds(loop, jump.at) {
				within++
			}
		}
		if within < jump.levels && n.loopsAround(finally) {
			p.errorAt(jump.at, msgLeavesFinally)
		}
	}
}

func (n functionNames) loopsAround(at ast.Span) bool {
	return slices.ContainsFunc(n.loops, func(loop ast.Span) bool { return surrounds(loop, at) })
}

func (n functionNames) labelNamed(jump ast.Span, src string) (ast.Span, bool) {
	i := slices.IndexFunc(n.labels, func(label ast.Span) bool { return label.Text(src) == jump.Text(src) })
	if i < 0 {
		return ast.Span{}, false
	}
	return n.labels[i], true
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

func repeats(before []ast.Span, named ast.Span, src string) bool {
	for _, other := range before {
		if other.Text(src) == named.Text(src) {
			return true
		}
	}
	return false
}

func (n functionNames) entersLoop(jump ast.Span, src string) bool {
	label, ok := n.labelNamed(jump, src)
	return ok && slices.ContainsFunc(n.loops, func(loop ast.Span) bool { return surrounds(loop, label) && !surrounds(loop, jump) })
}

func surrounds(outer, inner ast.Span) bool {
	return outer.Start <= inner.Start && inner.End <= outer.End
}
