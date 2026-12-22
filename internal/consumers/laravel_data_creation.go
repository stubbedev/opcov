package consumers

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

type payloadFit uint8

const (
	neverFits payloadFit = iota
	mayFit
	surelyFits
)

func (p payloadFit) decision() decision {
	switch p {
	case surelyFits:
		return decided(target.Typed)
	case mayFit:
		return decided(target.ByName)
	}
	return decision{}
}

func (p payloadFit) refused() payloadFit { return surelyFits - p }

type payload []types.Type

type payloads struct {
	given []payload
	open  bool
}

func payloadOf(t types.Type) payload {
	arena := types.NewArena()
	atoms := slices.Collect(arena.Import(t).Atoms())
	arena.Freeze()
	return atoms
}

var requestPayload = payloadOf(types.NewArena().Class(laravelRequest))

func (c *collector) payload(e ast.Expr) payload {
	t := c.typeOf(e.ID())
	if t.IsNil() || !c.h.Exists(dataContract) {
		return nil
	}
	return payloadOf(t)
}

func (p payload) items() payload {
	var items payload
	for _, atom := range p {
		items = append(items, flattenedAtoms(atom)...)
	}
	return items
}

func (f *framework) accepts(parameter types.Type, given payload) payloadFit {
	if parameter.IsNil() {
		return surelyFits
	}
	if len(given) == 0 {
		return mayFit
	}
	check := f.checkers.Get().(*types.Checker)
	defer f.checkers.Put(check)
	least, most := surelyFits, neverFits
	for _, atom := range given {
		accepted := acceptsAtom(check, parameter, atom)
		least, most = min(least, accepted), max(most, accepted)
	}
	if least == most {
		return least
	}
	return mayFit
}

func acceptsAtom(check *types.Checker, parameter, atom types.Type) payloadFit {
	switch {
	case atom.Kind() == types.KindMixed || atom.Kind() == types.KindTemplate:
		return mayFit
	case check.Contains(parameter, atom):
		return surelyFits
	case anyAtom(parameter, func(narrower types.Type) bool { return check.Contains(atom, narrower) }):
		return mayFit
	}
	return neverFits
}

func dataContextual(native types.Type) bool {
	class, ok := soleClass(native)
	return ok && strings.EqualFold(class, dataCreationContext)
}

func (f *framework) takes(creator codex.Lookup, p payloads) payloadFit {
	dst := types.NewArena()
	accepted := surelyFits
	if p.open {
		accepted = mayFit
	}
	at := 0
	for param := range creator.Params() {
		native := param.Native()
		if dataContextual(native) {
			continue
		}
		switch {
		case at < len(p.given):
			accepted = min(accepted, f.accepts(creator.InClass(dst, native), p.given[at]))
		case p.open:
		case param.Flags()&(symbols.Optional|symbols.Variadic) != symbols.Optional:
			return neverFits
		}
		at++
	}
	if len(p.given) > at {
		return neverFits
	}
	return accepted
}

func generationsTo(h *index.Hierarchy, class, declaring string) int {
	generations := 0
	for k, ok := h.Class(class); ok; k, ok = h.Class(k.Decl().Parent()) {
		if strings.EqualFold(k.Name(), declaring) || h.UsesTrait(k.Name(), declaring) {
			break
		}
		generations++
	}
	return generations
}

func (f *framework) dataCreators(class, prefix string) []codex.Lookup {
	k, ok := f.h.Class(class)
	if !ok {
		return nil
	}
	var found []codex.Lookup
	for look := range k.Members() {
		if look.Member().Kind() == symbols.Method && dataMagical(look, prefix) {
			found = append(found, look)
		}
	}
	slices.SortFunc(found, func(a, b codex.Lookup) int {
		return cmp.Or(
			cmp.Compare(generationsTo(f.h, class, a.Declaring().Name()), generationsTo(f.h, class, b.Declaring().Name())),
			cmp.Compare(a.Member().Span().Start, b.Member().Span().Start),
			cmp.Compare(a.Name(), b.Name()),
		)
	})
	return found
}

type dataSelection struct {
	creator  string
	accepted payloadFit
}

func (f *framework) selectedCreators(class, prefix string, p payloads) []dataSelection {
	var selected []dataSelection
	for _, creator := range f.dataCreators(class, prefix) {
		accepted := f.takes(creator, p)
		if accepted == neverFits {
			continue
		}
		selected = append(selected, dataSelection{creator: creator.Name(), accepted: accepted})
		if accepted == surelyFits {
			break
		}
	}
	return selected
}

func selectionOf(selected []dataSelection, method string) payloadFit {
	for _, s := range selected {
		if strings.EqualFold(s.creator, method) {
			return s.accepted
		}
	}
	return neverFits
}

func (f *framework) givesRequest(p payloads) payloadFit {
	given := neverFits
	if p.open {
		given = mayFit
	}
	for _, each := range p.given {
		given = max(given, f.accepts(requestPayload[0], each))
	}
	return given
}

type dataValidating uint8

const (
	validatesRequests dataValidating = iota
	validatesAlways
)

type dataCreation struct {
	payloads   payloads
	validation dataValidating
}

func (d decision) and(other decision) decision {
	return decision{resolution: d.resolution.Max(other.resolution), reached: d.reached && other.reached}
}

func pipedBy(magic, request payloadFit) decision {
	switch {
	case magic == surelyFits:
		return request.decision()
	case magic == mayFit && request != surelyFits:
		return decided(target.ByName)
	}
	return decided(target.Typed)
}

func (c dataCreation) enters(f *framework, u dataUse, class string) decision {
	if u.stage == dataResolved {
		return decided(target.Typed)
	}
	selected := f.selectedCreators(class, methodDataFrom, c.payloads)
	magic := neverFits
	for _, s := range selected {
		magic = max(magic, s.accepted)
	}
	request := f.givesRequest(c.payloads)
	switch u.stage {
	case dataMagic:
		return selectionOf(selected, u.method).decision()
	case dataPiped:
		return pipedBy(magic, request)
	case dataConstructed:
		return magic.refused().decision()
	case dataAuthorized:
		return pipedBy(magic, request).and(request.decision())
	case dataValidated:
		if c.validation == validatesAlways {
			return pipedBy(magic, request)
		}
		return pipedBy(magic, request).and(max(request, mayFit).decision())
	}
	return decision{}
}

type dataCollection struct {
	items payload
	into  bool
}

func (c dataCollection) enters(f *framework, u dataUse, class string) decision {
	if u.stage != dataCollecting {
		return dataCreation{payloads: payloads{given: []payload{c.items.items()}}}.enters(f, u, class)
	}
	accepted := selectionOf(f.selectedCreators(class, methodDataCollect, payloads{given: []payload{c.items}}), u.method)
	if c.into {
		accepted = min(accepted, mayFit)
	}
	return accepted.decision()
}
