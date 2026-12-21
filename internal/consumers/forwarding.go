package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

func (f *framework) forwardedTo(class string) []string {
	key := strings.ToLower(class)
	if found, ok := f.through.Load(key); ok {
		return found.([]string)
	}
	seen := map[string]bool{key: true}
	reached := []string{class}
	for at := 0; at < len(reached); at++ {
		for _, next := range f.forwards(reached[at]) {
			if lowered := strings.ToLower(next); !seen[lowered] {
				seen[lowered] = true
				reached = append(reached, next)
			}
		}
	}
	f.through.Store(key, reached)
	return reached
}

func (f *framework) forwards(class string) []string {
	k, ok := f.h.Class(class)
	if !ok {
		return nil
	}
	var next []string
	if root, ok := f.h.FacadeRoot(class); ok {
		next = append(next, root)
	}
	if builder, ok := f.h.Builder(class); ok {
		next = append(next, builder)
	}
	for declared := range chain(k.Decl(), k.Ancestors()) {
		for mixin := range declared.Mixins() {
			if mixin.Kind() == types.KindNamed && f.h.Exists(mixin.Class()) {
				next = append(next, mixin.Class())
			}
		}
	}
	return next
}

func (f *framework) anyForwarding(class string, reaches func(class string) bool) bool {
	return f.h.Exists(class) && slices.ContainsFunc(f.forwardedTo(class), reaches)
}

func (f *framework) forwardingTo(reaches func(class string) bool) []string {
	var found []string
	for _, class := range slices.Concat(f.h.Facades(), f.h.Descendants(index.EloquentModel)) {
		if f.anyForwarding(class, reaches) {
			found = append(found, index.ShortName(class))
		}
	}
	return found
}

type runsMacro struct {
	name   *string
	stores []string
}

func (r runsMacro) stored(f *framework, class string) bool {
	store, ok := macroStore(f.h, class)
	return ok && (len(r.stores) == 0 || listed(r.stores, store))
}

func (r runsMacro) reached(f *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(forwarded)
	if !ok || r.name != nil && *r.name != at.member {
		return 0, false
	}
	reached, ok := at.receivers.matching(func(class string) bool {
		return f.anyForwarding(class, func(class string) bool { return r.stored(f, class) })
	})
	if r.name == nil {
		reached = reached.Max(target.ByName)
	}
	return reached, ok
}

func (r runsMacro) needles(f *framework) []string {
	if r.name != nil {
		return []string{*r.name}
	}
	needles := []string{forwardedWord}
	for _, store := range r.stores {
		needles = append(needles, index.ShortName(store))
	}
	return append(needles, f.forwardingTo(func(class string) bool { return r.stored(f, class) })...)
}

type mixesIn struct {
	holders []string
	mixin   string
}

func (m mixesIn) reached(f *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(passes)
	if !ok || at.calling != onClass || !strings.EqualFold(at.member, methodMixin) || len(at.arguments) == 0 {
		return 0, false
	}
	if !slices.ContainsFunc(at.receivers.Known, func(class string) bool { return listed(m.holders, class) }) {
		return 0, false
	}
	return at.arguments[0].classes.matching(func(class string) bool { return strings.EqualFold(class, m.mixin) })
}

func (mixesIn) needles(*framework) []string { return []string{methodMixin} }
