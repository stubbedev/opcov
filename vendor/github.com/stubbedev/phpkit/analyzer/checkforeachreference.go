package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	foreachReferenceKey = "\\foreach\\"

	msgForeachReferenceOverwrite = "%s still refers to the last element of the array a foreach walked by reference, so this overwrites that element"
)

func isForeachReferenceKey(name string) bool { return strings.HasPrefix(name, foreachReferenceKey) }

func survivesJoin(name string) bool {
	return isObjectAliasKey(name) || isForeachReferenceKey(name) || isSharedCellKey(name) || isValueStateKey(name) || isKeptKey(name)
}

func (a *Analyzer) foreachReferenceLeft(st ast.Stmt, s *scope) {
	f, ok := ast.As[ast.Foreach](st)
	if !ok || !f.ByRef() || s.exited || !a.enabled.has(ForeachReferenceOverwrite) {
		return
	}
	if key, ok := a.stateKey(f.Value()); ok {
		s.put(variable{name: foreachReferenceKey + key, path: true})
	}
}

func keepForeachReferences(s, back *scope) {
	for _, v := range back.vars {
		if isForeachReferenceKey(v.name) && s.find(v.name) < 0 {
			s.vars = append(s.vars, v)
		}
	}
}

func (a *Analyzer) foreachReference(target ast.Expr, s *scope) int {
	if !slices.ContainsFunc(s.vars, func(v variable) bool { return isForeachReferenceKey(v.name) }) {
		return -1
	}
	for target.Kind() == ast.KindArrayDimFetch {
		target = ast.Narrow[ast.ArrayDimFetch](target).Array()
	}
	key, ok := a.stateKey(target)
	if !ok {
		return -1
	}
	return heldForeachReference(key, s)
}

func heldForeachReference(key string, s *scope) int {
	return slices.IndexFunc(s.vars, func(v variable) bool {
		referred, ok := strings.CutPrefix(v.name, foreachReferenceKey)
		return ok && referred == key
	})
}

func (a *Analyzer) foreachReferenceAssigned(target ast.Expr, s *scope) {
	if a.quiet == 0 && a.enabled.has(ForeachReferenceOverwrite) && a.foreachReference(target, s) >= 0 {
		a.breach(ForeachReferenceOverwrite, target.Span(), msgForeachReferenceOverwrite, target.Span().Text(a.src.Text))
	}
}

func (a *Analyzer) foreachReferenceWritten(name string, at ast.Span, s *scope) {
	if a.quiet == 0 && a.enabled.has(ForeachReferenceOverwrite) && heldForeachReference(name, s) >= 0 {
		a.breach(ForeachReferenceOverwrite, at, msgForeachReferenceOverwrite, token.TextVariablePrefix+name)
	}
}

func (a *Analyzer) foreachReferenceUnset(target ast.Expr, s *scope) {
	if target.Kind() == ast.KindArrayDimFetch {
		return
	}
	if i := a.foreachReference(target, s); i >= 0 {
		s.vars = slices.Delete(s.vars, i, i+1)
	}
}
