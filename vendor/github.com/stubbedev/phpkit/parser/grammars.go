package parser

import (
	"errors"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

// GrammarRange is the versions of PHP of which a source may be, narrowed by what it was seen to
// need.
type GrammarRange struct {
	oldest      token.Version
	belowLatest token.Version
	chosen      token.Version
	hasChosen   bool
}

func AnyGrammar() GrammarRange {
	return GrammarRange{}
}

func OnlyGrammar(version token.Version) GrammarRange {
	return GrammarsBetween(version, version)
}

func GrammarsBetween(a, b token.Version) GrammarRange {
	return GrammarRange{oldest: min(a, b), belowLatest: token.Latest - max(a, b)}
}

func (r GrammarRange) Oldest() token.Version {
	return r.oldest
}

func (r GrammarRange) Newest() token.Version {
	return token.Latest - r.belowLatest
}

func (r GrammarRange) Admits(version token.Version) bool {
	return r.oldest <= version && version <= r.Newest()
}

func (r GrammarRange) After(chosen token.Version) GrammarRange {
	if !r.Admits(chosen) {
		return GrammarRange{oldest: r.oldest, belowLatest: r.belowLatest}
	}
	r.chosen, r.hasChosen = chosen, true
	return r
}

func (r GrammarRange) String() string {
	if r.oldest == r.Newest() {
		return r.oldest.String()
	}
	return r.oldest.String() + grammarRangeSeparator + r.Newest().String()
}

func (r GrammarRange) Parse(src string) (*ast.File, error) {
	if r.hasChosen {
		return r.keepChosen(src)
	}
	newest, err := Parse(src, r.Newest())
	if err != nil || newest.Clean() {
		return newest, err
	}
	for version := r.Newest(); version > r.oldest; {
		version--
		tree, err := Parse(src, version)
		if err != nil {
			return nil, errors.Join(err, newest.Close())
		}
		if tree.Clean() {
			return keep(tree, newest)
		}
		if err := tree.Close(); err != nil {
			return nil, errors.Join(err, newest.Close())
		}
	}
	return newest, nil
}

func (r GrammarRange) keepChosen(src string) (*ast.File, error) {
	tree, err := Parse(src, r.chosen)
	if err != nil || tree.Clean() || r.chosen == r.Newest() {
		return tree, err
	}
	newest, err := Parse(src, r.Newest())
	if err != nil {
		return nil, errors.Join(err, tree.Close())
	}
	if newest.Clean() {
		return keep(newest, tree)
	}
	return keep(tree, newest)
}

func keep(tree, discarded *ast.File) (*ast.File, error) {
	if err := discarded.Close(); err != nil {
		return nil, errors.Join(err, tree.Close())
	}
	return tree, nil
}
