package extension

import (
	"iter"

	"github.com/stubbedev/phpkit/codex"
)

func Declarations(k codex.Class) iter.Seq[codex.ClassLike] {
	return func(yield func(codex.ClassLike) bool) {
		if !yield(k.Decl()) {
			return
		}
		for a := range k.Ancestors() {
			if a.Name() != k.Name() && !yield(a) {
				return
			}
		}
	}
}

func Generic(k codex.Class) bool {
	for range k.Decl().Templates() {
		return true
	}
	return false
}
