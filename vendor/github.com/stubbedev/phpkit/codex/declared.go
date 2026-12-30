package codex

import (
	"cmp"
	"slices"
	"sync"

	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// declared keeps what was asked of all files of the project over their changes, and has the part
// of one file replaced when that changes. Heirs are none until they are asked for, and methods
// holds what declares those that were asked for, by their lower-case names. Aliases are the names
// that class_alias() gives to each class, until a file declares something else than before.
type declared struct {
	lock    sync.Mutex
	heirs   heirs
	methods map[string][]ClassLike
	aliases map[string][]string
}

func (d *declared) heirsOf(files map[string]source) heirs {
	d.lock.Lock()
	defer d.lock.Unlock()
	if d.heirs == nil {
		held := make([]*File, 0, len(files))
		for _, s := range files {
			if s.file != nil {
				held = append(held, s.file)
			}
		}
		d.heirs = heirsIn(held...)
	}
	return d.heirs
}

func (d *declared) declaring(method string, files map[string]source) []ClassLike {
	d.lock.Lock()
	defer d.lock.Unlock()
	found, asked := d.methods[method]
	if asked {
		return found
	}
	for _, s := range files {
		found = s.file.appendDeclaring(found, method)
	}
	if d.methods == nil {
		d.methods = map[string][]ClassLike{}
	}
	d.methods[method] = found
	return found
}

func (f *File) appendDeclaring(found []ClassLike, method string) []ClassLike {
	if f == nil {
		return found
	}
	for class := range f.Classes() {
		for m := range class.members() {
			if m.Kind() == symbols.Method && token.EqualFoldASCII(m.Name(), method) {
				found = append(found, class)
			}
		}
	}
	return found
}

// aliasesOf is asked for by one at a time, and find asks the codebase itself.
func (d *declared) aliasesOf(find func() map[string][]string) map[string][]string {
	d.lock.Lock()
	held := d.aliases
	d.lock.Unlock()
	if held != nil {
		return held
	}
	found := find()
	d.lock.Lock()
	defer d.lock.Unlock()
	d.aliases = found
	return found
}

// chosenAnew lets go of what rests on which declaration of a name PHP takes.
func (d *declared) chosenAnew() {
	d.lock.Lock()
	defer d.lock.Unlock()
	d.aliases = nil
}

// replace is called while nothing reads what the codebase holds.
func (d *declared) replace(was, is *File) {
	d.lock.Lock()
	defer d.lock.Unlock()
	if d.heirs != nil {
		d.heirs = slices.DeleteFunc(d.heirs, func(h heir) bool { return h.class.File() == was })
		if is != nil {
			for _, h := range heirsIn(is) {
				at, _ := slices.BinarySearchFunc(d.heirs, h.above, func(k heir, of ask) int { return cmp.Compare(k.above, of) })
				d.heirs = slices.Insert(d.heirs, at, h)
			}
		}
	}
	for method, found := range d.methods {
		found = slices.DeleteFunc(found, func(class ClassLike) bool { return class.File() == was })
		d.methods[method] = is.appendDeclaring(found, method)
	}
}
