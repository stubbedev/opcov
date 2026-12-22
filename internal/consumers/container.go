package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

type consumerNeed struct{ consumer, needs string }

type container struct {
	h          *index.Hierarchy
	bound      map[string][]containerBinding
	handled    map[string][]containerBinding
	contextual map[consumerNeed][]containerBinding
	extenders  map[string][]extending
	altered    map[string]string
	tagged     map[string][]string
	untagged   bool
	roots      map[string]Classes
	shared     map[string]bool
	unnamed    Classes
	opaque     bool
}

type resolution struct {
	classes []string
	unique  bool
	listed  bool
}

func (r resolution) or(other resolution) resolution {
	return resolution{classes: sortedSet(slices.Concat(r.classes, other.classes)), listed: r.listed || other.listed}
}

type registeredProviders struct {
	h       *index.Hierarchy
	classes []scripts.Provider
}

type execution uint8

const (
	executed execution = iota
	mayExecute
	unregistered
)

func (r registeredProviders) execution(class string) execution {
	if class == "" || !r.h.Is(class, scripts.ServiceProvider) {
		return executed
	}
	found := unregistered
	for _, p := range r.classes {
		if !r.h.Is(p.Class, class) {
			continue
		}
		if p.Registered == scripts.Always {
			return executed
		}
		found = mayExecute
	}
	return found
}

func (r registeredProviders) runs(class string) bool {
	return slices.ContainsFunc(r.classes, func(p scripts.Provider) bool { return r.h.Is(p.Class, class) || r.h.UsesTrait(p.Class, class) })
}

func (b containerBinding) under(e execution) containerBinding {
	b.conditional = b.conditional || e == mayExecute
	return b
}

func newContainer(providers registeredProviders, all []bindings) *container {
	c := &container{
		h: providers.h, bound: map[string][]containerBinding{}, handled: map[string][]containerBinding{}, contextual: map[consumerNeed][]containerBinding{}, extenders: map[string][]extending{},
		altered: map[string]string{}, tagged: map[string][]string{}, roots: map[string]Classes{}, shared: map[string]bool{},
	}
	annotated := map[string][]containerBinding{}
	for _, w := range all {
		c.opaque, c.untagged = c.opaque || w.opaque, c.untagged || w.untagged
		for _, b := range w.unnamed {
			c.unnamed = c.unnamed.and(b.concrete)
		}
		c.adds(c.bound, w.bound, providers)
		c.adds(c.handled, w.handled, providers)
		for _, b := range w.bound {
			c.shared[c.key(b.abstract)] = c.shared[c.key(b.abstract)] || b.shared
		}
		for _, b := range w.annotated {
			annotated[c.key(b.abstract)] = append(annotated[c.key(b.abstract)], b)
		}
		for _, b := range w.contextual {
			at, bound := consumerNeed{consumer: c.key(b.consumer), needs: c.key(b.abstract)}, b.containerBinding
			run := providers.execution(b.owner)
			if run == unregistered {
				bound.product = product{}
			}
			c.contextual[at] = append(c.contextual[at], bound.under(run))
		}
		for _, e := range w.extenders {
			at, run := c.key(e.abstract), providers.execution(e.owner)
			if run == unregistered {
				c.altered[at] = e.abstract
				continue
			}
			e.conditional = e.conditional || run == mayExecute
			c.extenders[at] = append(c.extenders[at], e)
		}
		for _, t := range w.tagged {
			if providers.execution(t.owner) == unregistered {
				t.abstract = ""
			}
			c.tagged[t.tag] = append(c.tagged[t.tag], t.abstract)
		}
		for _, abstract := range w.altered {
			c.altered[c.key(abstract)] = abstract
		}
		for _, class := range w.shared {
			c.shared[c.key(class)] = true
		}
	}
	for at, bound := range annotated {
		if len(c.bound[at]) == 0 {
			c.bound[at] = bound
		}
	}
	c.rebound()
	return c
}

func (c *container) adds(to map[string][]containerBinding, bound []containerBinding, providers registeredProviders) {
	for _, b := range bound {
		at, run := c.key(b.abstract), providers.execution(b.owner)
		if run == unregistered {
			c.altered[at] = b.abstract
			continue
		}
		to[at] = append(to[at], b.under(run))
	}
}

func (c *container) rebound() {
	for _, abstract := range c.altered {
		c.rootsAt(abstract)
	}
	for at, bound := range c.bound {
		if len(bound) > 1 || len(c.extenders[at]) > 0 {
			c.rootsAt(bound[0].abstract)
		}
	}
	for at, extenders := range c.extenders {
		if len(c.bound[at]) == 0 {
			c.rootsAt(extenders[0].abstract)
		}
	}
}

func (c *container) rootsAt(abstract string) {
	root, ok := c.h.Bound(abstract)
	if !ok {
		return
	}
	reached := unknownClasses()
	if resolved, ok := c.resolved(abstract, nil); ok {
		reached = knownClasses(resolved.classes...)
	}
	at := c.key(root)
	c.roots[at] = c.roots[at].and(reached)
}

func (c *container) facadeRoots(facades Classes) Classes {
	roots := facades.facadeRoots(c.h)
	for _, root := range roots.Known {
		roots = roots.and(c.roots[c.key(root)])
		for _, concrete := range c.unnamed.Known {
			if c.related(concrete, root) {
				roots = roots.and(knownClasses(concrete))
			}
		}
	}
	return roots
}

func (c *container) related(concrete, root string) bool {
	if c.h.Is(concrete, root) {
		return true
	}
	k, ok := c.h.Class(root)
	if !ok {
		return false
	}
	for ancestor := range k.Ancestors() {
		if c.h.Is(concrete, ancestor.Name()) {
			return true
		}
	}
	return false
}

func (c *container) spelled(name string) (string, bool) {
	k, ok := c.h.Class(name)
	return strings.TrimPrefix(name, token.TextNamespaceSeparator), ok && (strings.Contains(name, token.TextNamespaceSeparator) || k.Name() == name)
}

func (c *container) key(name string) string {
	if class, ok := c.spelled(name); ok {
		return token.TextNamespaceSeparator + strings.ToLower(c.h.Canonical(class))
	}
	return name
}

func (c *container) alters(key string) bool {
	_, altered := c.altered[key]
	return altered
}

func (c *container) decides(abstract string) bool {
	at := c.key(abstract)
	return len(c.bound[at]) > 0 || len(c.extenders[at]) > 0 || c.alters(at)
}

func (c *container) binds(consumer, needs string) bool {
	return len(c.contextual[consumerNeed{consumer: c.key(consumer), needs: c.key(needs)}]) > 0 || c.decides(needs)
}

func (c *container) itself(abstract string) (resolution, bool) {
	if class, ok := c.spelled(abstract); ok {
		return resolution{classes: []string{c.h.Canonical(class)}, unique: true}, true
	}
	class, ok := c.h.Bound(abstract)
	return resolution{classes: []string{class}, unique: true}, ok
}

func (c *container) resolved(abstract string, through []string) (resolution, bool) {
	at := c.key(abstract)
	_, named := c.spelled(abstract)
	if c.alters(at) || c.opaque && named || slices.Contains(through, at) {
		return resolution{}, false
	}
	built, ok := c.built(abstract, through)
	if !ok {
		return resolution{}, false
	}
	return c.extended(built, c.extenders[at], append(through, at))
}

func (c *container) built(abstract string, through []string) (resolution, bool) {
	at := c.key(abstract)
	if bound := c.bound[at]; len(bound) > 0 {
		return c.alternatives(abstract, bound, append(slices.Clone(through), at))
	}
	return c.itself(abstract)
}

func (c *container) alternatives(abstract string, bound []containerBinding, through []string) (resolution, bool) {
	var found resolution
	for i, b := range bound {
		produced, ok := c.produces(abstract, b.product, through)
		if !ok {
			return resolution{}, false
		}
		if i == 0 {
			found = resolution{classes: produced.classes, unique: produced.unique && !b.conditional, listed: produced.listed}
			continue
		}
		found = found.or(produced)
	}
	return found, true
}

func (c *container) produces(abstract string, p product, through []string) (resolution, bool) {
	switch {
	case p.tag != "":
		classes, ok := c.taggedWith(p.tag)
		return resolution{classes: classes, unique: true, listed: true}, ok
	case p.class == "":
		return resolution{}, false
	case p.built:
		return resolution{classes: []string{c.h.Canonical(p.class)}, unique: true}, c.h.Exists(p.class)
	case c.key(p.class) == c.key(abstract):
		return c.itself(abstract)
	}
	return c.made(p.class, through)
}

func (c *container) extended(built resolution, extenders []extending, through []string) (resolution, bool) {
	for _, e := range extenders {
		var returned resolution
		if e.input {
			returned = built
		}
		for _, p := range e.returned {
			produced, ok := c.produces(e.abstract, p, through)
			if !ok {
				return resolution{}, false
			}
			returned = returned.or(produced)
		}
		if e.conditional {
			built = built.or(returned)
			continue
		}
		built = resolution{classes: returned.classes, unique: built.unique, listed: returned.listed}
	}
	return built, true
}

func (c *container) made(abstract string, through []string) (resolution, bool) {
	resolved, ok := c.resolved(abstract, through)
	class, named := c.spelled(abstract)
	if !named || ok && resolved.unique && c.within(resolved.classes, class) {
		return resolved, ok
	}
	return resolution{classes: []string{c.h.Canonical(class)}, unique: true}, true
}

func (c *container) within(classes []string, declared string) bool {
	return !slices.ContainsFunc(classes, func(class string) bool { return !c.h.Is(class, declared) })
}

func (c *container) extenderInput(abstract string) (resolution, bool) {
	built, ok := c.built(abstract, nil)
	found := built
	extenders := c.extenders[c.key(abstract)]
	for i := 0; ok && i+1 < len(extenders); i++ {
		if built, ok = c.extended(built, extenders[i:i+1], []string{c.key(abstract)}); ok {
			found = found.or(built)
		}
	}
	return found, ok
}

func (c *container) taggedWith(tag string) ([]string, bool) {
	abstracts := c.tagged[tag]
	if c.untagged || len(abstracts) == 0 {
		return nil, false
	}
	var found []string
	for _, abstract := range abstracts {
		if abstract == "" {
			return nil, false
		}
		made, ok := c.made(abstract, nil)
		if !ok {
			return nil, false
		}
		found = append(found, made.classes...)
	}
	return sortedSet(found), true
}

func (c *container) handles(attribute string) (found resolution, handled, ok bool) {
	at := c.key(attribute)
	if c.alters(at) {
		return resolution{}, true, false
	}
	if len(c.handled[at]) == 0 {
		return resolution{}, false, false
	}
	found, ok = c.alternatives(attribute, c.handled[at], nil)
	return found, true, ok
}

func (c *container) received(consumer, needs string) (resolution, bool) {
	given := c.contextual[consumerNeed{consumer: c.key(consumer), needs: c.key(needs)}]
	at := c.key(needs)
	if len(given) == 0 {
		found, ok := c.resolved(needs, nil)
		return found, ok && found.unique && len(c.bound[at]) > 0
	}
	if c.opaque || c.alters(at) {
		return resolution{}, false
	}
	found, ok := c.alternatives(needs, given, []string{at})
	if !ok {
		return resolution{}, false
	}
	if c.fallsBack(needs) && !slices.ContainsFunc(given, func(b containerBinding) bool { return !b.conditional }) {
		base, ok := c.built(needs, nil)
		if !ok {
			return resolution{}, false
		}
		found = found.or(base)
	}
	return c.extended(found, c.extenders[at], []string{at})
}

func (c *container) fallsBack(needs string) bool {
	return len(c.bound[c.key(needs)]) > 0 || c.h.Instantiable(needs)
}

func (c *container) builds(class string) bool {
	return !c.opaque && !c.decides(class) && c.h.Instantiable(class) && c.h.Declares(class)
}

func (c *container) shares(class string) bool { return c.shared[c.key(class)] }
