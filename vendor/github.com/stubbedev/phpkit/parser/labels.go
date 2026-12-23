package parser

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const zeroDigits = "0_xXbBoO"

type functionNames struct {
	statics []ast.Span
	labels  []ast.Span
	gotos   []ast.Span
	loops   []ast.Span
}

func (n functionNames) emptied() functionNames {
	return functionNames{statics: n.statics[:0], labels: n.labels[:0], gotos: n.gotos[:0], loops: n.loops[:0]}
}

func (n *functionNames) enter(node ast.Node) bool {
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

func (p *parser) functionBody() ast.Block {
	named := p.named
	body := p.block()
	if p.named > named || p.from != nil {
		p.inFunction = p.inFunction.emptied()
		ast.Walk(body, p.inFunction.enter)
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
		ast.Walk(s, p.inFunction.enter)
	}
	p.checkNames()
}

func (p *parser) checkNames() {
	n := p.inFunction
	if p.version >= token.PHP83 {
		for i, v := range n.statics {
			if repeats(n.statics[:i], v, p.src) {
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
	for _, label := range n.labels {
		if label.Text(src) != jump.Text(src) {
			continue
		}
		for _, loop := range n.loops {
			if surrounds(loop, label) && !surrounds(loop, jump) {
				return true
			}
		}
		return false
	}
	return false
}

func surrounds(outer, inner ast.Span) bool {
	return outer.Start <= inner.Start && inner.End <= outer.End
}
