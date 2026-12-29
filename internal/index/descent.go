package index

import (
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
)

// descent answers from what the declarations write, so that only the classes
// below one that is asked for are linked.
type descent struct {
	cb      *codex.Codebase
	written map[string][]string
	alone   func() map[string]codex.ClassLike
	found   sync.Map
}

func newDescent(cb *codex.Codebase, classes []string, files []scanned) *descent {
	written := make(map[string][]string, len(classes))
	for _, name := range classes {
		key := strings.ToLower(name)
		written[key] = append(written[key], name)
	}
	return &descent{cb: cb, written: written, alone: sync.OnceValue(func() map[string]codex.ClassLike { return declaredAlone(cb, files) })}
}

func (d *descent) of(class string) []string {
	key := strings.ToLower(strings.TrimLeft(class, token.TextNamespaceSeparator))
	if found, ok := d.found.Load(key); ok {
		return found.([]string)
	}
	found, _ := d.found.LoadOrStore(key, d.read(key))
	return found.([]string)
}

func (d *descent) read(key string) []string {
	var found []string
	declared, _ := d.cb.Below(key)
	seen := map[string]bool{key: true}
	for _, below := range declared {
		name := strings.ToLower(below.Name())
		if seen[name] {
			continue
		}
		seen[name] = true
		if class, ok := d.cb.Class(below.Name()); ok && class.Extends(key) {
			found = append(found, d.written[name]...)
		}
	}
	slices.Sort(found)
	return slices.Clip(found)
}

// declaredAlone gives the classes of which nothing else in the project
// declares or aliases the name.
func declaredAlone(cb *codex.Codebase, files []scanned) map[string]codex.ClassLike {
	alone, times := map[string]codex.ClassLike{}, map[string]int{}
	for _, f := range files {
		for class := range f.source.Scan.Classes() {
			key := strings.ToLower(class.Name())
			alone[key] = class
			times[key]++
		}
	}
	for key, count := range times {
		if count > 1 {
			delete(alone, key)
		}
	}
	for class := range cb.Builtins().Classes() {
		delete(alone, strings.ToLower(class.Name()))
	}
	for _, f := range files {
		for alias := range f.table.Aliases() {
			delete(alone, strings.ToLower(alias.Name()))
		}
	}
	return alone
}

func (d *descent) declaration(name string) (codex.ClassLike, bool) {
	return fold.Lookup(d.alone(), strings.TrimLeft(name, token.TextNamespaceSeparator))
}

func (d *descent) edited(f *codex.File) {
	alone := d.alone()
	for class := range f.Classes() {
		key := strings.ToLower(class.Name())
		if _, ok := alone[key]; ok {
			alone[key] = class
		}
	}
}
