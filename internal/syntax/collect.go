package syntax

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/kind"
)

const (
	namespaceSeparator = "\\"
	variableSigil      = "$"
)

type rawClass interface {
	classRef(b *builder) (cfg.ClassRef, error)
}

type namedRawClass struct {
	name string
}

type anonymousRawClass struct {
	span ast.Span
}

type rawKey interface {
	finish(into *collected, function rawFunction)
}

type rawDeclaration interface {
	rawKey
	functionKey(b *builder) (cfg.FunctionKey, error)
}

type mainRawKey struct{}

type functionRawKey struct {
	name string
}

type methodRawKey struct {
	class  rawClass
	method string
}

type hookRawKey struct {
	class    rawClass
	property string
	hook     string
	at       uint32
}

type closureRawKey struct {
	span     ast.Span
	order    uint32
	root     rawDeclaration
	deferred bool
}

type rawFunction struct {
	span        ast.Span
	declaration uint32
	braced      bool
	constructs  []Construct
	sites       []site
}

type declared struct {
	key      rawDeclaration
	function rawFunction
}

type enclosed struct {
	key      closureRawKey
	function rawFunction
}

func finishDeclaration(into *collected, key rawDeclaration, function rawFunction) {
	into.declared = append(into.declared, declared{key: key, function: function})
}

func (k mainRawKey) finish(into *collected, function rawFunction) {
	finishDeclaration(into, k, function)
}

func (k functionRawKey) finish(into *collected, function rawFunction) {
	finishDeclaration(into, k, function)
}

func (k methodRawKey) finish(into *collected, function rawFunction) {
	finishDeclaration(into, k, function)
}

func (k hookRawKey) finish(into *collected, function rawFunction) {
	finishDeclaration(into, k, function)
}

func (k closureRawKey) finish(into *collected, function rawFunction) {
	into.closures = append(into.closures, enclosed{key: k, function: function})
}

type unwindFrame struct {
	finally bool
	id      constructID
}

type scope struct {
	key       rawKey
	function  rawFunction
	root      rawDeclaration
	deferred  bool
	unwind    []unwindFrame
	constant  bool
	evaluated []ast.Span
	presence  presence
}

type nesting uint8

const (
	rootNesting nesting = iota
	nestedNesting
)

type loopLevels struct {
	count   uint64
	limited bool
}

var (
	oneLevel        = loopLevels{count: 1, limited: true}
	unlimitedLevels = loopLevels{}
)

type collected struct {
	declared  []declared
	closures  []enclosed
	anonymous []ast.Span
}

type collector struct {
	tree       *ast.File
	names      *names.Table
	src        string
	index      lineIndex
	namespace  string
	classes    []rawClass
	properties []string
	current    *scope
	parents    []*scope
	found      collected
	closures   uint32
	enclosing  uint32
	visit      func(ast.Node)
}

func collect(tree *ast.File, src string, index lineIndex) collected {
	c := &collector{
		tree:  tree,
		src:   src,
		index: index,
		current: &scope{
			key:      mainRawKey{},
			function: rawFunction{span: ast.Span{End: uint32(len(src))}},
			root:     mainRawKey{},
		},
	}
	c.visit = c.node
	c.children(tree.Program().Node())
	c.current.key.finish(&c.found, c.current.function)
	return c.found
}

func (c *collector) children(n ast.Node) {
	ast.Children(n, c.visit)
}

func (c *collector) expression(e ast.Expr) {
	if !e.IsNil() {
		c.node(e.Node())
	}
}

func encloses(k ast.Kind) bool {
	return k != ast.KindNamespace && k != ast.KindBlock && k != ast.KindFunctionDecl
}

func (c *collector) node(n ast.Node) {
	c.evaluating(entering(n, c.current.evaluated), func() { c.enclosed(n) })
}

func (c *collector) evaluating(evaluated []ast.Span, walk func()) {
	saved := c.current.evaluated
	c.current.evaluated = evaluated
	walk()
	c.current.evaluated = saved
}

func (c *collector) enclosed(n ast.Node) {
	_, statement := ast.As[ast.Stmt](n)
	if statement && encloses(n.Kind()) {
		c.enclosing++
		c.dispatch(n)
		c.enclosing--
		return
	}
	c.dispatch(n)
}

//nolint:gocyclo
func (c *collector) dispatch(n ast.Node) {
	switch n.Kind() {
	case ast.KindNamespace:
		c.namespaceNode(ast.Narrow[ast.Namespace](n))
	case ast.KindClassDecl:
		c.classLike(n, ast.Narrow[ast.ClassDecl](n).Name())
	case ast.KindInterfaceDecl:
		c.classLike(n, ast.Narrow[ast.InterfaceDecl](n).Name())
	case ast.KindTraitDecl:
		c.classLike(n, ast.Narrow[ast.TraitDecl](n).Name())
	case ast.KindEnumDecl:
		c.classLike(n, ast.Narrow[ast.EnumDecl](n).Name())
	case ast.KindNew:
		c.instantiation(ast.Narrow[ast.New](n))
	case ast.KindFunctionDecl:
		c.function(ast.Narrow[ast.FunctionDecl](n))
	case ast.KindMethod:
		c.method(ast.Narrow[ast.Method](n))
	case ast.KindClosure:
		c.closure(ast.Narrow[ast.Closure](n))
	case ast.KindArrowFunction:
		c.arrowFunction(ast.Narrow[ast.ArrowFunction](n))
	case ast.KindProperty:
		c.property(ast.Narrow[ast.Property](n))
	case ast.KindParam:
		c.param(ast.Narrow[ast.Param](n))
	case ast.KindPropertyHook:
		c.propertyHook(ast.Narrow[ast.PropertyHook](n))
	case ast.KindAttributeGroup, ast.KindClassConst, ast.KindEnumCase, ast.KindConst, ast.KindPropertyItem:
		c.constant(func() { c.children(n) })
	case ast.KindIf:
		c.ifStatement(ast.Narrow[ast.If](n))
	case ast.KindTernary:
		c.ternary(ast.Narrow[ast.Ternary](n))
	case ast.KindBinary:
		c.binary(ast.Narrow[ast.Binary](n))
	case ast.KindAssign:
		c.assignment(ast.Narrow[ast.Assign](n))
	case ast.KindIsset:
		c.isset(ast.Narrow[ast.Isset](n))
	case ast.KindPropertyFetch:
		c.propertyFetch(ast.Narrow[ast.PropertyFetch](n))
	case ast.KindMethodCall:
		c.methodCall(ast.Narrow[ast.MethodCall](n))
	case ast.KindMatch:
		c.match(ast.Narrow[ast.Match](n))
	case ast.KindSwitch:
		c.switchStatement(ast.Narrow[ast.Switch](n))
	case ast.KindForeach:
		c.foreach(ast.Narrow[ast.Foreach](n))
	case ast.KindFor:
		c.forStatement(ast.Narrow[ast.For](n))
	case ast.KindWhile:
		c.while(ast.Narrow[ast.While](n))
	case ast.KindDoWhile:
		c.doWhile(ast.Narrow[ast.DoWhile](n))
	case ast.KindTry:
		c.try(ast.Narrow[ast.Try](n))
	case ast.KindReturn:
		ret := ast.Narrow[ast.Return](n)
		c.expression(ret.Value())
		c.unwindFinally(ret.Span(), unlimitedLevels)
	case ast.KindBreak:
		jump := ast.Narrow[ast.Break](n)
		c.unwindFinally(jump.Span(), c.loopLevels(jump.Levels()))
	case ast.KindContinue:
		jump := ast.Narrow[ast.Continue](n)
		c.unwindFinally(jump.Span(), c.loopLevels(jump.Levels()))
	case ast.KindGoto:
		c.unwindFinally(n.Span(), unlimitedLevels)
	default:
		c.children(n)
	}
}

func (c *collector) qualify(name string) string {
	if c.namespace == "" {
		return name
	}
	return c.namespace + namespaceSeparator + name
}

func (c *collector) namespaceNode(namespace ast.Namespace) {
	name := ""
	if named := namespace.Name(); !named.IsNil() {
		name = strings.TrimPrefix(named.Span().Text(c.src), namespaceSeparator)
	}
	c.namespace = name
	if !namespace.Braced() {
		return
	}
	c.children(namespace.Node())
	c.namespace = ""
}

func (c *collector) classLike(n ast.Node, name ast.Identifier) {
	c.classes = append(c.classes, namedRawClass{name: c.qualify(name.Span().Text(c.src))})
	c.children(n)
	c.classes = c.classes[:len(c.classes)-1]
}

func (c *collector) instantiation(instantiation ast.New) {
	class := instantiation.Anonymous()
	if class.IsNil() {
		c.children(instantiation.Node())
		return
	}
	if args := class.Args(); !args.IsNil() {
		c.node(args.Node())
	}
	span := ast.Span{Start: nextToken(c.src, c.classKeywordSearch(class)), End: class.Span().End - 1}
	c.found.anonymous = append(c.found.anonymous, span)
	c.classes = append(c.classes, anonymousRawClass{span: span})
	for _, member := range class.Members().All() {
		c.node(member.Node())
	}
	c.classes = c.classes[:len(c.classes)-1]
}

func (c *collector) classKeywordSearch(class ast.ClassDecl) uint32 {
	if modifiers := class.Modifiers(); modifiers.Len() > 0 {
		return modifiers.At(modifiers.Len() - 1).Span().End
	}
	return afterAttributes(class.Span(), class.Attrs())
}

func afterAttributes(span ast.Span, attributes ast.Nodes[ast.AttributeGroup]) uint32 {
	if attributes.Len() == 0 {
		return span.Start
	}
	return attributes.At(attributes.Len() - 1).Span().End
}

func (c *collector) push(next *scope) {
	c.parents = append(c.parents, c.current)
	c.current = next
}

func (c *collector) leave() {
	done := c.current
	c.current = c.parents[len(c.parents)-1]
	c.parents = c.parents[:len(c.parents)-1]
	done.key.finish(&c.found, done.function)
}

func (c *collector) deferred() bool {
	return c.current.deferred || c.current.constant
}

func bodied(n, body ast.Node, declaredAt uint32) rawFunction {
	return rawFunction{span: n.Span(), declaration: declaredAt, braced: !body.IsNil() && body.Kind() == ast.KindBlock}
}

func (c *collector) enterDeclaration(key rawDeclaration, function rawFunction, place nesting) {
	root := key
	if place == nestedNesting {
		root = c.current.root
	}
	c.push(&scope{
		key:      key,
		function: function,
		root:     root,
		deferred: c.deferred(),
	})
}

func (c *collector) declaration(n, body ast.Node, key rawDeclaration, declaredAt uint32, place nesting) {
	c.enterDeclaration(key, bodied(n, body, declaredAt), place)
	c.children(n)
	c.leave()
}

func (c *collector) enterClosure(keySpan ast.Span, function rawFunction) {
	c.closures++
	key := closureRawKey{span: keySpan, order: c.closures, root: c.current.root, deferred: c.deferred()}
	c.push(&scope{
		key:      key,
		function: function,
		root:     key.root,
		deferred: key.deferred,
	})
}

func (c *collector) constant(walk func()) {
	saved := c.current.constant
	c.current.constant = true
	walk()
	c.current.constant = saved
}

func (c *collector) function(function ast.FunctionDecl) {
	place := nestedNesting
	if len(c.parents) == 0 && c.enclosing == 0 {
		place = rootNesting
	}
	key := functionRawKey{name: c.qualify(function.Name().Span().Text(c.src))}
	declaredAt := nextToken(c.src, afterAttributes(function.Span(), function.Attrs()))
	c.declaration(function.Node(), function.Body().Node(), key, declaredAt, place)
}

func (c *collector) method(method ast.Method) {
	name := method.Name()
	key := methodRawKey{class: c.classes[len(c.classes)-1], method: name.Span().Text(c.src)}
	declaredAt := nextToken(c.src, afterAttributes(method.Span(), method.Attrs()))
	if modifiers := method.Modifiers(); modifiers.Len() > 0 {
		declaredAt = modifiers.At(0).Span().Start
	}
	c.declaration(method.Node(), method.Body().Node(), key, declaredAt, rootNesting)
}

func (c *collector) introducer(span ast.Span, attributes ast.Nodes[ast.AttributeGroup], static bool) (declaredAt, keyword uint32) {
	declaredAt = nextToken(c.src, afterAttributes(span, attributes))
	if !static {
		return declaredAt, declaredAt
	}
	return declaredAt, nextToken(c.src, declaredAt+uint32(len(token.TextStatic)))
}

func (c *collector) closure(closure ast.Closure) {
	declaredAt, keyword := c.introducer(closure.Span(), closure.Attrs(), closure.Static())
	keySpan := ast.Span{Start: keyword, End: closure.Body().Span().End - 1}
	c.enterClosure(keySpan, bodied(closure.Node(), closure.Body().Node(), declaredAt))
	c.children(closure.Node())
	c.leave()
}

func (c *collector) arrowFunction(arrow ast.ArrowFunction) {
	declaredAt, keyword := c.introducer(arrow.Span(), arrow.Attrs(), arrow.Static())
	keySpan := ast.Span{Start: keyword, End: nextToken(c.src, arrow.Span().End)}
	c.enterClosure(keySpan, bodied(arrow.Node(), arrow.Body().Node(), declaredAt))
	c.children(arrow.Node())
	c.leave()
}

func (c *collector) variableName(variable ast.Variable) string {
	return strings.TrimPrefix(variable.Span().Text(c.src), variableSigil)
}

func (c *collector) withProperty(name string, walk func()) {
	c.properties = append(c.properties, name)
	walk()
	c.properties = c.properties[:len(c.properties)-1]
}

func (c *collector) property(property ast.Property) {
	if property.Hooks().Len() == 0 {
		c.children(property.Node())
		return
	}
	name := c.variableName(property.Items().At(0).Var())
	c.withProperty(name, func() { c.children(property.Node()) })
}

func (c *collector) param(param ast.Param) {
	walk := func() {
		value := param.Default()
		ast.Children(param.Node(), func(child ast.Node) {
			if child.ID() == value.ID() {
				c.constant(func() { c.node(child) })
				return
			}
			c.node(child)
		})
	}
	if param.Hooks().Len() == 0 {
		walk()
		return
	}
	c.withProperty(c.variableName(param.Var()), walk)
}

func (c *collector) propertyHook(hook ast.PropertyHook) {
	var class rawClass
	if len(c.classes) > 0 {
		class = c.classes[len(c.classes)-1]
	}
	name := hook.Name()
	key := hookRawKey{
		class:    class,
		property: c.properties[len(c.properties)-1],
		hook:     name.Span().Text(c.src),
		at:       name.Span().Start,
	}
	c.declaration(hook.Node(), hook.Body(), key, hook.Span().Start, rootNesting)
}

func (c *collector) record(span ast.Span, form shape) (constructID, bool) {
	if c.current.constant {
		return constructID{}, false
	}
	span = withoutCloseTagNewline(c.src, span)
	construct := Construct{span: c.index.span(span), offset: span.Start, endOffset: span.End, shape: form}
	c.current.function.constructs = append(c.current.function.constructs, construct)
	return construct.id(), true
}

func (c *collector) site(id constructID, class siteClass, at detail, landed ...landing) {
	claims := make([]claim, len(landed))
	for index, place := range landed {
		claims[index] = claim{lines: c.index.lineRange(place.span), presence: max(c.current.presence, place.presence)}
	}
	c.current.function.sites = append(c.current.function.sites, site{class: class, claims: claims, construct: id, detail: at})
}

func (c *collector) branch(span ast.Span, branch ConstructKind, class siteClass, operand ast.Expr) {
	if id, recorded := c.record(span, branchShape{branch: branch}); recorded {
		c.site(id, class, wholeConstruct, c.landed(operand, c.current.evaluated)...)
	}
}

func (c *collector) within(present presence, walk func()) {
	saved := c.current.presence
	c.current.presence = max(saved, present)
	walk()
	c.current.presence = saved
}

func (c *collector) replacedByOperand(condition ast.Expr) folding {
	if len(c.current.evaluated) == 0 {
		return unfolded
	}
	return c.folds(condition)
}

func (c *collector) condition(condition ast.Expr, branch ConstructKind) {
	c.expression(condition)
	c.branch(condition.OuterSpan(), branch, conditionSite, condition)
}

func (c *collector) looped(walk func()) {
	c.current.unwind = append(c.current.unwind, unwindFrame{})
	walk()
	c.current.unwind = c.current.unwind[:len(c.current.unwind)-1]
}

func (c *collector) unwindFinally(claim ast.Span, levels loopLevels) {
	var finals []constructID
	for _, frame := range slices.Backward(c.current.unwind) {
		if frame.finally {
			finals = append(finals, frame.id)
			continue
		}
		if !levels.limited {
			continue
		}
		if levels.count == 1 {
			break
		}
		levels.count--
	}
	for _, id := range finals {
		c.site(id, finallySite, wholeConstruct, everywhere(claim)...)
	}
}

func (c *collector) loopLevels(level ast.Expr) loopLevels {
	if level.IsNil() {
		return oneLevel
	}
	literal, isLiteral := ast.As[ast.Literal](level)
	if !isLiteral || literal.Token() != token.IntegerLiteral || literal.Parenthesized() {
		return unlimitedLevels
	}
	evaluator := consteval.New(c.src, nil, consteval.Options{})
	count, isInt := evaluator.Eval(level).Int()
	if !isInt || count < 0 {
		return unlimitedLevels
	}
	return loopLevels{count: uint64(count), limited: true}
}

func (c *collector) loop(span ast.Span, loop kind.LoopKind, test ast.Span) {
	id, recorded := c.record(span, loopShape{loop: loop})
	if !recorded {
		return
	}
	c.site(id, loopTestSite, wholeConstruct, everywhere(test)...)
	if loop != kind.DoWhile {
		c.within(conditional, func() { c.site(id, conditionSite, detail{part: unrepeatedTest}, everywhere(test)...) })
	}
}

func (c *collector) ifStatement(statement ast.If) {
	c.condition(statement.Cond(), If)
	c.node(statement.Then().Node())
	for _, clause := range statement.ElseIfs().All() {
		c.condition(clause.Cond(), ElseIf)
		c.node(clause.Body().Node())
	}
	if otherwise := statement.Else(); !otherwise.IsNil() {
		c.node(otherwise.Node())
	}
}

func (c *collector) ternary(ternary ast.Ternary) {
	condition := ternary.Cond()
	c.expression(condition)
	folded := c.replacedByOperand(condition)
	then := ternary.Then()
	c.within(folded.presence(), func() {
		if then.IsNil() {
			c.branch(ternary.Span(), ShortTernary, shortTernarySite, condition)
		} else {
			c.branch(ternary.Span(), Ternary, conditionSite, condition)
		}
	})
	c.within(whenSkipped(folded.possible()), func() {
		c.expression(then)
		c.expression(ternary.Else())
	})
}

func shortCircuit(op token.Kind) (ConstructKind, siteClass, bool) {
	switch op {
	case token.Coalesce:
		return Coalesce, coalesceSite, true
	case token.BooleanAnd:
		return And, shortCircuitSite, true
	case token.BooleanOr:
		return Or, shortCircuitSite, true
	case token.And:
		return LogicalAnd, shortCircuitSite, true
	case token.Or:
		return LogicalOr, shortCircuitSite, true
	}
	return 0, 0, false
}

func (c *collector) binary(binary ast.Binary) {
	left := binary.Left()
	c.expression(left)
	branch, class, short := shortCircuit(binary.Op())
	if !short {
		c.expression(binary.Right())
		return
	}
	folded := c.folds(left)
	skipped := folded.skips(binary.Op())
	if class == coalesceSite {
		folded = c.replacedByOperand(left)
		skipped = folded.possible()
	}
	c.within(folded.presence(), func() { c.branch(binary.Span(), branch, class, left) })
	c.decidedBy(left)
	c.within(whenSkipped(skipped), func() { c.expression(binary.Right()) })
}

func (c *collector) decidedBy(operand ast.Expr) {
	binary, isBinary := ast.As[ast.Binary](operand)
	if !isBinary || c.current.constant {
		return
	}
	if branch, _, short := shortCircuit(binary.Op()); short {
		c.current.function.sites[len(c.current.function.sites)-1].operand = constructID{span: c.index.span(binary.Span()), kind: branch}
	}
}

func isDestructuring(e ast.Expr) bool {
	return e.Kind() == ast.KindList || e.Kind() == ast.KindArray
}

func (c *collector) assignment(assignment ast.Assign) {
	target, value := assignment.Target(), assignment.Value()
	switch {
	case assignment.Op() == token.CoalesceEqual:
		c.expression(target)
		c.branch(assignment.Span(), CoalesceAssign, coalesceSite, target)
		c.expression(value)
	case isDestructuring(target):
		c.expression(value)
		c.expression(target)
	default:
		c.expression(target)
		c.expression(value)
	}
}

func (c *collector) isset(isset ast.Isset) {
	values := isset.Vars()
	for index, value := range values.All() {
		c.expression(value)
		if index+1 == values.Len() {
			continue
		}
		span := between(values.At(0).Span(), values.At(index+1).Span())
		if id, recorded := c.record(span, branchShape{branch: Isset}); recorded {
			c.site(id, shortCircuitSite, wholeConstruct, c.landed(value, c.current.evaluated)...)
		}
	}
}

func (c *collector) propertyFetch(fetch ast.PropertyFetch) {
	if !fetch.Nullsafe() {
		c.children(fetch.Node())
		return
	}
	c.expression(fetch.Object())
	c.branch(fetch.Span(), NullsafeProperty, nullsafeSite, fetch.Object())
	c.expression(fetch.Name())
}

func (c *collector) methodCall(call ast.MethodCall) {
	if !call.Nullsafe() {
		c.children(call.Node())
		return
	}
	c.expression(call.Object())
	c.branch(call.Span(), NullsafeMethodCall, nullsafeSite, call.Object())
	c.expression(call.Name())
	c.node(call.Args().Node())
}

func (c *collector) match(match ast.Match) {
	subject := match.Subject()
	c.expression(subject)
	arms := match.Arms()
	form := matchShape{arms: make([]Span, arms.Len())}
	fallback := kind.MatchNoArm
	table := alwaysFolded
	conditions := 0
	for index, arm := range arms.All() {
		form.arms[index] = c.index.span(arm.Span())
		if arm.Conds().Len() == 0 {
			form.hasDefault = true
			fallback = kind.MatchArm(uint32(index))
		}
		conditions += arm.Conds().Len()
		for _, condition := range arm.Conds().All() {
			table = table.with(c.jumpTableKey(condition))
		}
	}
	if conditions < jumpTableConditions {
		table = unfolded
	}
	id, recorded := c.record(match.Span(), form)
	if recorded && table.possible() {
		c.within(whenSkipped(!table.certain), func() { c.armSite(id, wholeConstruct, nil, everywhere(subject.Span())) })
	}
	compare := c.comparing(subject)
	for index, arm := range arms.All() {
		for _, condition := range arm.Conds().All() {
			landed := compare(condition)
			conditions--
			if !recorded || table.certain {
				continue
			}
			missed := optimizedAway
			if conditions == 0 {
				missed = table.presence()
			}
			c.within(table.presence(), func() { c.armSite(id, wholeConstruct, []kind.EdgeKind{kind.MatchArm(uint32(index))}, landed) })
			c.within(missed, func() { c.armSite(id, wholeConstruct, []kind.EdgeKind{fallback}, landed) })
		}
	}
	for _, arm := range arms.All() {
		c.expression(arm.Body())
	}
}

func (c *collector) comparing(subject ast.Expr) func(ast.Expr) []landing {
	evaluated := c.landings(subject, c.current.evaluated)
	return func(condition ast.Expr) []landing {
		c.evaluating(evaluated, func() { c.expression(condition) })
		landed := c.landed(condition, evaluated)
		if !c.jumpTableKey(condition).possible() {
			evaluated = nil
		}
		return landed
	}
}

func (c *collector) armSite(id constructID, at detail, edges []kind.EdgeKind, landed []landing) {
	c.site(id, armsSite, at, landed...)
	c.current.function.sites[len(c.current.function.sites)-1].edges = edges
}

func isExecutable(statement ast.Stmt) bool {
	switch statement.Kind() {
	case ast.KindNop, ast.KindLabel:
		return false
	case ast.KindBlock:
		for _, inner := range ast.Narrow[ast.Block](statement).Stmts().All() {
			if isExecutable(inner) {
				return true
			}
		}
		return false
	}
	return true
}

func (c *collector) clauses(cases ast.Nodes[ast.Case]) []clause {
	shaped := make([]clause, cases.Len())
	next := bodyAtEnd
	for index := cases.Len() - 1; index >= 0; index-- {
		current := cases.At(index)
		for _, statement := range current.Stmts().All() {
			if isExecutable(statement) {
				next = bodyPos(index)
				break
			}
		}
		shaped[index] = clause{span: c.index.span(current.Span()), isDefault: current.Cond().IsNil(), body: next}
	}
	return shaped
}

func (c *collector) switchStatement(statement ast.Switch) {
	subject := statement.Subject()
	c.expression(subject)
	cases := statement.Cases()
	form := newSwitchShape(c.switchSubject(subject), c.clauses(cases))
	id, recorded := c.record(statement.Span(), form)
	compare, jumpsToDefault := c.comparing(subject), func() {}
	for index, current := range cases.All() {
		condition := current.Cond()
		if condition.IsNil() {
			continue
		}
		landed := compare(condition)
		compared := detail{part: casePart, index: index}
		if !recorded {
			continue
		}
		if form.subject == subjectFalse {
			c.site(id, conditionSite, compared, landed...)
			continue
		}
		c.armSite(id, compared, form.compiledAs(compared), landed)
		jumpsToDefault = func() {
			toDefault := detail{part: defaultPart}
			c.armSite(id, toDefault, form.compiledAs(toDefault), landed)
		}
	}
	jumpsToDefault()
	c.looped(func() {
		for _, current := range cases.All() {
			for _, inner := range current.Stmts().All() {
				c.node(inner.Node())
			}
		}
	})
}

func (c *collector) switchSubject(subject ast.Expr) switchSubject {
	fetch, isFetch := ast.As[ast.ConstFetch](subject)
	if !isFetch {
		return subjectOther
	}
	name := fetch.Name()
	if name.Token() != token.Identifier && name.Token() != token.NameFullyQualified {
		return subjectOther
	}
	text := strings.TrimPrefix(name.Span().Text(c.src), namespaceSeparator)
	switch {
	case strings.EqualFold(text, token.TextTrue):
		return subjectTrue
	case strings.EqualFold(text, token.TextFalse):
		return subjectFalse
	}
	return subjectOther
}

func (c *collector) foreach(loop ast.Foreach) {
	subject := loop.Subject()
	c.expression(subject)
	if id, recorded := c.record(loop.Span(), loopShape{loop: kind.Foreach}); recorded {
		c.site(id, loopEntrySite, wholeConstruct, everywhere(subject.Span())...)
		c.site(id, loopTestSite, wholeConstruct, everywhere(subject.Span())...)
	}
	c.looped(func() {
		c.expression(loop.Value())
		c.expression(loop.Key())
		c.node(loop.Body().Node())
	})
}

func (c *collector) forStatement(loop ast.For) {
	for _, initialization := range loop.Init().All() {
		c.expression(initialization)
	}
	c.looped(func() { c.node(loop.Body().Node()) })
	for _, increment := range loop.Loop().All() {
		c.expression(increment)
	}
	conditions := loop.Cond()
	for _, condition := range conditions.All() {
		c.expression(condition)
	}
	c.loop(loop.Span(), kind.For, forTest(loop))
}

func forTest(loop ast.For) ast.Span {
	conditions, increments := loop.Cond(), loop.Loop()
	switch {
	case conditions.Len() > 0:
		return between(conditions.At(0).Span(), conditions.At(conditions.Len()-1).Span())
	case increments.Len() > 0:
		return increments.At(increments.Len() - 1).Span()
	}
	if last, found := lastStatement(loop.Body()); found {
		return compiledLast(last)
	}
	return loop.Span()
}

func lastStatement(body ast.Stmt) (ast.Stmt, bool) {
	if body.Kind() != ast.KindBlock {
		return body, isExecutable(body)
	}
	statements := ast.Narrow[ast.Block](body).Stmts()
	if statements.Len() == 0 {
		return body, false
	}
	return lastStatement(statements.At(statements.Len() - 1))
}

func compiledLast(statement ast.Stmt) ast.Span {
	switch statement.Kind() {
	case ast.KindFor:
		return forTest(ast.Narrow[ast.For](statement))
	case ast.KindWhile:
		return ast.Narrow[ast.While](statement).Cond().Span()
	case ast.KindDoWhile:
		return ast.Narrow[ast.DoWhile](statement).Cond().Span()
	}
	return statement.Span()
}

func (c *collector) while(loop ast.While) {
	c.looped(func() { c.node(loop.Body().Node()) })
	c.expression(loop.Cond())
	c.loop(loop.Span(), kind.While, loop.Cond().Span())
}

func (c *collector) doWhile(loop ast.DoWhile) {
	c.looped(func() { c.node(loop.Body().Node()) })
	c.expression(loop.Cond())
	c.loop(loop.Span(), kind.DoWhile, loop.Cond().Span())
}

func (c *collector) try(statement ast.Try) {
	body, catches, finally := statement.Body(), statement.Catches(), statement.Finally()
	var finallyID constructID
	var keyword uint32
	finallyRecorded := false
	if !finally.IsNil() {
		search := body.Span().End
		if catches.Len() > 0 {
			search = catches.At(catches.Len() - 1).Span().End
		}
		keyword = nextToken(c.src, search)
		clauseSpan := c.index.span(ast.Span{Start: keyword, End: finally.Span().End})
		finallyID, finallyRecorded = c.record(statement.Span(), finallyShape{clause: clauseSpan})
		if finallyRecorded {
			c.current.unwind = append(c.current.unwind, unwindFrame{finally: true, id: finallyID})
		}
	}
	c.node(body.Node())
	for _, caught := range catches.All() {
		types := caught.Types()
		spans := make([]Span, types.Len())
		for index, name := range types.All() {
			spans[index] = c.index.span(name.Span())
		}
		id, recorded := c.record(caught.Span(), catchShape{types: spans})
		if recorded {
			for index := range types.Len() {
				c.site(id, catchSite, detail{part: catchType, index: index}, everywhere(types.At(0).Span())...)
			}
		}
		c.node(caught.Body().Node())
	}
	if finally.IsNil() {
		return
	}
	if finallyRecorded {
		c.current.unwind = c.current.unwind[:len(c.current.unwind)-1]
		c.site(finallyID, finallySite, wholeConstruct, everywhere(ast.Span{Start: keyword, End: finally.Span().Start + 1})...)
		c.site(finallyID, finallyEntrySite, wholeConstruct, everywhere(entry(finally))...)
	}
	c.node(finally.Node())
}

func entry(body ast.Block) ast.Span {
	for _, statement := range body.Stmts().All() {
		if isExecutable(statement) {
			return ast.Span{Start: body.Span().Start, End: entered(statement).End}
		}
	}
	return body.Span()
}

func entered(statement ast.Stmt) ast.Span {
	switch statement.Kind() {
	case ast.KindTry:
		return entry(ast.Narrow[ast.Try](statement).Body())
	case ast.KindDoWhile:
		return entered(ast.Narrow[ast.DoWhile](statement).Body())
	case ast.KindBlock:
		return entry(ast.Narrow[ast.Block](statement))
	case ast.KindIf:
		return ast.Narrow[ast.If](statement).Cond().Span()
	case ast.KindWhile:
		return ast.Narrow[ast.While](statement).Cond().Span()
	case ast.KindForeach:
		return ast.Narrow[ast.Foreach](statement).Subject().Span()
	case ast.KindSwitch:
		return ast.Narrow[ast.Switch](statement).Subject().Span()
	case ast.KindFor:
		return ast.Span{Start: statement.Span().Start, End: ast.Narrow[ast.For](statement).Body().Span().Start}
	}
	return statement.Span()
}
