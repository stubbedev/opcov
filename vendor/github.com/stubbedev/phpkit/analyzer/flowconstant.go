package analyzer

import (
	"math"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	constantKey     = "\\const\\"
	defineArguments = 2
)

func isConstantKey(key string) bool { return strings.HasPrefix(key, constantKey) }

func (a *Analyzer) constantDefined(name string, value types.Type, s *scope) {
	k, found := a.cb.Constant(name)
	if !found || value.IsNil() || types.Equal(a.constantType(k), value) {
		return
	}
	s.put(variable{name: string(appendConstantKey(nil, name, true)), valued: certain(value), path: true})
	a.holdsConstants = true
}

func (a *Analyzer) defineCalled(fn codex.Member, args []argument, s *scope) {
	if len(args) < defineArguments || !strings.EqualFold(fn.Name(), token.TextDefine) {
		return
	}
	if name, ok := args[0].typ.StringValue(); ok {
		a.constantDefined(lexer.TrimLeadingSeparator(name), args[1].typ, s)
	}
}

func appendConstantKey(dst []byte, name string, qualified bool) []byte {
	dst = append(dst, constantKey...)
	if qualified {
		dst = append(dst, guardMark)
	}
	return append(dst, name...)
}

func (a *Analyzer) fullyQualified(c ast.ConstFetch) bool {
	return c.Name().Span().Text(a.src.Text)[0] == token.CharBackslash
}

func (a *Analyzer) heldConstant(name string, declared types.Type, qualified bool, s *scope) types.Type {
	if !a.holdsConstants {
		return declared
	}
	var buf [foldBuffer]byte
	if t, ok := a.constantAt(appendConstantKey(buf[:0], name, true), s); ok && !types.Equal(t, declared) {
		return t
	}
	if qualified {
		return declared
	}
	if t, ok := a.constantAt(appendConstantKey(buf[:0], name, false), s); ok {
		return t
	}
	return declared
}

func (a *Analyzer) constantAt(key []byte, s *scope) (types.Type, bool) {
	if i := s.findKey(key); i >= 0 {
		return s.vars[i].typ, true
	}
	for _, k := range a.constants {
		if k.variable == string(key) {
			return k.typ, true
		}
	}
	return types.Type{}, false
}

func (a *Analyzer) inheritConstants(s *scope) (outer int) {
	outer = len(a.constants)
	if !a.holdsConstants {
		return outer
	}
	for _, v := range s.vars {
		if isConstantKey(v.name) {
			a.constants = append(a.constants, written{variable: v.name, valued: v.valued})
		}
	}
	return outer
}

func (a *Analyzer) constantPath(c ast.ConstFetch) (string, bool) {
	if _, keyword := codex.KeywordConstant(a.arena, c.Name().Span().Text(a.src.Text)); keyword {
		return token.TextNone, false
	}
	k, _, found := a.constantNamed(c.Name())
	if !found {
		return token.TextNone, false
	}
	if !a.holdsConstants {
		if t := a.constantType(k); isUnknown(t) || fixedScalar(t) {
			return token.TextNone, false
		}
		a.holdsConstants = true
	}
	var buf [foldBuffer]byte
	return a.arena.TextOf(appendConstantKey(buf[:0], k.Name(), a.fullyQualified(c))), true
}

func (a *Analyzer) supports(v token.Version, s *scope) bool {
	oldest, newest := a.versionRange(s)
	if a.features&FeatureCheckWholeVersionRange != 0 {
		return newest >= v.ID()
	}
	return oldest >= v.ID()
}

func (a *Analyzer) outsideAnalysedVersion(s *scope) bool {
	if !a.infersFromValidParts() {
		return false
	}
	oldest, newest := a.versionRange(s)
	version := a.cb.Version().ID()
	return newest < version || version < oldest
}

func (a *Analyzer) versionRange(s *scope) (oldest, newest int64) {
	version := a.cb.Version().ID()
	declared, _ := codex.PredefinedConstant(a.arena, codex.ConstantPHPVersionID)
	bounds, limited := intBounds(a.heldConstant(codex.ConstantPHPVersionID, declared, false, s))
	since := limited && bounds.HasMin && bounds.Min > codex.MinAnalyzableVersionID
	switch {
	case since && bounds.HasMax:
		return bounds.Min, bounds.Max
	case since:
		return bounds.Min, math.MaxInt64
	case limited && bounds.HasMax:
		return min(version, bounds.Max), bounds.Max
	}
	return version, version
}
