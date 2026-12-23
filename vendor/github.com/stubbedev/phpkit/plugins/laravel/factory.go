package laravel

import (
	"strings"

	"github.com/stubbedev/phpkit/analyzer"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/plugins/extension"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	factoryMethod      = "factory"
	newFactoryMethod   = "newFactory"
	factoryModel       = "model"
	factoryProperty    = "factory"
	useFactoryParam    = "factoryClass"
	appNamespace       = `App\`
	modelsNamespace    = `App\Models\`
	factoriesNamespace = `Database\Factories\`
	factorySuffix      = "Factory"
	countMethod        = "count"
	paramCount         = "count"
	timesMethod        = "times"
	createMethod       = "create"
	makeMethod         = "make"
	createQuietly      = "createQuietly"
	factoryArgs        = 2
	factoryForPrefix   = "for"
	factoryHasPrefix   = "has"
	camelSeparators    = "-_"
	trashedMethod      = "trashed"
)

func (r *resolver) factoryReturns() []extension.Return {
	return []extension.Return{
		{On: extension.Callees(classModel, factoryMethod), Of: r.modelFactory},
		{On: extension.Callees(classFactory, countMethod, timesMethod), Of: r.countFactory},
		{On: extension.Callees(classFactory, createMethod, makeMethod, createQuietly), Of: r.factoryCreate},
	}
}

func (r *resolver) modelFactory(c analyzer.Call) (types.Type, bool) {
	k, ok := r.cb.Class(c.Callee.Class)
	if !ok {
		return types.Type{}, false
	}
	factory, ok := r.factoryOf(k)
	if !ok {
		return types.Type{}, false
	}
	model := c.Arena.Named(k.Name(), types.Exact)
	if count := extension.ArgNamed(c, 0, paramCount); !count.IsNil() && count.Kind() != types.KindNull {
		return c.Arena.Named(factory, types.Exact, model, c.Arena.Int()), true
	}
	return c.Arena.Named(factory, types.Exact, model), true
}

func (r *resolver) factoryOf(k codex.Class) (string, bool) {
	f := r.factories.Get(k.Name(), func() string { return r.declaredFactory(k) })
	return f, f != token.TextNone
}

var factoryMethods = [...]string{newFactoryMethod, factoryMethod}

func (r *resolver) declaredFactory(k codex.Class) string {
	for _, name := range factoryMethods {
		look, ok := k.Method(name)
		if !ok {
			continue
		}
		if f, ok := subclassNamed(r.cb, look.Type(r.arena), classFactory); ok {
			return f
		}
	}
	f, _ := conventionalFactory(r.cb, k)
	return f
}

func conventionalFactory(cb *codex.Codebase, k codex.Class) (string, bool) {
	relative, ok := strings.CutPrefix(k.Name(), modelsNamespace)
	if !ok {
		relative = strings.TrimPrefix(k.Name(), appNamespace)
	}
	f, ok := cb.Class(factoriesNamespace + relative + factorySuffix)
	if !ok {
		return token.TextNone, false
	}
	return strings.Clone(f.Name()), true
}

func FactoryOf(cb *codex.Codebase, model string) (string, bool) {
	k, ok := cb.Class(model)
	if !ok || !k.Extends(classModel) {
		return token.TextNone, false
	}
	if look, ok := k.Method(newFactoryMethod); ok && !strings.EqualFold(look.Declaring().Name(), classHasFactory) {
		return subclassNamed(cb, look.Type(types.NewArena()), classFactory)
	}
	if f, ok := staticValue(k, factoryProperty); ok {
		return subclassNamed(cb, f, classFactory)
	}
	if f, ok := attributeArg(k.Decl(), classUseFactory, useFactoryParam); ok {
		return subclassNamed(cb, f, classFactory)
	}
	return conventionalFactory(cb, k)
}

func (r *resolver) countFactory(c analyzer.Call) (types.Type, bool) {
	model, ok := r.factoryModel(c.Receiver)
	if !ok || extension.ArgNamed(c, 0, paramCount).Kind() == types.KindNull {
		return types.Type{}, false
	}
	return c.Arena.Named(c.Receiver.Class(), types.Exact, c.Arena.Import(model), c.Arena.Int()), true
}

func (r *resolver) factoryCreate(c analyzer.Call) (types.Type, bool) {
	model, ok := r.factoryModel(c.Receiver)
	if !ok {
		return types.Type{}, false
	}
	model = c.Arena.Import(model)
	if c.Receiver.Len() == factoryArgs {
		return eloquentCollectionOf(c.Arena, model), true
	}
	return model, true
}

func (r *resolver) factoryModel(receiver types.Type) (types.Type, bool) {
	if receiver.Kind() != types.KindNamed {
		return types.Type{}, false
	}
	if receiver.Len() > 0 && receiver.At(0).Kind() == types.KindNamed && !strings.EqualFold(receiver.At(0).Class(), classModel) {
		return receiver.At(0), true
	}
	model := r.models.Get(receiver.Class(), func() types.Type { return r.declaredModel(receiver.Class()) })
	return model, !model.IsNil()
}

func (r *resolver) declaredModel(factory string) types.Type {
	k, ok := r.cb.Class(factory)
	if !ok {
		return types.Type{}
	}
	look, ok := k.Property(factoryModel)
	if !ok {
		return types.Type{}
	}
	if v := look.Member().Value(); v.Kind() == types.KindClassStringLit {
		return r.arena.Named(v.Class(), types.Exact)
	}
	return types.Type{}
}

func (r *resolver) factoryStateMethod(dst *types.Arena, x analyzer.MemberAccess) (analyzer.ResolvedMethod, bool) {
	relationship, relates := factoryRelationship(x.Name)
	if !relates && x.Name != trashedMethod || x.Receiver.Kind() != types.KindNamed {
		return analyzer.ResolvedMethod{}, false
	}
	made, ok := r.factoryModel(x.Receiver)
	if !ok {
		made = r.concreteArg(x.Receiver, classFactory)
	}
	if made.Kind() != types.KindNamed {
		return analyzer.ResolvedMethod{}, false
	}
	model, ok := r.cb.Class(made.Class())
	if !ok {
		return analyzer.ResolvedMethod{}, false
	}
	if relates {
		_, ok = model.Method(relationship)
	} else {
		ok = model.Extends(softDeletesTrait)
	}
	if !ok {
		return analyzer.ResolvedMethod{}, false
	}
	return analyzer.ResolvedMethod{Callable: extension.Variadic(dst, dynamicWhereParam, x.Receiver)}, true
}

func factoryRelationship(method string) (string, bool) {
	rest, ok := strings.CutPrefix(method, factoryForPrefix)
	if !ok {
		rest, ok = strings.CutPrefix(method, factoryHasPrefix)
	}
	if !ok {
		return token.TextNone, false
	}
	words := strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(camelSeparators, r) })
	var b strings.Builder
	for i, word := range words {
		if i == 0 {
			b.WriteString(strings.ToLower(word[:1]) + word[1:])
			continue
		}
		b.WriteString(strings.ToUpper(word[:1]) + word[1:])
	}
	return b.String(), b.Len() > 0
}
