package codex

import (
	"iter"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

// FileVersion is what one version of a file declares, or nothing where there is no such version.
type FileVersion struct {
	Table *symbols.Table
	Scan  *File
}

// FileVersion gives the version of a file that the codebase has.
func (c *Codebase) FileVersion(path string) FileVersion {
	table, _ := c.d.index.Table(path)
	return FileVersion{Table: table, Scan: c.d.files[hostfs.Key(path)].file}
}

func (d FileVersion) as(other FileVersion) bool {
	return d.Table != nil && other.Table != nil && d.Table.DeclaresAs(other.Table) && d.Scan.DeclaresAs(other.Scan)
}

// Changed tells of which asks a codebase answers something else since a file changed.
type Changed struct {
	any  bool
	asks []ask
}

// Any tells that it may be any.
func (c Changed) Any() bool { return c.any }

// Concerns tells whether one of the asks may be answered with something else.
func (c Changed) Concerns(asks *Asks) bool {
	return c.any || slices.ContainsFunc(c.asks, asks.has)
}

// Changed gives what the last Set or Remove changed, which gave the file at the path another
// version.
func (c *Codebase) Changed(path string, was, is FileVersion) Changed {
	replaced := was.Table != nil && is.Table != nil
	if replaced && was.Table.LinksAs(is.Table) && was.as(is) {
		return Changed{asks: slices.Clone(c.d.answered)}
	}
	if c.d.supplying || replaced && !was.Table.LinksAs(is.Table) || !replaced && (was.links() || is.links()) {
		return Changed{any: true}
	}
	d := difference{d: c.d, changed: map[ask]struct{}{}, classes: map[ask]struct{}{}, members: map[ask][]memberName{}}
	for _, k := range c.d.answered {
		d.add(k)
	}
	d.classLikes(was, is)
	d.functions(was, is)
	d.constants(was, is)
	d.named(was.Scan, is.Scan)
	d.kin(was.Scan, is.Scan)
	d.below()
	if d.links {
		return Changed{any: true}
	}
	asks := make([]ask, 0, len(d.changed))
	for k := range d.changed {
		asks = append(asks, k)
	}
	slices.Sort(asks)
	return Changed{asks: asks}
}

func (d FileVersion) links() bool {
	return d.Table != nil && d.Table.NumIncludes()+d.Table.NumAliases() > 0
}

type memberName struct {
	kind symbols.MemberKind
	name string
}

// difference collects what two versions of a file tell apart. Classes are those that are
// others themselves, and members are of those of which only that is another. Links tells that
// files may include others than before.
type difference struct {
	d       *declarations
	changed map[ask]struct{}
	classes map[ask]struct{}
	members map[ask][]memberName
	links   bool
}

func (d *difference) add(k ask) { d.changed[k] = struct{}{} }

// unlike gives the keys for which two versions do not have the same in the same order.
func unlike[K comparable, T any](was, is []T, key func(T) K, same func(x, y T) bool) []K {
	group := func(of []T) (keys []K, held map[K][]T) {
		held = map[K][]T{}
		for _, v := range of {
			k := key(v)
			if _, known := held[k]; !known {
				keys = append(keys, k)
			}
			held[k] = append(held[k], v)
		}
		return keys, held
	}
	keys, before := group(was)
	added, after := group(is)
	for _, k := range added {
		if _, known := before[k]; !known {
			keys = append(keys, k)
		}
	}
	return slices.DeleteFunc(keys, func(k K) bool { return slices.EqualFunc(before[k], after[k], same) })
}

func collected[T any](f *File, of func(*File) iter.Seq[T]) []T {
	if f == nil {
		return nil
	}
	return slices.Collect(of(f))
}

type flagged interface {
	Name() string
	Flags() symbols.Flags
}

// flags adds the names of which the symbols of the index have other flags, which decide what
// of several declarations runs.
func flags[S flagged](was, is FileVersion, of func(*symbols.Table) iter.Seq[S], add func(name string)) {
	in := func(v FileVersion) []S {
		if v.Table == nil {
			return nil
		}
		return slices.Collect(of(v.Table))
	}
	for _, name := range unlike(in(was), in(is), func(s S) string { return token.ToLowerASCII(s.Name()) }, func(x, y S) bool { return x.Flags() == y.Flags() }) {
		add(name)
	}
}

func (d *difference) isOther(class ask) bool {
	_, other := d.classes[class]
	return other
}

func (d *difference) class(name string) { d.classes[ofClass.about(name)] = struct{}{} }

func (d *difference) classLikes(was, is FileVersion) {
	before, after := collected(was.Scan, (*File).Classes), collected(is.Scan, (*File).Classes)
	key := func(c ClassLike) string { return classKey(c.Name()) }
	for _, name := range unlike(before, after, key, sameClass) {
		d.class(name)
	}
	for _, name := range unlike(before, after, key, sameMembers) {
		members := func(of []ClassLike) (all []Member) {
			for _, c := range of {
				if key(c) == name {
					all = slices.AppendSeq(all, c.members())
				}
			}
			return all
		}
		others := unlike(members(before), members(after), func(m Member) memberName {
			if m.Kind() == symbols.Method {
				return memberName{m.Kind(), token.ToLowerASCII(m.Name())}
			}
			return memberName{m.Kind(), m.Name()}
		}, sameMember)
		for _, m := range others {
			if m.kind == symbols.Method {
				d.add(ofDeclaring.about(m.name))
			}
		}
		if class := ofClass.about(name); !d.isOther(class) {
			d.members[class] = others
		}
	}
}

// sameClass tells whether two versions of a class are the same but for their members.
func sameClass(x, y ClassLike) bool {
	_, stringable := x.declaredMethod(token.TextToString)
	_, too := y.declaredMethod(token.TextToString)
	return stringable == too && x.f.strictTypes == y.f.strictTypes && x.KeepsConstructor() == y.KeepsConstructor() && twins{x.f, y.f}.sameClass(*x.r(), *y.r())
}

func sameMembers(x, y ClassLike) bool {
	return slices.EqualFunc(slices.Collect(x.members()), slices.Collect(y.members()), sameMember)
}

func sameMember(x, y Member) bool { return twins{x.f, y.f}.sameMember(x, y) }

func (d *difference) functions(was, is FileVersion) {
	add := func(name string) { d.add(ofFunction.about(name)) }
	flags(was, is, (*symbols.Table).Functions, add)
	for _, name := range unlike(collected(was.Scan, (*File).Functions), collected(is.Scan, (*File).Functions), func(m Member) string { return token.ToLowerASCII(m.Name()) }, sameMember) {
		add(name)
	}
}

func (d *difference) constants(was, is FileVersion) {
	add := func(name string) {
		d.add(ofConstant.about(name))
		d.add(ofAllConstants.about(token.TextNone))
		d.links = d.links || d.d.index.IncludesBy(name)
	}
	flags(was, is, (*symbols.Table).Constants, add)
	for _, name := range unlike(collected(was.Scan, (*File).Constants), collected(is.Scan, (*File).Constants), Constant.Name, func(x, y Constant) bool {
		t := twins{x.f, y.f}
		return x.Doc() == y.Doc() && t.typ(x.r().value, y.r().value) && t.typ(x.r().docType, y.r().docType)
	}) {
		add(name)
	}
}

// named adds what is told of members by their names alone.
func (d *difference) named(was, is *File) {
	names := func(f *File) *memberNames {
		n := &memberNames{moved: map[string]mover{}, byReference: map[string]struct{}{}}
		if f != nil {
			n.add(f)
		}
		return n
	}
	before, after := names(was), names(is)
	for _, name := range unlikeKeys(before.moved, after.moved) {
		d.add(ofMovedCode.about(name))
	}
	referring := map[string]struct{}{}
	for _, name := range unlikeKeys(before.byReference, after.byReference) {
		referring[name] = struct{}{}
	}
	for _, r := range unlike(before.renamed, after.renamed, func(r renaming) renaming { return r }, func(renaming, renaming) bool { return true }) {
		referring[r.alias] = struct{}{}
	}
	if len(referring) > 0 {
		(&memberNames{byReference: referring, renamed: d.d.memberNames().renamed}).rename()
	}
	for name := range referring {
		d.add(ofReferences.about(name))
	}
}

func unlikeKeys[V comparable](x, y map[string]V) []string {
	var keys []string
	for k, v := range x {
		if w, ok := y[k]; !ok || v != w {
			keys = append(keys, k)
		}
	}
	for k := range y {
		if _, ok := x[k]; !ok {
			keys = append(keys, k)
		}
	}
	return keys
}

// kin adds the asks of what is built on the classes on which something came to be built, or
// ceased to be. A class that is declared by the name of an alias takes what is built on that from
// the class that the alias stands for.
func (d *difference) kin(was, is *File) {
	x, y := was.kin(nil), is.kin(nil)
	var hidden []ask
	if len(d.classes) > 0 {
		held := d.d.lineageOf()
		for _, k := range held {
			if k.as == standingFor && d.isOther(k.below) && len(held.under(k.below)) > 0 {
				hidden = append(hidden, k.below)
			}
		}
	}
	above := func(as kinship, asked question) {
		classes := map[ask]struct{}{}
		for _, alias := range hidden {
			classes[alias] = struct{}{}
		}
		for _, k := range unlike(x, y, func(k kin) kin { return k }, func(kin, kin) bool { return true }) {
			if k.as&as != 0 {
				classes[k.above] = struct{}{}
			}
		}
		if len(classes) == 0 {
			return
		}
		d.d.lineageOf().over(classes, as)
		for class := range classes {
			d.add(asked.of(class))
		}
	}
	above(extending, ofHeirs)
	above(subtyping|using, ofSubtypes)
	above(subtyping|using, ofBelow)
	above(using, ofTraitUsers)
}

// below adds all that is asked of the classes and members, and of the classes built on them. A
// class that adapts a trait may have its members by another name.
func (d *difference) below() {
	if len(d.classes)+len(d.members) == 0 {
		return
	}
	held := d.d.lineageOf()
	for class, members := range d.members {
		held.descend([]ask{class}, func(k ask, adapts bool) bool {
			if adapts {
				d.classes[k] = struct{}{}
				return false
			}
			d.add(ofMembers.of(k))
			for _, m := range members {
				d.add(k.member(m.kind, m.name))
			}
			return true
		})
	}
	others := make([]ask, 0, len(d.classes))
	for class := range d.classes {
		others = append(others, class)
	}
	held.descend(others, func(k ask, _ bool) bool {
		d.add(k)
		return true
	})
}

// descend visits the classes and what is built on them, as long as visit tells to go on below.
func (l lineage) descend(classes []ask, visit func(class ask, adapts bool) bool) {
	seen := map[ask]struct{}{}
	for _, class := range classes {
		if seen[class] = struct{}{}; !visit(class, false) {
			return
		}
	}
	for i := 0; i < len(classes); i++ {
		for _, k := range l.under(classes[i]) {
			if _, known := seen[k.below]; known {
				continue
			}
			seen[k.below] = struct{}{}
			if visit(k.below, k.adapts && k.as == using) {
				classes = append(classes, k.below)
			}
		}
	}
}

func (t twins) sameClass(x, y classRecord) bool {
	return t.header(x, y) && t.templates(x.templates, y.templates) && t.attributes(x.attributes, y.attributes) &&
		slices.EqualFunc(cut(t.f.aliases(), x.aliases), cut(t.g.aliases(), y.aliases), func(x, y aliasRecord) bool {
			return x.imported == y.imported && t.text(x.name, y.name) && t.typ(x.typ, y.typ) && t.templates(x.templates, y.templates)
		}) &&
		slices.EqualFunc(cut(t.f.adaptations(), x.adaptations), cut(t.g.adaptations(), y.adaptations), t.adaptation)
}

// header tells whether two classes are built on the same.
func (t twins) header(x, y classRecord) bool {
	alike := t.text(x.parent, y.parent) && t.names(x.interfaces, y.interfaces) && t.names(x.traits, y.traits) && t.types(x.mixins, y.mixins) && t.typ(x.backing, y.backing) &&
		slices.EqualFunc(cut(t.f.inherits(), x.inherits), cut(t.g.inherits(), y.inherits), func(x, y inheritRecord) bool {
			return x.kind == y.kind && t.text(x.name, y.name) && t.types(x.args, y.args)
		})
	for _, r := range [...]*classRecord{&x, &y} {
		r.withoutPlaces()
	}
	return alike && x == y
}

// withoutPlaces leaves of a class what it has itself, and nothing that lies elsewhere.
func (r *classRecord) withoutPlaces() {
	r.name, r.parent, r.backing, r.span, r.nameSpan = text{}, text{}, 0, ast.Span{}, ast.Span{}
	r.interfaces, r.traits, r.inherits, r.mixins, r.attributes, r.members = list{}, list{}, list{}, list{}, list{}, list{}
	r.templates, r.aliases, r.adaptations = list{}, list{}, list{}
}

func (t twins) adaptation(x, y adaptationRecord) bool {
	alike := t.text(x.trait, y.trait) && t.text(x.method, y.method) && t.text(x.alias, y.alias) && t.names(x.insteadOf, y.insteadOf)
	for _, r := range [...]*adaptationRecord{&x, &y} {
		r.trait, r.method, r.alias, r.insteadOf = text{}, text{}, text{}, list{}
	}
	return alike && x == y
}

func (t twins) templates(x, y list) bool {
	return slices.EqualFunc(cut(t.f.templates(), x), cut(t.g.templates(), y), func(x, y templateRecord) bool {
		alike := t.text(x.name, y.name) && t.typ(x.bound, y.bound) && t.typ(x.lower, y.lower) && t.typ(x.def, y.def)
		for _, r := range [...]*templateRecord{&x, &y} {
			r.name, r.bound, r.lower, r.def = text{}, 0, 0, 0
		}
		return alike && x == y
	})
}

func (t twins) attributes(x, y list) bool {
	return slices.EqualFunc(cut(t.f.attributes(), x), cut(t.g.attributes(), y), func(x, y attributeRecord) bool {
		return t.text(x.name, y.name) && t.typ(x.args, y.args)
	})
}

func (t twins) sameMember(x, y Member) bool {
	r, s := *x.r(), *y.r()
	alike := t.text(r.name, s.name) && t.typ(r.native, s.native) && t.typ(r.docType, s.docType) && t.typ(r.value, s.value) && t.attributes(r.attributes, s.attributes) &&
		slices.EqualFunc(cut(t.f.params, r.params), cut(t.g.params, s.params), t.param) && t.wholeSignature(x.signature(), y.signature()) &&
		slices.EqualFunc(x.aliases(), y.aliases(), func(x, y functionAliasRecord) bool { return t.text(x.name, y.name) && t.typ(x.typ, y.typ) })
	for _, r := range [...]*memberRecord{&r, &s} {
		r.withoutPlaces()
		r.bodyFlags = 0
	}
	return alike && r == s
}

// withoutPlaces leaves of a member what it has itself, and nothing that lies elsewhere.
func (r *memberRecord) withoutPlaces() {
	r.name, r.native, r.docType, r.value, r.span, r.nameSpan = text{}, 0, 0, 0, ast.Span{}, ast.Span{}
	r.attributes, r.params, r.signature, r.body = list{}, list{}, 0, 0
}

// aliases gives the names that the member itself gives to types.
func (m Member) aliases() []functionAliasRecord {
	all, owner := m.f.fnAliases(), m.NameSpan().Start
	return slices.DeleteFunc(slices.Clone(all), func(r functionAliasRecord) bool { return r.owner != owner })
}

func (t twins) wholeSignature(x, y signatureRecord) bool {
	alike := t.templates(x.templates, y.templates) && t.types(x.throws, y.throws) && t.typ(x.selfOut, y.selfOut) && t.typ(x.ifThisIs, y.ifThisIs) && t.typ(x.globalReturn, y.globalReturn) &&
		slices.EqualFunc(cut(t.f.asserts(), x.asserts), cut(t.g.asserts(), y.asserts), func(x, y assertRecord) bool {
			alike := t.text(x.target, y.target) && t.text(x.member, y.member) && t.typ(x.typ, y.typ)
			for _, r := range [...]*assertRecord{&x, &y} {
				r.target, r.member, r.typ = text{}, text{}, 0
			}
			return alike && x == y
		})
	for _, r := range [...]*signatureRecord{&x, &y} {
		r.templates, r.throws, r.asserts, r.selfOut, r.ifThisIs, r.globalReturn = list{}, list{}, list{}, 0, 0, 0
	}
	return alike && x == y
}
