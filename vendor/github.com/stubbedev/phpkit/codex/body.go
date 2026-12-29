package codex

import (
	"iter"
	"slices"
	"strings"
)

// BodyReader is told of each file that it reads what the bodies do of.
type BodyReader interface{ ReadsBodies(of *File) }

// Body is what the body of a member does.
type Body struct{ m Member }

// Body gives what the body does to who then rests on the bodies of the file. What
// Stated gives does not depend on who asks.
func (m Member) Body(by BodyReader) Body {
	by.ReadsBodies(m.f)
	return Body{m}
}

func (b Body) r() *bodyRecord {
	if i := b.m.r().body; i > 0 {
		return &b.m.f.bodies[i-1]
	}
	return &noBody
}

func (b Body) Flags() BodyFlags { return b.m.r().bodyFlags }

// GivesThis tells whether a return in the body names $this.
func (b Body) GivesThis() bool {
	return b.Flags()&(LetsThisOut|HandsThisOut) == LetsThisOut || b.Flags()&(HandsThisOut|WritesAnyProperty) == HandsThisOut|WritesAnyProperty
}

func (b Body) Writes() iter.Seq[string] { return b.names(b.r().writes) }

func (b Body) Replaces() iter.Seq[string] { return b.names(b.r().replaces) }

func (b Body) Calls() iter.Seq[string] { return b.names(b.r().calls) }

// CallsOwn tells whether the body names a method that it calls on its object.
func (b Body) CallsOwn() bool { return b.r().calls.count > 0 }

// OnlyReadsAlone tells whether the body only reads and calls no method of its object.
func (b Body) OnlyReadsAlone() bool {
	return b.Flags()&OnlyReads != 0 && b.r().calls.count == 0 && b.r().parentCalls.count == 0
}

func (b Body) LambdaWrites() iter.Seq[string] { return b.names(b.r().lambdaWrites) }

func (b Body) LambdaCalls() iter.Seq[string] { return b.names(b.r().lambdaCalls) }

func (b Body) ParentCalls() iter.Seq[string] { return b.names(b.r().parentCalls) }

func (b Body) Lends() iter.Seq[string] { return b.names(b.r().lent) }

func (b Body) LendsProperties() bool { return b.r().lent.count > 0 || b.Flags()&LendsToCalls != 0 }

func (b Body) ReturnedChain() iter.Seq[string] { return b.names(b.r().chained) }

func (b Body) CallsAnywhere() iter.Seq[string] { return b.names(b.r().calls, b.r().lambdaCalls) }

func (b Body) CallsItself() bool {
	r := b.r()
	for called := range b.names(r.calls, r.lambdaCalls, r.parentCalls) {
		if strings.EqualFold(called, b.m.Name()) {
			return true
		}
	}
	return false
}

func (b Body) WritesAnywhere() iter.Seq[string] { return b.names(b.r().writes, b.r().lambdaWrites) }

func (b Body) names(lists ...list) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, l := range lists {
			for _, name := range cut(b.m.f.bodyNames(), l) {
				if !yield(b.m.f.str(text(name))) {
					return
				}
			}
		}
	}
}

func (b Body) sameNames(other Body, x, y list) bool {
	return slices.EqualFunc(cut(b.m.f.bodyNames(), x), cut(other.m.f.bodyNames(), y), func(x, y bodyName) bool {
		return b.m.f.str(text(x)) == other.m.f.str(text(y))
	})
}

// DoesAs tells whether two bodies do the same as far as Body tells anything of them: what
// File.BodiesDoAs tells of all in a file. It holds between any two members, of one file or of
// two versions of it, and says nothing of what they declare.
func (b Body) DoesAs(other Body) bool {
	x, y := b.r(), other.r()
	return b.Flags() == other.Flags() && b.sameNames(other, x.writes, y.writes) && x.replaces.count == y.replaces.count && b.sameNames(other, x.calls, y.calls) &&
		b.sameNames(other, x.lambdaWrites, y.lambdaWrites) && b.sameNames(other, x.lambdaCalls, y.lambdaCalls) && b.sameNames(other, x.parentCalls, y.parentCalls) &&
		b.sameNames(other, x.lent, y.lent) && b.sameNames(other, x.chained, y.chained) &&
		slices.EqualFunc(b.handed(), other.handed(), func(x, y handedRecord) bool {
			alike := b.m.f.str(x.target) == other.m.f.str(y.target)
			x.target, y.target = text{}, text{}
			return alike && x == y
		})
}

// BodiesDoAs tells whether the bodies of two scans that declare the same do the same,
// as far as Member.Body and Codebase.Included tell.
func (f *File) BodiesDoAs(other *File) bool {
	alike := func(members []memberRecord, from memberList) bool {
		for i := range uint32(len(members)) {
			if !(Body{Member{f: f, i: i, from: from}}).DoesAs(Body{Member{f: other, i: i, from: from}}) {
				return false
			}
		}
		return true
	}
	return alike(f.members, classMembers) && alike(f.functions, fileFunctions) && f.scopeDoesAs(other)
}
