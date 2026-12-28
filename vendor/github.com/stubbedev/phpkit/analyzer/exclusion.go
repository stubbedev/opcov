package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	exclusionKey    = string(rune(token.CharBackslash)) + token.TextInstanceOf + string(rune(token.CharBackslash)) + token.TextVariablePrefix
	exclusionOfNone = token.TextNone
)

func isExclusionKey(name string) bool { return strings.HasPrefix(name, exclusionKey) }

// exclusion splits the key of what an instanceof has ruled out into the path
// of the object and the class.
func exclusion(key string) (path, class string) {
	path, ok := strings.CutPrefix(key, exclusionKey)
	at := strings.LastIndexByte(path, token.CharSpace)
	if !ok || at < 0 {
		return exclusionOfNone, exclusionOfNone
	}
	return path[:at], path[at+1:]
}

// exclude remembers that an object is not one of the class, which its type
// cannot say.
func (a *Analyzer) exclude(object ast.Expr, removed types.Type, s *scope) {
	if removed.IsNil() {
		return
	}
	path, ok := a.objectPath(object)
	if !ok {
		return
	}
	held, ok := s.get(path)
	if !ok || held.maybe {
		return
	}
	for class := range removed.Atoms() {
		if !excludable(class) || a.relation(held.typ, class) != types.MaybeTruthy {
			continue
		}
		if key := a.exclusionOf(path, class); !s.has(key) {
			excluded := documented(a.arena.True())
			a.guarded(s, s.narrowPath(a.arena.TextOf(key), excluded), excluded.typ)
		}
	}
}

func excludable(class types.Type) bool {
	return class.Kind() == types.KindNamed && class.Late() == types.Exact && class.Len() == 0
}

// exclusionOf gives the key of an exclusion, which holds until the next one is
// built.
func (a *Analyzer) exclusionOf(path string, class types.Type) []byte {
	a.keyBuf = append(append(append(a.keyBuf[:0], exclusionKey...), path...), token.CharSpace)
	a.keyBuf = names.AppendKey(a.keyBuf, names.Class, class.Class())
	return a.keyBuf
}

// guardInstance adds as a guard that an instanceof may yet rule out the class
// the object is of in the other scope, which leaves only the own scope.
func (a *Analyzer) guardInstance(path string, own, other types.Type) {
	if excludable(other) && a.known(own) && a.relation(own, other) == types.MaybeTruthy {
		a.guards = append(a.guards, guard{subject: a.arena.TextOf(a.exclusionOf(path, other)), typ: a.arena.True()})
	}
}

func (a *Analyzer) excluded(i ast.InstanceOf, s *scope) bool {
	ref, named := codex.ClassOf(i.Class(), a.src)
	path, known := a.objectPath(i.Operand())
	return named && known && ref.Late == types.Exact && a.ruledOut(s, path, a.arena.Named(ref.Name, types.Exact))
}

// excludesAll tells whether every class of the type is one the object at the
// path is not of, by its type or by what an instanceof ruled out.
func (a *Analyzer) excludesAll(s *scope, object ast.Expr, held, t types.Type) bool {
	path, ok := a.objectPath(object)
	if !ok {
		return false
	}
	for atom := range t.Atoms() {
		if a.relation(held, atom) != types.AlwaysFalsy && !a.ruledOut(s, path, atom) {
			return false
		}
	}
	return true
}

// ruledOut tells whether an instanceof has ruled out that the object at the
// path is one of the type.
func (a *Analyzer) ruledOut(s *scope, path string, t types.Type) bool {
	if t.Kind() != types.KindNamed {
		return false
	}
	for _, v := range s.vars {
		if !v.path || !isExclusionKey(v.name) {
			continue
		}
		if object, class := exclusion(v.name); object == path && a.check.Contains(a.arena.Named(class, types.Exact), t) {
			return true
		}
	}
	return false
}

// guardExclusions adds as guards what an instanceof tells the two scopes
// apart by: an object of a class that only the other scope rules out, and a
// class ruled out in the own scope that the object is of in the other.
func (a *Analyzer) guardExclusions(own, other *scope) {
	for _, v := range other.vars {
		if v.path && isExclusionKey(v.name) && own.find(v.name) < 0 {
			path, class := exclusion(v.name)
			a.guards = append(a.guards, guard{subject: path, typ: a.arena.Named(class, types.Exact)})
		}
	}
	for _, v := range own.vars {
		if v.path && isExclusionKey(v.name) && a.isOfExcluded(other, v.name) {
			a.guards = append(a.guards, guard{subject: v.name, typ: v.typ})
		}
	}
}

// isOfExcluded tells whether the object of an exclusion is of its class in the
// scope, which no scope with the exclusion can be true of.
func (a *Analyzer) isOfExcluded(s *scope, key string) bool {
	path, class := exclusion(key)
	held, ok := s.get(path)
	return ok && !held.maybe && a.known(held.typ) && a.relation(held.typ, a.arena.Named(class, types.Exact)) == types.AlwaysTruthy
}

// shareExclusions gives each of two joined scopes what the type of an object
// rules out there and an instanceof in the other.
func (a *Analyzer) shareExclusions(dst, src *scope) {
	a.takeExclusions(dst, src)
	a.takeExclusions(src, dst)
}

func (a *Analyzer) takeExclusions(to, from *scope) {
	for _, v := range from.vars {
		if v.path && isExclusionKey(v.name) && to.find(v.name) < 0 && a.rulesOutInstance(to, v.name) {
			to.vars = append(to.vars, v)
		}
	}
}

func (a *Analyzer) rulesOutInstance(s *scope, key string) bool {
	path, class := exclusion(key)
	held, ok := s.get(path)
	return ok && !held.maybe && a.known(held.typ) && a.relation(held.typ, a.arena.Named(class, types.Exact)) == types.AlwaysFalsy
}
