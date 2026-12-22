package targeting

import "slices"

type span struct {
	first int
	last  int
}

type Spans []span

func (s Spans) Has(line int) bool {
	return slices.ContainsFunc(s, func(each span) bool { return each.first <= line && line <= each.last })
}

type Lines map[string]Spans

func (l Lines) add(path string, spans ...span) {
	for _, each := range spans {
		if !slices.Contains(l[path], each) {
			l[path] = append(l[path], each)
		}
	}
}

func (l Lines) absorb(other Lines) {
	for path, spans := range other {
		l.add(path, spans...)
	}
}

type index struct {
	order []string
	lines map[string]Lines
}

func newIndex() *index {
	return &index{lines: make(map[string]Lines)}
}

func (x *index) declare(name string) Lines {
	lines, declared := x.lines[name]
	if !declared {
		lines = make(Lines)
		x.lines[name] = lines
		x.order = append(x.order, name)
	}
	return lines
}
