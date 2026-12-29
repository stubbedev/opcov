package analyzer

import (
	"math"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"
)

const unlimited = math.MaxInt

type arity struct {
	subject                  subject
	span                     ast.Span
	required, allowed, given int
}

type unionCall struct {
	from      int
	calls     []joinedCall
	params    []parameter
	arguments []unionArgument
}

type unionArgument struct {
	Issue
	coercedTo types.Type
	reported  bool
}

type joinedCall struct {
	callee callee
	args   []argument
	span   ast.Span
	params int
}

type unionMark struct{ from, arguments int }

func (a *Analyzer) openUnionCall() unionMark {
	mark := unionMark{a.union.from, len(a.union.arguments)}
	a.union.from = len(a.union.calls)
	return mark
}

func (a *Analyzer) takeUnionCall() bool {
	opened := a.unionOpened
	a.unionOpened = false
	return opened
}

func (a *Analyzer) closeUnionCall(mark unionMark) {
	if a.union.from < len(a.union.calls) {
		a.checkJoined(a.union.calls[a.union.from])
	}
	a.union.calls, a.union.from = a.union.calls[:a.union.from], mark.from
	arguments := a.union.arguments[mark.arguments:]
	if a.infersAsPsalm() {
		a.checkEachArgument(arguments)
	} else {
		a.checkJoinedArguments(arguments)
	}
	a.union.arguments = a.union.arguments[:mark.arguments]
}

func (a *Analyzer) dropTakenByOne(mark unionMark) {
	arguments := a.union.arguments[mark.arguments:]
	kept := slices.DeleteFunc(arguments, func(arg unionArgument) bool {
		declared, given := arg.types[0], arg.types[1]
		return !isUnknown(given) && a.accepts(declared, given) != acceptsAll && a.widerThan(given, declared) &&
			slices.ContainsFunc(arguments, func(other unionArgument) bool {
				return other.Span == arg.Span && a.accepts(other.types[0], given) == acceptsAll
			})
	})
	a.union.arguments = a.union.arguments[:mark.arguments+len(kept)]
}

func (a *Analyzer) checkEachArgument(arguments []unionArgument) {
	for i := range arguments {
		if arg := &arguments[i]; !reportedAt(arguments, arg.Span) {
			arg.reported = a.checkArgument(arg.Issue)
		}
	}
	for i := range arguments {
		if arg := &arguments[i]; !arg.coercedTo.IsNil() && !reportedAt(arguments, arg.Span) {
			arg.reported = true
			a.coercedArgument(arg.Issue, arg.coercedTo)
		}
	}
}

func (a *Analyzer) checkJoinedArguments(arguments []unionArgument) {
	for i, arg := range arguments {
		issue := arg.Issue
		if sharesSpan(arguments[:i], issue) {
			continue
		}
		buffered := len(a.typeBuf)
		for _, other := range arguments[i:] {
			if other.Span == issue.Span {
				a.typeBuf = append(a.typeBuf, other.types[0])
			}
		}
		issue.types[0] = a.arena.Union(a.typeBuf[buffered:]...)
		a.typeBuf = a.typeBuf[:buffered]
		a.checkArgument(issue)
	}
}

func (a *Analyzer) joinCallee(c callee, args []argument, at ast.Span) {
	u := &a.union
	if u.from == len(u.calls) {
		u.calls = append(u.calls, joinedCall{callee: c, args: args, span: at, params: len(u.params)})
		u.params = append(u.params, c.params...)
		return
	}
	joined := &u.calls[len(u.calls)-1]
	joined.callee.extra = joined.callee.extra || c.extra
	held := len(u.params) - joined.params
	for i, p := range c.params {
		if i < held {
			u.params[joined.params+i] = joinParameters(u.params[joined.params+i], p)
			continue
		}
		p.flags |= symbols.Optional
		u.params = append(u.params, p)
	}
	for i := len(c.params); i < held; i++ {
		u.params[joined.params+i].flags |= symbols.Optional
	}
}

func joinParameters(p, other parameter) parameter {
	if p.name != other.name {
		p.name += phpdoc.TextUnion + other.name
	}
	p.flags |= other.flags & (symbols.Optional | symbols.Variadic)
	return p
}

func (a *Analyzer) checkJoined(call joinedCall) {
	mark := len(a.pairs)
	call.callee.params = a.union.params[call.params:]
	a.checkPassed(call.callee, call.args, a.pair(call.callee, call.args), call.span)
	a.pairs, a.union.params = a.pairs[:mark], a.union.params[:call.params]
}

func reportedAt(arguments []unionArgument, at ast.Span) bool {
	return slices.ContainsFunc(arguments, func(arg unionArgument) bool { return arg.reported && arg.Span == at })
}

func sharesSpan(issues []unionArgument, issue Issue) bool {
	for i := range issues {
		if issues[i].Span == issue.Span {
			return true
		}
	}
	return false
}

func arityOf(c callee, given int, at ast.Span) arity {
	n := arity{subject: c.subject, span: at, allowed: len(c.params), given: given}
	if c.extra {
		n.allowed = unlimited
	}
	for _, p := range c.params {
		if p.flags&symbols.Optional == 0 {
			n.required++
		}
		if p.flags&symbols.Variadic != 0 {
			n.allowed = unlimited
		}
	}
	return n
}

func (a *Analyzer) checkArity(n arity) {
	switch {
	case n.given < n.required:
		a.report(Issue{Code: TooFewArguments, Span: n.span, subject: n.subject, counts: [2]int{n.required, n.given}})
	case n.given > n.allowed:
		a.report(Issue{Code: TooManyArguments, Span: n.span, subject: n.subject, counts: [2]int{n.allowed, n.given}})
	}
}

func (a *Analyzer) checkArgument(issue Issue) (rejected bool) {
	issue.Code, rejected = a.argumentCode(issue.types[0], issue.types[1])
	if rejected {
		a.report(issue)
	}
	return rejected
}

func (a *Analyzer) argumentCode(declared, given types.Type) (code Code, rejected bool) {
	if a.infersAsPsalm() && isUnknown(given) && !a.uncheckedMixed(given) && a.anyOf(declared, unboundTemplate) {
		return InvalidArgument, true
	}
	switch a.accepts(declared, given) {
	case acceptsNone:
		return InvalidArgument, true
	case acceptsSome:
		return PossiblyInvalidArgument, true
	}
	return 0, false
}
