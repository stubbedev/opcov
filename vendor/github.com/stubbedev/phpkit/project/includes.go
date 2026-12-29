package project

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

type step struct {
	at uint32
	to string
}

type links struct {
	steps map[string][]step
	in    map[string][]string
	order executionOrder
}

type segment struct {
	from uint32
	rank uint32
}

type executionOrder map[string][]segment

type execution interface{ executionOrder() executionOrder }

func (o executionOrder) executionOrder() executionOrder { return o }

func (x *Index) executionOrder() executionOrder {
	if len(x.loadFirst) == 0 {
		return nil
	}
	return x.links().order
}

func (o executionOrder) rank(file string, at uint32) (uint32, bool) {
	segments, ok := o[file]
	if !ok {
		return 0, false
	}
	i, _ := slices.BinarySearchFunc(segments, at, func(s segment, at uint32) int {
		if s.from <= at {
			return -1
		}
		return 1
	})
	return segments[i-1].rank, true
}

func (x *Index) trace(g links) executionOrder {
	if len(x.loadFirst) == 0 {
		return nil
	}
	o := executionOrder{}
	next := uint32(0)
	var run func(file string)
	run = func(file string) {
		segments := []segment{{0, next}}
		o[file] = segments
		next++
		for _, s := range g.steps[file] {
			if _, ran := o[s.to]; ran {
				continue
			}
			run(s.to)
			segments = append(segments, segment{s.at, next})
			next++
		}
		o[file] = segments
	}
	for _, path := range x.loadFirst {
		if f, ok := x.indexed(path); ok {
			if _, ran := o[f.path]; !ran {
				run(f.path)
			}
		}
	}
	return o
}

type evaluation struct {
	x     *Index
	order precedence
	seen  map[string]bool
}

func (x *Index) evaluation(order precedence) evaluation {
	return evaluation{x, order, map[string]bool{}}
}

// ConstantValue gives the text of a constant where the project defines it as one that is
// known.
func (x *Index) ConstantValue(name string) (string, bool) {
	return x.evaluation(x.precedence()).constantValue(lexer.TrimLeadingSeparator(name))
}

func (e evaluation) constantValue(name string) (string, bool) {
	key := names.Key(names.Constant, name)
	if e.seen[key] {
		return token.TextNone, false
	}
	e.seen[key] = true
	defer delete(e.seen, key)
	constants := &e.x.declarations().constants
	if d, ok := chosen(constants, e.x.files, name, anywhere, constantValuePolicy, e.order); ok {
		return e.declared(d)
	}
	return e.agreed(constants.matches(e.x.files, name))
}

func (e evaluation) declared(d Decl[symbols.ConstantSymbol]) (string, bool) {
	parts := d.Symbol.Parts()
	if parts == nil {
		return token.TextNone, false
	}
	return e.value(d.Path, parts)
}

func (e evaluation) agreed(decls []Decl[symbols.ConstantSymbol]) (string, bool) {
	if len(decls) == 0 {
		return token.TextNone, false
	}
	v, ok := e.declared(decls[0])
	if !ok {
		return token.TextNone, false
	}
	for _, d := range decls[1:] {
		if other, ok := e.declared(d); !ok || other != v {
			return token.TextNone, false
		}
	}
	return v, true
}

func (e evaluation) value(file string, parts []consteval.Part) (string, bool) {
	var b strings.Builder
	for _, p := range parts {
		switch p.Kind {
		case consteval.PartText:
			b.WriteString(p.Text)
		case consteval.PartFile:
			b.WriteString(file)
		case consteval.PartDir:
			b.WriteString(dirJoin(filepath.Dir(file), p.Text))
		case consteval.PartConstant, consteval.PartConstantOrGlobal:
			v, ok := e.constantValue(p.Text)
			if !ok && p.Kind == consteval.PartConstantOrGlobal {
				v, ok = e.constantValue(lexer.LastSegment(p.Text))
			}
			if !ok {
				return token.TextNone, false
			}
			b.WriteString(v)
		}
	}
	return b.String(), true
}

func dirJoin(dir, rel string) string {
	joined := filepath.Join(dir, rel)
	if strings.HasSuffix(rel, token.TextPathSeparator) && !os.IsPathSeparator(joined[len(joined)-1]) {
		joined += string(filepath.Separator)
	}
	return joined
}

func (x *Index) candidates(file string, inc symbols.IncludeSymbol, workingDirs []string, order precedence) []string {
	parts := inc.Parts()
	if parts == nil {
		return nil
	}
	s, ok := x.evaluation(order).value(file, parts)
	if !ok || s == token.TextNone {
		return nil
	}
	join := func(dirs []string) []string {
		out := make([]string, len(dirs))
		for i, d := range dirs {
			out[i] = filepath.Join(d, s)
		}
		return out
	}
	switch symbols.PathBaseOf(s) {
	case symbols.Absolute:
		return []string{hostfs.OnVolumeOf(s, file)}
	case symbols.FromWorkingDir:
		return join(workingDirs)
	}
	return join(slices.Concat(x.includePaths, workingDirs, []string{filepath.Dir(file)}))
}

func (x *Index) resolve(file string, inc symbols.IncludeSymbol, workingDirs []string, order precedence) (string, bool) {
	for _, c := range x.candidates(file, inc, workingDirs, order) {
		if f, ok := x.indexed(c); ok {
			return f.path, true
		}
	}
	return token.TextNone, false
}

func (x *Index) links() links {
	x.graphLock.Lock()
	defer x.graphLock.Unlock()
	if x.graph != nil {
		return *x.graph
	}
	first := x.link(func(string) []string { return nil }, precedence{x.loadOrder, executionOrder(nil)})
	first.order = x.trace(first)
	dirs := map[string][]string{}
	g := x.link(func(file string) []string {
		if d, ok := dirs[file]; ok {
			return d
		}
		d := entryDirs(first.in, file)
		for _, root := range x.projectDirs {
			if !slices.Contains(d, root) {
				d = append(d, root)
			}
		}
		dirs[file] = d
		return d
	}, precedence{x.loadOrder, first.order})
	g.order = x.trace(g)
	x.graph = &g
	return g
}

func (x *Index) link(workingDirs func(file string) []string, order precedence) links {
	g := links{steps: map[string][]step{}, in: map[string][]string{}}
	for _, id := range x.ids {
		f := x.files[id]
		file := f.path
		for i := range f.table.NumIncludes() {
			inc := f.table.IncludeAt(i)
			to, ok := x.resolve(file, inc, workingDirs(file), order)
			if !ok || slices.ContainsFunc(g.steps[file], func(s step) bool { return s.to == to }) {
				continue
			}
			g.steps[file] = append(g.steps[file], step{inc.Span().End, to})
			g.in[to] = append(g.in[to], file)
		}
	}
	for _, from := range g.in {
		slices.Sort(from)
	}
	return g
}

func entryDirs(in map[string][]string, file string) []string {
	seen := map[string]bool{file: true}
	queue := []string{file}
	var dirs []string
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		if len(in[f]) == 0 {
			dirs = append(dirs, filepath.Dir(f))
			continue
		}
		for _, from := range in[f] {
			if !seen[from] {
				seen[from] = true
				queue = append(queue, from)
			}
		}
	}
	if len(dirs) == 0 {
		dirs = append(dirs, filepath.Dir(file))
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

// IncludesBy tells whether the path of any include is written with a constant, by itself or
// through other constants. The case of the name is not looked at.
func (x *Index) IncludesBy(constant string) bool {
	var named []string
	add := func(parts []consteval.Part) {
		for _, p := range parts {
			if (p.Kind == consteval.PartConstant || p.Kind == consteval.PartConstantOrGlobal) && !slices.Contains(named, p.Text) {
				named = append(named, p.Text)
			}
		}
	}
	for _, id := range x.ids {
		for include := range x.files[id].table.Includes() {
			add(include.Parts())
		}
	}
	for followed := 0; followed < len(named); {
		full := named[followed]
		followed++
		for _, name := range [...]string{full, lexer.LastSegment(full)} {
			if token.EqualFoldASCII(name, constant) {
				return true
			}
			for _, d := range x.Constants(name) {
				add(d.Symbol.Parts())
			}
		}
	}
	return false
}

// Includes gives the files of the project that a file includes by itself, in order.
func (x *Index) Includes(file string) []string {
	f, ok := x.indexed(file)
	if !ok {
		return nil
	}
	steps := x.links().steps[f.path]
	if len(steps) == 0 {
		return nil
	}
	files := make([]string, len(steps))
	for i, s := range steps {
		files[i] = s.to
	}
	return files
}

// IncludedAt gives the file that the code at a place of a file includes, where the path says
// which one that is without the working directory or the include path.
func (x *Index) IncludedAt(file string, at ast.Span) (string, bool) {
	f, ok := x.indexed(file)
	if !ok {
		return token.TextNone, false
	}
	i := uint32(sort.Search(int(f.table.NumIncludes()), func(i int) bool { return f.table.IncludeAt(uint32(i)).Span().Start >= at.Start }))
	if i == f.table.NumIncludes() || f.table.IncludeAt(i).Span() != at {
		return token.TextNone, false
	}
	path, ok := x.evaluation(x.precedence()).value(f.path, f.table.IncludeAt(i).Parts())
	if !ok || symbols.PathBaseOf(path) != symbols.Absolute {
		return token.TextNone, false
	}
	to, ok := x.indexed(hostfs.OnVolumeOf(path, f.path))
	return to.path, ok
}

// IncludedBy gives the files of the project that include a file.
func (x *Index) IncludedBy(file string) []string {
	f, ok := x.indexed(file)
	if !ok {
		return nil
	}
	return slices.Clone(x.links().in[f.path])
}
