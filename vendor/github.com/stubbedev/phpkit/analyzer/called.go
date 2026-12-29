package analyzer

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const errLoadedScan = "analyzer: Config.Load(%s) returned an input whose scan is not the one the codebase holds"

type walking struct {
	class   codex.Class
	trait   codex.Class
	members ast.Nodes[ast.Member]
	current string
	scan    *classScan
	callers *callerScan
	guards  []variable
}

type calledKey struct {
	class string
	trait codex.Class
	at    uint32
}

type calledExit struct {
	from, to                 uint32
	assignedFrom, assignedTo uint32
}

func runsExactly(d declared) bool {
	return d.member.Visibility() == symbols.Private || d.member.Flags()&symbols.Final != 0 || d.class.Decl().Flags()&symbols.Final != 0
}

func (a *Analyzer) calledOnThis(d declared, late bool, s *scope) {
	if !d.ok {
		return
	}
	exactly := !late || runsExactly(d)
	if a.fn.inClass && d.member.Flags()&symbols.Static == 0 {
		a.thisWritten(d, exactly, s)
	}
	exit := a.calledExitOf(d, exactly)
	if exit.from == exit.to {
		return
	}
	known := !a.fn.inClass || a.ownWritesKnown(d, exactly)
	for _, w := range a.calledPaths[exit.from:exit.to] {
		if a.fn.exit != nil {
			a.writes = append(a.writes, w.variable)
		}
		if w.typ.IsNil() || !known || s.find(w.variable) >= 0 {
			continue
		}
		property, _ := propertyOf(strings.TrimPrefix(w.variable, token.TextThis))
		if overridden, ok := a.overrideAssigned(property); ok {
			s.setPath(w.variable, w.with(certain(overridden), a.unionOf))
			s.doubtObject(w.variable)
		}
	}
}

func (a *Analyzer) calledExitOf(d declared, exactly bool) calledExit {
	if !exactly || d.member.Flags()&symbols.Static != 0 || a.walking.class != d.class || a.walking.trait != (codex.Class{}) || !a.traitsFollowed(d.class) {
		return calledExit{}
	}
	c := a.classScan()
	m, ok := c.declaredMethod(d.member)
	if !ok || !c.walkedBefore(m, a.walking.current) || a.assignsNothing(d.class, d.look) {
		return calledExit{}
	}
	return a.walkOf(m)
}

func (a *Analyzer) walkOf(m *scannedMethod) calledExit {
	key := calledKey{class: a.walking.class.Name(), trait: m.trait, at: m.method.Span().Start}
	if exit, ok := a.called[key]; ok {
		return exit
	}
	a.called[key] = calledExit{}
	exit := a.walkCalled(m)
	a.called[key] = exit
	return exit
}

func (a *Analyzer) walkCalled(m *scannedMethod) calledExit {
	defer a.enterFile(m.file)()
	trait, current := a.walking.trait, a.walking.current
	a.walking.trait, a.walking.current = m.trait, m.name
	defer func() { a.walking.trait, a.walking.current = trait, current }()
	rec, outs, overwritten := a.rec, a.outs, a.overwritten
	a.rec, a.outs, a.overwritten = nil, nil, nil
	defer func() { a.rec, a.outs, a.overwritten = rec, outs, overwritten }()
	f, s, ok := a.methodEntry(a.walking.class, m.trait, m.method)
	if !ok {
		return calledExit{}
	}
	assigned := len(a.assigned)
	exit := a.fresh()
	exit.exited = true
	f.exit = exit
	mark := len(a.writes)
	a.quiet++
	a.body(f, m.method.Body(), s)
	a.quiet--
	a.absorb(exit, s)
	from := len(a.calledPaths)
	a.calledNames.reset()
	for _, key := range a.writes[mark:] {
		if a.calledNames.number(key) < len(a.calledPaths)-from {
			continue
		}
		w := written{variable: key}
		property, _ := propertyOf(strings.TrimPrefix(key, token.TextThis))
		if v, ok := exit.get(key); ok && v.path && !exit.exited && !types.HasTemplate(v.typ) && !a.lambdaWritten(a.walking.class).has(property) {
			w.valued = v.valued
		}
		a.calledPaths = append(a.calledPaths, w)
	}
	a.writes = a.writes[:mark]
	a.release(exit)
	a.leaveBody(s)
	assignedFrom := len(a.calledAssigned)
	a.calledAssigned = append(a.calledAssigned, a.assigned[assigned:]...)
	a.assigned = a.assigned[:assigned]
	return calledExit{from: uint32(from), to: uint32(len(a.calledPaths)), assignedFrom: uint32(assignedFrom), assignedTo: uint32(len(a.calledAssigned))}
}

func (a *Analyzer) enterFile(f *codex.File) func() {
	if f == a.file {
		return func() {}
	}
	in := a.fileInput(f)
	tree, src, file, asserted, anonymous, names, outer := a.tree, a.src, a.file, a.asserting, a.anonymous, a.memberNames, a.flow
	a.tree, a.src.Text, a.src.Names, a.file = in.Tree, in.Src, in.Names, in.Scan
	a.asserting, a.anonymous, a.memberNames, a.flow = newAssertingCalls(), nil, nil, a.innerFlow()
	return func() {
		a.tree, a.src, a.file, a.asserting, a.anonymous, a.memberNames, a.flow = tree, src, file, asserted, anonymous, names, outer
	}
}

func (a *Analyzer) innerFlow() flow {
	return flow{ends: a.flow.ends[len(a.flow.ends):], unreturned: a.flow.unreturned[len(a.flow.unreturned):]}
}

// readable tells whether the bodies of a file are at hand. Config.Load gives an
// empty input for a file of which only the declarations are kept.
func (a *Analyzer) readable(f *codex.File) bool {
	return f == a.file || a.load != nil && !a.cb.Builtin(f) && a.loadedInput(f).Tree != nil
}

// followable tells whether calls into a file are followed to learn what they do to
// properties and arguments, which is done in analysed files alone.
func (a *Analyzer) followable(f *codex.File) bool {
	return f == a.file || a.analysed(f.Path()) && a.readable(f)
}

func (a *Analyzer) fileInput(f *codex.File) Input {
	a.readsTwin(f)
	if f == a.file {
		return a.input()
	}
	return a.loadedInput(f)
}

func (a *Analyzer) loadedInput(f *codex.File) Input {
	a.ask(f, AskBodies)
	path := f.Path()
	if in, ok := a.loaded[path]; ok && in.Scan == f {
		return in
	}
	if _, asked := a.bodiless[f]; asked {
		return Input{}
	}
	in := a.load(path)
	if in.Tree == nil {
		a.bodiless[f] = struct{}{}
		return Input{}
	}
	if in.Scan != f {
		panic(fmt.Sprintf(errLoadedScan, path))
	}
	a.loaded[path] = in
	return in
}

func (a *Analyzer) exitThrough(s *scope) {
	if a.fn.exit != nil {
		a.absorb(a.fn.exit, s)
	}
}

func (a *Analyzer) assignedProperty(p ast.PropertyFetch, value types.Type) {
	if a.fn.exit == nil {
		return
	}
	if name, ok := codex.PropertyName(p, a.src.Text); ok {
		a.assigned = append(a.assigned, assignment{property: name, typ: value})
	}
}

func (a *Analyzer) wroteProperty(p ast.PropertyFetch, key string) {
	if a.fn.exit != nil && codex.IsThis(p.Object(), a.src.Text) {
		a.writes = append(a.writes, key)
	}
}
