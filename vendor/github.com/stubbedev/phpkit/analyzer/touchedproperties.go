package analyzer

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// touchedProperty is a property that a body writes on an object. It has no name where that is
// made at run time.
type touchedProperty struct {
	property string
	object   ast.Expr
	effect   writeEffect
}

func (u *staticUses) noteTouched(site bodySite, target ast.Expr, effect writeEffect) {
	p, ok := ast.As[ast.PropertyFetch](offsetBase(target))
	if !ok || codex.IsThis(p.Object(), site.src.Text) && site.member != (codex.Member{}) && constructor(site.member) {
		return
	}
	property, _ := codex.PropertyName(p, site.src.Text)
	u.touched = append(u.touched, touchedProperty{property, p.Object(), effect})
}

// touchedOnce leaves one of the properties, from a place on, that are written on what is written
// alike.
func (u *staticUses) touchedOnce(from int32, src string) {
	compare := func(x, y touchedProperty) int {
		return cmp.Or(strings.Compare(x.property, y.property), strings.Compare(x.object.Span().Text(src), y.object.Span().Text(src)), cmp.Compare(x.effect, y.effect))
	}
	own := u.touched[from:]
	slices.SortStableFunc(own, compare)
	own = slices.CompactFunc(own, func(x, y touchedProperty) bool { return compare(x, y) == 0 })
	u.touched = u.touched[:int(from)+len(own)]
}

// touching lists the bodies followed last that write properties of objects.
func (u *staticUses) touching() spread {
	from := int32(len(u.touches))
	for _, at := range u.pending {
		if !u.bodies[at].touches.empty() {
			u.touches = append(u.touches, at)
		}
	}
	for _, settled := range u.settled {
		below := u.bodies[settled].reached.touches
		for i := below.from; i < below.to; i++ {
			at := u.touches[i]
			if at == settled || u.bodies[at].seen != u.round {
				u.bodies[at].seen = u.round
				u.touches = append(u.touches, at)
			}
		}
	}
	return spread{from, int32(len(u.touches))}
}

// objectsTouched doubts the properties that code writes on objects which came to it other than by
// a name that is known here.
func (a *Analyzer) objectsTouched(reach staticReach, s *scope) {
	if !a.forgetsAliases() {
		a.touchedBut(notFollowed, reach, s)
	}
}

// notFollowed stands for no body, of which what it does to its own arguments is followed.
const notFollowed = -1

// touchedBut leaves out what a body that is followed writes on what it is given itself.
func (a *Analyzer) touchedBut(followed int32, reach staticReach, s *scope) {
	for at := reach.touches.from; at < reach.touches.to; at++ {
		body := a.staticUses.touches[at]
		a.bodyTouched(body, body == followed, s)
	}
}

// bodyTouched doubts what a body writes on the objects of the classes on which it does.
func (a *Analyzer) bodyTouched(body int32, followed bool, s *scope) {
	b := a.staticUses.bodies[body]
	var site bodySite
	var params ast.Nodes[ast.Param]
	for i := b.touches.from; i < b.touches.to; i++ {
		touched := a.staticUses.touched[i]
		if !s.vars.undoubtedReader(touched.property) {
			continue
		}
		if site.body.IsNil() {
			site, params = a.staticSite(&b)
		}
		if !followed || !a.followsWrites(site, touched.object) {
			a.touchedOn(site, params, touched, s)
		}
	}
}

func (a *Analyzer) staticSite(b *staticBody) (bodySite, ast.Nodes[ast.Param]) {
	if b.lambda.IsNil() {
		site, _ := a.siteOf(b.declared())
		return site, ast.Nodes[ast.Param]{}
	}
	code, params, _ := lambdaParts(b.lambda)
	return a.lambdaSite(code), params
}

// followsWrites tells whether an object is that of the method, or an argument in the variable that
// it was given in: what is written on those is told of the call.
func (a *Analyzer) followsWrites(site bodySite, object ast.Expr) bool {
	v, ok := ast.As[ast.Variable](object)
	if !ok {
		return false
	}
	name := ast.VariableName(site.src.Text, v)
	if name == token.TextThis {
		return true
	}
	p, given := parameterNamed(site.member, name)
	if !given || p.Flags()&symbols.Variadic != 0 {
		return false
	}
	use, _ := a.usesIn(site, namesOfAll, name)
	return !use.written
}

func (a *Analyzer) touchedOn(site bodySite, params ast.Nodes[ast.Param], touched touchedProperty, s *scope) {
	object, property := touched.object, touched.property
	if v, ok := ast.As[ast.Variable](object); ok && madeAlone(a.receiverUses(site, ast.VariableName(site.src.Text, v))) {
		return
	}
	var few [fewTargets]codex.Class
	classes, known := a.lambdaReceivers(site, params, object, few[:0])
	if !known {
		classes, known = a.siteReceivers(site, object, few[:0])
	}
	a.pathsDoubted(property, func(path string) bool {
		if a.propertyLeftByWrite(path, property, touched.effect, s) {
			return false
		}
		return !known && a.readsOn(path, property, types.Type{}, s) ||
			slices.ContainsFunc(classes, func(class codex.Class) bool { return a.readsOn(path, property, a.arena.Class(class.Name()), s) })
	}, s)
}

// madeAlone tells whether a variable holds an object that the code with these uses of it makes and
// gives to nothing else.
func madeAlone(uses objectUses, kept bool) bool {
	return kept && uses.assignments == 1 && makesObject(uses.value)
}

func (a *Analyzer) codeReached(reach staticReach, s *scope) {
	if reach.unnamed {
		a.anyCodeReached(s)
		return
	}
	a.staticsForgotten(reach, s)
	a.objectsTouched(reach, s)
}

// heldTouched doubts the properties that a function writes on what its arguments or its object
// hold.
func (a *Analyzer) heldTouched(d declared, args []argument, s *scope) {
	if !d.ok || !s.vars.undoubtedReader(token.TextNone) ||
		d.kind != MethodCall && !slices.ContainsFunc(args, func(arg argument) bool { return a.mayHoldObject(arg.typ) }) {
		return
	}
	body, writes := a.staticPlace(d)
	if !writes {
		return
	}
	reach := a.codeReachedFrom(body)
	if reach.unnamed {
		a.anyObjectTouched(s)
		return
	}
	a.touchedBut(body, reach, s)
}

// anyCodeReached doubts what code may write that is not known.
func (a *Analyzer) anyCodeReached(s *scope) {
	a.anyStaticWritten(s)
	a.anyObjectTouched(s)
}

// anyObjectTouched doubts the properties of the objects that other code may refer to. What it does
// to those of the object at hand is followed on its own.
func (a *Analyzer) anyObjectTouched(s *scope) {
	if a.forgetsAliases() {
		return
	}
	a.pathsDoubted(token.TextNone, func(path string) bool {
		variable, _, _ := strings.Cut(path, pathSeparator)
		return variable != token.TextThis
	}, s)
}

// pathsDoubted doubts the paths that read a property and of which reached tells, but for those of an
// object that nothing else can refer to.
func (a *Analyzer) pathsDoubted(property string, reached func(path string) bool, s *scope) {
	mark := len(s.aliases.keys)
	site := a.lambdaSite(a.functionRoot())
	s.vars.undoubtedReading(property, func(_ int, v *variable) {
		if variable, _, _ := strings.Cut(v.name, pathSeparator); reached(v.name) && !madeAlone(a.receiverUsesHere(site, variable)) {
			s.aliases.keys = append(s.aliases.keys, v.name)
		}
	})
	paths := s.aliases.keys[mark:]
	for _, path := range paths {
		s.doubt(path)
		a.flow.doubts = true
	}
	s.popKeys(paths)
}

// readsOn tells whether a path reads a property of an object that may be of a type.
func (a *Analyzer) readsOn(path, property string, on types.Type, s *scope) bool {
	for at := 0; ; {
		next := strings.Index(path[at:], pathSeparator)
		if next < 0 {
			return false
		}
		holder := path[:at+next]
		at += next + len(pathSeparator)
		if label := propertyLabel(path[at:]); property != token.TextNone && label != property && !strings.HasPrefix(label, token.TextVariablePrefix) {
			continue
		}
		if held, ok := s.get(holder); !ok || a.mayBeSame(held.typ, on) {
			return true
		}
	}
}
