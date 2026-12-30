package codex

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
)

// kinship tells how a class is built on another one.
type kinship uint8

const (
	extending kinship = 1 << iota
	implementing
	using
	standingFor

	subtyping = extending | implementing
)

// kin is a class or trait that is built on another one, or a name that stands for it. It
// adapts when it may give what it uses another name, and is itself a trait or not.
type kin struct {
	above, below ask
	as           kinship
	adapts       bool
	trait        bool
}

func compareKin(x, y kin) int {
	flags := func(k kin) (n int) {
		n = int(k.as)
		if k.adapts {
			n |= int(standingFor) << 1
		}
		if k.trait {
			n |= int(standingFor) << 2
		}
		return n
	}
	return cmp.Or(cmp.Compare(x.above, y.above), cmp.Compare(x.below, y.below), cmp.Compare(flags(x), flags(y)))
}

// lineage tells of all classes on which others they are built, sorted by those. It is made
// when a declaration first changes, and holds until a change of which class is built on what.
type lineage []kin

// kin adds how the classes of the file are built on others.
func (f *File) kin(held []kin) []kin {
	if f == nil {
		return held
	}
	for class := range f.Classes() {
		k := kin{below: ofClass.about(class.Name()), adapts: class.NumAdaptations() > 0, trait: class.Kind() == symbols.Trait}
		for name, as := range class.builtOn {
			k.above, k.as = ofClass.about(lexer.TrimLeadingSeparator(name)), as
			held = append(held, k)
		}
	}
	return held
}

func (c *declarations) lineageOf() lineage {
	if c.lineage != nil {
		return c.lineage
	}
	held := c.builtins.kin(nil)
	for _, s := range c.files {
		held = s.file.kin(held)
		if len(s.aliases) == 0 {
			continue
		}
		if table, ok := c.index.Table(s.path); ok {
			for alias := range table.Aliases() {
				held = append(held, kin{above: ofClass.about(lexer.TrimLeadingSeparator(alias.Original())), below: ofClass.about(lexer.TrimLeadingSeparator(alias.Name())), as: standingFor})
			}
		}
	}
	slices.SortFunc(held, compareKin)
	c.lineage = slices.Clip(slices.Compact(held))
	return c.lineage
}

// under gives those that are built on a class.
func (l lineage) under(class ask) []kin {
	first, _ := slices.BinarySearchFunc(l, class, func(k kin, of ask) int { return cmp.Compare(k.above, of) })
	end := first
	for end < len(l) && l[end].above == class {
		end++
	}
	return l[first:end]
}

// over adds to the classes all that they are built on in one of the ways, or stand for.
func (l lineage) over(classes map[ask]struct{}, as kinship) {
	for grown := true; grown; {
		grown = false
		for _, k := range l {
			if k.as&(as|standingFor) == 0 {
				continue
			}
			if _, below := classes[k.below]; !below {
				continue
			}
			if _, known := classes[k.above]; !known {
				classes[k.above], grown = struct{}{}, true
			}
		}
	}
}

// relate lets go of the lineage when the classes of a file come to be built on others, and
// has what is kept of all files tell of the new one.
func (c *declarations) relate(was, is *File) {
	if c.lineage != nil && !slices.Equal(was.kin(nil), is.kin(nil)) {
		c.lineage = nil
	}
	c.declared.replace(was, is)
}
