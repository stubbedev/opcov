package analyzer

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const neverMade = -1

// watchedCaptures is what a scope knows of the closures that capture its variables by
// reference. Where the writes are unlisted, as those to a global are, what an escaped closure
// captures is unknown.
type watchedCaptures struct {
	log      *captureWrites
	unlisted bool
	// statics are the static variables of the function while it is read for what it writes
	// to them.
	statics []staticVar
}

func (s *scope) noteWritten(name string, t valued) {
	s.watched.log.note(name, t.typ, s.arena)
	for i := range s.watched.statics {
		v := &s.watched.statics[i]
		if v.name != name || !v.unsettled() {
			continue
		}
		if t.typ.IsNil() {
			t = certain(s.arena.Mixed(types.MixedAny))
		}
		if n := len(v.written); n == 0 || !v.written[n-1].alike(t) {
			v.written = append(v.written, t)
		}
	}
}

// captureWrites notes in order what is written to the variables that escaped closures
// capture. Such a closure may run at any time after it is made, also between two writes of
// one statement, as in a destructor, so that it may find each value written since.
type captureWrites struct {
	sites  []closureSite
	names  numbering
	writes []variableWrites
	// bound is the variable that is made to refer to something else.
	bound string
}

// binding assigns a variable by reference. The closures that captured it keep what it referred
// to, which that does not write to.
func (w *captureWrites) binding(target ast.Expr, src string, assign func()) {
	v, ok := ast.As[ast.Variable](target)
	if w == nil || !ok {
		assign()
		return
	}
	outer := w.bound
	w.bound = ast.VariableName(src, v)
	assign()
	w.bound = outer
}

// variableWrites holds what the function writes to a variable, and what the closures that
// capture it write, which they may do at any time. The first read of those listed were there
// when a closure was made.
type variableWrites struct {
	listed   []types.Type
	read     int
	captured []types.Type
	readers  []captureReader
}

type captureReader struct {
	capture *written
	since   int
}

func watchCaptures(sites []closureSite, repeats bool) *captureWrites {
	if !slices.ContainsFunc(sites, func(site closureSite) bool { return site.escapes && len(site.captures) > 0 }) {
		return nil
	}
	w := &captureWrites{sites: sites, names: newNumbering()}
	for i := range sites {
		site := &sites[i]
		if !site.escapes {
			continue
		}
		site.since = make([]int, len(site.captures))
		for j, capture := range site.captures {
			w.names.number(capture.variable)
			if !repeats {
				site.since[j] = neverMade
			}
		}
	}
	w.writes = make([]variableWrites, len(w.names.names))
	return w
}

func siteAt(sites []closureSite, lambda ast.Span) *closureSite {
	i, ok := slices.BinarySearchFunc(sites, lambda.Start, func(site closureSite, start uint32) int { return cmp.Compare(site.span.Start, start) })
	if !ok {
		return nil
	}
	return &sites[i]
}

func (w *captureWrites) of(name string) *variableWrites {
	if w == nil {
		return nil
	}
	if i := w.names.find(name); i != missing {
		return &w.writes[i]
	}
	return nil
}

func (w *captureWrites) note(name string, t types.Type, arena *types.Arena) {
	if v := w.of(name); v != nil && name != w.bound {
		v.listed = append(v.listed[:v.read], appendWritten(v.listed[v.read:], t, arena)...)
	}
}

func (w *captureWrites) noteCaptured(ref written, arena *types.Arena) {
	if v := w.of(ref.variable); v != nil {
		v.captured = appendWritten(v.captured, ref.typ, arena)
	}
}

func appendWritten(writes []types.Type, t types.Type, arena *types.Arena) []types.Type {
	if t.IsNil() || holdsClosureMarker(t) {
		t = arena.Mixed(types.MixedAny)
	}
	if n := len(writes); n > 0 && types.Equal(writes[n-1], t) {
		return writes
	}
	return append(writes, t)
}

func (w *captureWrites) made(site *closureSite) {
	for j, capture := range site.captures {
		if site.since[j] == neverMade {
			v := w.of(capture.variable)
			v.read = len(v.listed)
			site.since[j] = v.read
		}
	}
}

func (w *captureWrites) closureMade(closure ast.Closure) {
	if w == nil {
		return
	}
	if site := siteAt(w.sites, closure.Span()); site != nil && site.escapes {
		w.made(site)
	}
}

// repeated takes the closures within a loop for made before it. A later run of the loop writes
// while those of an earlier run are there.
func (w *captureWrites) repeated(loop ast.Span) {
	if w == nil {
		return
	}
	first, _ := slices.BinarySearchFunc(w.sites, loop.Start, func(site closureSite, start uint32) int { return cmp.Compare(site.span.Start, start) })
	for i := first; i < len(w.sites) && w.sites[i].span.Start < loop.End; i++ {
		if w.sites[i].escapes {
			w.made(&w.sites[i])
		}
	}
}

// settle gives each escaped closure what is written since it was made. It joins the writes
// from the last to the first, so that each is joined once however many closures there are.
func (w *captureWrites) settle(join func(x, y types.Type) types.Type) {
	if w == nil {
		return
	}
	for i := range w.sites {
		site := &w.sites[i]
		if !site.escapes {
			continue
		}
		for j := range site.captures {
			v := w.of(site.captures[j].variable)
			v.readers = append(v.readers, captureReader{capture: &site.captures[j], since: site.since[j]})
		}
	}
	for _, v := range w.writes {
		found, next := types.Type{}, len(v.listed)
		for _, t := range v.captured {
			found = joinWritten(found, t, join)
		}
		slices.SortStableFunc(v.readers, func(x, y captureReader) int { return cmp.Compare(y.since, x.since) })
		for _, reader := range v.readers {
			for reader.since != neverMade && next > reader.since {
				next--
				found = joinWritten(found, v.listed[next], join)
			}
			reader.capture.typ = joinWritten(reader.capture.typ, found, join)
		}
	}
}

func joinWritten(x, y types.Type, join func(x, y types.Type) types.Type) types.Type {
	switch {
	case x.IsNil():
		return y
	case y.IsNil():
		return x
	}
	return join(x, y)
}
