package analyzer

import (
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// countChange tells what a write to an item does to the count of its array.
type countChange uint8

const (
	countMayGrow countChange = iota
	countStays
	countMayShrink
)

type dimWrite struct {
	container string
	array     types.Type
	key       types.Type
	value     valued
	count     countChange
}

// keptItems are the items of a container that a write to others of them leaves
// as they are.
type keptItems struct {
	container string
	written   []string
}

func (k *keptItems) keeps(path string) bool {
	if x, y, ok := aliasSides(path); ok {
		return k.keepsBeside(x, y) || k.keepsBeside(y, x)
	}
	return k.keepsItem(path)
}

// keepsBeside tells whether an alias stays of an item that is kept.
func (k *keptItems) keepsBeside(item, other string) bool {
	return k.keepsItem(item) && (k.keepsItem(other) || !readsThrough(other, k.container))
}

func (k *keptItems) keepsItem(path string) bool {
	offset, ok := itemOffset(path, k.container)
	return ok && !slices.Contains(k.written, offset)
}

func (s *scope) keeps(path string) bool {
	return slices.ContainsFunc(s.kept, func(k keptItems) bool { return k.keeps(path) })
}

func (a *Analyzer) rewriteOffset(w dimWrite, s *scope, write func()) {
	if a.provesIndexes() && w.count != countMayShrink && !w.array.IsNil() && a.allOf(w.array, isArray) {
		margins := a.marginsLeft(w, s)
		defer s.vars.putAll(margins)
	}
	mark := len(a.textBuf)
	defer func() { a.textBuf = a.textBuf[:mark] }()
	if !w.key.IsNil() && !a.anyOf(w.array, isObject) && (literalKey(w.key) || a.allOf(w.array, isArray)) && a.writtenOffsets(w.key) {
		s.kept = append(s.kept, keptItems{container: w.container, written: a.textBuf[mark:]})
		defer func() { s.kept = s.kept[:len(s.kept)-1] }()
		write()
		return
	}
	set := a.itemsStillSet(w, s)
	write()
	s.vars.putAll(set)
}

// itemsStillSet gives the items of an array, held under other variables, as they are after
// a write under a key that may be any of theirs: what they were, or what is written.
func (a *Analyzer) itemsStillSet(w dimWrite, s *scope) []variable {
	if w.key.IsNil() || w.value.typ.IsNil() || isUnknown(w.value.typ) || a.infersAsPsalm() || !a.allOf(w.array, isArray) {
		return nil
	}
	var set []variable
	s.vars.readBy(w.container, nil, func(_ int, v *variable) {
		key, ok := variableOffset(v.name, w.container)
		if !ok || !v.path || v.maybe || v.partly || v.excluded || v.untracked || v.bound != boundByWrite || v.typ.IsNil() || key == w.container || a.aliased(key) {
			return
		}
		set = append(set, variable{name: v.name, valued: v.with(w.value, a.join), path: true})
	})
	return set
}

// variableOffset gives the variable under which a path has an item of a container.
func variableOffset(path, container string) (string, bool) {
	rest, ok := strings.CutPrefix(path, container)
	if !ok {
		return token.TextNone, false
	}
	rest, ok = strings.CutPrefix(rest, dimOpen+token.TextVariablePrefix)
	if !ok {
		return token.TextNone, false
	}
	name, ok := strings.CutSuffix(rest, dimClose)
	for i := range len(name) {
		ok = ok && lexer.IsLabelChar(name[i])
	}
	return name, ok && name != token.TextNone
}

func (a *Analyzer) writtenOffsets(key types.Type) bool {
	for atom := range key.Atoms() {
		written, ok := literalText(atom)
		if !ok {
			return false
		}
		a.textBuf = append(a.textBuf, written)
	}
	return true
}

// itemOffset gives the offset of a path that is one item of a container.
func itemOffset(path, container string) (string, bool) {
	rest, ok := strings.CutPrefix(path, container)
	if !ok {
		return token.TextNone, false
	}
	rest, ok = strings.CutPrefix(rest, dimOpen)
	if !ok {
		return token.TextNone, false
	}
	operand, rest, ok := strings.Cut(rest, dimClose)
	if !ok || rest != token.TextNone {
		return token.TextNone, false
	}
	return plainOffset(operand)
}

func plainOffset(operand string) (string, bool) {
	if operand != token.TextNone && (token.IsDigit(operand[0]) || strings.IndexByte(printfSigns, operand[0]) >= 0) {
		if n, err := strconv.ParseInt(operand, decimalBase, 64); err == nil {
			return operand, strconv.FormatInt(n, decimalBase) == operand
		}
	}
	if len(operand) < len(quotes) || operand[0] != operand[len(operand)-1] || !strings.ContainsRune(quotes, rune(operand[0])) {
		return token.TextNone, false
	}
	text := operand[1 : len(operand)-1]
	return text, !strings.ContainsAny(text, interpolating)
}
