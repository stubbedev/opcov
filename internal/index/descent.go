package index

import (
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
)

// descent finds the classes below another from the names their declarations
// write, so that only those classes are linked. Classes below a name the
// declarations do not settle, such as an alias, are linked once to learn their
// ancestors.
type descent struct {
	cb       *codex.Codebase
	classes  []string
	declared func() declaredDescent
	linked   func() map[string][]string
	found    sync.Map
}

type declaredDescent struct {
	names     map[string]string
	alone     map[string]codex.ClassLike
	below     map[string][]string
	uncertain map[string]bool
	settled   map[string][]string
}

func newDescent(cb *codex.Codebase, classes []string, files []scanned) *descent {
	d := &descent{cb: cb, classes: classes}
	d.declared = sync.OnceValue(func() declaredDescent { return d.readDeclared(files) })
	d.linked = sync.OnceValue(func() map[string][]string { return d.link(classes) })
	return d
}

func (d *descent) of(class string) []string {
	key := strings.ToLower(class)
	if found, ok := d.found.Load(key); ok {
		return found.([]string)
	}
	found, _ := d.found.LoadOrStore(key, d.read(key))
	return found.([]string)
}

func (d *descent) read(key string) []string {
	if implicitAncestor(key) {
		return d.linked()[key]
	}
	declared := d.declared()
	found := slices.Clone(declared.settled[key])
	for below := range declared.reached([]string{key}) {
		name, scanned := declared.names[below]
		if !scanned || declared.uncertain[below] || below == key {
			continue
		}
		if class, ok := d.cb.Class(name); ok && class.Extends(key) {
			found = append(found, name)
		}
	}
	slices.Sort(found)
	return slices.Clip(found)
}

func implicitAncestor(key string) bool {
	switch key {
	case strings.ToLower(token.TextUnitEnum), strings.ToLower(token.TextBackedEnum), strings.ToLower(token.TextStringable):
		return true
	}
	return false
}

func (d *descent) link(classes []string) map[string][]string {
	descendants := map[string][]string{}
	for _, name := range classes {
		class, ok := d.cb.Class(name)
		if !ok {
			continue
		}
		for ancestor := range class.Ancestors() {
			at := strings.ToLower(ancestor.Name())
			descendants[at] = append(descendants[at], name)
		}
	}
	return descendants
}

func (d *descent) readDeclared(files []scanned) declaredDescent {
	found := declaredDescent{names: make(map[string]string, len(d.classes)), below: make(map[string][]string, len(d.classes)), alone: make(map[string]codex.ClassLike, len(d.classes))}
	var ambiguous []string
	for _, name := range d.classes {
		key := strings.ToLower(name)
		if _, taken := found.names[key]; taken {
			ambiguous = append(ambiguous, key)
		}
		found.names[key] = name
	}
	builtin, contested := map[string]bool{}, map[string]bool{}
	add := func(class codex.ClassLike) {
		key := strings.ToLower(class.Name())
		for above := range directAncestors(class) {
			at := strings.ToLower(strings.TrimLeft(above, token.TextNamespaceSeparator))
			found.below[at] = append(found.below[at], key)
		}
	}
	for class := range d.cb.Builtins().Classes() {
		builtin[strings.ToLower(class.Name())] = true
		add(class)
	}
	aliased := map[string]bool{}
	for _, f := range files {
		for class := range f.source.Scan.Classes() {
			add(class)
			key := strings.ToLower(class.Name())
			if _, declared := found.alone[key]; declared || builtin[key] {
				contested[key] = true
			}
			found.alone[key] = class
		}
		for alias := range f.table.Aliases() {
			aliased[strings.ToLower(alias.Name())] = true
		}
	}
	maps.DeleteFunc(found.alone, func(key string, _ codex.ClassLike) bool { return contested[key] || aliased[key] })
	for above := range found.below {
		if _, scanned := found.names[above]; aliased[above] || !scanned && !builtin[above] {
			ambiguous = append(ambiguous, above)
		}
	}
	found.uncertain = found.reached(ambiguous)
	var uncertain []string
	for _, name := range d.classes {
		if found.uncertain[strings.ToLower(name)] {
			uncertain = append(uncertain, name)
		}
	}
	found.settled = d.link(uncertain)
	return found
}

func directAncestors(class codex.ClassLike) iter.Seq[string] {
	return func(yield func(string) bool) {
		if parent := class.Parent(); parent != "" && !yield(parent) {
			return
		}
		for name := range class.Interfaces() {
			if !yield(name) {
				return
			}
		}
		for name := range class.Traits() {
			if !yield(name) {
				return
			}
		}
	}
}

// declaration is the class a name declares when nothing else in the project
// declares or aliases that name.
func (d *descent) declaration(name string) (codex.ClassLike, bool) {
	return fold.Lookup(d.declared().alone, strings.TrimLeft(name, token.TextNamespaceSeparator))
}

func (d *descent) edited(f *codex.File) {
	alone := d.declared().alone
	for class := range f.Classes() {
		key := strings.ToLower(class.Name())
		if _, ok := alone[key]; ok {
			alone[key] = class
		}
	}
}

func (d declaredDescent) reached(from []string) map[string]bool {
	reached := make(map[string]bool, len(from))
	for len(from) > 0 {
		key := from[len(from)-1]
		from = from[:len(from)-1]
		if reached[key] {
			continue
		}
		reached[key] = true
		from = append(from, d.below[key]...)
	}
	return reached
}
