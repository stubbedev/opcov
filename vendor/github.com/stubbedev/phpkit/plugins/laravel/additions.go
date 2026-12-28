package laravel

import (
	"bytes"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	mixinMethod          = "mixin"
	hasMacroMethod       = "hasMacro"
	hasGlobalMacroMethod = "hasGlobalMacro"
	macrosProperty       = "macros"
	localMacrosProperty  = "localMacros"
	queryNamespace       = `Database\Query`
	callableItems        = 2
)

var (
	additionNeedles = [...][]byte{[]byte(macroMethod), []byte(mixinMethod), []byte(hasMacroMethod), []byte(hasGlobalMacroMethod), []byte(localMacrosProperty)}
	queryBuilders   = [...]string{classQueryBuilder, classJoinClause, classJoinLateral}
	queryNeedles    = [...][]byte{[]byte(queryNamespace), []byte(token.TextExtends)}
)

// addition is a method a class may be given at run time and whose signature is
// not known. Without a name it stands for any method, without a class for any
// class. With a maker the class is the one that method of class returns.
type addition struct{ class, maker, name string }

func mentionsAdditions(src []byte) bool {
	for _, needle := range additionNeedles {
		if bytes.Contains(src, needle) {
			return true
		}
	}
	for _, needle := range queryNeedles {
		if !bytes.Contains(src, needle) {
			return false
		}
	}
	return true
}

// ownMacros tells whether the class is one that keeps the macros of the
// builders, so that what it does to itself is how it takes in those of others.
func ownMacros(class string) bool {
	return strings.EqualFold(class, classEloquentBuilder) || strings.EqualFold(class, classMacroable)
}

func (found *Findings) addition(in place, to receiver, name string) {
	if !ownMacros(in.class) {
		found.additions = append(found.additions, addition{strings.Clone(to.class), strings.Clone(to.maker), strings.Clone(name)})
	}
}

func (found *Findings) macrosWritten(f *phpfile.File, in place, target ast.Expr) {
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	switch target.Kind() {
	case ast.KindStaticPropertyFetch:
		fetch := ast.Narrow[ast.StaticPropertyFetch](target)
		if v, ok := ast.As[ast.Variable](fetch.Name()); ok && f.Variable(v) == macrosProperty {
			found.addition(in, receiver{class: in.called(f, fetch.Class())}, token.TextNone)
		}
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](target)
		if f.Identifier(fetch.Name()) == localMacrosProperty {
			found.addition(in, in.receiver(f, fetch.Object()), token.TextNone)
		}
	}
}

// declaresQuery tells whether the class is a query builder of its own, which a
// connection may give in place of the one of the framework.
func declaresQuery(f *phpfile.File, class string, decl symbols.ClassDecl) bool {
	if decl.Parent.IsNil() || buildsQueries(class) {
		return false
	}
	parent, ok := f.Names.Lookup(decl.Parent.ID())
	return ok && buildsQueries(parent.Name)
}

func buildsQueries(class string) bool {
	return slices.ContainsFunc(queryBuilders[:], func(builder string) bool { return strings.EqualFold(builder, class) })
}

// addsByName tells whether the file may add a method by a call it does not
// write out: it holds a callable that names macro() or mixin(), or one of these
// names while it calls methods by names it computes.
func addsByName(f *phpfile.File) bool {
	if !strings.Contains(f.Src, macroMethod) && !strings.Contains(f.Src, mixinMethod) || slices.ContainsFunc(f.Classes(), ownMacros) {
		return false
	}
	callable, named, computed := false, false, false
	ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindLiteral:
			text, _ := f.Literal(ast.Narrow[ast.Expr](n))
			named = named || addsMethods(text)
			callable = callable || callsAddition(text)
		case ast.KindArray:
			items := ast.Narrow[ast.Array](n).Items()
			if items.Len() != callableItems || !items.At(1).Key().IsNil() {
				break
			}
			text, literal := f.Literal(items.At(1).Value())
			callable = callable || addsMethods(text)
			computed = computed || !literal
		case ast.KindMethodCall:
			computed = computed || f.Identifier(ast.Narrow[ast.MethodCall](n).Name()) == token.TextNone
		case ast.KindStaticCall:
			computed = computed || f.Identifier(ast.Narrow[ast.StaticCall](n).Name()) == token.TextNone
		}
		return !callable
	})
	return callable || named && computed
}

func addsMethods(name string) bool {
	return strings.EqualFold(name, macroMethod) || strings.EqualFold(name, mixinMethod)
}

func callsAddition(callable string) bool {
	_, method, named := strings.CutLast(callable, token.TextDoubleColon)
	return named && addsMethods(method)
}
