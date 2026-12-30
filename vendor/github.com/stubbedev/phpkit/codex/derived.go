package codex

import (
	"cmp"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// derived holds what is made of all declarations. Extended is what Extended told of each
// class, and unset what was told of properties that are unset. Both outlive a change so that
// the change can tell whom it concerns.
type derived struct {
	lock     sync.Mutex
	held     map[any]any
	extended map[string]bool
	unset    map[unsetAsk]bool
	read     map[string]struct{}
}

// once gives what create made for the key, which lives until a declaration of the
// codebase changes.
func (d *derived) once(key any, create func() any) any {
	d.lock.Lock()
	defer d.lock.Unlock()
	held, ok := d.held[key]
	if !ok {
		if d.held == nil {
			d.held = map[any]any{}
		}
		held = create()
		d.held[key] = held
	}
	return held
}

// summed is a key of what the files of the project add up to, each by itself. That stands over a
// change of one that adds the same as before.
type summed interface{ sameFrom(old, now source) bool }

func standsOver(old, now source) func(key any) bool {
	return func(key any) bool {
		of, sums := key.(summed)
		return sums && of.sameFrom(old, now)
	}
}

func nothingStands(any) bool { return false }

// forget lets go before a change of what may be another after it: of all but what stands.
func (c *declarations) forget(stands func(key any) bool) {
	c.derived.lock.Lock()
	defer c.derived.lock.Unlock()
	maps.DeleteFunc(c.derived.held, func(key, _ any) bool { return !stands(key) })
	c.answered = append(c.answered[:0], ofFiles.about(token.TextNone))
}

// Derived gives what create made for the key, which lives until a declaration of the codebase
// changes. Create is to ask only the view that it is given: whoever is given what it made is
// noted to have asked for all of that. What it made may not hold on to the view.
func (c *Codebase) Derived(key any, create func(view *Codebase) any) any {
	held := c.d.onceAsked(key, func() any {
		asks := NewAsks()
		return asked{create(c.View(asks)), asks}
	}).(asked)
	c.noteAll(held.asks)
	return held.gives
}

// asked is what was made and what the codebase was asked for that.
type asked struct {
	gives any
	asks  *Asks
}

// onceAsked is once for what asks the codebase itself.
func (c *declarations) onceAsked(key any, create func() any) any {
	return c.derived.once(key, func() any { return sync.OnceValue(create) }).(func() any)()
}

// OnlyFunction tells whether no other declaration of the function can run in
// place of the one the codebase chose.
func (c *Codebase) OnlyFunction(name string) bool {
	c.noteName(ofFunction, name)
	return c.d.index.OnlyFunction(name)
}

// OnlyClass is OnlyFunction for a class.
func (c *Codebase) OnlyClass(name string) bool {
	c.noteName(ofClass, name)
	_, _, anonymous := ParseAnonymousClassName(name)
	return anonymous || c.d.index.OnlyClass(name)
}

// memberNames holds what is told of members by their names. Renamed are the names
// that classes give to methods of traits. Supplying tells that there may be classes that
// are not read yet.
type memberNames struct {
	moved       map[string]mover
	byReference map[string]struct{}
	renamed     []renaming
	supplying   bool
}

type renaming struct{ method, alias string }

// mover is the only class of which moved code names a member that the class has
// itself, or none when there are others.
type mover struct{ class string }

// ReadsBodies makes the codebase the codex.BodyReader for who cannot tell for which file
// it reads. BodiesRead then tells it of the file for good.
func (c *Codebase) ReadsBodies(of *File) {
	c.d.derived.lock.Lock()
	defer c.d.derived.lock.Unlock()
	if c.d.derived.read == nil {
		c.d.derived.read = map[string]struct{}{}
	}
	c.d.derived.read[hostfs.Key(of.Path())] = struct{}{}
}

func (c *Codebase) BodiesRead(path string) bool {
	c.d.derived.lock.Lock()
	defer c.d.derived.lock.Unlock()
	_, read := c.d.derived.read[hostfs.Key(path)]
	return read
}

type memberNamesKey struct{}

func (memberNamesKey) sameFrom(old, now source) bool {
	was, is := newMemberNames(), newMemberNames()
	was.add(old.file)
	is.add(now.file)
	return maps.Equal(was.moved, is.moved) && maps.Equal(was.byReference, is.byReference) && slices.Equal(was.renamed, is.renamed)
}

func newMemberNames() *memberNames {
	return &memberNames{moved: map[string]mover{}, byReference: map[string]struct{}{}}
}

func (c *declarations) memberNames() *memberNames {
	return c.derived.once(memberNamesKey{}, func() any {
		names := newMemberNames()
		names.supplying = c.supplying
		names.add(c.builtins)
		for _, s := range c.files {
			names.add(s.file)
		}
		names.rename()
		return names
	}).(*memberNames)
}

func (n *memberNames) add(f *File) {
	if f == nil {
		return
	}
	for name := range f.MovedNames() {
		n.moved[token.ToLowerASCII(name)] = mover{}
	}
	n.addMovers(f)
	for class := range f.Classes() {
		for adapted := range class.Adaptations() {
			if adapted.Alias() != token.TextNone {
				n.renamed = append(n.renamed, renaming{method: token.ToLowerASCII(adapted.Method()), alias: token.ToLowerASCII(adapted.Alias())})
			}
		}
	}
	for i := range f.members {
		m := f.members[i]
		if m.kind != symbols.Method {
			continue
		}
		for _, p := range cut(f.params, m.params) {
			if p.flags&symbols.ByRef != 0 {
				n.byReference[token.ToLowerASCII(f.str(m.name))] = struct{}{}
				break
			}
		}
	}
}

// rename tells of each alias what is told of the method, which may be an alias too.
func (n *memberNames) rename() {
	for grown := true; grown; {
		known := len(n.byReference)
		for _, r := range n.renamed {
			if _, ok := n.byReference[r.method]; ok {
				n.byReference[r.alias] = struct{}{}
			}
		}
		grown = len(n.byReference) > known
	}
}

// addMovers notes the members that moved code names in the class that has them. What
// a trait has is there in every class that uses it.
func (n *memberNames) addMovers(f *File) {
	for class := range f.Classes() {
		var by mover
		if class.Kind() != symbols.Trait {
			by.class = class.Name()
		}
		for m := range class.members() {
			if m.Stated()&NamedByMoved == 0 {
				continue
			}
			name := token.ToLowerASCII(m.Name())
			if known, ok := n.moved[name]; ok && known != by {
				n.moved[name] = mover{}
				continue
			}
			n.moved[name] = by
		}
	}
}

// MovedCodeReaches tells whether code outside of the class has a closure that writes
// or calls a member of the name, which may be bound to the scope of the class, or a
// callable that may be called in it.
func (c *Codebase) MovedCodeReaches(class, member string) bool {
	c.noteName(ofMovedCode, member)
	by, ok := c.d.memberNames().moved[token.ToLowerASCII(member)]
	return ok && (by == mover{} || !strings.EqualFold(by.class, class))
}

// TakesReferences tells whether any class may have a method of the name that takes an
// argument by reference.
func (c *Codebase) TakesReferences(method string) bool {
	c.noteName(ofReferences, method)
	names := c.d.memberNames()
	_, ok := names.byReference[token.ToLowerASCII(method)]
	return ok || names.supplying
}

type (
	hierarchyKey struct{}

	// heir is a class or trait that names another one that it is built on.
	heir struct {
		class ClassLike
		above ask
		as    kinship
	}

	// heirs are sorted by the class that they name.
	heirs []heir
)

func heirsIn(files ...*File) heirs {
	classes := 0
	for _, f := range files {
		classes += len(f.classes)
	}
	found := make(heirs, 0, 2*classes)
	for _, f := range files {
		for class := range f.Classes() {
			for name, as := range class.builtOn {
				found = append(found, heir{class, ofClass.about(lexer.TrimLeadingSeparator(name)), as})
			}
		}
	}
	slices.SortFunc(found, func(x, y heir) int { return cmp.Compare(x.above, y.above) })
	return found
}

// of gives the classes and traits that name a class to be built on it in one of the ways.
func (h heirs) of(name string, as kinship) iter.Seq[ClassLike] {
	return func(yield func(ClassLike) bool) {
		above := ofClass.about(name)
		at, _ := slices.BinarySearchFunc(h, above, func(k heir, of ask) int { return cmp.Compare(k.above, of) })
		for ; at < len(h) && h[at].above == above; at++ {
			if k := h[at]; k.as&as != 0 && k.class.names(name, k.as) && !yield(k.class) {
				return
			}
		}
	}
}

func (c ClassLike) names(above string, built kinship) bool {
	for name, as := range c.builtOn {
		if as == built && token.EqualFoldASCII(lexer.TrimLeadingSeparator(name), above) {
			return true
		}
	}
	return false
}

// builtOn gives the names of all that the class is built on, also of what PHP itself makes
// it implement.
func (c ClassLike) builtOn(yield func(name string, as kinship) bool) {
	if parent := c.Parent(); parent != token.TextNone && !yield(parent, extending) {
		return
	}
	for name := range c.Interfaces() {
		if !yield(name, implementing) {
			return
		}
	}
	for _, name := range implicitInterfaces(c, token.Latest) {
		if !yield(name, implementing) {
			return
		}
	}
	for name := range c.Traits() {
		if !yield(name, using) {
			return
		}
	}
}

// hierarchy is which classes and traits of the project are built on what. Builtin are those of
// PHP itself. Aliases are the lower-case names that class_alias() gives to each class, by its
// own in lower case. Counted holds how many extend those that were asked for.
type hierarchy struct {
	project, builtin heirs
	aliases          map[string][]string
	builtins         *File
	lock             sync.Mutex
	counted          map[string]int
}

// hierarchy is not noted: who asks for what is below a class is told when these are others.
func (c *Codebase) hierarchy() *hierarchy {
	return c.d.onceAsked(hierarchyKey{}, func() any {
		return &hierarchy{project: c.d.declared.heirsOf(c.d.files), builtin: c.d.builtinHeirs(), aliases: c.d.declared.aliasesOf(c.d.view().aliasesOf), builtins: c.d.builtins, counted: map[string]int{}}
	}).(*hierarchy)
}

func (h *hierarchy) isBuiltin(class ClassLike) bool { return class.File() == h.builtins }

// descend visits once each declaration that is built on a class in one of the ways, and what is
// built on that as long as visit tells to go on below.
func (h *hierarchy) descend(class string, as kinship, visit func(ClassLike) bool) {
	from := classKey(class)
	seen := map[ClassLike]struct{}{}
	reached := []string{from}
	for next := 0; next < len(reached); {
		above := reached[next]
		next++
		for _, name := range append(slices.Clip(h.aliases[above]), above) {
			for _, held := range [...]heirs{h.project, h.builtin} {
				for below := range held.of(name, as) {
					if _, known := seen[below]; known {
						continue
					}
					seen[below] = struct{}{}
					if key := classKey(below.Name()); key != from && visit(below) {
						reached = append(reached, key)
					}
				}
			}
		}
	}
}

// Heirs counts the classes of the project that extend a class, directly or not. It is not known
// where classes are supplied on demand, which may not be read yet.
func (c *Codebase) Heirs(class string) (count int, known bool) {
	if c.d.supplying {
		return 0, false
	}
	h := c.hierarchy()
	class = c.unaliased(h, class)
	c.note(ofHeirs.of(ofClass.about(class)))
	return h.count(classKey(class)), true
}

func (c *Codebase) unaliased(h *hierarchy, class string) string {
	if len(h.aliases) > 0 {
		if original, aliased := c.Aliased(class); aliased {
			return original
		}
	}
	return lexer.TrimLeadingSeparator(class)
}

func (h *hierarchy) count(class string) int {
	h.lock.Lock()
	defer h.lock.Unlock()
	count, known := h.counted[class]
	if known {
		return count
	}
	names := map[string]struct{}{}
	h.descend(class, extending, func(heir ClassLike) bool {
		if !h.isBuiltin(heir) {
			names[classKey(heir.Name())] = struct{}{}
		}
		return true
	})
	h.counted[class] = len(names)
	return len(names)
}

// Subtypes gives the classes, interfaces and enums that extend or implement a class or an
// interface, directly or not, by name, and whether these are all of the project: classes
// that are supplied on demand may not be read yet.
func (c *Codebase) Subtypes(class string) (subtypes []Class, all bool) {
	asked, ok := c.Class(class)
	if !ok {
		return nil, false
	}
	return c.hierarchy().subtypes(c, asked), !c.d.supplying
}

// subtypes goes through traits too below a class of PHP's own, as that may be what a trait has
// its users implement.
func (h *hierarchy) subtypes(c *Codebase, asked Class) []Class {
	c.note(ofSubtypes.of(ofClass.about(asked.Name())))
	as := subtyping
	if h.isBuiltin(asked.Decl()) {
		as |= using
	}
	var below []Class
	seen := map[string]struct{}{}
	h.descend(asked.Name(), as, func(heir ClassLike) bool {
		k, ok := c.Class(heir.Name())
		if !ok || !k.Extends(asked.Name()) {
			return false
		}
		if _, known := seen[k.Name()]; !known {
			seen[k.Name()] = struct{}{}
			if !h.isBuiltin(k.Decl()) && k.Decl().Kind() != symbols.Trait {
				below = append(below, k)
			}
		}
		return true
	})
	slices.SortFunc(below, byClassName)
	return below
}

// Below gives each declaration in the project of a class, interface, enum or trait that extends,
// implements or uses one of a name, directly or not, by name and place, and whether these are
// all, as Subtypes does. Of a name that is declared several times it is not decided which one
// PHP loads: all of them are given, and what is built on any of them. What the members do of
// the declarations given is not asked for by this.
func (c *Codebase) Below(name string) (below []ClassLike, all bool) {
	h := c.hierarchy()
	name = c.unaliased(h, name)
	c.note(ofBelow.of(ofClass.about(name)))
	h.descend(name, subtyping|using, func(k ClassLike) bool {
		if !h.isBuiltin(k) {
			below = append(below, k)
		}
		return true
	})
	slices.SortFunc(below, func(x, y ClassLike) int {
		return cmp.Or(strings.Compare(x.Name(), y.Name()), strings.Compare(x.File().Path(), y.File().Path()), cmp.Compare(x.Span().Start, y.Span().Start))
	})
	return below, !c.d.supplying
}

func byClassName(x, y Class) int { return strings.Compare(x.Name(), y.Name()) }

// aliasesOf gives the lower-case names that class_alias() gives to each class, by its own in
// lower case.
func (c *Codebase) aliasesOf() map[string][]string {
	c.d.mu.Lock()
	names := slices.Collect(maps.Keys(c.d.aliases))
	c.d.mu.Unlock()
	of := make(map[string][]string, len(names))
	for _, alias := range names {
		if original, ok := c.Aliased(alias); ok {
			key := token.ToLowerASCII(original)
			of[key] = append(of[key], alias)
		}
	}
	return of
}

// Overrides gives the methods with a body that run in place of the one that Class.Method
// finds, when the object is of a subtype: those of the subtypes or of the traits they use.
// It tells whether these are all of the project, as Subtypes does.
func (c *Codebase) Overrides(class, method string) (overrides []Lookup, all bool) {
	subtypes, all := c.Subtypes(class)
	seen := map[Member]struct{}{}
	if k, ok := c.Class(class); ok {
		if own, ok := k.Method(method); ok {
			seen[own.Member()] = struct{}{}
		}
	}
	for _, sub := range subtypes {
		look, ok := sub.Method(method)
		if !ok || look.Member().Flags()&symbols.Abstract != 0 || look.Declaring().Kind() == symbols.Interface {
			continue
		}
		if _, known := seen[look.Member()]; !known {
			seen[look.Member()] = struct{}{}
			overrides = append(overrides, look)
		}
	}
	return overrides, all
}

type havingKey struct{ method string }

// Having gives the classes and enums of the project whose objects have a method, their
// own, from a trait or inherited, by name, and whether these are all, as Subtypes does.
func (c *Codebase) Having(method string) (classes []Class, all bool) {
	key := token.ToLowerASCII(method)
	held := c.Derived(havingKey{key}, func(view *Codebase) any { return view.having(key) }).([]*class)
	classes = make([]Class, len(held))
	for i, k := range held {
		classes[i] = Class{k, c}
	}
	return classes, !c.d.supplying
}

func (c *Codebase) having(method string) []*class {
	h := c.hierarchy()
	var classes []*class
	seen := map[string]struct{}{}
	add := func(k Class) {
		if _, known := seen[k.Name()]; !known && k.Decl().Kind() != symbols.Interface {
			seen[k.Name()] = struct{}{}
			classes = append(classes, k.c)
		}
	}
	below := func(class string) {
		if k, ok := c.Class(class); ok {
			add(k)
			for _, sub := range h.subtypes(c, k) {
				add(sub)
			}
		}
	}
	for _, class := range c.declaring(method) {
		if class.Kind() != symbols.Trait {
			below(class.Name())
			continue
		}
		for _, user := range c.TraitUsers(class.Name()) {
			below(user.Class.Name())
		}
	}
	slices.SortFunc(classes, func(x, y *class) int { return strings.Compare(x.decl.Name(), y.decl.Name()) })
	return classes
}

// declaring gives what declares a method, by its lower-case name.
func (c *Codebase) declaring(method string) []ClassLike {
	c.noteName(ofDeclaring, method)
	return c.d.declared.declaring(method, c.d.files)
}

type extendedKey struct{}

func (extendedKey) sameFrom(old, now source) bool {
	was, is := map[string]string{}, map[string]string{}
	old.file.addSupertypes(was)
	now.file.addSupertypes(is)
	return maps.Equal(was, is) && maps.Equal(old.file.classKeys(), now.file.classKeys())
}

// classKeys gives the lower-case names of the classes in the file.
func (f *File) classKeys() map[string]struct{} {
	keys := map[string]struct{}{}
	if f == nil {
		return keys
	}
	for class := range f.Classes() {
		keys[token.ToLowerASCII(class.Name())] = struct{}{}
	}
	return keys
}

// extended are the builtin classes that others are a subtype of, by their lower-case name,
// and the names of parents that nothing declares, which may be aliases of builtin ones.
type extended struct {
	builtins map[string]struct{}
	unknown  []string
}

// Extended tells whether a class that is not builtin may be a subtype of the builtin one,
// and so have methods that run in place of the builtin ones. Classes that are supplied on
// demand may not be read yet. Set and Remove name the builtin class when they change that.
func (c *Codebase) Extended(builtin string) bool {
	if c.d.supplying {
		return true
	}
	key := token.ToLowerASCII(builtin)
	held := c.d.derived.once(extendedKey{}, func() any { return c.d.extended() }).(*extended)
	_, is := held.builtins[key]
	is = is || slices.ContainsFunc(held.unknown, func(alias string) bool {
		k, ok := c.Class(alias)
		return ok && k.Extends(builtin)
	})
	c.note(ofExtended.of(ofClass.about(key)))
	c.d.derived.noteExtended(key, is)
	return is
}

func (d *derived) noteExtended(key string, is bool) {
	d.lock.Lock()
	defer d.lock.Unlock()
	if d.extended == nil {
		d.extended = map[string]bool{}
	}
	d.extended[key] = is
}

func (c *declarations) extended() *extended {
	builtins := c.builtinClasses()
	parents := map[string]string{}
	declared := map[string]struct{}{}
	for _, s := range c.files {
		if s.file == nil {
			continue
		}
		maps.Copy(declared, s.file.classKeys())
		s.file.addSupertypes(parents)
	}
	held := &extended{builtins: map[string]struct{}{}}
	for key, name := range parents {
		_, known := declared[key]
		if class, ok := builtins[key]; ok {
			held.add(class, builtins)
		} else if !known {
			held.unknown = append(held.unknown, name)
		}
	}
	return held
}

func (c *declarations) builtinClasses() map[string]ClassLike {
	builtins := make(map[string]ClassLike, len(c.builtins.classes))
	for class := range c.builtins.Classes() {
		builtins[token.ToLowerASCII(class.Name())] = class
	}
	return builtins
}

// invalidateExtended adds the builtin classes of which Extended may tell something else
// once a file changed: those that its classes begin or cease to be a subtype of. An alias
// may stand for any.
func (c *declarations) invalidateExtended(old, now source, changed []string) []string {
	if len(c.derived.extended) == 0 {
		return changed
	}
	before, after := map[string]string{}, map[string]string{}
	old.file.addSupertypes(before)
	now.file.addSupertypes(after)
	aliased := len(old.aliases)+len(now.aliases) > 0
	if !aliased && maps.Equal(before, after) {
		return changed
	}
	gained, lost := c.builtinsAbove(after, before), c.builtinsAbove(before, after)
	var concerned []string
	for key, is := range c.derived.extended {
		by := gained
		if is {
			by = lost
		}
		if _, ok := by[key]; ok || aliased {
			concerned = append(concerned, key)
		}
	}
	slices.Sort(concerned)
	for _, key := range concerned {
		delete(c.derived.extended, key)
		c.answered = append(c.answered, ofExtended.of(ofClass.about(key)))
		changed = c.invalidate(key, changed)
	}
	return changed
}

// builtinsAbove gives the builtin classes that those of the names which are not among the
// others are or are a subtype of.
func (c *declarations) builtinsAbove(names, others map[string]string) map[string]struct{} {
	above := &extended{builtins: map[string]struct{}{}}
	var builtins map[string]ClassLike
	for key, name := range names {
		if _, ok := others[key]; ok {
			continue
		}
		if class, ok := c.decl(name); ok && c.builtin(class.File()) {
			if builtins == nil {
				builtins = c.builtinClasses()
			}
			above.add(class, builtins)
		}
	}
	return above.builtins
}

func (e *extended) add(class ClassLike, builtins map[string]ClassLike) {
	name := token.ToLowerASCII(class.Name())
	if _, known := e.builtins[name]; known {
		return
	}
	e.builtins[name] = struct{}{}
	for parent := range class.supertypes {
		if above, ok := builtins[token.ToLowerASCII(parent)]; ok {
			e.add(above, builtins)
		}
	}
}

// addSupertypes adds the names of the parents and the interfaces of the classes in the file.
func (f *File) addSupertypes(names map[string]string) {
	if f == nil {
		return
	}
	for class := range f.Classes() {
		for name := range class.supertypes {
			names[token.ToLowerASCII(name)] = name
		}
	}
}

// supertypes gives the names of the parent and the interfaces a class is declared with.
func (c ClassLike) supertypes(yield func(string) bool) {
	if parent := c.Parent(); parent != token.TextNone && !yield(parent) {
		return
	}
	for name := range c.Interfaces() {
		if !yield(name) {
			return
		}
	}
}
