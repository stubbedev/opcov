package laravel

import (
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	newEloquentBuilder    = "newEloquentBuilder"
	builderProperty       = "builder"
	useBuilderParam       = "builderClass"
	builderFromAttribute  = "resolveCustomBuilderClass"
	resolveClassAttribute = "resolveClassAttribute"
)

func BuilderOf(cb *codex.Codebase, model string) (string, bool) {
	k, ok := cb.Class(model)
	if !ok || !k.Extends(classModel) {
		return token.TextNone, false
	}
	return modelBuilder(cb, k, types.NewArena()), true
}

func modelBuilder(cb *codex.Codebase, k codex.Class, arena *types.Arena) string {
	if look, ok := k.Method(newEloquentBuilder); ok && !strings.EqualFold(look.Declaring().Name(), classModel) {
		if b, ok := subclassNamed(cb, look.Type(arena), classEloquentBuilder); ok {
			return b
		}
		if !strings.EqualFold(look.Declaring().Name(), classHasBuilder) {
			return classEloquentBuilder
		}
	}
	if used, ok := useBuilder(cb, k); ok {
		if b, ok := subclassNamed(cb, used, classEloquentBuilder); ok {
			return b
		}
	}
	if static, ok := staticValue(k, builderProperty); ok {
		if b, ok := subclassNamed(cb, static, classEloquentBuilder); ok {
			return b
		}
	}
	return classEloquentBuilder
}

func useBuilder(cb *codex.Codebase, k codex.Class) (types.Type, bool) {
	if look, ok := k.Method(builderFromAttribute); ok {
		for call := range look.Member().Body(cb).Calls() {
			if strings.EqualFold(call, resolveClassAttribute) {
				return inheritedAttributeArg(cb, k, classUseBuilder, useBuilderParam)
			}
		}
	}
	return attributeArg(k.Decl(), classUseBuilder, useBuilderParam)
}
