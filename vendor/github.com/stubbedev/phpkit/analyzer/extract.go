package analyzer

import (
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// extractMode is what extract() does with a key that is the name of a variable already.
type extractMode int64

const (
	extractOverwrite extractMode = iota
	extractSkip
	extractPrefixSame
	extractPrefixAll
	extractPrefixInvalid
	extractPrefixIfExists
	extractIfExists
	numExtractModes
)

const (
	extractReferences = 1 << 8
	extractFlagsArg   = 1
	extractPrefixArg  = 2
	extractFlags      = "flags"
	extractPrefix     = "prefix"
	prefixSeparator   = "_"
)

// extraction is how a call of extract() names variables.
type extraction struct {
	mode   extractMode
	refers bool
	prefix string
}

type extractedVariable struct {
	name     string
	key      types.Type
	typ      types.Type
	shapes   int
	possible bool
}

// extract lets a call write the variables that it names by what it is given.
func (a *Analyzer) extract(c ast.Call, mark int, s *scope) {
	args := c.Args().Args()
	x, known := a.extraction(c, mark)
	if !known || args.Len() == 0 || args.At(0).Unpack() {
		a.anyMayBeWritten(a.anyWritten(), everyName, s)
		s.extract()
		return
	}
	arrays, ok := a.evaluatedType(args.At(0).Value(), mark)
	if !ok || arrays.IsNil() || !a.allOf(arrays, isArray) {
		a.extractUnnamed(x, a.anyWritten().typ, s)
		return
	}
	var extracted []extractedVariable
	var unnamed types.Type
	atLeastUnnamed := func(key, value types.Type) {
		if x.names(a, key) {
			unnamed = a.arena.Union(a.orMixed(value), orNever(unnamed, a.arena))
		}
	}
	for atom := range arrays.Atoms() {
		if atom.Kind() != types.KindShape {
			atLeastUnnamed(a.keyValue(atom))
			continue
		}
		for item := range atom.Elems() {
			if name, ok := x.key(item.Key()); ok {
				extracted = a.extractItem(extracted, x, name, item, s)
			} else {
				atLeastUnnamed(item.Key(), item.Value())
			}
		}
		if atom.Unsealed() {
			atLeastUnnamed(atom.Key(), atom.Value())
		}
	}
	if !unnamed.IsNil() {
		a.extractUnnamed(x, unnamed, s)
	}
	for _, v := range extracted {
		if v.possible || v.shapes < arrays.NumAtoms() {
			a.assignPossibly(v.name, documented(v.typ), s)
			continue
		}
		s.set(v.name, documented(v.typ))
		if x.refers {
			a.referToItem(v.name, args.At(0).Value(), v.key, s)
		}
	}
}

func orNever(t types.Type, arena *types.Arena) types.Type {
	if t.IsNil() {
		return arena.Never()
	}
	return t
}

// extraction gives how a call names variables, unless its flags or its prefix are not known.
func (a *Analyzer) extraction(c ast.Call, mark int) (extraction, bool) {
	args := c.Args().Args()
	given := func(at int, name string) (types.Type, bool) {
		for i, arg := range args.All() {
			if arg.Unpack() {
				return types.Type{}, true
			}
			if arg.Name().IsNil() && i == at || !arg.Name().IsNil() && arg.Name().Span().Text(a.src.Text) == name {
				t, _ := a.evaluatedType(arg.Value(), mark)
				return t, true
			}
		}
		return types.Type{}, false
	}
	x := extraction{}
	if flags, ok := given(extractFlagsArg, extractFlags); ok {
		if flags.IsNil() || flags.Kind() != types.KindIntLit {
			return x, false
		}
		x.mode, x.refers = extractMode(flags.IntValue()&^extractReferences), flags.IntValue()&extractReferences != 0
	}
	if prefix, ok := given(extractPrefixArg, extractPrefix); ok {
		if prefix.IsNil() || prefix.Kind() != types.KindStringLit {
			return x, false
		}
		x.prefix = prefix.Literal() + prefixSeparator
	}
	return x, x.mode >= extractOverwrite && x.mode < numExtractModes
}

// key gives a literal key as the text that names a variable, of a number only where a
// prefix makes a name of it.
func (x extraction) key(key types.Type) (string, bool) {
	if key.Kind() == types.KindIntLit {
		return strconv.FormatInt(key.IntValue(), decimalBase), true
	}
	return key.StringValue()
}

func (x extraction) prefixesNumbers() bool {
	return x.mode == extractPrefixAll || x.mode == extractPrefixInvalid
}

// names tells whether keys of a type may name variables.
func (x extraction) names(a *Analyzer, key types.Type) bool {
	return key.IsNil() || x.prefixesNumbers() || a.anyOf(key, func(atom types.Type) bool { return !isInt(atom) })
}

// extractItem adds the variables that an item is written to: under its own name, or with
// the prefix, by whether there is a variable of its name.
func (a *Analyzer) extractItem(extracted []extractedVariable, x extraction, name string, item types.Type, s *scope) []extractedVariable {
	held := maybePresent
	if lexer.IsLabel(name) {
		held = a.presenceOf(name, s)
	}
	own, prefixed := x.writes(name, held)
	for _, w := range [...]struct {
		name string
		presence
	}{{name, own}, {x.prefix + name, prefixed}} {
		if w.presence == absent || !lexer.IsLabel(w.name) || w.name == token.TextThis {
			continue
		}
		i := slices.IndexFunc(extracted, func(v extractedVariable) bool { return v.name == w.name })
		if i < 0 {
			i = len(extracted)
			extracted = append(extracted, extractedVariable{name: w.name, key: item.Key(), typ: item.Value()})
		} else {
			extracted[i].typ = a.arena.Union(extracted[i].typ, item.Value())
		}
		extracted[i].shapes++
		extracted[i].possible = extracted[i].possible || item.Optional() || w.presence == maybePresent
	}
	return extracted
}

// writes tells whether a key is written to the variable of its name, and whether to that of
// the name with the prefix.
func (x extraction) writes(name string, held presence) (own, prefixed presence) {
	valid := lexer.IsLabel(name) && name != token.TextThis
	switch x.mode {
	case extractSkip:
		return held.opposite(), absent
	case extractIfExists:
		return held, absent
	case extractPrefixSame:
		return held.opposite(), held
	case extractPrefixIfExists:
		return absent, held
	case extractPrefixAll:
		return absent, present
	case extractPrefixInvalid:
		if !valid {
			return absent, present
		}
	}
	return present, absent
}

func (p presence) opposite() presence {
	switch p {
	case present:
		return absent
	case absent:
		return present
	}
	return p
}

// extractUnnamed lets a call write a value to the variables that keys which are not known
// may name.
func (a *Analyzer) extractUnnamed(x extraction, value types.Type, s *scope) {
	prefixed := func(name string) bool { return x.prefix != token.TextNone && strings.HasPrefix(name, x.prefix) }
	reached := everyName
	switch x.mode {
	case extractPrefixAll, extractPrefixIfExists:
		reached = prefixed
	case extractSkip, extractPrefixSame:
		reached = func(name string) bool { return x.mode == extractPrefixSame && prefixed(name) || !s.surelyHolds(name) }
	}
	a.anyMayBeWritten(documented(value), reached, s)
	if x.mode != extractIfExists {
		s.extract()
	}
}

func (a *Analyzer) assignPossibly(name string, t valued, s *scope) {
	prior, defined := s.get(name)
	if defined {
		t = prior.with(t, a.either)
	}
	s.set(name, t)
	if !defined || prior.maybe {
		s.possibly(name)
	}
}
