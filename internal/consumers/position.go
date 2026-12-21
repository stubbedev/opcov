package consumers

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const interfaceTraversable = "Traversable"

type position interface {
	accepts() (target.Resolution, bool)
	natives() ([]types.Type, bool)
}

type argumentPosition struct {
	cb      *codex.Codebase
	dst     *types.Arena
	callees func() ([]codex.Member, bool)
	slot    slot
}

func (p argumentPosition) accepts() (target.Resolution, bool) {
	members, open := p.callees()
	acceptances := make([]acceptance, 0, len(members))
	for _, member := range members {
		if a, ok := argumentAcceptance(p.cb, p.dst, member, p.slot); ok {
			acceptances = append(acceptances, a)
		}
	}
	return certainty(acceptances, open)
}

func (p argumentPosition) natives() ([]types.Type, bool) {
	members, open := p.callees()
	natives := make([]types.Type, 0, len(members))
	for _, member := range members {
		param, ok := p.slot.param(member)
		if !ok {
			continue
		}
		if member.Origin() == codex.PseudoMethod {
			natives = append(natives, present(param.Type())...)
			continue
		}
		natives = append(natives, present(param.Native())...)
	}
	return natives, open
}

type propertyPosition struct {
	h        *index.Hierarchy
	dst      *types.Arena
	owners   Classes
	property string
}

func (p propertyPosition) accepts() (target.Resolution, bool) {
	acceptances := make([]acceptance, 0, len(p.owners.Known))
	for _, class := range p.owners.Known {
		lookup, ok := p.h.Lookup(target.Property, class, p.property)
		if !ok {
			acceptances = append(acceptances, acceptsUnknown)
			continue
		}
		acceptances = append(acceptances, declaredAcceptance(p.h.Codebase(), p.dst, lookup.Type(p.dst)))
	}
	return certainty(acceptances, p.owners.Open)
}

func (p propertyPosition) natives() ([]types.Type, bool) {
	natives := make([]types.Type, 0, len(p.owners.Known))
	for _, class := range p.owners.Known {
		if lookup, ok := p.h.Lookup(target.Property, class, p.property); ok {
			natives = append(natives, present(lookup.Member().Native())...)
		}
	}
	return natives, p.owners.Open
}

type returnPosition struct{ body body }

func (p returnPosition) accepts() (target.Resolution, bool) { return p.body.returns().certain() }
func (p returnPosition) natives() ([]types.Type, bool)      { return p.body.nativeReturn() }

type defaultPosition struct {
	body body
	name string
}

func (p defaultPosition) accepts() (target.Resolution, bool) {
	return p.body.parameter(p.name).certain()
}
func (defaultPosition) natives() ([]types.Type, bool) { return nil, false }

type invokedPosition struct{}

func (invokedPosition) accepts() (target.Resolution, bool) { return target.Typed, true }
func (invokedPosition) natives() ([]types.Type, bool)      { return nil, false }

func (c *collector) coerce(value ast.Expr, p position) {
	if c.source.Scan.StrictTypes() || !holdsObject(value) || !mayBeObject(value) {
		return
	}
	receivers := c.types(value.ID())
	if len(receivers.Known) == 0 && !receivers.Open {
		return
	}
	natives, open := p.natives()
	textual := slices.DeleteFunc(natives, func(native types.Type) bool { return !anyAtom(native, isString) })
	if len(textual) == 0 && !open {
		return
	}
	coerced := slices.DeleteFunc(slices.Clone(receivers.Known), func(class string) bool {
		return !open && !slices.ContainsFunc(textual, func(native types.Type) bool { return !c.passesAsObject(native, class) })
	})
	floor := target.Typed
	if len(textual) == 0 {
		floor = target.ByName
	}
	c.calledFloored(value.Node(), token.TextToString, receivers.with(coerced), floor)
}

func isString(atom types.Type) bool { return atom.Kind() == types.KindString }

func (c *collector) passesAsObject(native types.Type, class string) bool {
	return anyAtom(native, func(atom types.Type) bool {
		switch atom.Kind() {
		case types.KindMixed, types.KindObject:
			return true
		case types.KindNamed:
			return c.h.Is(class, atom.Class())
		case types.KindCallable:
			_, invokable := c.h.Lookup(target.Method, class, token.TextInvoke)
			return invokable
		case types.KindIterable:
			return c.h.Is(class, interfaceTraversable)
		}
		return false
	})
}
