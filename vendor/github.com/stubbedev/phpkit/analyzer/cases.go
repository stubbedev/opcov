package analyzer

import (
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type closedClasses struct {
	cb    *codex.Codebase
	parts []types.Type
}

func (e *closedClasses) Cases(dst *types.Arena, enum string) (types.Type, bool) {
	k, ok := e.cb.Class(enum)
	if !ok || k.Decl().Kind() != symbols.Enum {
		return types.Type{}, false
	}
	e.parts = e.parts[:0]
	for l := range k.Members() {
		if l.Member().Kind() == symbols.Case {
			e.parts = append(e.parts, dst.EnumCase(k.Name(), l.Name()))
		}
	}
	if len(e.parts) == 0 {
		return types.Type{}, false
	}
	return dst.Union(e.parts...), true
}

// nativelySealed lists the interfaces that PHP lets no class implement but these and what
// extends them. Only an enum has the last two, and it cannot declare their methods.
var nativelySealed = map[string][]string{
	token.TextDateTimeInterface: {token.TextDateTimeImmutable, token.TextDateTime},
	token.TextThrowable:         {token.TextError, token.TextException},
	token.TextUnitEnum:          nil,
	token.TextBackedEnum:        nil,
}

func (e *closedClasses) Permitted(dst *types.Arena, sealed string) (types.Type, bool) {
	k, ok := e.cb.Class(sealed)
	if !ok {
		return types.Type{}, false
	}
	e.parts = e.parts[:0]
	for _, class := range nativelySealed[k.Name()] {
		e.parts = append(e.parts, dst.Named(class, types.Exact))
	}
	for h := range k.Decl().Inherits() {
		if h.Kind() == codex.InheritSealed {
			e.parts = append(e.parts, dst.Named(h.Name(), types.Exact))
		}
	}
	if len(e.parts) == 0 {
		return types.Type{}, false
	}
	return dst.Union(e.parts...), true
}
