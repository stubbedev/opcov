package consumers

import (
	"slices"

	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	usingClass  = "\x00using"
	usingParent = "\x00parent"
)

type Dispatch uint8

const (
	Late Dispatch = iota
	Exact
)

type Classes struct {
	Known []string
	Open  bool
}

func unknownClasses() Classes { return Classes{Open: true} }

func knownClasses(classes ...string) Classes { return Classes{Known: sortedSet(classes)} }

func sortedSet(items []string) []string {
	if isSortedSet(items) {
		return slices.Clip(items)
	}
	sorted := slices.Clone(items)
	slices.Sort(sorted)
	return slices.Compact(sorted)
}

func isSortedSet(items []string) bool {
	for i := 1; i < len(items); i++ {
		if items[i-1] >= items[i] {
			return false
		}
	}
	return true
}

func (c Classes) one() (string, bool) {
	if c.Open || len(c.Known) != 1 {
		return "", false
	}
	return c.Known[0], true
}

func (c Classes) with(classes []string) Classes {
	return Classes{Known: sortedSet(classes), Open: c.Open}
}

func (c Classes) and(others Classes) Classes {
	open := c.Open || others.Open
	if len(others.Known) == 0 {
		return Classes{Known: sortedSet(c.Known), Open: open}
	}
	return Classes{Known: sortedSet(slices.Concat(c.Known, others.Known)), Open: open}
}

func (c Classes) resolving(reaches func(class string) (target.Resolution, bool)) (target.Resolution, bool) {
	best, found := target.Resolution(0), false
	for _, class := range c.Known {
		if resolution, ok := reaches(class); ok && (!found || resolution < best) {
			best, found = resolution, true
		}
	}
	if found {
		return best, true
	}
	if c.Open {
		return target.Unresolved(target.UnknownReceiver), true
	}
	return 0, false
}

func (c Classes) matching(reaches func(class string) bool) (target.Resolution, bool) {
	return c.resolving(func(class string) (target.Resolution, bool) { return target.Typed, reaches(class) })
}

func (c Classes) facadeRoots(h *index.Hierarchy) Classes {
	var roots []string
	for _, class := range c.Known {
		if root, ok := h.FacadeRoot(class); ok {
			roots = append(roots, root)
		}
	}
	return knownClasses(roots...)
}

func (c Classes) withFacadeRoots(h *index.Hierarchy) Classes {
	return c.and(c.facadeRoots(h))
}

func (c Classes) hasPlaceholder() bool {
	return slices.Contains(c.Known, usingClass) || slices.Contains(c.Known, usingParent)
}

func (c Classes) forCopy(user, parent string) Classes {
	if !c.hasPlaceholder() {
		return c
	}
	substituted := make([]string, 0, len(c.Known))
	for _, class := range c.Known {
		switch class {
		case usingClass:
			substituted = append(substituted, user)
		case usingParent:
			if parent == "" {
				return unknownClasses()
			}
			substituted = append(substituted, parent)
		default:
			substituted = append(substituted, class)
		}
	}
	return c.with(substituted)
}

type reading uint8

const (
	readObjects reading = iota
	readClassNames
)

type collected struct {
	classes []string
	unknown bool
}

func (c *collected) atom(t types.Type, this string, r reading) {
	switch t.Kind() {
	case types.KindNamed:
		if t.Late() != types.Exact && this != "" {
			c.classes = append(c.classes, this)
			return
		}
		c.classes = append(c.classes, t.Class())
	case types.KindEnumCase:
		c.classes = append(c.classes, t.Class())
	case types.KindIntersection:
		for part := range t.Elems() {
			c.atom(part, this, r)
		}
	case types.KindTemplate:
		c.atom(t.Bound(), this, r)
	case types.KindUnion:
		for part := range t.Atoms() {
			c.atom(part, this, r)
		}
	case types.KindClassStringLit:
		if r == readClassNames {
			c.classes = append(c.classes, t.Class())
		}
	case types.KindClassString:
		if r == readClassNames {
			c.classString(t, this)
		}
	case types.KindStringLit:
		if r == readClassNames {
			c.classes = append(c.classes, t.Literal())
		}
	case types.KindString, types.KindScalar, types.KindArrayKey:
		if r == readClassNames {
			c.unknown = true
		}
	case types.KindObjectShape, types.KindNull, types.KindVoid, types.KindNever, types.KindBool, types.KindTrue,
		types.KindFalse, types.KindInt, types.KindIntLit, types.KindFloat, types.KindFloatLit, types.KindNumeric,
		types.KindArray, types.KindList, types.KindShape, types.KindResource:
	default:
		c.unknown = true
	}
}

func (c *collected) classString(t types.Type, this string) {
	of := t.Of()
	if of.IsNil() {
		c.unknown = true
		return
	}
	c.atom(of, this, readObjects)
}

func classesOf(t types.Type, this string, r reading) Classes {
	if t.IsNil() {
		return unknownClasses()
	}
	var found collected
	found.atom(t, this, r)
	return Classes{Known: sortedSet(found.classes), Open: found.unknown}
}
