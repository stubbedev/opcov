package index

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/target"
)

const classConstant = token.TextDoubleColon + token.TextClass

type Method struct{ Class, Name string }

func (x *Index) UntypedMethods() []Method {
	var found []Method
	for _, s := range x.sources {
		for class := range s.Scan.Classes() {
			for m := range class.Members() {
				if m.Kind() == symbols.Method && leavesClassOpen(m) {
					found = append(found, Method{Class: class.Name(), Name: m.Name()})
				}
			}
		}
	}
	return found
}

func leavesClassOpen(m codex.Member) bool {
	declared := m.Type()
	return declared.IsNil() || declared.Kind() == types.KindString
}

func (x *Index) ReturnedClasses(class, method string) ([]string, bool) {
	var classes, read []string
	for _, runtime := range append([]string{class}, x.hierarchy.Descendants(class)...) {
		found, ok := x.hierarchy.Lookup(target.Method, runtime, method)
		if !ok || !leavesClassOpen(found.Member()) {
			return nil, false
		}
		declaring := found.Declaring().Name()
		if found.Member().Flags()&symbols.Abstract != 0 || slices.Contains(read, declaring) {
			continue
		}
		read = append(read, declaring)
		path, declared := x.hierarchy.declaredIn[strings.ToLower(declaring)]
		source, ok := x.Source(path)
		if !declared || !ok {
			return nil, false
		}
		returned, ok := source.returnedClasses(declaring, found.Member())
		if !ok {
			return nil, false
		}
		classes = append(classes, returned...)
	}
	slices.Sort(classes)
	return slices.Compact(classes), len(classes) > 0
}

func (s *Source) returnedClasses(class string, m codex.Member) ([]string, bool) {
	if !strings.Contains(m.Span().Text(s.Src), classConstant) {
		return nil, false
	}
	var method ast.Method
	ast.Walk(s.Tree.Program().Node(), func(n ast.Node) bool {
		if n.Kind() == ast.KindMethod && n.Span() == m.Span() {
			method = ast.Narrow[ast.Method](n)
		}
		return method.IsNil()
	})
	if method.IsNil() || method.Body().IsNil() {
		return nil, false
	}
	return classesReturnedBy(s, class, method)
}

type returnedReader struct {
	s        *Source
	in       codex.Enclosing
	assigned map[string][]ast.Expr
	settled  map[ast.NodeID]bool
	spoiled  map[string]bool
	seen     map[string]bool
	found    []string
}

func classesReturnedBy(s *Source, class string, method ast.Method) ([]string, bool) {
	r := returnedReader{s: s, in: codex.Enclosing{Self: class}, assigned: map[string][]ast.Expr{}, settled: map[ast.NodeID]bool{}, spoiled: map[string]bool{}, seen: map[string]bool{}}
	for _, param := range method.Params().All() {
		r.spoiled[ast.VariableName(s.Src, param.Var())] = true
	}
	returned := returns(method.Body().Node())
	ast.Walk(method.Body().Node(), r.variables)
	for _, value := range returned {
		if !r.read(value) {
			return nil, false
		}
	}
	return r.found, len(r.found) > 0
}

func (r *returnedReader) variables(n ast.Node) bool {
	settle := func(e ast.Expr) {
		if e.Kind() == ast.KindVariable {
			r.settled[e.ID()] = true
		}
	}
	switch n.Kind() {
	case ast.KindAssign:
		assign := ast.Narrow[ast.Assign](n)
		if v, ok := ast.As[ast.Variable](assign.Target()); ok && assign.Op() == token.Equals && !assign.ByRef() {
			name := ast.VariableName(r.s.Src, v)
			r.assigned[name] = append(r.assigned[name], assign.Value())
			settle(assign.Target())
			settle(assign.Value())
		}
	case ast.KindReturn:
		if value := ast.Narrow[ast.Return](n).Value(); !value.IsNil() {
			settle(value)
		}
	case ast.KindTernary:
		choice := ast.Narrow[ast.Ternary](n)
		settle(choice.Cond())
		if !choice.Then().IsNil() {
			settle(choice.Then())
		}
		settle(choice.Else())
	case ast.KindVariable:
		if !r.settled[n.ID()] {
			r.spoiled[ast.VariableName(r.s.Src, ast.Narrow[ast.Variable](n))] = true
		}
	}
	return true
}

func (r *returnedReader) read(e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindClassConstFetch:
		class, ok := r.class(ast.Narrow[ast.ClassConstFetch](e))
		r.found = append(r.found, class)
		return ok
	case ast.KindThrow:
		return true
	case ast.KindTernary:
		choice := ast.Narrow[ast.Ternary](e)
		then := choice.Then()
		if then.IsNil() {
			then = choice.Cond()
		}
		return r.read(then) && r.read(choice.Else())
	case ast.KindMatch:
		for _, arm := range ast.Narrow[ast.Match](e).Arms().All() {
			if !r.read(arm.Body()) {
				return false
			}
		}
		return true
	case ast.KindVariable:
		name := ast.VariableName(r.s.Src, ast.Narrow[ast.Variable](e))
		if r.seen[name] {
			return true
		}
		r.seen[name] = true
		values := r.assigned[name]
		return !r.spoiled[name] && len(values) > 0 && !slices.ContainsFunc(values, func(value ast.Expr) bool { return !r.read(value) })
	}
	return false
}

func (r *returnedReader) class(fetch ast.ClassConstFetch) (string, bool) {
	if !strings.EqualFold(fetch.Name().Span().Text(r.s.Src), token.TextClass) {
		return "", false
	}
	ref, ok := codex.ClassOf(fetch.Class(), codex.Source{Text: r.s.Src, Names: r.s.Names, In: r.in})
	return strings.Clone(ref.Name), ok && ref.Late == types.Exact
}
