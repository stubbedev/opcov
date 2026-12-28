package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const msgDuplicateKey = "the array has more than one item with key %s"

func (a *Analyzer) duplicateKeys(entries []types.Type, spans []ast.Span) {
	if len(spans) < 2 || !a.reportable(Issue{Code: DuplicateArrayKey, Span: spans[0]}) {
		return
	}
	seen := a.keysSeen
	if len(spans) > arrayCountLimit {
		seen = a.manyKeysSeen
	}
	clear(seen)
	for i, at := range spans {
		key := entries[i*arrayEntry+entryKey]
		if at == (ast.Span{}) || !a.allOf(key, literalKey) {
			continue
		}
		repeated := a.allOf(key, func(atom types.Type) bool { _, repeats := seen[atom]; return repeats })
		if repeated {
			for atom := range key.Atoms() {
				a.breach(DuplicateArrayKey, seen[atom], msgDuplicateKey, atom.Describe())
			}
		} else if key.NumAtoms() == 1 {
			seen[key] = at
		}
	}
}

func (a *Analyzer) repeatsKeyText(items ast.Nodes[ast.ArrayItem]) bool {
	if !a.enabled.has(DuplicateArrayKey) {
		return false
	}
	texts := a.textBuf[:0]
	for _, item := range items.All() {
		if !item.IsNil() && !item.Key().IsNil() {
			texts = append(texts, item.Key().Span().Text(a.src.Text))
		}
	}
	slices.Sort(texts)
	unique := len(slices.Compact(texts))
	a.textBuf = texts[:0]
	return unique < len(texts)
}
