package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	ignoredPrefix = "_"
	unusedPrefix  = "unused"
)

var scopeBoundFunctions = [...]string{token.TextCompact, token.TextExtract, token.TextFuncGetArg, token.TextFuncGetArgs, token.TextFuncNumArgs, token.TextGetDefinedVars}

var unusedCodes = codes(UnusedVariable, UnusedParameter)

type variableUse struct {
	name    string
	written ast.Span
	write   bool
	read    bool
	param   bool
}

type variableUses struct {
	a      *Analyzer
	list   []variableUse
	writes []ast.NodeID
	opaque bool
	args   bool
}

// variableUses starts a walk that notes in list, which is empty, what a body does with its
// variables.
func (a *Analyzer) variableUses(list []variableUse) variableUses {
	a.useNames.reset()
	return variableUses{a: a, list: list}
}

func (u *variableUses) entry(name string) int {
	at := u.a.useNames.number(name)
	if at == len(u.list) {
		u.list = append(u.list, variableUse{name: name})
	}
	return at
}

func (u *variableUses) readName(name string) { u.list[u.entry(name)].read = true }

func (u *variableUses) visit(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindVariableVariable, ast.KindInclude, ast.KindEval:
		u.opaque = true
	case ast.KindClosure:
		for _, use := range ast.Narrow[ast.Closure](n).Uses().All() {
			u.readName(ast.VariableName(u.a.src.Text, use.Var()))
		}
		return false
	case ast.KindFunctionDecl:
		return false
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		if v, ok := ast.As[ast.Variable](as.Target()); ok && as.Op() == token.Equals && !as.ByRef() {
			u.writes = append(u.writes, v.ID())
		}
	case ast.KindCall:
		u.call(ast.Narrow[ast.Call](n))
	case ast.KindVariable:
		u.variable(ast.Narrow[ast.Variable](n))
	}
	return !isDeclaration(n)
}

func (u *variableUses) call(c ast.Call) {
	name, args, ok := u.a.calledFunction(c.Expr())
	if !ok {
		return
	}
	if codex.WritesByName(name, args) {
		u.opaque = true
		return
	}
	var buf [foldBuffer]byte
	switch string(token.AppendLowerASCII(buf[:0], name)) {
	case token.TextGetDefinedVars:
		u.opaque = true
	case token.TextFuncGetArgs, token.TextFuncGetArg, token.TextFuncNumArgs:
		u.args = true
	case token.TextCompact:
		names, _ := u.a.compactedNames(args)
		for _, name := range names {
			u.readName(name)
		}
	}
}

func (u *variableUses) variable(v ast.Variable) {
	name := ast.VariableName(u.a.src.Text, v)
	i := u.entry(name)
	for _, id := range u.writes {
		if id == v.ID() {
			if !u.list[i].write {
				u.list[i].written, u.list[i].write = v.Span(), true
			}
			return
		}
	}
	u.list[i].read = true
}

func (a *Analyzer) unused(body ast.Block) {
	if !a.reports(unusedCodes) || a.inClosure() {
		return
	}
	member, ok := a.current()
	if !ok {
		return
	}
	u := a.variableUses(a.flow.uses[:0])
	for p := range member.Params() {
		u.list[u.entry(p.Name())] = variableUse{name: p.Name(), written: p.Span(), param: p.Flags()&(symbols.ByRef|symbols.Promoted) == 0}
	}
	params := len(u.list)
	ast.Walk(body.Node(), u.visit)
	a.flow.uses = u.list[:0]
	if u.opaque {
		return
	}
	for i, v := range u.list {
		switch {
		case v.read || strings.HasPrefix(v.name, ignoredPrefix):
		case i < params:
			if v.param && !unusedByName(v.name) && !u.args && a.enabled.has(UnusedParameter) && !a.overridesAncestor() && !a.contracted() {
				a.report(named(UnusedParameter, v.written, v.name))
			}
		case v.write && v.name != token.TextThis && !superglobals[v.name]:
			a.report(named(UnusedVariable, v.written, v.name))
		}
	}
}

func unusedByName(name string) bool {
	return strings.HasPrefix(name, ignoredPrefix) || len(name) > len(unusedPrefix) && strings.HasPrefix(name, unusedPrefix)
}

func (a *Analyzer) unusedClosureParameters(params ast.Nodes[ast.Param], body ast.Node) {
	if params.Len() == 0 || !a.reports(codes(UnusedClosureParameter)) {
		return
	}
	u := a.variableUses(a.flow.uses[:0])
	for _, p := range params.All() {
		u.entry(ast.VariableName(a.src.Text, p.Var()))
	}
	declared := len(u.list)
	ast.Walk(body, u.visit)
	a.flow.uses = u.list[:0]
	if u.opaque || u.args {
		return
	}
	for i, v := range slices.Backward(u.list[:declared]) {
		if unusedByName(v.name) {
			continue
		}
		if v.read {
			return
		}
		a.report(named(UnusedClosureParameter, params.At(i).Var().Span(), v.name))
	}
}

func (a *Analyzer) inClosure() bool {
	return a.fn.subject.class == token.TextNone && a.fn.subject.name == token.TextFunction
}

func (a *Analyzer) contracted() bool {
	for _, e := range a.hooks.contracts {
		if e.Contracted(a.caller()) {
			return true
		}
	}
	return false
}

func (a *Analyzer) overridesAncestor() bool {
	if !a.fn.inClass {
		return false
	}
	k := a.fn.class
	if k.Decl().Kind() == symbols.Interface || k.Decl().Kind() == symbols.Trait {
		return true
	}
	for ancestor := range k.Ancestors() {
		if strings.EqualFold(ancestor.Name(), k.Name()) {
			continue
		}
		if ancestor.Declares(a, symbols.Method, a.fn.subject.name) {
			return true
		}
	}
	return false
}
