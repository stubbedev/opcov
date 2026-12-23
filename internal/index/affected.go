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
	"github.com/stubbedev/phpkit/laravel"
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
	for field := range laravel.NumModelFields {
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
	for start, word := range words(src) {
		if n[foldedName(word)] && !NamesVariable(src[:start]) {
			return true
		}
	}
	return false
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
	Names   Names
	Sources map[string]bool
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
	if r.fixed(changed) || r.registrationsDiffer(changed) || r.rekeyed(changed) || r.referenced(absent, changed) || r.forwardingDiffers() || r.schemaDiffers() || !r.declarations(changed, absent) {
		return Affected{}, false
	}
	r.traits()
	r.bodies(changed)
	return r.found, true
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
			if !side[1].hierarchy.Exists(class) {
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
	ast.Walk(source.Tree.Program().Node(), func(n ast.Node) bool {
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

func differing[K comparable](a, b map[K]string) map[K]bool {
	found := map[K]bool{}
	for _, side := range [][2]map[K]string{{a, b}, {b, a}} {
		for key, value := range side[0] {
			if other, ok := side[1][key]; !ok || other != value {
				found[key] = true
			}
		}
	}
	return found
}

func altered(before, after map[string]string) map[string]bool {
	found := map[string]bool{}
	for method, effect := range before {
		if now, kept := after[method]; kept && now != effect {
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

func (r revisions) bodies(changed []string) {
	effects := [2]map[string]string{{}, {}}
	for _, path := range changed {
		var written [2]map[classMember]string
		for i, x := range []*Index{r.base, r.head} {
			if source, ok := x.Source(path); ok {
				source.effects(effects[i])
				written[i] = x.writtenTypes(source)
			}
		}
		for _, x := range []*Index{r.base, r.head} {
			x.writtenOtherwise(written[0], written[1], r.found.Names)
		}
	}
	moved := altered(effects[0], effects[1])
	for _, x := range []*Index{r.base, r.head} {
		x.runningAny(moved, r.found.Names)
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

func ownCalls(m codex.Member) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, calls := range []iter.Seq[string]{m.Calls(), m.LambdaCalls()} {
			for name := range calls {
				if !yield(strings.ToLower(name)) {
					return
				}
			}
		}
	}
}

func (s *Source) effects(into map[string]string) {
	for class := range s.Scan.Classes() {
		for m := range class.Members() {
			if m.Kind() == symbols.Method {
				var returned []string
				if leavesClassOpen(m) {
					returned, _ = s.returnedClasses(class.Name(), m)
				}
				into[strings.ToLower(class.Name()+token.TextDoubleColon+m.Name())] = fmt.Sprint(
					m.Body(), slices.Collect(m.Writes()), slices.Collect(m.LambdaWrites()), slices.Collect(ownCalls(m)),
					slices.Collect(m.Stores()), slices.Collect(m.Passes()), returned,
				)
			}
		}
	}
}

func (x *Index) runningAny(moved map[string]bool, names Names) {
	if len(moved) == 0 {
		return
	}
	reached := map[string]bool{}
	var pending []string
	reach := func(method string) {
		if !reached[method] {
			reached[method] = true
			pending = append(pending, method)
			names.Add(method)
		}
	}
	for method := range moved {
		_, name, _ := strings.Cut(method, token.TextDoubleColon)
		reach(name)
	}
	callers := x.ownCallers()
	for len(pending) > 0 {
		called := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, caller := range callers[called] {
			reach(caller)
		}
	}
}

func (x *Index) ownCallers() map[string][]string {
	callers := map[string][]string{}
	for _, name := range x.hierarchy.classes {
		class, ok := x.hierarchy.Class(name)
		if !ok {
			continue
		}
		for m := range class.Decl().Members() {
			if m.Kind() != symbols.Method {
				continue
			}
			for called := range ownCalls(m) {
				callers[called] = append(callers[called], strings.ToLower(m.Name()))
			}
		}
	}
	return callers
}
