package paths

import (
	"errors"
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	grammar            = index.Version
	namespaceSeparator = "\\"
	errParse           = "cannot read the conditions of %s: %w"
	errSyntax          = "PHP %s does not accept it: %w"
	errNoFunction      = "cannot read the conditions of %s: no declaration spans %s"
)

type declaration struct {
	node  ast.Node
	class ast.Node
}

type File struct {
	tree      *ast.File
	src       string
	names     *names.Table
	lines     ast.Lines
	functions []declaration
}

func Read(path, src string) (*File, error) {
	tree, err := parser.Parse(src, grammar)
	if err != nil {
		return nil, fmt.Errorf(errParse, path, err)
	}
	if refused := tree.Err(path, src); refused != nil {
		return nil, fmt.Errorf(errParse, path, errors.Join(fmt.Errorf(errSyntax, grammar, refused), tree.Close()))
	}
	f := &File{tree: tree, src: src, names: names.Resolve(tree, src), lines: ast.NewLines(src)}
	f.declare(tree.Program().Node(), ast.Node{})
	return f, nil
}

func (f *File) Close() error {
	return f.tree.Close()
}

func (f *File) declare(n, class ast.Node) {
	if n.Kind() == ast.KindProgram || isFunction(n) {
		f.functions = append(f.functions, declaration{node: n, class: class})
	}
	if isClass(n) {
		class = n
	}
	ast.Children(n, func(child ast.Node) { f.declare(child, class) })
}

func (f *File) at(position syntax.Position, offset uint32) bool {
	line, column := f.lines.Position(offset)
	return uint32(line)+1 == position.Line.Get() && uint32(column)+1 == uint32(position.Column)
}

func (f *File) declaration(function *syntax.FunctionSource) (declaration, error) {
	for _, declared := range f.functions {
		span := declared.node.Span()
		if declared.node.Kind() == ast.KindProgram {
			span = ast.Span{End: uint32(len(f.src))}
		}
		if span.End == function.EndOffset() && f.at(function.Span().Start, span.Start) {
			return declared, nil
		}
	}
	return declaration{}, fmt.Errorf(errNoFunction, function.Key(), function.Span())
}

func (f *File) builtin(call ast.Call) (string, bool) {
	fetch, isName := ast.As[ast.ConstFetch](call.Callee())
	if !isName {
		return "", false
	}
	resolved, found := f.names.Lookup(fetch.Name().ID())
	if found && resolved.Fallback {
		return "", false
	}
	name := ast.FunctionName(f.src, call)
	if found {
		name = resolved.Effective()
	}
	return strings.ToLower(strings.TrimPrefix(name, namespaceSeparator)), true
}
