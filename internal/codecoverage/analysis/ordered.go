package analysis

type orderedEntry[V any] struct {
	line    int
	value   V
	removed bool
}

type orderedLines[V any] struct {
	entries []orderedEntry[V]
	index   map[int]int
}

func newOrderedLines[V any]() *orderedLines[V] {
	return &orderedLines[V]{index: map[int]int{}}
}

func (o *orderedLines[V]) set(line int, value V) {
	if i, ok := o.index[line]; ok {
		o.entries[i].value = value
		return
	}
	o.index[line] = len(o.entries)
	o.entries = append(o.entries, orderedEntry[V]{line: line, value: value})
}

func (o *orderedLines[V]) get(line int) (V, bool) {
	i, ok := o.index[line]
	if !ok {
		var zero V
		return zero, false
	}
	return o.entries[i].value, true
}

func (o *orderedLines[V]) has(line int) bool {
	_, ok := o.index[line]
	return ok
}

func (o *orderedLines[V]) unset(line int) {
	i, ok := o.index[line]
	if !ok {
		return
	}
	o.entries[i].removed = true
	delete(o.index, line)
}

func (o *orderedLines[V]) each(visit func(line int, value V)) {
	for _, e := range o.entries {
		if !e.removed {
			visit(e.line, e.value)
		}
	}
}

func (o *orderedLines[V]) keys() []int {
	keys := make([]int, 0, len(o.index))
	o.each(func(line int, _ V) { keys = append(keys, line) })
	return keys
}
