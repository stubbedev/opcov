package analyzer

import (
	"fmt"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

type CallKind uint8

const (
	FunctionCall CallKind = iota
	MethodCall
	StaticCall
)

// Callee is a function, or a method if it has a Class.
type Callee struct {
	Class string
	Name  string
}

// Call is a call that an extension is asked about. Args are the types of what is given, and Names
// the names that arguments were given by.
type Call struct {
	Kind     CallKind
	Callee   Callee
	Receiver types.Type
	Args     []types.Type
	Names    []string
	Returns  types.Type
	Arena    *types.Arena
	Caller   Callee
	from     *Analyzer
	at       ast.Span
	args     []argument
	scope    *scope
	chain    ast.Expr
	param    types.Type
}

// Link is a call of the chain that a Call is made on.
type Link struct {
	Kind   CallKind
	Callee Callee
	Args   []types.Type
}

// Link gives the call k steps up a chain of calls, as with() in $x->with(1)->get(): 0 is the
// call itself.
func (c Call) Link(k int) (Link, bool) {
	if k == 0 {
		return Link{Kind: c.Kind, Callee: c.Callee, Args: c.Args}, true
	}
	l, ok := c.from.linkOf(c.chain, k, c.scope)
	c.from.showsTwin(l.Callee.Class, l.Args...)
	return l, ok
}

const (
	Receiver  = -1
	WholeCall = -2
)

const errUnformatted = "analyzer: %s is not a registered code and cannot be reported by an extension"

// Report adds an issue at argument arg of the call.
func (c Call) Report(code Code, arg int, values ...any) {
	c.report(code, arg, false, values...)
}

func (c Call) reportWhere(code Code, arg int, holds func(types.Type) bool) bool {
	if !c.from.allOf(c.Args[arg], holds) {
		return false
	}
	c.report(code, arg, !c.from.allOf(c.args[arg].native, holds), c.Args[arg].Describe())
	return true
}

func (c Call) report(code Code, arg int, documented bool, values ...any) {
	at := c.at
	if arg != WholeCall {
		at = c.args[arg].span
	}
	c.from.reportWith(Issue{Code: code, Span: at, documented: documented}, values)
}

// Span is that of the whole call.
func (c Call) Span() ast.Span { return c.at }

// File gives the file that holds the call.
func (c Call) File() Input { return c.from.input() }

// Guarded tells whether a condition before the call established g.
func (c Call) Guarded(g Guard) bool {
	var buf [foldBuffer]byte
	return c.scope.has(appendGuardKey(buf[:0], g))
}

func (a *Analyzer) reportFormatted(code Code, at ast.Span, values []any) {
	a.reportWith(Issue{Code: code, Span: at}, values)
}

func (a *Analyzer) reportWith(issue Issue, values []any) {
	if codeTable[issue.Code].shape != shapeFormatted {
		panic(fmt.Sprintf(errUnformatted, issue.Code))
	}
	if a.quiet > 0 || !a.enabled.has(issue.Code) {
		return
	}
	issue.name = fmt.Sprintf(codeTable[issue.Code].format, values...)
	a.report(issue)
}

func (a *Analyzer) input() Input {
	return Input{Tree: a.tree, Src: a.src.Text, Names: a.src.Names, Scan: a.file, Asks: a.asks.own}
}

type DeclarationKind uint8

const (
	ClassDeclaration DeclarationKind = iota
	MethodDeclaration
	FunctionDeclaration
)

// Declaration is what a DeclarationExtension checks.
type Declaration struct {
	Kind   DeclarationKind
	Class  codex.Class
	Member codex.Member
	Node   ast.Node
	from   *Analyzer
}

// Report adds an issue at a place in the file of the declaration.
func (d Declaration) Report(code Code, at ast.Span, values ...any) {
	d.from.reportFormatted(code, at, values)
}

// File gives the file that holds the declaration.
func (d Declaration) File() Input { return d.from.input() }

// Guard is a fact that a call found, as that a key is there: about the Subject, within a Topic
// that the extension names.
type Guard struct {
	Topic   string
	Subject string
}

// Narrowing says that an argument of a call has a Type if the call gave true or false, or that it
// has not if Negated. Link is the call of the chain that it was given to.
type Narrowing struct {
	Link    int
	Arg     int
	Type    types.Type
	Negated bool
}

// Targeted names the functions and methods that an extension is asked about.
type Targeted interface {
	Callees() []Callee
}

// ReturnTypeExtension tells what a call gives, where its declaration cannot.
type ReturnTypeExtension interface {
	Targeted
	ReturnType(c Call) (types.Type, bool)
}

// TypeSpecifyingExtension tells what is known of the arguments of a call by its result.
type TypeSpecifyingExtension interface {
	Targeted
	Specify(c Call, when codex.AssertKind) []Narrowing
}

// ParameterOutExtension tells what an argument that is passed by reference holds after a call.
type ParameterOutExtension interface {
	Targeted
	ParameterOut(c Call, arg int) (types.Type, bool)
}

// ParameterTypeExtension tells what a parameter takes in a particular call.
type ParameterTypeExtension interface {
	Targeted
	ParameterType(c Call, param int) (types.Type, bool)
}

// ClosureThisExtension tells what $this is in a closure that is given to a call.
type ClosureThisExtension interface {
	Targeted
	ClosureThis(c Call, arg int) (types.Type, bool)
}

// ClosureParamsExtension tells what a call gives to a closure that it takes.
type ClosureParamsExtension interface {
	Targeted
	ClosureParams(c Call, arg int) ([]types.Type, bool)
}

// MemberAccess is the use of a member by its Name on a Receiver.
type MemberAccess struct {
	Class    codex.Class
	Receiver types.Type
	Name     string
}

// ResolvedMethod is what a method that no class declares does: its signature, and the method that
// is really called.
type ResolvedMethod struct {
	Callable types.Type
	Callee   Callee
}

// MethodsExtension gives the methods that a class answers to without declaring them.
type MethodsExtension interface {
	Method(dst *types.Arena, x MemberAccess) (ResolvedMethod, bool)
}

// RefusingExtension tells of methods that a class does not have, though it has a __call().
type RefusingExtension interface {
	Refuses(dst *types.Arena, x MemberAccess) bool
}

// PropertiesExtension gives the properties that a class answers to without declaring them.
type PropertiesExtension interface {
	Property(dst *types.Arena, x MemberAccess) (types.Type, bool)
}

// PropertyTypeExtension tells the type of a declared property better than its declaration.
type PropertyTypeExtension interface {
	PropertyType(dst *types.Arena, x MemberAccess, declared types.Type) (types.Type, bool)
}

// ArrayAccessExtension names the ArrayAccess class whose offsets the objects of
// a type that does not extend it have.
type ArrayAccessExtension interface {
	ArrayAccess(k codex.Class) (codex.Class, bool)
}

// GenericsExtension tells how many type arguments a class takes that declares
// no templates itself.
type GenericsExtension interface {
	TypeArguments(k codex.Class) int
}

// GlobalsExtension gives the types of global variables.
type GlobalsExtension interface {
	Global(dst *types.Arena, name string) (types.Type, bool)
}

// ContractExtension tells of functions whose parameters are given by what calls them, so that one
// that is not used is no issue.
type ContractExtension interface {
	Contracted(fn Callee) bool
}

// SelfOutExtension tells what an object is after a call of its method.
type SelfOutExtension interface {
	Targeted
	SelfOut(c Call) (types.Type, bool)
}

// CallCheckExtension reports issues of its own about calls.
type CallCheckExtension interface {
	Targeted
	CheckCall(c Call)
}

// GuardingExtension tells which facts hold if a call gave true or false.
type GuardingExtension interface {
	Targeted
	Guards(c Call, when codex.AssertKind) []Guard
}

// DeclarationExtension reports issues of its own about classes and members.
type DeclarationExtension interface {
	CheckDeclaration(d Declaration)
}

// Extensions are the extensions of an analyzer by what they are asked.
type Extensions struct {
	ReturnTypes    []ReturnTypeExtension
	ParameterOuts  []ParameterOutExtension
	ParameterTypes []ParameterTypeExtension
	Specifiers     []TypeSpecifyingExtension
	ClosureThis    []ClosureThisExtension
	ClosureParams  []ClosureParamsExtension
	SelfOuts       []SelfOutExtension
	Methods        []MethodsExtension
	Refusals       []RefusingExtension
	Properties     []PropertiesExtension
	PropertyTypes  []PropertyTypeExtension
	ArrayAccesses  []ArrayAccessExtension
	Generics       []GenericsExtension
	Globals        []GlobalsExtension
	Contracts      []ContractExtension
	Checks         []CallCheckExtension
	Guards         []GuardingExtension
	Declarations   []DeclarationExtension
}

func join(sets ...Extensions) Extensions {
	var out Extensions
	for _, s := range sets {
		out.ReturnTypes = append(out.ReturnTypes, s.ReturnTypes...)
		out.ParameterOuts = append(out.ParameterOuts, s.ParameterOuts...)
		out.ParameterTypes = append(out.ParameterTypes, s.ParameterTypes...)
		out.Specifiers = append(out.Specifiers, s.Specifiers...)
		out.ClosureThis = append(out.ClosureThis, s.ClosureThis...)
		out.ClosureParams = append(out.ClosureParams, s.ClosureParams...)
		out.SelfOuts = append(out.SelfOuts, s.SelfOuts...)
		out.Methods = append(out.Methods, s.Methods...)
		out.Refusals = append(out.Refusals, s.Refusals...)
		out.Properties = append(out.Properties, s.Properties...)
		out.PropertyTypes = append(out.PropertyTypes, s.PropertyTypes...)
		out.ArrayAccesses = append(out.ArrayAccesses, s.ArrayAccesses...)
		out.Generics = append(out.Generics, s.Generics...)
		out.Globals = append(out.Globals, s.Globals...)
		out.Contracts = append(out.Contracts, s.Contracts...)
		out.Checks = append(out.Checks, s.Checks...)
		out.Guards = append(out.Guards, s.Guards...)
		out.Declarations = append(out.Declarations, s.Declarations...)
	}
	return out
}

type hooked[E any] struct {
	class string
	ext   E
}

type targets[E any] struct {
	functions map[string][]E
	methods   map[string][]hooked[E]
}

func prepare[E Targeted](exts []E) targets[E] {
	var t targets[E]
	for _, e := range exts {
		for _, c := range e.Callees() {
			key := token.ToLowerASCII(c.Name)
			if c.Class == token.TextNone {
				if t.functions == nil {
					t.functions = map[string][]E{}
				}
				t.functions[key] = append(t.functions[key], e)
				continue
			}
			if t.methods == nil {
				t.methods = map[string][]hooked[E]{}
			}
			t.methods[key] = append(t.methods[key], hooked[E]{c.Class, e})
		}
	}
	return t
}

func (t *targets[E]) appendMatching(out []E, k codex.Class, lower []byte) []E {
	if t.methods == nil {
		return out
	}
	return appendExtending(appendExtending(out, t.methods[string(lower)], k), t.methods[token.TextNone], k)
}

func appendExtending[E any](out []E, hooked []hooked[E], k codex.Class) []E {
	for _, h := range hooked {
		if k.Extends(h.class) {
			out = append(out, h.ext)
		}
	}
	return out
}

func (t *targets[E]) hooked(kind CallKind) bool {
	if kind == FunctionCall {
		return t.functions != nil
	}
	return t.methods != nil
}

func (t *targets[E]) appendCalled(out []E, kind CallKind, k codex.Class, lower []byte) []E {
	if kind == FunctionCall {
		return append(out, t.functions[string(lower)]...)
	}
	return t.appendMatching(out, k, lower)
}

type numbered struct {
	CallCheckExtension
	n int
}

type hooks struct {
	returns        targets[ReturnTypeExtension]
	parameterOuts  targets[ParameterOutExtension]
	parameterTypes targets[ParameterTypeExtension]
	specifiers     targets[TypeSpecifyingExtension]
	guards         targets[GuardingExtension]
	closures       targets[ClosureThisExtension]
	closureParams  targets[ClosureParamsExtension]
	selfOuts       targets[SelfOutExtension]
	checks         targets[numbered]
	methods        []MethodsExtension
	refusals       []RefusingExtension
	properties     []PropertiesExtension
	propertyTypes  []PropertyTypeExtension
	arrayAccesses  []ArrayAccessExtension
	generics       []GenericsExtension
	globals        []GlobalsExtension
	contracts      []ContractExtension
	declarations   []DeclarationExtension
	lower          []byte
	matched        []ReturnTypeExtension
	writing        []ParameterOutExtension
	retyping       []ParameterTypeExtension
	noted          []TypeSpecifyingExtension
	guarding       []GuardingExtension
	bound          []ClosureThisExtension
	typing         []ClosureParamsExtension
	outs           []SelfOutExtension
	checking       []numbered
	ran            []int
	ranFrom        int
	names          []string
	linked         []types.Type
}

func newHooks(e Extensions) hooks {
	checks := make([]numbered, len(e.Checks))
	for i, c := range e.Checks {
		checks[i] = numbered{c, i}
	}
	return hooks{
		returns: prepare(e.ReturnTypes), parameterOuts: prepare(e.ParameterOuts), parameterTypes: prepare(e.ParameterTypes), specifiers: prepare(e.Specifiers), guards: prepare(e.Guards), closures: prepare(e.ClosureThis),
		closureParams: prepare(e.ClosureParams),
		selfOuts:      prepare(e.SelfOuts), checks: prepare(checks),
		methods: e.Methods, refusals: e.Refusals, properties: e.Properties, propertyTypes: e.PropertyTypes, arrayAccesses: e.ArrayAccesses, generics: e.Generics, globals: e.Globals, contracts: e.Contracts,
		declarations: e.Declarations,
	}
}

func (h *hooks) lowered(name string) []byte {
	h.lower = token.AppendLowerASCII(h.lower[:0], name)
	return h.lower
}

func (a *Analyzer) hookCall(c Call, args []argument, at ast.Span) Call {
	h := &a.hooks
	typed, named := len(a.typeBuf), len(h.names)
	for _, arg := range args {
		a.typeBuf = append(a.typeBuf, arg.typ)
		h.names = append(h.names, arg.name)
	}
	c.Receiver = boundReceiver(c.Receiver)
	c.Args, c.Names = a.typeBuf[typed:len(a.typeBuf):len(a.typeBuf)], h.names[named:len(h.names):len(h.names)]
	a.showsTwin(c.Callee.Class, c.Receiver, c.Returns)
	a.showsTwin(c.Callee.Class, c.Args...)
	c.Arena, c.Caller, c.from, c.at, c.args, c.scope, c.chain = a.arena, a.caller(), a, at, args, a.callScope, a.callObject
	return c
}

type callFrame struct {
	scope  *scope
	object ast.Expr
	ran    int
	linked int
}

// enterCall starts a call on the object, if it has one.
func (a *Analyzer) enterCall(object ast.Expr, s *scope) callFrame {
	outer := callFrame{a.callScope, a.callObject, a.hooks.ranFrom, len(a.hooks.linked)}
	a.callScope, a.callObject, a.hooks.ranFrom = s, object, len(a.hooks.ran)
	return outer
}

func (a *Analyzer) leaveCall(outer callFrame) {
	a.hooks.ran = a.hooks.ran[:a.hooks.ranFrom]
	a.hooks.linked = a.hooks.linked[:outer.linked]
	a.callScope, a.callObject, a.hooks.ranFrom = outer.scope, outer.object, outer.ran
}

func (a *Analyzer) checkCall(c Call, k codex.Class, args []argument, at ast.Span) {
	h := &a.hooks
	if a.quiet > 0 || !h.checks.hooked(c.Kind) {
		return
	}
	mark := len(h.checking)
	defer func() { h.checking = h.checking[:mark] }()
	h.checking = h.checks.appendCalled(h.checking, c.Kind, k, h.lowered(c.Callee.Name))
	if len(h.checking) == mark {
		return
	}
	c = a.hookCall(c, args, at)
	defer a.dropCall(c)
	for _, e := range h.checking[mark:] {
		if slices.Contains(h.ran[h.ranFrom:], e.n) {
			continue
		}
		h.ran = append(h.ran, e.n)
		e.CheckCall(c)
	}
}

func (a *Analyzer) parameterOutHooks(c Call, k codex.Class, args []argument, at ast.Span) {
	h := &a.hooks
	if !h.parameterOuts.hooked(c.Kind) {
		return
	}
	mark := len(h.writing)
	defer func() { h.writing = h.writing[:mark] }()
	h.writing = h.parameterOuts.appendCalled(h.writing, c.Kind, k, h.lowered(c.Callee.Name))
	if len(h.writing) == mark {
		return
	}
	c = a.hookCall(c, args, at)
	defer a.dropCall(c)
	for i, arg := range args {
		for _, e := range h.writing[mark:] {
			t, ok := e.ParameterOut(c, i)
			if !ok {
				continue
			}
			out := documented(t)
			if own, rewrites := e.(builtinWriting); rewrites {
				out = own.rewritten(c, i, arg.valued, t)
			}
			if arg.variable == token.TextNone {
				a.willOverwrite(arg.value, out)
			} else {
				a.outs = append(a.outs, written{variable: arg.variable, at: arg.span, valued: out, extended: a.keepsItems(c.Callee.Name)})
			}
			break
		}
	}
}

func (a *Analyzer) checkDeclaration(d Declaration) {
	d.from = a
	for _, e := range a.hooks.declarations {
		e.CheckDeclaration(d)
	}
}

func (a *Analyzer) dropCall(c Call) {
	a.typeBuf = a.typeBuf[:len(a.typeBuf)-len(c.Args)]
	a.hooks.names = a.hooks.names[:len(a.hooks.names)-len(c.Names)]
}

func (a *Analyzer) caller() Callee {
	var c Callee
	switch {
	case a.fn.trait != codex.Class{}:
		c.Class = a.fn.trait.Name()
	case a.fn.inClass:
		c.Class = a.fn.class.Name()
	}
	if a.fn.member != (codex.Member{}) {
		c.Name = a.fn.member.Name()
	}
	return c
}
