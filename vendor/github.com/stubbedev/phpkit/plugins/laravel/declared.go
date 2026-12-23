package laravel

import (
	"iter"
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func subclassNamed(cb *codex.Codebase, t types.Type, ancestor string) (string, bool) {
	name, ok := extension.Text(t)
	if t.Kind() == types.KindNamed {
		name, ok = t.Class(), true
	}
	if !ok {
		return token.TextNone, false
	}
	k, ok := cb.Class(name)
	if !ok || !k.Extends(ancestor) || strings.EqualFold(k.Name(), ancestor) {
		return token.TextNone, false
	}
	return k.Name(), true
}

func staticValue(k codex.Class, property string) (types.Type, bool) {
	look, ok := k.Property(property)
	if !ok || look.Member().Flags()&symbols.Static == 0 {
		return types.Type{}, false
	}
	return look.Member().Value(), true
}

func attributeNamed(attributes iter.Seq[codex.Attribute], class string) (codex.Attribute, bool) {
	for attr := range attributes {
		if strings.EqualFold(attr.Name(), class) {
			return attr, true
		}
	}
	return codex.Attribute{}, false
}

func attributeArg(decl codex.ClassLike, class, param string) (types.Type, bool) {
	attr, ok := attributeNamed(decl.Attributes(), class)
	if !ok {
		return types.Type{}, false
	}
	for arg := range attr.Args().Elems() {
		if key, named := arg.Key().StringValue(); arg.Key().Kind() == types.KindIntLit || named && key == param {
			return arg.Value(), true
		}
	}
	return types.Type{}, false
}

func inheritedAttributeArg(cb *codex.Codebase, k codex.Class, class, param string) (types.Type, bool) {
	for ok := true; ok; k, ok = cb.Class(k.Decl().Parent()) {
		if arg, ok := attributeArg(k.Decl(), class, param); ok {
			return arg, true
		}
		for name := range k.Decl().Traits() {
			trait, ok := cb.Class(name)
			if !ok {
				continue
			}
			if arg, ok := attributeArg(trait.Decl(), class, param); ok {
				return arg, true
			}
		}
	}
	return types.Type{}, false
}
