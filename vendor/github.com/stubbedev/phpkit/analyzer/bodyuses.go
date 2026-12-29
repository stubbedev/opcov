package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
)

// bodyUses keeps what bodies do with their variables. A body is read once for all of them.
type bodyUses struct {
	bodies  map[readBody]usesOfBody
	uses    []nameUse
	names   numbering
	lambdas []ast.Node
}

// readBody is a body with the names of a function, or with those of the lambdas in it too, which
// may be names of other variables.
type readBody struct {
	body  ast.Node
	names namesRead
}

type namesRead uint8

const (
	namesOfAll namesRead = iota
	namesOfFunction
)

// usesOfBody are the uses in the order of the names. A body is open where a name that is made at
// run time may be that of any variable.
type usesOfBody struct {
	spread
	open bool
}

type nameUse struct {
	name string
	objectUses
	// passed tells that the variable is used for more than its object and what is assigned to it.
	passed bool
	// written tells that anything writes the variable, iterated that a loop does.
	written, iterated bool
	// givenLambda and givenOther tell what is assigned to it.
	givenLambda, givenOther bool
}

func (u *bodyUses) reset() {
	clear(u.bodies)
	clear(u.uses)
	u.uses = u.uses[:0]
}

// usesIn gives what a body does with a variable, and whether it may be used by a name that is made
// at run time.
func (a *Analyzer) usesIn(site bodySite, names namesRead, variable string) (use nameUse, open bool) {
	u := &a.bodyUses
	key := readBody{body: site.body, names: names}
	b, known := u.bodies[key]
	if !known {
		a.searches(site.body)
		b = u.read(site, names)
		u.bodies[key] = b
	}
	uses := u.uses[b.from:b.to]
	if at, used := slices.BinarySearchFunc(uses, variable, func(use nameUse, name string) int { return strings.Compare(use.name, name) }); used {
		return uses[at], b.open
	}
	return nameUse{}, b.open
}

func (u *bodyUses) read(site bodySite, names namesRead) usesOfBody {
	from, src := len(u.uses), site.src.Text
	u.names.reset()
	open := false
	lambdas := u.lambdas[:0]
	use := func(v ast.Variable) *nameUse {
		name := ast.VariableName(src, v)
		if slices.ContainsFunc(lambdas, func(lambda ast.Node) bool { return hides(lambda, name, src) }) {
			return &nameUse{}
		}
		if u.names.add(name) {
			u.uses = append(u.uses, nameUse{name: name})
		}
		return &u.uses[from+u.names.number(name)]
	}
	var receiver ast.NodeID
	ast.Walk(site.body, func(n ast.Node) bool {
		for len(lambdas) > 0 && n.Span().Start >= lambdas[len(lambdas)-1].Span().End {
			lambdas = lambdas[:len(lambdas)-1]
		}
		codex.WriteTargets(n, func(target ast.Expr) {
			if v, ok := ast.As[ast.Variable](target); ok {
				use(v).wrote(n)
			}
		})
		switch n.Kind() {
		case ast.KindAssign:
			as := ast.Narrow[ast.Assign](n)
			if v, ok := ast.As[ast.Variable](as.Target()); ok && as.Op() == token.Equals && !as.ByRef() {
				receiver = v.ID()
				of := use(v)
				of.objectUses = objectUses{value: as.Value(), assignments: of.assignments + 1}
			}
		case ast.KindMethodCall:
			receiver = ast.Narrow[ast.MethodCall](n).Object().ID()
		case ast.KindPropertyFetch:
			receiver = ast.Narrow[ast.PropertyFetch](n).Object().ID()
		case ast.KindVariableVariable:
			open = true
		case ast.KindVariable:
			of := use(ast.Narrow[ast.Variable](n))
			of.passed = of.passed || n.ID() != receiver
		case ast.KindCall:
			open = open || codex.CallsByName(ast.Narrow[ast.Call](n), src)
		case ast.KindClosure, ast.KindArrowFunction:
			if names == namesOfFunction {
				lambdas = append(lambdas, n)
			}
		}
		return true
	})
	clear(lambdas[:cap(lambdas)])
	u.lambdas = lambdas[:0]
	slices.SortFunc(u.uses[from:], func(x, y nameUse) int { return strings.Compare(x.name, y.name) })
	return usesOfBody{spread: spread{int32(from), int32(len(u.uses))}, open: open}
}

func (use *nameUse) wrote(by ast.Node) {
	use.written = true
	use.iterated = use.iterated || by.Kind() == ast.KindForeach
	as, assigned := ast.As[ast.Assign](by)
	lambda := assigned && (as.Value().Kind() == ast.KindClosure || as.Value().Kind() == ast.KindArrowFunction)
	use.givenLambda, use.givenOther = use.givenLambda || lambda, use.givenOther || !lambda
}

// hides tells whether a name is that of another variable in a lambda.
func hides(lambda ast.Node, variable, src string) bool {
	if c, ok := ast.As[ast.Closure](lambda); ok {
		return !captures(c, variable, src)
	}
	return takes(ast.Narrow[ast.ArrowFunction](lambda).Params(), variable, src)
}

func (a *Analyzer) receiverUses(site bodySite, variable string) (objectUses, bool) {
	return a.receiverUsesBy(site, namesOfAll, variable)
}

// receiverUsesHere leaves out the lambdas in which a name is that of another variable.
func (a *Analyzer) receiverUsesHere(site bodySite, variable string) (objectUses, bool) {
	return a.receiverUsesBy(site, namesOfFunction, variable)
}

func (a *Analyzer) receiverUsesBy(site bodySite, names namesRead, variable string) (objectUses, bool) {
	use, open := a.usesIn(site, names, variable)
	return use.objectUses, !open && !use.passed
}
