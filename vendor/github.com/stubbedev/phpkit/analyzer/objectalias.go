package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	objectAliasPrefix     = "\\alias\\"
	objectAliasSeparator  = string(rune(token.CharBackslash))
	objectAliasClassLimit = 256
	aliasBuffer           = 8
)

type objectAlias struct {
	side    string
	other   string
	certain bool
}

type aliasedObject struct {
	key     string
	certain bool
}

func appendObjectAliasKey(b []byte, x, y string) []byte {
	if x > y {
		x, y = y, x
	}
	b = append(append(append(b, objectAliasPrefix...), token.TextVariablePrefix...), x...)
	return append(append(append(b, objectAliasSeparator...), token.TextVariablePrefix...), y...)
}

func isObjectAliasKey(name string) bool { return strings.HasPrefix(name, objectAliasPrefix) }

func (e objectAlias) across(side string) (string, bool) {
	switch side {
	case e.side:
		return e.other, true
	case e.other:
		return e.side, true
	}
	return token.TextNone, false
}

func (s *scope) objectAliases(edges []objectAlias) []objectAlias {
	for _, v := range s.vars {
		rest, ok := strings.CutPrefix(v.name, objectAliasPrefix)
		if !ok {
			continue
		}
		x, y, _ := strings.Cut(rest, objectAliasSeparator)
		edges = append(edges, objectAlias{
			side:    strings.TrimPrefix(x, token.TextVariablePrefix),
			other:   strings.TrimPrefix(y, token.TextVariablePrefix),
			certain: !v.maybe,
		})
	}
	return edges
}

func (s *scope) linkObjects(x, y string, certain bool) {
	if x != y {
		var buf [foldBuffer]byte
		s.put(variable{name: s.arena.TextOf(appendObjectAliasKey(buf[:0], x, y)), path: true, maybe: !certain})
	}
}

func splitPropertyPath(key string) (string, string, bool) {
	i := strings.LastIndex(key, pathSeparator)
	if i <= 0 {
		return token.TextNone, token.TextNone, false
	}
	name := key[i+len(pathSeparator):]
	if name == token.TextNone {
		return token.TextNone, token.TextNone, false
	}
	for j := range len(name) {
		if !lexer.IsLabelChar(name[j]) {
			return token.TextNone, token.TextNone, false
		}
	}
	return key[:i], name, true
}

func fetchedFrom(key, object string) (string, bool) {
	if key == object {
		return token.TextNone, true
	}
	for prefix := key; ; {
		outer, _, ok := splitPropertyPath(prefix)
		if !ok {
			return token.TextNone, false
		}
		if outer == object {
			return key[len(object):], true
		}
		prefix = outer
	}
}

func (o aliasedObject) joins(object, names string) bool {
	return len(o.key) == len(object)+len(names) && o.key[:len(object)] == object && o.key[len(object):] == names
}

func aliasClass(buf []aliasedObject, key string, edges []objectAlias) []aliasedObject {
	class := append(buf, aliasedObject{key: key, certain: true})
	for i := 0; i < len(class); i++ {
		member := class[i]
		for prefix := member.key; ; {
			names := member.key[len(prefix):]
			for _, e := range edges {
				other, ok := e.across(prefix)
				if !ok {
					continue
				}
				if slices.ContainsFunc(class, func(c aliasedObject) bool { return c.joins(other, names) }) {
					continue
				}
				if len(class) >= objectAliasClassLimit {
					return class[1:]
				}
				class = append(class, aliasedObject{key: other + names, certain: member.certain && e.certain})
			}
			outer, _, ok := splitPropertyPath(prefix)
			if !ok {
				break
			}
			prefix = outer
		}
	}
	return class[1:]
}

func heldObjects(key string, edges []objectAlias) []string {
	var visitedBuf, queueBuf, memberBuf [aliasBuffer]string
	var classBuf [aliasBuffer]aliasedObject
	visited := append(visitedBuf[:0], key)
	var targets []string
	for queue := append(queueBuf[:0], key); len(queue) > 0; queue = queue[1:] {
		members := append(memberBuf[:0], queue[0])
		for _, m := range aliasClass(classBuf[:0], queue[0], edges) {
			members = append(members, m.key)
			if !slices.Contains(visited, m.key) {
				visited = append(visited, m.key)
				targets = append(targets, m.key)
			}
		}
		for _, e := range edges {
			for _, pair := range [...][2]string{{e.side, e.other}, {e.other, e.side}} {
				side, other := pair[0], pair[1]
				if slices.Contains(visited, other) || !slices.ContainsFunc(members, func(m string) bool { return heldIn(side, m) }) {
					continue
				}
				visited = append(visited, other)
				targets = append(targets, other)
				queue = append(queue, other)
			}
		}
	}
	return targets
}

func heldIn(key, object string) bool {
	names, ok := fetchedFrom(key, object)
	return ok && names != token.TextNone
}

type brokenAlias struct {
	side     string
	survivor aliasedObject
}

func (s *scope) reconnectObjects(edges []objectAlias, changed func(side string) bool) {
	var brokenBuf [aliasBuffer]brokenAlias
	broken := brokenBuf[:0]
	in := scopeCursor{scope: s}
	var keyBuf [foldBuffer]byte
	for _, e := range edges {
		if in.find(packed.Text(appendObjectAliasKey(keyBuf[:0], e.side, e.other))) >= 0 {
			continue
		}
		side, survivor := e.side, e.other
		switch sideChanged, otherChanged := changed(side), changed(survivor); {
		case sideChanged == otherChanged:
			continue
		case otherChanged:
			side, survivor = survivor, side
		}
		broken = append(broken, brokenAlias{side: side, survivor: aliasedObject{key: survivor, certain: e.certain}})
	}
	var classBuf [aliasBuffer]aliasedObject
	for i, b := range broken {
		sameSide := func(other brokenAlias) bool { return other.side == b.side }
		if slices.ContainsFunc(broken[:i], sameSide) {
			continue
		}
		class := aliasClass(classBuf[:0], b.side, edges)
		r := slices.IndexFunc(class, func(m aliasedObject) bool { return !changed(m.key) })
		if r < 0 {
			continue
		}
		representative := class[r]
		for _, other := range broken[i:] {
			if sameSide(other) {
				s.linkObjects(other.survivor.key, representative.key, other.survivor.certain && representative.certain)
			}
		}
	}
}

func replacedBy(keys []string) func(side string) bool {
	return func(side string) bool {
		return slices.ContainsFunc(keys, func(key string) bool { _, ok := fetchedFrom(side, key); return ok })
	}
}

func (s *scope) reconnectReplaced(edges []objectAlias, key string) {
	if len(edges) > 0 {
		s.reconnectObjects(edges, replacedBy([]string{key}))
	}
}

func (s *scope) writeObjectPath(key string, t valued, write func(key string, t valued)) {
	var edgeBuf [aliasBuffer]objectAlias
	edges := s.objectAliases(edgeBuf[:0])
	object, name, property := splitPropertyPath(key)
	if property {
		s.forgetMethodResults(object)
	}
	if len(edges) == 0 {
		write(key, t)
		return
	}
	written := []string{key}
	if property {
		var classBuf [aliasBuffer]aliasedObject
		for _, alias := range aliasClass(classBuf[:0], object, edges) {
			s.forgetMethodResults(alias.key)
			aliased := s.arena.Text(alias.key, pathSeparator, name)
			written = append(written, aliased)
			if held, ok := s.get(aliased); alias.certain && ok && held.path && !held.maybe {
				s.replacePath(aliased, t)
				continue
			}
			s.forgetPath(aliased)
		}
	}
	write(key, t)
	s.reconnectObjects(edges, replacedBy(written))
}

func methodResult(rest string) bool {
	_, tail, ok := splitMember(rest)
	return ok && strings.HasPrefix(tail, token.TextLeftParen)
}

func (s *scope) mutateObject(key string, forgotten func(rest string) bool) {
	var edgeBuf [aliasBuffer]objectAlias
	edges := s.objectAliases(edgeBuf[:0])
	if s.holdsBinding(key, boundByForeach) {
		s.bind(key, boundByWrite)
	}
	forgotten = keepingMethodGuards(forgotten)
	s.forgetPaths(key, forgotten)
	if len(edges) == 0 {
		return
	}
	targets := heldObjects(key, edges)
	for _, target := range targets {
		s.forgetPaths(target, forgotten)
	}
	targets = append(targets, key)
	s.reconnectObjects(edges, func(side string) bool {
		return slices.ContainsFunc(targets, func(t string) bool { return heldIn(side, t) })
	})
}

func keepingMethodGuards(forgotten func(rest string) bool) func(rest string) bool {
	return func(rest string) bool { return !guardsMethodOf(rest) && forgotten(rest) }
}

func (a *Analyzer) linkObjectAlias(target, value ast.Expr, certain bool, s *scope) {
	v, ok := ast.As[ast.Variable](target)
	if !ok {
		return
	}
	name := ast.VariableName(a.src.Text, v)
	held, ok := s.get(name)
	if !ok || a.allOf(held.typ, cannotHoldObject) {
		return
	}
	a.linkAssignedObject(name, value, certain, s)
}

func (a *Analyzer) linkAssignedObject(name string, value ast.Expr, certain bool, s *scope) {
	switch value.Kind() {
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](value)
		then := t.Then()
		if then.IsNil() {
			then = t.Cond()
		}
		a.linkAssignedObject(name, then, false, s)
		a.linkAssignedObject(name, t.Else(), false, s)
		return
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](value); b.Op() == token.Coalesce {
			a.linkAssignedObject(name, b.Left(), false, s)
			a.linkAssignedObject(name, b.Right(), false, s)
			return
		}
	}
	if held, ok := a.objectHolder(value, s); ok && held.root != name {
		s.linkObjects(name, held.key, certain && !held.hooked)
	}
}

type objectHolder struct {
	key    string
	root   string
	hooked bool
}

func (a *Analyzer) objectHolder(e ast.Expr, s *scope) (objectHolder, bool) {
	switch e.Kind() {
	case ast.KindVariable:
		name := ast.VariableName(a.src.Text, ast.Narrow[ast.Variable](e))
		return objectHolder{key: name, root: name}, true
	case ast.KindPropertyFetch:
		p := ast.Narrow[ast.PropertyFetch](e)
		name, ok := codex.MemberName(p.Name(), a.src.Text)
		if !ok || p.Nullsafe() {
			break
		}
		held, ok := a.objectHolder(p.Object(), s)
		if !ok {
			break
		}
		a.quiet++
		holder := a.expr(p.Object(), s)
		a.quiet--
		if a.allProperties(holder, name, func(m codex.Member) bool { return m.Origin() == codex.Declared }) {
			held.key += pathSeparator + name
			held.hooked = held.hooked || !a.allProperties(holder, name, func(m codex.Member) bool { return m.Body()&codex.GetHook == 0 })
			return held, true
		}
	}
	return objectHolder{}, false
}

func (a *Analyzer) allProperties(holder types.Type, name string, holds func(codex.Member) bool) bool {
	return holder.NumAtoms() > 0 && a.allOf(holder, func(atom types.Type) bool {
		if atom.Kind() != types.KindNamed {
			return false
		}
		k, ok := a.classNamed(atom.Class())
		if !ok {
			return false
		}
		look, ok := k.Property(name)
		return ok && holds(look.Member())
	})
}

func cannotHoldObject(t types.Type) bool {
	switch t.Kind() {
	case types.KindNull, types.KindResource, types.KindNever, types.KindVoid, types.KindScalar, types.KindNumeric, types.KindArrayKey:
		return true
	}
	return isScalar(t) || isArray(t) || isIntersection(t) && anyPart(t, cannotHoldObject)
}
