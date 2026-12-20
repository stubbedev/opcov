package analysis

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

func complexity(body ast.Block) int {
	if body.IsNil() {
		return 0
	}
	ccn := 1
	ast.Walk(body, func(n ast.Node) bool {
		if branches(n) {
			ccn++
		}
		return true
	})
	return ccn
}

func branches(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindCase, ast.KindCatch, ast.KindElseIf, ast.KindFor, ast.KindForeach, ast.KindIf, ast.KindMatchArm, ast.KindTernary, ast.KindWhile:
		return true
	case ast.KindBinary:
		switch ast.Narrow[ast.Binary](n).Op() {
		case token.BooleanAnd, token.BooleanOr, token.And, token.Or:
			return true
		}
	}
	return false
}
