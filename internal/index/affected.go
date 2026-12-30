package index

import (
	"fmt"
	"iter"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/plugins/laravel/discovery"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	bladeExtension = ".blade" + scripts.Extension
	docOpening     = "/**"
	whitespace     = " \t\r\n\f\v"
)

var fixedBases = []string{scripts.ServiceProvider, ClassFacade}

func configuresModel(member string) bool {
	for field := range discovery.NumModelFields {
		if strings.EqualFold(field.Name(), member) {
			return true
		}
	}
	return false
}

type Names map[string]bool

func (n Names) Add(member string) {
	member = foldedName(member)
	n[member] = true
	for _, affix := range [...]struct{ before, after string }{{PrefixScope, ""}, {PrefixGet, SuffixAttribute}, {PrefixSet, SuffixAttribute}} {
		if inner, ok := strings.CutPrefix(member, affix.before); ok {
			if inner, ok = strings.CutSuffix(inner, strings.ToLower(affix.after)); ok && inner != "" {
				n[inner] = true
			}
		}
	}
}

func (n Names) MentionedIn(src string) bool {
	if len(n) == 0 {
		return false
	}
	initials := n.initials()
	for start, word := range words(src) {
		if initials[foldedInitial(word)] && n[foldedName(word)] && !NamesVariable(src[:start]) {
			return true
		}
	}
	return false
}

func (n Names) initials() *[256]bool {
	var found [256]bool
	for b := utf8.RuneSelf; b < len(found); b++ {
		found[b] = true
	}
	for name := range n {
		found[foldedInitial(name)] = true
	}
	return &found
}

func foldedInitial(word string) byte {
	for i := range len(word) {
		if word[i] != '_' {
			return token.LowerASCII(word[i])
		}
	}
	return 0
}

func foldedName(name string) string { return strings.ToLower(strings.ReplaceAll(name, "_", "")) }

func NamesVariable(preceding string) bool {
	owner, ok := strings.CutSuffix(preceding, variableSigil)
	return ok && !strings.HasSuffix(strings.TrimRight(owner, whitespace), token.TextDoubleColon)
}

func IsNameByte(b byte) bool {
	return b >= utf8.RuneSelf || b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

func words(text string) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		for at := 0; at < len(text); at++ {
			start := at
			for at < len(text) && IsNameByte(text[at]) {
				at++
			}
			if at > start && !yield(start, text[start:at]) {
				return
			}
		}
	}
}

type Affected struct {
	Names    Names
	Sources  map[string]bool
	OneSided []codex.ClassLike
}

type revisions struct {
	base, head *Index
	implicit   []string
	found      Affected
}

func (x *Index) Affected(head *Index, paths, implicit []string) (Affected, bool) {
	r := revisions{base: x, head: head, implicit: implicit, found: Affected{Names: Names{}, Sources: map[string]bool{}}}
	for _, path := range paths {
		_, inBase := x.Position(path)
		_, inHead := head.Position(path)
		if !inBase && !inHead && IsInput(path) && !strings.HasSuffix(path, bladeExtension) && r.looksAt(path) {
			return Affected{}, false
		}
	}
	changed := r.changed()
	absent := r.absent()
	if r.fixed(changed) || r.registrationsDiffer(changed) || r.rekeyed(changed) || r.referenced(absent, changed) || r.forwardingDiffers() || r.schemaDiffers() || r.hookedDiffer(changed) || !r.declarations(changed, absent) {
		return Affected{}, false
	}
	r.traits()
	oneSided := [2][]codex.ClassLike{r.base.declarationsOf(absent), r.head.declarationsOf(absent)}
	r.found.OneSided = slices.Concat(oneSided[:]...)
	r.bodies(changed, absent)
	r.lent(changed, oneSided)
	return r.found, true
}

// SameDeclarations reports whether the indexes hold the same files and none of
// those that differ do so in a declaration.
func (x *Index) SameDeclarations(other *Index) bool {
	r := revisions{base: x, head: other}
	return !slices.ContainsFunc(r.changed(), func(path string) bool {
		sides := r.sides(path)
		return len(sides) != 2 || slices.ContainsFunc(sides, (*Source).declares) && skeleton(sides[0]) != skeleton(sides[1])
	})
}

func (s *Source) declares() bool {
	for range s.Scan.Classes() {
		return true
	}
	for range s.Scan.Functions() {
		return true
	}
	for range s.Scan.Constants() {
		return true
	}
	return false
}

func (x *Index) declarationsOf(classes map[string]bool) []codex.ClassLike {
	var found []codex.ClassLike
	for _, class := range slices.Sorted(maps.Keys(classes)) {
		if declared, ok := x.hierarchy.Declaration(class); ok {
			found = append(found, declared)
		}
	}
	return found
}

func (r revisions) lent(changed []string, oneSided [2][]codex.ClassLike) {
	var takes [2]map[classMember]bool
	for i, x := range []*Index{r.base, r.head} {
		takes[i] = map[classMember]bool{}
		classes := oneSided[i]
		for _, path := range changed {
			if source, ok := x.Source(path); ok {
				classes = slices.AppendSeq(classes, source.Scan.Classes())
			}
		}
		for _, class := range classes {
			for m := range class.Members(codex.Unnoted{}) {
				if m.Kind() == symbols.Method {
					takes[i][memberOf(class.Name(), token.ToLowerASCII(m.Name()))] = takesReference(m)
				}
			}
		}
	}
	methods, references := Names{}, Names{}
	for method := range differing(takes[0], takes[1]) {
		methods.Add(method.name)
		if takes[0][method] || takes[1][method] {
			references.Add(method.name)
		}
	}
	for _, source := range r.head.sources {
		if _, differs := slices.BinarySearch(changed, source.Path); differs || !references.MentionedIn(source.Src) && (!source.writesStatics() || !methods.MentionedIn(source.Src)) {
			continue
		}
		if before, ok := r.base.Source(source.Path); ok {
			r.writtenApart(r.base.writtenTypes(before), r.head.writtenTypes(source))
		}
	}
}

func (r revisions) writtenApart(before, after map[classMember]string) {
	for _, x := range []*Index{r.base, r.head} {
		x.writtenOtherwise(before, after, r.found.Names)
	}
}

func (r revisions) looksAt(path string) bool {
	if path == RootManifest {
		return true
	}
	looked := func(names func(*lookups) *nameSet, abs string) bool {
		return names(r.base.lookups).has(hostfs.Name(abs)) || names(r.head.lookups).has(hostfs.Name(abs))
	}
	abs := r.head.project.Absolute(path)
	if looked(func(l *lookups) *nameSet { return &l.read }, abs) {
		return true
	}
	for r.base.project.exists(abs) != r.head.project.exists(abs) {
		if looked(func(l *lookups) *nameSet { return &l.stated }, abs) || looked(func(l *lookups) *nameSet { return &l.listed }, filepath.Dir(abs)) {
			return true
		}
		abs = filepath.Dir(abs)
	}
	return false
}

func (r revisions) sides(path string) []*Source {
	var found []*Source
	for _, x := range []*Index{r.base, r.head} {
		if source, ok := x.Source(path); ok {
			found = append(found, source)
		}
	}
	return found
}

func (r revisions) changed() []string {
	var changed []string
	for _, side := range [][2]*Index{{r.base, r.head}, {r.head, r.base}} {
		for _, source := range side[0].sources {
			if other, ok := side[1].Source(source.Path); !ok || other.Src != source.Src {
				changed = append(changed, source.Path)
			}
		}
	}
	slices.Sort(changed)
	return slices.Compact(changed)
}

func (r revisions) fixed(changed []string) bool {
	return slices.ContainsFunc(changed, func(path string) bool {
		sides := r.sides(path)
		for _, x := range []*Index{r.base, r.head} {
			if source, ok := x.Source(path); ok && (x.layout.Configures(source.Abs) || x.extends(source, fixedBases)) {
				return true
			}
		}
		if len(sides) == 1 {
			return len(sides[0].includes) > 0
		}
		return !slices.Equal(sides[0].includes, sides[1].includes) || !scripts.SameLoads(sides[0].Parsed(), sides[1].Parsed())
	})
}

func (r revisions) absent() map[string]bool {
	absent := map[string]bool{}
	for _, side := range [][2]*Index{{r.base, r.head}, {r.head, r.base}} {
		for _, class := range side[0].hierarchy.classes {
			if _, listed := slices.BinarySearch(side[1].hierarchy.classes, class); !listed && !side[1].hierarchy.Exists(class) {
				absent[strings.ToLower(class)] = true
			}
		}
	}
	return absent
}

func (r revisions) referenced(absent map[string]bool, changed []string) bool {
	for _, source := range r.head.sources {
		if _, differs := slices.BinarySearch(changed, source.Path); !differs &&
			slices.ContainsFunc(source.References, func(class string) bool { return absent[strings.ToLower(class)] }) {
			return true
		}
	}
	return false
}

func (r revisions) forwardingDiffers() bool {
	for _, facade := range r.base.hierarchy.Facades() {
		before, _ := r.base.hierarchy.FacadeRoot(facade)
		if after, ok := r.head.hierarchy.FacadeRoot(facade); ok && after != before {
			return true
		}
	}
	return false
}

func (r revisions) schemaDiffers() bool {
	return !reflect.DeepEqual(r.base.hierarchy.migrations(), r.head.hierarchy.migrations())
}

func (r revisions) hookedDiffer(changed []string) bool {
	var hooked [2]map[classMember]bool
	for i, x := range []*Index{r.base, r.head} {
		hooked[i] = map[classMember]bool{}
		for _, path := range changed {
			source, ok := x.Source(path)
			if !ok {
				continue
			}
			for class := range source.Scan.Classes() {
				for m := range class.Members(codex.Unnoted{}) {
					if m.Kind() == symbols.Property && m.Stated()&codex.HookedProperty != 0 {
						hooked[i][memberOf(class.Name(), m.Name())] = true
					}
				}
			}
		}
	}
	return !maps.Equal(hooked[0], hooked[1])
}

func (r revisions) traits() {
	for _, side := range [][2]*Index{{r.base, r.head}, {r.head, r.base}} {
		h, other := side[0].hierarchy, side[1].hierarchy
		for _, class := range h.classes {
			if !h.IsTrait(class) || slices.Equal(h.TraitUsers(class), other.TraitUsers(class)) {
				continue
			}
			if trait, ok := h.Class(class); ok {
				r.found.Sources[side[0].project.Relative(trait.Decl().File().Path())] = true
			}
		}
	}
}

func mentionsAny(texts map[string]bool, names map[string]bool) bool {
	for text := range texts {
		for part := range strings.SplitSeq(text, string(normalSeparator)) {
			for _, word := range words(withoutSummary(part)) {
				if names[strings.ToLower(word)] {
					return true
				}
			}
		}
	}
	return false
}

func withoutSummary(part string) string {
	if !strings.HasPrefix(part, docOpening) {
		return part
	}
	if tag := strings.IndexByte(part, token.CharAt); tag >= 0 {
		return part[tag:]
	}
	return ""
}

func imports(source *Source) map[string]string {
	found := map[string]string{}
	ast.Walk(source.Tree().Program().Node(), func(n ast.Node) bool {
		statement, ok := ast.As[ast.Use](n)
		if !ok {
			return true
		}
		written := statement.Stmt().Span().Text(source.Src)
		for _, item := range statement.Items().All() {
			alias := ShortName(item.Name().Span().Text(source.Src))
			if !item.Alias().IsNil() {
				alias = item.Alias().Span().Text(source.Src)
			}
			found[strings.ToLower(alias)] = written
		}
		return false
	})
	return found
}

func (r revisions) declarations(changed []string, absent map[string]bool) bool {
	gone := map[string]bool{}
	for class := range absent {
		gone[ShortName(class)] = true
		r.found.Names.Add(ShortName(class))
	}
	declared := [2]map[string]bool{{}, {}}
	for _, path := range changed {
		var sides [2]Signatures
		var imported [2]map[string]string
		for i, x := range []*Index{r.base, r.head} {
			sides[i] = x.Signatures([]string{path})
			source, ok := x.Source(path)
			if !ok {
				continue
			}
			imported[i] = imports(source)
			for class := range source.Scan.Classes() {
				name := strings.ToLower(class.Name())
				if declared[i][name] {
					return false
				}
				declared[i][name] = true
			}
			for constant := range source.Scan.Constants() {
				if !r.sameConstant(constant) {
					r.found.Names.Add(ShortName(constant.Name()))
				}
			}
		}
		suspects := maps.Clone(gone)
		for alias := range differing(imported[0], imported[1]) {
			suspects[alias] = true
		}
		if !r.signatures(sides[0], sides[1], suspects) {
			return false
		}
	}
	return true
}

func differing[K, V comparable](a, b map[K]V) map[K]bool {
	found := map[K]bool{}
	for _, side := range [][2]map[K]V{{a, b}, {b, a}} {
		for key, value := range side[0] {
			if other, ok := side[1][key]; !ok || other != value {
				found[key] = true
			}
		}
	}
	return found
}

func altered(before, after map[classMember]effect) map[classMember]bool {
	found := map[classMember]bool{}
	for method, effect := range before {
		if now, kept := after[method]; kept && !now.same(effect) {
			found[method] = true
		}
	}
	return found
}

func (r revisions) sameConstant(constant codex.Constant) bool {
	written := func(x *Index) (string, bool) {
		found, ok := x.codebase.Constant(constant.Name())
		if !ok {
			return "", false
		}
		return fmt.Sprint(found.Type()), true
	}
	before, inBase := written(r.base)
	after, inHead := written(r.head)
	return inBase && inHead && before == after
}

func (r revisions) signatures(before, after Signatures, suspects map[string]bool) bool {
	for class, header := range before.headers {
		other, kept := after.headers[class]
		if kept && (!maps.Equal(header, other) || mentionsAny(header, suspects) || mentionsAny(other, suspects)) {
			return false
		}
	}
	for _, side := range [][2]Signatures{{before, after}, {after, before}} {
		for key, texts := range side[0].declarations {
			if key.class != "" && (len(before.headers[key.class]) == 0 || len(after.headers[key.class]) == 0) {
				continue
			}
			changed := !maps.Equal(texts, side[1].declarations[key]) || mentionsAny(texts, suspects)
			if !changed && (key.member != CastsMethod || maps.Equal(side[0].bodies[key], side[1].bodies[key])) {
				continue
			}
			if !r.member(key) {
				return false
			}
		}
	}
	return true
}

func (r revisions) member(key signatureKey) bool {
	if configuresModel(key.member) || slices.ContainsFunc(r.implicit, func(member string) bool { return strings.EqualFold(member, key.member) }) {
		return false
	}
	if key.kind != target.Method || !strings.EqualFold(key.member, token.TextConstructor) {
		r.found.Names.Add(key.member)
		return true
	}
	r.found.Names.Add(ShortName(key.class))
	for _, x := range []*Index{r.base, r.head} {
		for _, class := range x.hierarchy.Descendants(key.class) {
			r.found.Names.Add(ShortName(class))
		}
	}
	return true
}

func (r revisions) bodies(changed []string, absent map[string]bool) {
	effects := [2]map[classMember]effect{{}, {}}
	for _, path := range changed {
		var written [2]map[classMember]string
		for i, x := range []*Index{r.base, r.head} {
			if source, ok := x.Source(path); ok {
				source.effects(effects[i])
				written[i] = x.writtenTypes(source)
			}
		}
		r.writtenApart(written[0], written[1])
	}
	moved, oneSided := altered(effects[0], effects[1]), r.oneSided(effects, absent)
	for i, x := range []*Index{r.base, r.head} {
		x.runningAny(moved, oneSided[i], r.found.Names)
	}
	for _, path := range changed {
		sides := r.sides(path)
		if len(sides) == 2 && slices.ContainsFunc(sides, r.feedsTypes) {
			before, after := r.base.Signatures([]string{path}), r.head.Signatures([]string{path})
			for key := range before.bodies {
				if !maps.Equal(before.bodies[key], after.bodies[key]) {
					r.found.Names.Add(key.member)
				}
			}
		}
	}
}

func (r revisions) feedsTypes(source *Source) bool {
	return r.base.extends(source, frameworkBases) || r.head.extends(source, frameworkBases) || declaresModelBodies(source)
}

func (x *Index) extends(source *Source, bases []string) bool {
	if slices.Contains(x.followed, source.Abs) {
		return true
	}
	for class := range source.Scan.Classes() {
		if slices.ContainsFunc(bases, func(base string) bool { return x.hierarchy.Is(class.Name(), base) }) {
			return true
		}
	}
	return false
}

func ownCalls(body codex.Body) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, calls := range []iter.Seq[string]{body.Calls(), body.LambdaCalls()} {
			for name := range calls {
				if !yield(strings.ToLower(name)) {
					return
				}
			}
		}
	}
}

type effect struct {
	method   codex.Member
	returned []string
}

func (e effect) same(other effect) bool {
	return e.method.Flags() == other.method.Flags() && e.method.Visibility() == other.method.Visibility() && e.method.Stated() == other.method.Stated() &&
		slices.EqualFunc(slices.Collect(e.method.Params()), slices.Collect(other.method.Params()), func(x, y codex.Param) bool { return x.Flags() == y.Flags() }) &&
		e.method.Body(codex.Unnoted{}).DoesAs(other.method.Body(codex.Unnoted{})) && slices.Equal(e.returned, other.returned)
}

func (s *Source) effects(into map[classMember]effect) {
	for class := range s.Scan.Classes() {
		for m := range class.Members(codex.Unnoted{}) {
			if m.Kind() != symbols.Method {
				continue
			}
			found := effect{method: m}
			if leavesClassOpen(m) {
				found.returned, _ = s.returnedClasses(class.Name(), m)
			}
			into[methodOf(class, m)] = found
		}
	}
}

type ownCaller struct {
	class  codex.ClassLike
	method codex.Member
}

func methodOf(class codex.ClassLike, m codex.Member) classMember {
	return memberOf(class.Name(), strings.ToLower(m.Name()))
}

func (r revisions) oneSided(effects [2]map[classMember]effect, absent map[string]bool) [2][]classMember {
	var found [2][]classMember
	for i, x := range []*Index{r.base, r.head} {
		for method := range effects[i] {
			if _, kept := effects[1-i][method]; !kept {
				found[i] = append(found[i], method)
			}
		}
		for class := range absent {
			resolved, shadowing := x.hierarchy.resolvedAnew(class)
			found[i] = append(found[i], resolved...)
			for _, method := range shadowing {
				r.found.Names.Add(method)
			}
		}
	}
	return found
}

func (h *Hierarchy) resolvedAnew(class string) (methods []classMember, shadowing []string) {
	k, ok := h.Class(class)
	if !ok {
		return nil, nil
	}
	parent, extends := h.Class(k.Decl().Parent())
	for look := range k.Members() {
		if look.Member().Kind() != symbols.Method {
			continue
		}
		if extends {
			inherited, ok := parent.Method(look.Name())
			if ok && inherited.Member() == look.Member() {
				continue
			}
			if ok && !strings.EqualFold(look.Name(), token.TextConstructor) {
				shadowing = append(shadowing, look.Name())
			}
		}
		methods = append(methods, methodOf(look.Declaring(), look.Member()))
	}
	return methods, shadowing
}

func (x *Index) runningAny(moved map[classMember]bool, resolvedAnew []classMember, names Names) {
	if len(moved)+len(resolvedAnew) == 0 {
		return
	}
	callers, aliases := x.ownCallers(), x.hierarchy.aliases()
	reached := maps.Clone(moved)
	for method := range moved {
		names.addMethod(method.name, aliases)
	}
	for _, method := range resolvedAnew {
		reached[method] = true
	}
	pending := slices.Collect(maps.Keys(reached))
	for len(pending) > 0 {
		called := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, name := range slices.Concat([]string{called.name}, aliases[called.name]) {
			for _, caller := range callers[name] {
				at := methodOf(caller.class, caller.method)
				if reached[at] || !x.hierarchy.mayRun(caller.class.Name(), name, called) {
					continue
				}
				reached[at] = true
				pending = append(pending, at)
				names.addMethod(at.name, aliases)
			}
		}
	}
}

func (n Names) addMethod(name string, aliases map[string][]string) {
	n.Add(name)
	for _, alias := range aliases[name] {
		n.Add(alias)
	}
}

func (x *Index) ownCallers() map[string][]ownCaller {
	callers := map[string][]ownCaller{}
	for _, name := range x.hierarchy.classes {
		class, ok := x.hierarchy.Declaration(name)
		if !ok {
			continue
		}
		for m := range class.Members(codex.Unnoted{}) {
			if m.Kind() != symbols.Method {
				continue
			}
			for called := range ownCalls(m.Body(codex.Unnoted{})) {
				callers[called] = append(callers[called], ownCaller{class: class, method: m})
			}
		}
	}
	return callers
}

func (h *Hierarchy) aliases() map[string][]string {
	aliases := map[string][]string{}
	for _, name := range h.classes {
		class, ok := h.Declaration(name)
		if !ok {
			continue
		}
		for adaptation := range class.Adaptations() {
			if alias := adaptation.Alias(); alias != token.TextNone {
				method := strings.ToLower(adaptation.Method())
				aliases[method] = append(aliases[method], strings.ToLower(alias))
			}
		}
	}
	return aliases
}

func (h *Hierarchy) mayRun(class, name string, called classMember) bool {
	return slices.ContainsFunc(h.Runtimes(class), func(runtime string) bool {
		found, ok := h.Lookup(target.Method, runtime, name)
		return ok && methodOf(found.Declaring(), found.Member()) == called
	})
}
