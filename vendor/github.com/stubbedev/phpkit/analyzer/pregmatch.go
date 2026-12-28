package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/pcre"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionPregMatch    = "preg_match"
	functionPregMatchAll = "preg_match_all"
	functionPregCallback = "preg_replace_callback"
	pregPatternOrder     = 1
	pregSetOrder         = 2
	pregOffsetCapture    = 256
	pregUnmatchedAsNull  = 512
	pregMatchFlags       = pregPatternOrder | pregSetOrder | pregOffsetCapture | pregUnmatchedAsNull
	pregPatternArg       = 0
	pregSubjectArg       = 1
	pregMatchesArg       = 2
	pregFlagsArg         = 3
	pregCallbackArg      = 1
	pregCallbackFlagsArg = 5
	unmatchedOffset      = -1
)

type matchOutcome uint8

const (
	maybeMatched matchOutcome = iota
	matched
	unmatched
)

type regexMatch struct {
	flags   int64
	outcome matchOutcome
	all     bool
}

func (m regexMatch) unmatchedAsNull() bool { return m.flags&pregUnmatchedAsNull != 0 }
func (m regexMatch) setOrder() bool        { return m.flags&pregSetOrder != 0 }
func (m regexMatch) offsets() bool         { return m.flags&pregOffsetCapture != 0 }

type regexMatching struct{}

func (regexMatching) Callees() []Callee {
	return []Callee{{Name: functionPregMatch}, {Name: functionPregMatchAll}}
}

func (r regexMatching) ParameterOut(c Call, arg int) (types.Type, bool) {
	out := c.args[arg]
	c, ok := c.inParameterOrder()
	if !ok || c.position(out) != pregMatchesArg {
		return types.Type{}, false
	}
	if c.Callee.Name == functionPregMatchAll {
		return c.matches(true, maybeMatched)
	}
	t, ok := c.matches(false, matched)
	if !ok {
		return types.Type{}, false
	}
	return c.Arena.Union(c.Arena.Shape(types.ShapeSpec{}), t), true
}

func (r regexMatching) Specify(c Call, when codex.AssertKind) []Narrowing {
	var outcome matchOutcome
	switch when {
	case codex.AssertsIfTrue:
		outcome = matched
	case codex.AssertsIfFalse:
		outcome = unmatched
	default:
		return nil
	}
	ordered, ok := c.inParameterOrder()
	if !ok {
		return nil
	}
	var narrowed []Narrowing
	narrow := func(param int, t types.Type) {
		if at := c.position(ordered.args[param]); at >= 0 {
			narrowed = append(narrowed, Narrowing{Arg: at, Type: t})
		}
	}
	if subject, ok := ordered.matchedSubject(outcome); ok {
		narrow(pregSubjectArg, subject)
	}
	if t, ok := ordered.matches(c.Callee.Name == functionPregMatchAll, outcome); ok && len(ordered.Args) > pregMatchesArg {
		narrow(pregMatchesArg, t)
	}
	return narrowed
}

// matchedSubject is what holds of a string that contains a match: it is as
// little empty or falsy as the shortest match.
func (c Call) matchedSubject(outcome matchOutcome) (types.Type, bool) {
	if outcome != matched || len(c.Args) <= pregSubjectArg || !c.from.allOf(c.Args[pregSubjectArg], isString) {
		return types.Type{}, false
	}
	pattern := c.Args[pregPatternArg]
	flags := types.NonEmpty | types.NonFalsy
	for atom := range pattern.Atoms() {
		if atom.Kind() != types.KindStringLit {
			return types.Type{}, false
		}
		p, ok := c.from.regex(atom.Literal())
		if !ok {
			return types.Type{}, false
		}
		flags &= containedFlags(p.Subject)
	}
	return c.Arena.String(flags), flags != 0
}

func containedFlags(match pcre.Text) types.StringFlags {
	var flags types.StringFlags
	if match.NonEmpty {
		flags |= types.NonEmpty
	}
	if match.NonFalsy {
		flags |= types.NonFalsy
	}
	return flags
}

func (c Call) matches(all bool, outcome matchOutcome) (types.Type, bool) {
	if outcome == unmatched {
		if all {
			return types.Type{}, false
		}
		return c.Arena.Shape(types.ShapeSpec{}), true
	}
	pattern, ok := c.arg(pregPatternArg)
	if !ok {
		return types.Type{}, false
	}
	return c.matchedBy(pattern, regexMatch{outcome: outcome, all: all}, pregFlagsArg)
}

type matchReplacing struct{}

func (matchReplacing) Callees() []Callee { return []Callee{{Name: functionPregCallback}} }

func (matchReplacing) ParameterType(c Call, param int) (types.Type, bool) {
	c, ok := c.inParameterOrder()
	if !ok || param != pregCallbackArg || c.from.infersFromValidParts() || len(c.Args) > pregCallbackArg && !isClosureOrUnknown(c.Args[pregCallbackArg]) {
		return types.Type{}, false
	}
	pattern, ok := c.arg(pregPatternArg)
	if !ok {
		return types.Type{}, false
	}
	matches, ok := c.matchedBy(pattern, regexMatch{outcome: matched}, pregCallbackFlagsArg)
	if !ok {
		return types.Type{}, false
	}
	params := []types.Type{c.Arena.Param(types.ParamSpec{Type: matches})}
	return c.Arena.Callable(types.CallableSpec{Signature: true, Params: params, Return: c.Arena.String(0)}), true
}

func isClosureOrUnknown(t types.Type) bool { return isUnknown(t) || t.Kind() == types.KindCallable }

func (c Call) matchedBy(pattern types.Type, m regexMatch, flagsArg int) (types.Type, bool) {
	if len(c.Args) > flagsArg {
		flags, ok := c.intArg(flagsArg)
		if !ok || flags&^pregMatchFlags != 0 {
			return types.Type{}, false
		}
		m.flags = flags
	}
	var buf [4]types.Type
	parts := buf[:0]
	for atom := range pattern.Atoms() {
		if atom.Kind() != types.KindStringLit || len(parts) == len(buf) {
			return types.Type{}, false
		}
		t, ok := c.from.matchShape(atom.Literal(), m)
		if !ok {
			return types.Type{}, false
		}
		parts = append(parts, t)
	}
	return c.Arena.Union(parts...), true
}

const patternsLimit = 256

func (a *Analyzer) regex(pattern string) (*pcre.Pattern, bool) {
	if p, ok := a.patterns[pattern]; ok {
		return p, p != nil
	}
	if len(a.patterns) >= patternsLimit {
		clear(a.patterns)
	}
	pattern = strings.Clone(pattern)
	p, err := pcre.Parse(pattern)
	if err != nil {
		p = nil
	}
	a.patterns[pattern] = p
	return p, p != nil
}

type matchedShape struct {
	pattern string
	match   regexMatch
}

func (a *Analyzer) matchShape(pattern string, m regexMatch) (types.Type, bool) {
	key := matchedShape{pattern, m}
	if t, ok := a.matchShapes[key]; ok {
		return t, !t.IsNil()
	}
	p, ok := a.regex(pattern)
	if !ok {
		return types.Type{}, false
	}
	t, _ := m.shape(a.arena, p)
	a.matchShapes[key] = t
	return t, !t.IsNil()
}

func (m regexMatch) shape(ar *types.Arena, p *pcre.Pattern) (types.Type, bool) {
	subject := ar.String(0)
	if m.outcome == matched {
		subject = textType(ar, []pcre.Text{p.Subject})
	}
	trailing := p.TrailingOptionals()
	optionalTop, hasOptionalTop := p.OnlyOptionalTopLevelGroup()
	alternation, hasAlternation := p.OnlyTopLevelAlternation()
	if p.DuplicateNames() {
		return types.Type{}, false
	}
	if p.ResetsCounter() && (m.all || hasOptionalTop || !hasAlternation || m.unmatchedAsNull()) {
		return types.Type{}, false
	}
	switch {
	case !m.all && m.outcome == matched && hasOptionalTop:
		combined := m.build(ar, p.WithRequired(optionalTop), subject, trailing)
		if m.unmatchedAsNull() {
			return combined, true
		}
		return ar.Union(m.subjectOnly(ar, subject), combined), true
	case !m.all && !hasOptionalTop && hasAlternation:
		return m.alternatives(ar, p, alternation, subject, trailing), true
	}
	return m.build(ar, p, subject, trailing), true
}

func (m regexMatch) alternatives(ar *types.Arena, p *pcre.Pattern, alternation int, subject types.Type, trailing int) types.Type {
	alt := p.Alternation(alternation)
	var parts []types.Type
	optionalAlternation := false
	for branch := range alt.Branches {
		ids := alt.Branch(branch)
		if len(ids) == 0 {
			continue
		}
		combo := p
		before := true
		var removed []int
		for i := range p.Groups {
			switch {
			case slices.Contains(ids, i):
				optionalAlternation = p.InOptionalAlternation(i)
				combo = combo.WithBranchMatched(i)
				before = false
			case before && !p.Groups[i].ResetsCounter():
				combo = combo.WithUnmatched(i, unmatchedText(m.flags))
			case p.Groups[i].Alternation() == alternation && !m.unmatchedAsNull():
				removed = append(removed, i)
			}
		}
		parts = append(parts, m.buildWithout(ar, combo, subject, trailing, removed))
	}
	if !m.unmatchedAsNull() && (alt.Branches != alt.Combinations() || optionalAlternation) {
		parts = append(parts, m.subjectOnly(ar, subject))
	}
	return ar.Union(parts...)
}

func unmatchedText(flags int64) pcre.Text {
	if flags&pregUnmatchedAsNull != 0 {
		return pcre.Text{Null: true}
	}
	return pcre.Text{Constant: true, Literals: []string{emptyLiteral}}
}

const emptyLiteral = ""

func (m regexMatch) subjectOnly(ar *types.Arena, subject types.Type) types.Type {
	item := ar.ShapeItem(ar.IntLit(0), m.subjectValue(ar, subject), false)
	return ar.Shape(types.ShapeSpec{Items: []types.Type{item}, List: true})
}

func (m regexMatch) build(ar *types.Arena, p *pcre.Pattern, subject types.Type, trailing int) types.Type {
	return m.buildWithout(ar, p, subject, trailing, nil)
}

func (m regexMatch) buildWithout(ar *types.Arena, p *pcre.Pattern, subject types.Type, trailing int, removed []int) types.Type {
	items := append(make([]types.Type, 0, 1+len(p.Groups)), ar.ShapeItem(ar.IntLit(0), m.subjectValue(ar, subject), !m.all && m.outcome != matched))
	list := true
	count := len(p.Groups) - len(removed)
	position := 0
	for i := range p.Groups {
		if slices.Contains(removed, i) {
			continue
		}
		g := p.Groups[i]
		trailingOptional := position >= count-trailing
		last := position == count-1
		value := m.groupValue(ar, p, i, trailingOptional, last)
		optional := m.groupOptional(p, i, trailingOptional)
		if g.Name != emptyLiteral {
			list = false
			items = append(items, ar.ShapeItem(ar.StringLit(g.Name), value, optional))
		}
		position++
		items = append(items, ar.ShapeItem(ar.IntLit(int64(position)), value, optional))
	}
	shape := ar.Shape(types.ShapeSpec{Items: items, List: list})
	if m.all && m.setOrder() {
		return ar.List(shape, m.size())
	}
	return shape
}

func (m regexMatch) size() types.Size {
	if m.outcome == matched {
		return types.NonEmptySize
	}
	return types.MaybeEmpty
}

func (m regexMatch) subjectValue(ar *types.Arena, subject types.Type) types.Type {
	if !m.all {
		return withoutNull(ar, m.value(ar, subject))
	}
	value := withoutNull(ar, m.value(ar, ar.String(0)))
	if m.setOrder() {
		return value
	}
	return ar.List(value, m.size())
}

func (m regexMatch) groupOptional(p *pcre.Pattern, g int, trailingOptional bool) bool {
	if m.all {
		return trailingOptional && !m.unmatchedAsNull() && m.setOrder()
	}
	switch {
	case m.outcome != matched:
		return true
	case !trailingOptional, m.unmatchedAsNull():
		return false
	}
	return p.Optional(g)
}

func (m regexMatch) groupValue(ar *types.Arena, p *pcre.Pattern, g int, trailingOptional, last bool) types.Type {
	text := textType(ar, p.Groups[g].Texts)
	optional := p.Optional(g)
	if m.all {
		var value types.Type
		if optional && !m.unmatchedAsNull() && (!m.setOrder() || !last) {
			value = withoutNull(ar, m.value(ar, ar.Union(text, ar.StringLit(emptyLiteral))))
		} else {
			value = m.value(ar, text)
		}
		if !trailingOptional && m.unmatchedAsNull() && !optional {
			value = withoutNull(ar, value)
		}
		if !m.setOrder() {
			return ar.List(value, m.size())
		}
		return value
	}
	var value types.Type
	if !last && !m.unmatchedAsNull() && optional {
		value = m.value(ar, ar.Union(text, textType(ar, []pcre.Text{unmatchedText(m.flags)})))
	} else {
		value = m.value(ar, text)
	}
	if m.outcome == matched && !trailingOptional && m.unmatchedAsNull() && !optional {
		value = withoutNull(ar, value)
	}
	return value
}

func (m regexMatch) value(ar *types.Arena, base types.Type) types.Type {
	value := base
	if m.unmatchedAsNull() {
		value = ar.Union(value, ar.Null())
	}
	if !m.offsets() {
		return value
	}
	offset := ar.IntRange(types.Range{Min: unmatchedOffset, HasMin: true})
	items := []types.Type{ar.ShapeItem(ar.IntLit(0), value, false), ar.ShapeItem(ar.IntLit(1), offset, false)}
	return ar.Shape(types.ShapeSpec{Items: items, List: true})
}

func withoutNull(ar *types.Arena, t types.Type) types.Type {
	return ar.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() == types.KindNull {
			return ar.Never(), true
		}
		return types.Type{}, false
	})
}

func textType(ar *types.Arena, texts []pcre.Text) types.Type {
	parts := make([]types.Type, 0, len(texts))
	for _, t := range texts {
		switch {
		case t.Null:
			parts = append(parts, ar.Null())
		case t.Constant:
			for _, l := range t.Literals {
				parts = append(parts, ar.StringLit(l))
			}
		default:
			var flags types.StringFlags
			if t.NonEmpty {
				flags |= types.NonEmpty
			}
			if t.NonFalsy {
				flags |= types.NonFalsy
			}
			if t.Numeric {
				flags |= types.Numeric
			}
			parts = append(parts, ar.String(flags))
		}
	}
	return ar.Union(parts...)
}
