package evaluate

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

func (a *activation) place(e ast.Expr, s *state) (at variable, path place, ok bool) {
	switch e.Kind() {
	case ast.KindVariable:
		at.name = ast.VariableName(a.view.source.Src, ast.Narrow[ast.Variable](e))
		return at, nil, at.name != token.TextThis
	case ast.KindVariableVariable:
		a.dynamic = true
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		if name, named := codex.MemberName(fetch.Name(), a.view.source.Src); named && codex.IsThis(fetch.Object(), a.view.source.Src) {
			return variable{name: name, property: true}, nil, true
		}
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		at, path, ok = a.place(fetch.Array(), s)
		if fetch.Dim().IsNil() {
			return at, append(path, nil), ok
		}
		index := a.eval(fetch.Dim(), s)
		return at, append(path, &index), ok
	}
	a.effects(e.Node(), s)
	return variable{}, nil, false
}

func (a *activation) held(at variable, s *state) Possible {
	if value, ok := s.values[at]; ok {
		return value
	}
	if at.property {
		return a.property(at.name)
	}
	return Possible{}
}

func (a *activation) write(at variable, path place, value Possible, s *state) {
	if len(path) > 0 {
		value = a.held(at, s).placing(path, value)
	}
	s.values[at] = value
}

func (a *activation) overwrite(e ast.Expr, s *state) {
	switch e.Kind() {
	case ast.KindArray, ast.KindList:
		a.assigned(e, unknown, s)
	default:
		if at, _, ok := a.place(e, s); ok {
			s.values[at] = a.held(at, s).Or(unknown)
		}
	}
}

func (a *activation) assigned(target ast.Expr, value Possible, s *state) {
	switch target.Kind() {
	case ast.KindArray:
		a.destructured(ast.Narrow[ast.Array](target).Items(), value, s)
	case ast.KindList:
		a.destructured(ast.Narrow[ast.List](target).Items(), value, s)
	default:
		if at, path, ok := a.place(target, s); ok {
			a.write(at, path, value, s)
		}
	}
}

func (a *activation) destructured(items ast.Nodes[ast.ArrayItem], value Possible, s *state) {
	for position, item := range items.All() {
		if item.IsNil() || item.Value().IsNil() {
			continue
		}
		index := Of(Value{Kind: Int, Int: int64(position)})
		if !item.Key().IsNil() {
			index = a.eval(item.Key(), s)
		}
		a.assigned(item.Value(), value.at(index), s)
	}
}

func (a *activation) assign(assign ast.Assign, s *state) Possible {
	target := assign.Target()
	if target.Kind() == ast.KindArray || target.Kind() == ast.KindList {
		value := a.eval(assign.Value(), s)
		a.assigned(target, value, s)
		return value
	}
	at, path, ok := a.place(target, s)
	if assign.Op() == token.CoalesceEqual {
		return a.either(s, func(s *state) Possible { return a.reached(at, path, s).without(Null) }, func(s *state) Possible {
			value := a.eval(assign.Value(), s)
			if ok {
				a.write(at, path, value, s)
			}
			return value
		})
	}
	value := a.eval(assign.Value(), s)
	switch {
	case assign.ByRef():
		a.overwrite(assign.Value(), s)
		value = unknown
	case assign.Op() == token.Equals:
	case assign.Op() == token.PlusEqual:
		value = merged([]Possible{a.reached(at, path, s), value}, keepsKeys)
	case assign.Op() == token.ConcatEqual:
		value = concatenated(a.reached(at, path, s), value)
	default:
		value = unknown
	}
	if ok {
		a.write(at, path, value, s)
	}
	return value
}

func (a *activation) reached(at variable, path place, s *state) Possible {
	value := a.held(at, s)
	for _, index := range path {
		if index == nil {
			return null
		}
		value = value.at(*index)
	}
	return value
}

type writer struct {
	position int
	name     string
	variadic bool
}

func (w writer) writes(position int, name string) bool {
	if name != "" {
		return w.name == name
	}
	return position == w.position || w.variadic && position > w.position
}

func writersOf(m codex.Member) []writer {
	var found []writer
	position := 0
	for p := range m.Params() {
		if p.Flags()&symbols.ByRef != 0 {
			found = append(found, writer{position: position, name: strings.TrimPrefix(p.Name(), token.TextVariablePrefix), variadic: p.Flags()&symbols.Variadic != 0})
		}
		position++
	}
	return found
}

func (e *Evaluator) methodWriters(name string) []writer {
	if e.writers == nil {
		e.writers = map[string][]writer{}
		for _, class := range e.Hierarchy.Classes() {
			declared, ok := e.Hierarchy.Declaration(class)
			if !ok {
				continue
			}
			for m := range declared.Members(codex.Unnoted{}) {
				if m.Kind() == symbols.Method {
					if found := writersOf(m); len(found) > 0 {
						at := strings.ToLower(m.Name())
						e.writers[at] = append(e.writers[at], found...)
					}
				}
			}
		}
	}
	return e.writers[strings.ToLower(name)]
}

func (a *activation) lend(list ast.ArgList, writers []writer, s *state) {
	for position, arg := range list.Args().All() {
		name := ""
		if !arg.Name().IsNil() {
			name = a.view.text(arg.Name().Node())
		}
		for _, w := range writers {
			if w.writes(position, name) {
				a.lent(arg.Value(), s)
				break
			}
		}
	}
}

func (a *activation) lent(e ast.Expr, s *state) {
	switch e.Kind() {
	case ast.KindVariable, ast.KindVariableVariable, ast.KindArrayDimFetch, ast.KindArray, ast.KindList:
		a.overwrite(e, s)
	}
}
