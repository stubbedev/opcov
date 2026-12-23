package index

import (
	"cmp"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/hostfs"

	"github.com/stubbedev/opcov/internal/parallel"
)

type kind uint8

const (
	nowhere kind = iota
	directory
	regular
)

type tracedSource struct{ path, src string }

type tracedRead struct {
	name  string
	kind  kind
	state fileState
}

type tracedStat struct {
	name string
	kind kind
}

type tracedListing struct {
	name    string
	entries []string
}

type tracedVariable struct {
	name, value string
	set, prefix bool
}

type Trace struct {
	scope     []string
	inputs    []string
	sources   []tracedSource
	reads     []tracedRead
	stats     []tracedStat
	listings  []tracedListing
	variables []tracedVariable
}

type recordingEnvironment struct {
	composer.Environment
	variables *sync.Map
}

func (r recordingEnvironment) Lookup(name string) (string, bool) {
	value, set := r.Environment.Lookup(name)
	r.variables.Store(tracedVariable{name: name, value: value, set: set}, struct{}{})
	return value, set
}

func (r recordingEnvironment) HasPrefix(prefix string) bool {
	set := r.Environment.HasPrefix(prefix)
	r.variables.Store(tracedVariable{name: prefix, set: set, prefix: true}, struct{}{})
	return set
}

func (v tracedVariable) holds(env composer.Environment) bool {
	if v.prefix {
		return env.HasPrefix(v.name) == v.set
	}
	value, set := env.Lookup(v.name)
	return value == v.value && set == v.set
}

func (s *nameSet) sorted() []string {
	var names []string
	for name := range s.names.Range {
		names = append(names, name.(string))
	}
	slices.Sort(names)
	return names
}

func kindOf(fsys fs.FS, name string) kind {
	info, err := fs.Stat(fsys, name)
	switch {
	case err != nil:
		return nowhere
	case info.IsDir():
		return directory
	}
	return regular
}

func entriesOf(fsys fs.FS, name string) []string {
	found, _ := fs.ReadDir(fsys, name)
	entries := make([]string, len(found))
	for i, entry := range found {
		entries[i] = entry.Name()
		if entry.IsDir() {
			entries[i] += "/"
		}
	}
	return entries
}

func (r tracedRead) answer(disk *snapshot) (tracedRead, bool) {
	read := tracedRead{name: r.name, kind: kindOf(disk, r.name)}
	if read.kind != regular {
		return read, true
	}
	read.state = disk.state(hostfs.Abs(r.name))
	return read, read.state.settled()
}

func (x *Index) Trace() (Trace, bool) {
	disk := x.lookups.disk
	if len(x.project.overlay) > 0 || x.hierarchy.consults.Load() {
		return Trace{}, false
	}
	t := Trace{scope: x.project.scope, inputs: x.project.autoload.Layout().Inputs(), sources: make([]tracedSource, len(x.sources))}
	sources := make(map[string]bool, len(x.sources))
	for i, source := range x.sources {
		t.sources[i] = tracedSource{path: source.Path, src: source.Src}
		sources[hostfs.Name(source.Abs)] = true
	}
	for _, name := range x.lookups.read.sorted() {
		if !sources[name] {
			t.reads = append(t.reads, tracedRead{name: name})
		}
	}
	var unsettled atomic.Bool
	parallel.For(len(t.reads), func(i int) {
		read, settled := t.reads[i].answer(disk)
		if t.reads[i] = read; !settled {
			unsettled.Store(true)
		}
	})
	if unsettled.Load() {
		return Trace{}, false
	}
	for _, name := range x.lookups.stated.sorted() {
		t.stats = append(t.stats, tracedStat{name: name, kind: kindOf(disk, name)})
	}
	for _, name := range x.lookups.listed.sorted() {
		t.listings = append(t.listings, tracedListing{name: name, entries: entriesOf(disk, name)})
	}
	for variable := range x.lookups.variables.Range {
		t.variables = append(t.variables, variable.(tracedVariable))
	}
	slices.SortFunc(t.variables, func(a, b tracedVariable) int { return cmp.Compare(a.name, b.name) })
	return t, true
}

func (x *Index) Since(t *Trace) (map[string]Overlaid, bool) {
	disk := x.lookups.disk
	if len(x.project.overlay) > 0 || !slices.Equal(t.scope, x.project.scope) || !slices.Equal(t.inputs, x.project.autoload.Layout().Inputs()) {
		return nil, false
	}
	if !t.sameEnvironment(x.project.env) {
		return nil, false
	}
	changed := x.changedSince(t.sources)
	moved := movedNames(x.project, changed)
	if !t.sameAnswers(disk, moved) {
		return nil, false
	}
	x.lookups.inherit(t)
	return changed, true
}

func (l *lookups) inherit(t *Trace) {
	for _, read := range t.reads {
		l.read.add(read.name)
	}
	for _, stat := range t.stats {
		l.stated.add(stat.name)
	}
	for _, listing := range t.listings {
		l.listed.add(listing.name)
	}
	for _, variable := range t.variables {
		l.variables.Store(variable, struct{}{})
	}
}

func (t *Trace) sameEnvironment(env composer.Environment) bool {
	return !slices.ContainsFunc(t.variables, func(v tracedVariable) bool { return !v.holds(env) })
}

func (x *Index) changedSince(sources []tracedSource) map[string]Overlaid {
	changed := map[string]Overlaid{}
	known := make(map[string]bool, len(sources))
	for _, source := range sources {
		known[source.path] = true
		if now, ok := x.Source(source.path); !ok || now.Src != source.src {
			changed[source.path] = Contents([]byte(source.src))
		}
	}
	for _, source := range x.sources {
		if !known[source.Path] {
			changed[source.Path] = Absent()
		}
	}
	return changed
}

func movedNames(p *Project, changed map[string]Overlaid) map[string]bool {
	moved := map[string]bool{}
	for relative := range maps.Keys(changed) {
		for name := hostfs.Name(p.Absolute(relative)); name != "." && !moved[name]; name = path.Dir(name) {
			moved[name] = true
		}
	}
	return moved
}

func (t *Trace) sameAnswers(disk *snapshot, moved map[string]bool) bool {
	var differs atomic.Bool
	check := func(n int, same func(i int) bool) {
		parallel.For(n, func(i int) {
			if !differs.Load() && !same(i) {
				differs.Store(true)
			}
		})
	}
	check(len(t.reads), func(i int) bool {
		if moved[t.reads[i].name] {
			return true
		}
		now, _ := t.reads[i].answer(disk)
		return now == t.reads[i]
	})
	check(len(t.stats), func(i int) bool {
		return moved[t.stats[i].name] || kindOf(disk, t.stats[i].name) == t.stats[i].kind
	})
	check(len(t.listings), func(i int) bool {
		listing := t.listings[i]
		return slices.Equal(settledEntries(listing.name, listing.entries, moved), settledEntries(listing.name, entriesOf(disk, listing.name), moved))
	})
	return !differs.Load()
}

func settledEntries(directory string, entries []string, moved map[string]bool) []string {
	if !moved[directory] {
		return entries
	}
	return slices.DeleteFunc(slices.Clone(entries), func(entry string) bool {
		return moved[path.Join(directory, strings.TrimSuffix(entry, "/"))]
	})
}
