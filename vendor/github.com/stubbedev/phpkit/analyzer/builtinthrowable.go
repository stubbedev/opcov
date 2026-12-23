package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	methodGetCode     = "getCode"
	classPDOException = "PDOException"
)

var looselyCoded = [...]string{token.TextThrowable, token.TextException, token.TextRuntimeException}

type throwableReturning struct{}

func (throwableReturning) Callees() []Callee {
	return []Callee{{Class: token.TextThrowable, Name: methodGetCode}}
}

func (throwableReturning) ReturnType(c Call) (types.Type, bool) {
	ar := c.Arena
	codes := make([]types.Type, 0, c.Receiver.NumAtoms())
	for atom := range c.Receiver.Atoms() {
		if atom.Kind() != types.KindNamed {
			return types.Type{}, false
		}
		k, ok := c.from.classNamed(atom.Class())
		if !ok {
			return types.Type{}, false
		}
		codes = append(codes, errorCode(ar, k))
	}
	return ar.Union(codes...), true
}

func errorCode(ar *types.Arena, k codex.Class) types.Type {
	if m, ok := k.Decl().DeclaredMethod(methodGetCode); ok && m.Origin() == codex.PseudoMethod {
		return ar.Import(m.DocType())
	}
	if k.Extends(classPDOException) || isLooselyCoded(k.Name()) {
		return ar.Benevolent(ar.Int(), ar.String(0))
	}
	return ar.Int()
}

func isLooselyCoded(name string) bool {
	return slices.ContainsFunc(looselyCoded[:], func(loose string) bool { return strings.EqualFold(name, loose) })
}
