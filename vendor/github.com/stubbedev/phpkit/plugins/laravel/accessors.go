package laravel

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

const (
	attributeMake   = "make"
	attributeGet    = "get"
	attributeSet    = "set"
	attributeNeedle = "Attribute"
	accessorGetArg  = 0
	attributeTypes  = 2
)

// TypeArguments lets an Attribute tell what it reads and writes, as everyone
// documents it though Laravel declares no templates for it.
func (r *resolver) TypeArguments(k codex.Class) int {
	if strings.EqualFold(k.Name(), classAttribute) {
		return attributeTypes
	}
	return 0
}

// accessor is what an Attribute method without type arguments reads as. Its
// type is nil where the method does not tell, and stored where the Attribute
// has no get and the attribute reads as it does without one.
type accessor struct {
	typ    types.Type
	stored bool
}

func (found *Findings) accessorDecls(f *phpfile.File, class string, decl symbols.ClassDecl) {
	for _, member := range decl.Members.All() {
		m, ok := ast.As[ast.Method](member.Node())
		if !ok || m.Body().IsNil() {
			continue
		}
		if returned, ok := f.TypeName(m.ReturnType()); !ok || !strings.EqualFold(returned, classAttribute) {
			continue
		}
		if x, ok := onlyReturn(m.Body()); ok {
			if read, ok := found.accessor(f, x); ok {
				found.attributes = append(found.attributes, foundAttribute{extension.Member{Class: strings.ToLower(class), Name: strings.ToLower(m.Name().Span().Text(f.Src))}, read})
			}
		}
	}
}

func (found *Findings) accessor(f *phpfile.File, x ast.Expr) (accessor, bool) {
	for {
		call, ok := ast.As[ast.MethodCall](x)
		if !ok {
			break
		}
		x = call.Object()
	}
	switch x.Kind() {
	case ast.KindNew:
		made := ast.Narrow[ast.New](x)
		if strings.EqualFold(f.ClassName(made.Class()), classAttribute) {
			return found.getter(f, made.Args())
		}
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](x)
		switch {
		case !strings.EqualFold(f.ClassName(call.Class()), classAttribute):
		case f.Is(call.Name(), attributeMake), f.Is(call.Name(), attributeGet):
			return found.getter(f, call.Args())
		case f.Is(call.Name(), attributeSet):
			return accessor{stored: true}, true
		}
	}
	return accessor{}, false
}

func (found *Findings) getter(f *phpfile.File, list ast.ArgList) (accessor, bool) {
	for _, arg := range list.Args().All() {
		if arg.Unpack() {
			return accessor{}, false
		}
	}
	get, ok := list.Find(accessorGetArg, attributeGet, f.Src)
	if !ok {
		return accessor{stored: true}, true
	}
	var declared ast.Type
	switch get.Kind() {
	case ast.KindClosure:
		declared = ast.Narrow[ast.Closure](get).ReturnType()
	case ast.KindArrowFunction:
		declared = ast.Narrow[ast.ArrowFunction](get).ReturnType()
	}
	if declared.IsNil() {
		return accessor{}, false
	}
	typ, ok := codex.NativeType(found.types(), declared, codex.Source{Text: f.Src, Names: f.Names})
	return accessor{typ: typ}, ok
}

func (r *resolver) attributeType(k codex.Class, look codex.Lookup) accessor {
	if t := r.concreteArg(look.Type(r.arena), classAttribute); !t.IsNil() {
		return accessor{typ: t}
	}
	read := r.app.attributes[extension.Member{Class: strings.ToLower(look.Declaring().Name()), Name: strings.ToLower(look.Name())}]
	if !read.typ.IsNil() {
		read.typ, _ = r.bound(r.arena.Import(read.typ), r.plain(k))
	}
	return read
}
