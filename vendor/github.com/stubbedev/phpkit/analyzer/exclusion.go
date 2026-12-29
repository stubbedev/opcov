package analyzer

import (
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const exclusionKey = string(rune(token.CharBackslash)) + token.TextInstanceOf + string(rune(token.CharBackslash)) + token.TextVariablePrefix

func isExclusionKey(name string) bool { return strings.HasPrefix(name, exclusionKey) }

func exclusionPath(key string) string {
	path, _ := strings.CutPrefix(key, exclusionKey)
	return path[:strings.LastIndexByte(path, token.CharSpace)]
}

func (a *Analyzer) exclude(held ast.Expr, removed types.Type, s *scope) {
	if removed.IsNil() {
		return
	}
	path, ok := a.objectPath(held)
	if !ok {
		return
	}
	v, ok := s.get(path)
	if !ok || v.maybe {
		return
	}
	for t := range removed.Atoms() {
		if !a.leavesUnsaid(v.typ, t) {
			continue
		}
		if key := a.exclusionOf(path, t); !s.has(key) {
			a.guarded(s, s.narrowPath(a.arena.TextOf(key), documented(a.arena.Import(t))), t)
		}
	}
}

func (a *Analyzer) excludeText(held ast.Expr, unequal types.Type, s *scope) {
	if unequal.IsNil() || !textOnly(unequal) {
		return
	}
	if path, ok := a.objectPath(held); ok {
		if v, ok := s.get(path); ok && a.allOf(v.typ, isString) {
			a.exclude(held, unequal, s)
		}
	}
}

func (a *Analyzer) leavesUnsaid(held, t types.Type) bool {
	if !excludable(t) || a.relation(held, t) != types.MaybeTruthy {
		return false
	}
	return t.Kind() == types.KindNamed || a.anyOf(held, func(atom types.Type) bool {
		return stringLike(atom) && !constantValue(atom) && a.relation(atom, t) == types.MaybeTruthy
	})
}

func excludable(t types.Type) bool {
	return t.Kind() == types.KindStringLit || t.Kind() == types.KindNamed && t.Late() == types.Exact && t.Len() == 0
}

// exclusionOf gives the key of an exclusion, which holds until the next one is
// built.
func (a *Analyzer) exclusionOf(path string, t types.Type) []byte {
	a.keyBuf = append(append(append(a.keyBuf[:0], exclusionKey...), path...), token.CharSpace)
	a.keyBuf = strconv.AppendUint(a.keyBuf, uint64(a.arena.Import(t).ID()), decimalBase)
	return a.keyBuf
}

func (a *Analyzer) guardExclusion(path string, own, other types.Type) {
	if a.known(own) && a.leavesUnsaid(own, other) {
		a.guards = append(a.guards, guard{subject: a.arena.TextOf(a.exclusionOf(path, other)), typ: other})
	}
}

func (a *Analyzer) excluded(i ast.InstanceOf, s *scope) bool {
	ref, named := codex.ClassOf(i.Class(), a.src)
	path, known := a.objectPath(i.Operand())
	return named && known && ref.Late == types.Exact && a.ruledOut(s, path, a.referred(ref))
}

func (a *Analyzer) excludesAll(s *scope, object ast.Expr, held, t types.Type, relate func(held, t types.Type) types.Truth) bool {
	path, ok := a.objectPath(object)
	if !ok || !a.known(t) {
		return false
	}
	for atom := range t.Atoms() {
		if relate(held, atom) != types.AlwaysFalsy && !a.ruledOut(s, path, atom) {
			return false
		}
	}
	return true
}

func (a *Analyzer) excludesText(s *scope, object ast.Expr, held, t types.Type) bool {
	return a.allOf(held, isString) && a.allOf(t, textOnly) && a.excludesAll(s, object, held, t, a.identical)
}

func textOnly(t types.Type) bool { return t.Kind() == types.KindStringLit && !numericText(t) }

func (a *Analyzer) ruledOut(s *scope, path string, t types.Type) bool {
	switch t.Kind() {
	case types.KindStringLit:
		return s.has(a.exclusionOf(path, t))
	case types.KindNamed:
	default:
		return false
	}
	for _, v := range s.vars.of(markedVariable) {
		if isExclusionKey(v.name) && exclusionPath(v.name) == path && a.check.Contains(v.typ, t) {
			return true
		}
	}
	return false
}

func (a *Analyzer) guardExclusions(x side) {
	own, other := x.own, x.other
	for _, v := range other.vars.among(x.chunks, markedVariable) {
		if isExclusionKey(v.name) && own.find(v.name) < 0 {
			a.guards = append(a.guards, guard{subject: exclusionPath(v.name), typ: v.typ})
		}
	}
	for _, v := range own.vars.among(x.chunks, markedVariable) {
		if isExclusionKey(v.name) && a.onlyExcluded(other, v.name, v.typ) {
			a.guards = append(a.guards, guard{subject: v.name, typ: v.typ})
		}
	}
}

func (a *Analyzer) knownBeside(s *scope, key string) (types.Type, bool) {
	held, ok := s.get(exclusionPath(key))
	if !ok || held.maybe || !a.known(held.typ) {
		return types.Type{}, false
	}
	return a.exact(held.typ), true
}

func (a *Analyzer) onlyExcluded(s *scope, key string, excluded types.Type) bool {
	held, ok := a.knownBeside(s, key)
	return ok && a.check.Contains(excluded, held)
}

func (a *Analyzer) shareExclusions(dst, src *scope) {
	a.takeExclusions(dst, src)
	a.takeExclusions(src, dst)
}

func (a *Analyzer) takeExclusions(to, from *scope) {
	for _, v := range from.vars.among(a.unjoined, markedVariable) {
		if !isExclusionKey(v.name) || to.find(v.name) >= 0 {
			continue
		}
		if held, ok := a.knownBeside(to, v.name); ok && a.relation(held, v.typ) == types.AlwaysFalsy {
			to.vars.put(*v)
		}
	}
}
