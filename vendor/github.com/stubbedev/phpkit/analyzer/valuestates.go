package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// A value state is what happened to the generator or the resource that a
// variable holds. It stays with the variable until that is written.
const (
	advancedKey = "\\advanced\\"
	finishedKey = "\\finished\\"
	closedKey   = "\\closed\\"
)

func isValueStateKey(name string) bool {
	return strings.HasPrefix(name, advancedKey) || strings.HasPrefix(name, finishedKey) || strings.HasPrefix(name, closedKey)
}

func (s *scope) enterState(state, key string) {
	s.put(variable{name: s.arena.Text(state, token.TextVariablePrefix, key), path: true})
}

func (s *scope) inState(state, key string) bool {
	return s.find(state+token.TextVariablePrefix+key) >= 0
}

func (s *scope) leaveStates(key string) {
	s.forgetWhere(func(held string) bool {
		_, label, ok := strings.Cut(held, token.TextVariablePrefix)
		return ok && label == key && isValueStateKey(held)
	})
}

// capturedReplaced leaves the states of the variables that a closure of the
// function captures by reference, since it may have given them another value.
func (a *Analyzer) capturedReplaced(s *scope) {
	if !slices.ContainsFunc(s.vars, func(v variable) bool { return isValueStateKey(v.name) }) {
		return
	}
	a.capturedWrites()
	for _, name := range a.fn.capturedByReference {
		s.leaveStates(name)
		if i := s.find(name); i >= 0 {
			s.vars[i].valued = s.vars[i].each(func(t types.Type) types.Type {
				return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
					return a.arena.Resource(types.AnyResource), closedResource(atom)
				})
			})
		}
	}
}
