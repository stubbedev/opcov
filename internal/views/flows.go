package views

import (
	"fmt"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	argumentsOpen  = "<?php f("
	argumentsClose = ");"
	eachItems      = 1
	eachItem       = 2

	errParseArguments = "cannot parse the arguments %s: %w"
)

func withArguments(expression string, inspect func(src string, arguments []ast.Expr) []Given) ([]Given, error) {
	src := argumentsOpen + expression + argumentsClose
	var found []Given
	err := parser.Inspect(src, token.Latest, func(tree *ast.File) {
		ast.Walk(tree.Program(), func(n ast.Node) bool {
			call, ok := ast.As[ast.Call](n)
			if !ok {
				return true
			}
			found = inspect(src, scripts.ArgumentValues(call.Args()))
			return false
		})
	})
	if err != nil {
		return nil, fmt.Errorf(errParseArguments, expression, err)
	}
	return found, nil
}

func variableOf(e ast.Expr, src string) (string, bool) {
	v, ok := ast.As[ast.Variable](e)
	if !ok {
		return token.TextNone, false
	}
	return ast.VariableName(src, v), true
}

func passedAt(expression string, position int) ([]Given, error) {
	return withArguments(expression, func(src string, arguments []ast.Expr) []Given {
		if position >= len(arguments) {
			return nil
		}
		array, ok := ast.As[ast.Array](arguments[position])
		if !ok {
			return nil
		}
		var found []Given
		for _, item := range array.Items().All() {
			if item.IsNil() || item.Key().IsNil() || item.Unpack() {
				continue
			}
			key, ok := ast.StringValue(item.Key(), src)
			if !ok {
				continue
			}
			given := Passed{}
			if name, ok := variableOf(item.Value(), src); ok {
				given = Passed{Variable: name, Known: true}
			}
			found = append(found, Given{Key: key, Passed: given})
		}
		return found
	})
}

func each(expression string) ([]Given, error) {
	return withArguments(expression, func(src string, arguments []ast.Expr) []Given {
		if eachItem >= len(arguments) {
			return nil
		}
		item, ok := ast.StringValue(arguments[eachItem], src)
		if !ok {
			return nil
		}
		given := Passed{}
		if name, ok := variableOf(arguments[eachItems], src); ok {
			given = Passed{Variable: name, Items: true, Known: true}
		}
		return []Given{{Key: item, Passed: given}}
	})
}
