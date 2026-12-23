package parser

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

type increment struct {
	from   *reuse
	record *trace
}

func (inc *increment) begin(p *parser) {
	if inc.from != nil {
		p.from = inc.from.against(p.toks)
	}
	p.trace = inc.record.start()
}

type reuse struct {
	file *ast.File
	old  *trace
	edit lexer.Edit

	unchanged lexer.Unchanged
	head      int
	tail      int

	prefix    int
	suffixOld int
	suffixNew int
	next      int
	reused    []ast.Relocation
}

func (r *reuse) against(toks []lexer.Token) *reuse {
	old, shift := r.old.tokens, r.edit.Shift()
	r.prefix, r.next = r.head, 0
	for r.prefix < len(old) && r.prefix < len(toks) && old[r.prefix] == toks[r.prefix] && int(toks[r.prefix].End) <= r.edit.Start {
		r.prefix++
	}
	tail := r.tail
	for tail < len(old)-r.prefix && tail < len(toks)-r.prefix {
		o, n := old[len(old)-1-tail], toks[len(toks)-1-tail]
		if o.Kind != n.Kind || o.End-o.Start != n.End-n.Start || int(o.Start) < r.edit.OldEnd || int(n.Start) != int(o.Start)+shift {
			break
		}
		tail++
	}
	r.suffixOld, r.suffixNew = len(old)-tail, len(toks)-tail
	return r
}

func (r *reuse) seek(key parsed) (int, bool) {
	all := r.old.parsed
	lo, step := r.next, 1
	for lo+step < len(all) && byCall(all[lo+step], key) < 0 {
		lo += step
		step *= 2
	}
	hi := min(lo+step+1, len(all))
	i, found := slices.BinarySearchFunc(all[lo:hi], key, byCall)
	r.next = lo + i
	return r.next, found
}

func (r *reuse) find(at int, lead token.Kind, c call, depth int) (match, bool) {
	var m match
	switch {
	case at < r.prefix:
	case at > r.suffixNew:
		m.tokens, m.shift = int32(r.suffixNew-r.suffixOld), int32(r.edit.Shift())
	default:
		return match{}, false
	}
	i, found := r.seek(parsed{first: int32(at) - m.tokens, call: c})
	if !found {
		return match{}, false
	}
	e := r.old.parsed[i]
	if e.lead != lead || at < r.prefix && int(e.horizon) >= r.prefix || depth+int(e.depth) > maxDepth {
		return match{}, false
	}
	m.index = i
	return m, true
}

func graft[T ast.View[T]](p *parser, m match) T {
	e := p.from.old.parsed[m.index]
	n, moved := ast.Graft[T](p.b, ast.Subtree{From: p.from.file, Start: e.start, End: e.finish, Root: e.root, Shift: m.shift})
	rewrites := 0
	if p.trace != nil {
		rewrites = len(p.trace.rewrites)
	}
	for _, r := range p.from.old.rewrites[e.rewrite[0]:e.rewrite[1]] {
		p.rewrite(int(r.at+m.tokens), r.to)
	}
	p.pos = int(e.end + m.tokens)
	p.prevEnd = p.toks[p.pos-1].End
	if e.emptyAt != 0 {
		p.emptyAt = max(p.emptyAt, uint32(int64(e.emptyAt)+int64(m.shift)))
	}
	p.see(int(e.horizon + m.tokens))
	p.peak = max(p.peak, p.depth+int(e.depth))
	p.from.next = int(e.next)
	p.from.reused = append(p.from.reused, moved)
	if p.trace != nil {
		p.trace.adopt(p.from.old, m, moved, rewrites)
	}
	return n
}
