package parallel

import (
	"cmp"
	"runtime"
	"slices"
	"sync"
)

const (
	aheadPerCore = 64
	firstPerCore = 32
)

// Ordered produces n values on all cores and hands them to use one at a time, by
// index. Producing runs at most a few values per core ahead of use.
func Ordered[T any](n int, produce func(i int) T, use func(i int, made T)) {
	ordered(n, nil, produce, use)
}

// OrderedByCost is Ordered for values of which some cost far more than others. It begins with
// the costliest few for each core, so that none of them is left when all others are done.
func OrderedByCost[T any](costs []int, produce func(i int) T, use func(i int, made T)) {
	ordered(len(costs), costliest(costs, firstPerCore*runtime.GOMAXPROCS(0)), produce, use)
}

func costliest(costs []int, most int) []int {
	all := make([]int, len(costs))
	for i := range all {
		all[i] = i
	}
	slices.SortFunc(all, func(x, y int) int { return cmp.Or(cmp.Compare(costs[y], costs[x]), cmp.Compare(x, y)) })
	return all[:min(most, len(all))]
}

func ordered[T any](n int, first []int, produce func(i int) T, use func(i int, made T)) {
	o := newDelivery[T](aheadPerCore*runtime.GOMAXPROCS(0), first)
	order := append(make([]int, 0, n), first...)
	for i := range n {
		if _, begun := o.first[i]; !begun {
			order = append(order, i)
		}
	}
	For(n, 1, func(int) func(int) {
		return func(at int) {
			i := order[at]
			if at >= len(first) {
				o.await(i)
			}
			o.deliver(i, produce(i), use)
		}
	})
}

type slot[T any] struct {
	made  T
	ready bool
}

type delivery[T any] struct {
	mu         sync.Mutex
	moved      *sync.Cond
	ahead      []slot[T]
	first      map[int]*slot[T]
	next       int
	delivering bool
}

func newDelivery[T any](ahead int, first []int) *delivery[T] {
	o := &delivery[T]{ahead: make([]slot[T], ahead), first: make(map[int]*slot[T], len(first))}
	o.moved = sync.NewCond(&o.mu)
	places := make([]slot[T], len(first))
	for at, i := range first {
		o.first[i] = &places[at]
	}
	return o
}

func (o *delivery[T]) place(i int) *slot[T] {
	if s, ok := o.first[i]; ok {
		return s
	}
	return &o.ahead[i%len(o.ahead)]
}

func (o *delivery[T]) await(i int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for i >= o.next+len(o.ahead) {
		o.moved.Wait()
	}
}

func (o *delivery[T]) deliver(i int, made T, use func(i int, made T)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	*o.place(i) = slot[T]{made: made, ready: true}
	if o.delivering {
		return
	}
	o.delivering = true
	for {
		held := o.place(o.next)
		if !held.ready {
			break
		}
		due := held.made
		*held = slot[T]{}
		o.mu.Unlock()
		use(o.next, due)
		o.mu.Lock()
		o.next++
		o.moved.Broadcast()
	}
	o.delivering = false
}
