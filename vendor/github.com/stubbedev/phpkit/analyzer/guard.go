package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	guardFunctionTopic = "function"
	guardConstantTopic = "constant"
	guardClassTopic    = "class"
	guardMark          = token.CharBackslash
	functionGuards     = string(rune(guardMark)) + guardFunctionTopic + string(rune(guardMark))
	classGuards        = string(rune(guardMark)) + guardClassTopic + string(rune(guardMark))
)

var guardTopics = [...]string{names.Function: guardFunctionTopic, names.Constant: guardConstantTopic, names.Class: guardClassTopic}

const (
	foldBuffer = 64
	thisMember = token.TextThis + pathSeparator
)

var rebuildingMethods = [...]string{token.TextSleep, token.TextSerializeMethod, token.TextUnserializeMethod, token.TextCloneMethod}

func appendTopic(dst []byte, topic string) []byte {
	return append(append(append(dst, guardMark), topic...), guardMark)
}

func appendGuardKey(dst []byte, g Guard) []byte {
	return append(appendTopic(dst, g.Topic), g.Subject...)
}

func appendBuiltinKey(dst []byte, sym names.Symbol, name string) []byte {
	return names.AppendKey(appendTopic(dst, guardTopics[sym]), sym, lexer.TrimLeadingSeparator(name))
}

func guardKey(sym names.Symbol, name string) string {
	var buf [foldBuffer]byte
	return string(appendBuiltinKey(buf[:0], sym, name))
}

func guarded(s *scope, sym names.Symbol, name string) bool {
	var buf [foldBuffer]byte
	return s.has(appendBuiltinKey(buf[:0], sym, name))
}

func (s *scope) appendGuards(dst []variable) []variable {
	for _, v := range s.vars.of(markedVariable) {
		if strings.HasPrefix(v.name, classGuards) || strings.HasPrefix(v.name, functionGuards) || isConstantKey(v.name) {
			dst = append(dst, *v)
		}
	}
	return dst
}

func (a *Analyzer) checksExistence(body ast.Block) bool {
	found := false
	ast.Walk(body, func(n ast.Node) bool {
		if call, ok := ast.As[ast.Call](n); ok {
			if name, _, named := a.calledFunction(call.Expr()); named {
				_, checks := symbols.ExistenceCheck(name)
				found = found || checks
			}
		}
		return !found
	})
	return found
}

func (a *Analyzer) calledFunction(e ast.Expr) (string, ast.ArgList, bool) {
	c, ok := ast.As[ast.Call](e)
	if !ok {
		return token.TextNone, ast.ArgList{}, false
	}
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return token.TextNone, ast.ArgList{}, false
	}
	fn, _, found := a.function(fetch.Name())
	if !found {
		return token.TextNone, ast.ArgList{}, false
	}
	return fn.Name(), c.Args(), true
}

func (a *Analyzer) narrowGuard(e ast.Expr, s *scope) {
	name, args, ok := a.calledFunction(e)
	if !ok || args.Args().Len() == 0 {
		return
	}
	g, ok := symbols.ExistenceCheck(name)
	if !ok {
		return
	}
	arg := args.Args().At(0).Value()
	if class, ok := a.classFetched(arg); ok {
		s.narrowPath(guardKey(g, class), valued{})
		return
	}
	a.quiet++
	t := a.expr(arg, s)
	a.quiet--
	switch t.Kind() {
	case types.KindStringLit:
		s.narrowPath(guardKey(g, t.Literal()), valued{})
	case types.KindClassStringLit:
		s.narrowPath(guardKey(g, t.Class()), valued{})
	}
}

func (a *Analyzer) classFetched(e ast.Expr) (string, bool) {
	c, ok := ast.As[ast.ClassConstFetch](e)
	if !ok || !strings.EqualFold(c.Name().Span().Text(a.src.Text), token.TextClass) {
		return token.TextNone, false
	}
	ref, ok := codex.ClassOf(c.Class(), a.src)
	return ref.Name, ok
}

func (a *Analyzer) silencedArguments(name string) codeSet {
	if sym, ok := symbols.ExistenceCheck(name); ok && sym == names.Class {
		return classCodes
	}
	return codeSet{}
}

// writesByName tells whether a call may write to any variable of the function it is in.
func (a *Analyzer) writesByName(c ast.Call) bool {
	name, ok := a.calleeName(c)
	if !ok || !codex.WritesByName(name, c.Args()) {
		return false
	}
	called, _, found := a.calledFunction(c.Expr())
	return found && codex.WritesByName(called, c.Args())
}

func (a *Analyzer) calleeName(c ast.Call) (string, bool) {
	fetch, ok := ast.As[ast.ConstFetch](c.Callee())
	if !ok {
		return token.TextNone, false
	}
	if r, ok := a.src.Names.Lookup(fetch.Name().ID()); ok {
		return r.Effective(), true
	}
	return fetch.Name().Span().Text(a.src.Text), true
}

func (a *Analyzer) callsNamed(c ast.Call, function string) bool {
	if name, ok := a.calleeName(c); !ok || !strings.EqualFold(name, function) {
		return false
	}
	called, _, found := a.calledFunction(c.Expr())
	return found && strings.EqualFold(called, function)
}

func (a *Analyzer) constructedBy(k codex.Class, constructor ast.Block, s *scope, dst []variable) []variable {
	if s.exited || rebuilt(k) || ast.HasReturn(constructor) || clonesWith(a.walking.members) {
		return dst
	}
	for _, v := range s.vars.of(pathVariable) {
		if a.settledProperty(k, *v) {
			dst = append(dst, *v)
		}
	}
	return dst
}

func (a *Analyzer) settledProperty(k codex.Class, v variable) bool {
	name, own := strings.CutPrefix(v.name, thisMember)
	if !own || !v.path || v.maybe || v.typ.IsNil() {
		return false
	}
	look, ok := k.Property(name)
	if !ok || !nativelyReadonly(look.Member()) {
		return false
	}
	declared := a.expand(a.memberType(look))
	return !types.Equal(v.typ, declared) && a.check.Contains(declared, v.typ)
}

func rebuilt(k codex.Class) bool {
	return slices.ContainsFunc(rebuildingMethods[:], func(name string) bool {
		_, ok := k.Method(name)
		return ok
	})
}

func clonesWith(members ast.Nodes[ast.Member]) bool {
	found := false
	visit := func(n ast.Node) bool {
		if c, ok := ast.As[ast.Clone](n); ok && !c.Args().IsNil() {
			args := c.Args().Args()
			found = found || args.Len() > 1 || args.Len() == 1 && args.At(0).Unpack()
		}
		return !found
	}
	for _, m := range members.All() {
		ast.Walk(m, visit)
	}
	return found
}

func (a *Analyzer) setsReadonly(k codex.Class) bool {
	for m := range k.Decl().Members(a) {
		if m.Kind() == symbols.Property && nativelyReadonly(m) {
			return true
		}
	}
	return false
}

func nativelyReadonly(m codex.Member) bool {
	return m.Flags()&(symbols.Readonly|symbols.Static) == symbols.Readonly
}
