package index

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	ClassContainer = `Illuminate\Contracts\Container\Container`

	extends = " extends "
	also    = ", "
)

func readByOffset(files []scanned, p *Project) error {
	abs, ok := p.ClassFile(ClassContainer)
	if !ok {
		return nil
	}
	for i, f := range files {
		if f.source.Abs != abs || f.reach != declarations {
			continue
		}
		data, err := p.Read(abs)
		if err != nil {
			return err
		}
		src, ok, err := offsetReadable(abs, string(data))
		if err != nil || !ok {
			return err
		}
		amended, err := parse(f.source.Path, abs, src, f.reach)
		if err != nil {
			return err
		}
		files[i].source, files[i].table = amended.source, amended.table
		return nil
	}
	return nil
}

func offsetReadable(abs, src string) (string, bool, error) {
	tree, err := parse(abs, abs, src, provides)
	if err != nil {
		return "", false, err
	}
	amended, found := src, false
	ast.Walk(tree.source.Tree.Program().Node(), func(n ast.Node) bool {
		declared, ok := ast.As[ast.InterfaceDecl](n)
		if !ok {
			return true
		}
		if tree.source.Names.Class(declared.Name().Span().Text(src), declared.Span().Start) != ClassContainer {
			return false
		}
		at, before := declared.Name().Span().End, extends
		if parents := declared.Extends(); parents.Len() > 0 {
			at, before = parents.At(parents.Len()-1).Span().End, also
		}
		amended, found = src[:at]+before+token.TextNamespaceSeparator+token.TextArrayAccess+src[at:], true
		return false
	})
	return amended, found, tree.source.Tree.Close()
}
