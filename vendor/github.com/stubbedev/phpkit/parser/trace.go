package parser

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

type call uint8

const (
	callStatement call = iota
	callMember
	callArrayItem
	callArg
)

const minGraftedTokens = 32

func (c call) worthGrafting(tokens int) bool {
	return c <= callMember || tokens >= minGraftedTokens
}

type parsed struct {
	first   int32
	end     int32
	horizon int32
	depth   int32
	next    int32
	start   ast.Mark
	finish  ast.Mark
	root    ast.NodeID
	emptyAt uint32
	rewrite [2]int32
	lead    token.Kind
	call    call
}

func (e parsed) recorded() bool { return e.end > e.first }

func byCall(a, b parsed) int {
	return cmp.Or(cmp.Compare(a.first, b.first), cmp.Compare(a.call, b.call))
}

type rewrite struct {
	at       int32
	from, to token.Kind
}

type trace struct {
	tokens   []lexer.Token
	parsed   []parsed
	rewrites []rewrite
	kept     []int32
}

func (t *trace) start() *trace {
	t.parsed, t.rewrites = t.parsed[:0], t.rewrites[:0]
	return t
}

func (t *trace) finish(toks []lexer.Token) {
	for _, r := range slices.Backward(t.rewrites) {
		toks[r.at].Kind = r.from
	}
	t.tokens = toks
	t.kept = slices.Grow(t.kept[:0], len(t.parsed)+1)[:len(t.parsed)+1]
	n := 0
	for i, e := range t.parsed {
		t.kept[i] = int32(n)
		if !e.recorded() || n > 0 && byCall(t.parsed[n-1], e) == 0 {
			continue
		}
		t.parsed[n] = e
		n++
	}
	t.kept[len(t.parsed)] = int32(n)
	t.parsed = t.parsed[:n]
	for i := range t.parsed {
		t.parsed[i].next = t.kept[t.parsed[i].next]
	}
}

type match struct {
	index  int
	tokens int32
	shift  int32
}

func (t *trace) adopt(old *trace, m match, moved ast.Relocation, rewrites int) {
	from := old.parsed[m.index]
	base, rewritten := int32(len(t.parsed)), int32(rewrites)-from.rewrite[0]
	for _, e := range old.parsed[m.index:from.next] {
		e.first, e.end, e.horizon = e.first+m.tokens, e.end+m.tokens, e.horizon+m.tokens
		e.next += base - int32(m.index)
		e.start, e.finish, e.root = moved.Mark(e.start), moved.Mark(e.finish), moved.ID(e.root)
		if e.emptyAt != 0 {
			e.emptyAt = uint32(int64(e.emptyAt) + int64(m.shift))
		}
		e.rewrite = [2]int32{e.rewrite[0] + rewritten, e.rewrite[1] + rewritten}
		t.parsed = append(t.parsed, e)
	}
}

func (p *parser) destructure(e ast.Expr) ast.Expr {
	p.forgetFrom(e.Span().Start)
	return p.b.Destructure(e)
}

func (p *parser) forgetFrom(offset uint32) {
	if p.trace == nil {
		return
	}
	all := p.trace.parsed
	for i := len(all) - 1; i >= 0; i-- {
		e := all[i]
		if !e.recorded() {
			continue
		}
		if p.toks[e.first].Start < offset {
			return
		}
		all[i] = parsed{next: e.next}
	}
}

func (p *parser) rewrite(at int, to token.Kind) {
	if p.trace != nil {
		p.trace.rewrites = append(p.trace.rewrites, rewrite{at: int32(at), from: p.toks[at].Kind, to: to})
	}
	p.toks[at].Kind = to
}

func (p *parser) incremental() bool { return p.from != nil || p.trace != nil }

func traced[T ast.View[T]](p *parser, c call, parse func(*parser) T) T {
	if p.from != nil {
		if m, ok := p.from.find(p.pos, p.peek(), c, p.depth); ok {
			return graft[T](p, m)
		}
	}
	if p.trace == nil {
		return parse(p)
	}
	at := len(p.trace.parsed)
	p.trace.parsed = append(p.trace.parsed, parsed{})
	first, lead, start, depth, rewrites := p.pos, p.peek(), p.b.Mark(), p.depth, len(p.trace.rewrites)
	horizon, peak, calls, faults := p.horizon, p.peak, p.errorCalls, len(p.faults)
	p.horizon, p.peak = p.pos, p.depth
	n := parse(p)
	p.see(p.pos)
	e := parsed{next: int32(len(p.trace.parsed))}
	if p.errorCalls == calls && len(p.faults) == faults && p.pos > first && c.worthGrafting(p.pos-first) {
		e = parsed{
			call:    c,
			lead:    lead,
			first:   int32(first),
			end:     int32(p.pos),
			horizon: int32(p.horizon),
			depth:   int32(p.peak - depth),
			next:    e.next,
			start:   start,
			finish:  p.b.Mark(),
			root:    n.ID(),
			emptyAt: p.raisedEmptyAt(first),
			rewrite: [2]int32{int32(rewrites), int32(len(p.trace.rewrites))},
		}
	}
	p.trace.parsed[at] = e
	p.horizon, p.peak = max(horizon, p.horizon), max(peak, p.peak)
	return n
}

func (p *parser) raisedEmptyAt(first int) uint32 {
	if p.emptyAt < p.toks[first].Start {
		return 0
	}
	return p.emptyAt
}
