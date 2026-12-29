package analyzer

import (
	"iter"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

func (f function) memberStart() ast.Span {
	start := f.member.Span().Start
	return ast.Span{Start: start, End: start}
}

func (a *Analyzer) openMember() bool {
	return a.fn.inClass && a.fn.member.Visibility() != symbols.Private && a.fn.member.Flags()&symbols.Final == 0 && !a.finalClass(a.fn.class) && !anonymousClass(a.fn.class)
}

func (a *Analyzer) closedMember() bool {
	if a.fn.member == (codex.Member{}) || a.fn.trait != (codex.Class{}) || a.openMember() {
		return false
	}
	return !a.redeclares()
}

func (a *Analyzer) redeclares() bool {
	if !a.fn.inClass {
		return false
	}
	for ancestor := range a.fn.class.Ancestors() {
		if _, _, ok := a.ancestorMethod(ancestor, a.fn.member.Name()); ok {
			return true
		}
	}
	return false
}

func constantScalar(t types.Type) bool {
	return caseLiteral(t) && t.Kind() != types.KindShape && t.Kind() != types.KindEnumCase
}

func (a *Analyzer) unusedAtoms(declared, used types.Type) iter.Seq[types.Type] {
	return func(yield func(types.Type) bool) {
		if !declared.IsUnion() || a.allOf(declared, constantScalar) && a.allOf(used, constantScalar) || a.indefinite(used) {
			return
		}
		for atom := range declared.Atoms() {
			if isTemplate(atom) || isUnknown(atom) || a.namesUnknown(atom) || a.reaches(atom, used) || closedResource(atom) && a.anyOf(used, isResource) {
				continue
			}
			if !yield(atom) {
				return
			}
		}
	}
}

func (a *Analyzer) unusedBool(declared, used types.Type) (unused, kept types.Type, found bool) {
	if declared.Kind() != types.KindBool || a.indefinite(used) {
		return types.Type{}, types.Type{}, false
	}
	unused, kept = a.arena.True(), a.arena.False()
	if a.reaches(unused, used) {
		unused, kept = kept, unused
	}
	return unused, kept, !a.reaches(unused, used)
}

func (a *Analyzer) tooWideBool(declared, used types.Type, at ast.Span, of subject) {
	if unused, kept, found := a.unusedBool(declared, used); found {
		a.reportFormatted(TooWideBool, at, []any{of.String(), unused.String(), kept.String()})
	}
}

func (a *Analyzer) reaches(atom, used types.Type) bool {
	return a.anyOf(used, func(t types.Type) bool { return !a.check.Disjoint(atom, t) })
}

// indefinite tells whether a type may be anything declared. One that is only known not to be
// null still leaves out the null.
func (a *Analyzer) indefinite(t types.Type) bool {
	return isUnknown(t) && !nonNullMixed(t) || a.anyOf(t, func(atom types.Type) bool {
		return isUnknown(atom) && !nonNullMixed(atom) || isTemplate(atom) || atom.Kind() == types.KindVoid || a.namesUnknown(atom)
	})
}

func (a *Analyzer) namesUnknown(t types.Type) bool {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	return slices.ContainsFunc(a.unknownClasses(t, types.Type{}), a.unknownClass)
}

func (a *Analyzer) narrowsBool(native types.Type, doc types.Type) bool {
	return !doc.IsNil() || !native.IsNil() && a.cb.Version() >= token.PHP82
}

func (a *Analyzer) tooWideReturn(returned []types.Type) {
	if !a.enabled.intersects(codes(TooWideReturnType, TooWideBool)) || a.fn.member == (codex.Member{}) || a.fn.trait != (codex.Class{}) || len(returned) == 0 || a.openMember() || a.generator() {
		return
	}
	declared := a.expand(a.fn.returns)
	if !declared.IsUnion() && declared.Kind() != types.KindBool {
		return
	}
	actual := a.keptAs(a.fn.member.Native(), a.orMissed(a.orOverflown(a.inferredReturn(returned), a.flow.overflown&overflowsTyped != 0), a.flow.missable))
	if a.repeatsConstant(declared, actual) {
		return
	}
	at := a.fn.memberStart()
	if a.narrowsBool(a.fn.member.Native(), a.fn.member.DocType()) {
		a.tooWideBool(declared, actual, at, a.fn.subject)
	}
	for atom := range a.unusedAtoms(declared, actual) {
		a.reportFormatted(TooWideReturnType, at, []any{a.fn.subject.String(), atom.String()})
	}
}

func (a *Analyzer) repeatsConstant(declared, actual types.Type) bool {
	switch actual.Kind() {
	case types.KindTrue, types.KindFalse:
		return a.allOf(declared, isBoolean) && a.returnsKeyword(a.fn.body) || a.redeclares()
	case types.KindNull:
		return a.redeclares()
	}
	return false
}

func (a *Analyzer) returnsKeyword(body ast.Block) bool {
	count, keyword := 0, false
	ast.Walk(body.Node(), func(n ast.Node) bool {
		if r, ok := ast.As[ast.Return](n); ok && !r.Value().IsNil() {
			count++
			_, keyword = codex.KeywordConstant(a.arena, r.Value().Span().Text(a.src.Text))
		}
		return !nestsBody(n)
	})
	return count == 1 && keyword
}

func (a *Analyzer) tooWideLambda(declared types.Type, returned valued, at ast.Span) {
	declared = a.expand(declared)
	actual := a.keptAs(declared, a.orMissed(a.withOverflow(returned), returned.missable))
	if a.enabled.has(TooWideReturnType) && actual.Kind() != types.KindNull && !actual.IsNil() {
		for atom := range a.unusedAtoms(declared, actual) {
			a.reportFormatted(TooWideReturnType, ast.Span{Start: at.Start, End: at.Start}, []any{token.TextFunction, atom.String()})
		}
	}
}

type propertyWidth struct {
	member   codex.Member
	class    codex.Class
	native   types.Type
	declared types.Type
	assigned []types.Type
}

type propertyWidths struct {
	properties []propertyWidth
	unknown    bool
}

func (a *Analyzer) propertyWidths(k codex.Class, members ast.Nodes[ast.Member]) propertyWidths {
	var widths propertyWidths
	if !a.reports(codes(TooWidePropertyType, TooWideBool)) || k.Decl().Kind() != symbols.Class {
		return widths
	}
	for m := range k.Decl().Members(a) {
		if m.Kind() != symbols.Property || m.Origin() != codex.Declared || m.Visibility() != symbols.Private || m.Flags()&symbols.Promoted != 0 {
			continue
		}
		look, ok := k.Property(m.Name())
		if !ok || look.Member() != m {
			continue
		}
		declared := a.expand(look.Type(a.arena))
		if !declared.IsUnion() && (declared.Kind() != types.KindBool || !a.narrowsBool(m.Native(), m.DocType())) {
			continue
		}
		widths.properties = append(widths.properties, propertyWidth{member: m, class: k, native: look.Native(a.arena), declared: declared})
	}
	if len(widths.properties) == 0 {
		return widths
	}
	for _, m := range members.All() {
		p, ok := ast.As[ast.Property](m)
		if !ok {
			continue
		}
		for _, item := range p.Items().All() {
			if w := widths.find(k, ast.VariableName(a.src.Text, item.Var())); w != nil {
				w.assigned = a.initiallyAssigned(p, item, w.assigned)
			}
		}
	}
	return widths
}

func (a *Analyzer) initiallyAssigned(p ast.Property, item ast.PropertyItem, assigned []types.Type) []types.Type {
	switch {
	case !item.Default().IsNil():
		rec := a.rec
		a.rec = nil
		a.outsideBodies(token.TextNone, func(s *scope) { assigned = append(assigned, a.quietly(item.Default(), s).typ) })
		a.rec = rec
	case p.Type().IsNil():
		assigned = append(assigned, a.arena.Null())
	}
	return assigned
}

func (a *Analyzer) tooWide(declared, used types.Type) bool {
	for range a.unusedAtoms(declared, used) {
		return true
	}
	_, _, found := a.unusedBool(declared, used)
	return found
}

func (a *Analyzer) traitsWrite(decl codex.ClassLike, property string) bool {
	for name := range decl.Traits() {
		trait, ok := a.cb.Class(name)
		if !ok {
			return true
		}
		for m := range trait.Decl().Members(a) {
			for written := range m.Body(a).WritesAnywhere() {
				if written == property {
					return true
				}
			}
		}
		if a.traitsWrite(trait.Decl(), property) {
			return true
		}
	}
	return false
}

func mayLackProperty(t types.Type) bool {
	return isNull(t) || t.Kind() == types.KindObject || notObject(t.Kind())
}

func (w *propertyWidths) find(k codex.Class, name string) *propertyWidth {
	for i := range w.properties {
		if p := &w.properties[i]; p.member.Name() == name && p.class == k {
			return p
		}
	}
	return nil
}

// widthReferenced notes what a callee may leave in a property that it takes by reference.
func (a *Analyzer) widthReferenced(d declared, i int, arg ast.Arg, s *scope) {
	if len(a.widths.properties) == 0 || d.prefersReference() {
		return
	}
	value := arg.Value()
	for value.Kind() == ast.KindArrayDimFetch {
		value = ast.Narrow[ast.ArrayDimFetch](value).Array()
	}
	if !isPropertyFetch(value) {
		return
	}
	a.quiet++
	p, ok := a.fetchedProperty(value, s)
	a.quiet--
	if !ok {
		return
	}
	width := a.widths.find(p.class, p.look.Name())
	if width == nil {
		return
	}
	left := width.declared
	if value == arg.Value() {
		left = a.leftByReference(d, i, arg, left)
	}
	width.assigned = append(width.assigned, left)
}

func (a *Analyzer) leftByReference(d declared, i int, arg ast.Arg, held types.Type) types.Type {
	if !d.ok {
		return held
	}
	param, ok := memberParam(d.member, i, a.argumentName(arg))
	if !ok {
		return held
	}
	left := param.Out()
	if left.IsNil() {
		left = param.Type()
	}
	if left.IsNil() || isUnknown(left) {
		return held
	}
	return a.expand(a.templateBounds(a.arena.Import(left)))
}

func (a *Analyzer) tooWideProperties() {
	if a.widths.unknown {
		return
	}
	for _, w := range a.widths.properties {
		if len(w.assigned) == 0 {
			continue
		}
		assigned, at := a.keptAs(w.native, a.arena.Union(w.assigned...)), memberHead(w.member)
		if assigned.IsNil() {
			continue
		}
		if !a.tooWide(w.declared, assigned) || a.traitsWrite(w.class.Decl(), w.member.Name()) || a.handsOut(w.class, w.member.Name()) {
			continue
		}
		a.tooWideBool(w.declared, assigned, at, subject{class: w.class.Name(), name: token.TextVariablePrefix + w.member.Name()})
		for atom := range a.unusedAtoms(w.declared, assigned) {
			a.reportFormatted(TooWidePropertyType, at, []any{w.class.Name(), w.member.Name(), atom.String()})
		}
	}
}
