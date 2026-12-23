package consumers

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	classCarbonMacro      = `Carbon\Traits\Macro`
	classAuthManager      = `Illuminate\Auth\AuthManager`
	classExceptions       = `Illuminate\Foundation\Configuration\Exceptions`
	classExceptionHandler = `Illuminate\Foundation\Exceptions\Handler`

	propertyMacros = "macros"
	methodMacro    = index.MethodMacro
	methodMixin    = "mixin"
	methodExtend   = index.MethodExtend
	methodGet      = "get"
	functionConfig = "config"
	functionMake   = "resolve"

	atTopLevel        = "the file's top level"
	registersDriver   = "a driver"
	registersMixin    = "a mixin"
	unattributedError = " on a receiver opcov cannot type, so the code it registers has no consumers"
	registersWord     = " registers "
	noArguments       = "()"
)

type registrationKind uint8

const (
	registersMacros registrationKind = iota
	registersMethods
	registersDrivers
	registersGuards
	registersUserProviders
	registersExceptions
	registersServers
)

type registrar struct {
	kind     registrationKind
	handling exceptionHandling
	filtered bool
	served   transport
}

var registrars = map[string]registrar{
	methodMacro:              {kind: registersMacros},
	methodMixin:              {kind: registersMethods},
	methodExtend:             {kind: registersDrivers},
	"addconnector":           {kind: registersDrivers},
	index.MethodRequest:      {kind: registersGuards},
	index.MethodUsers:        {kind: registersUserProviders},
	"reportable":             {kind: registersExceptions, handling: reported, filtered: true},
	"report":                 {kind: registersExceptions, handling: reported, filtered: true},
	"renderable":             {kind: registersExceptions, handling: rendered, filtered: true},
	"render":                 {kind: registersExceptions, handling: rendered, filtered: true},
	"map":                    {kind: registersExceptions, handling: reportedAndRendered, filtered: true},
	"throttle":               {kind: registersExceptions, handling: reported, filtered: true},
	"throttleusing":          {kind: registersExceptions, handling: reported, filtered: true},
	"context":                {kind: registersExceptions, handling: reported},
	"buildcontextusing":      {kind: registersExceptions, handling: reported},
	"dontreportwhen":         {kind: registersExceptions, handling: reported},
	"respond":                {kind: registersExceptions, handling: rendered},
	"respondusing":           {kind: registersExceptions, handling: rendered},
	"shouldrenderjsonwhen":   {kind: registersExceptions, handling: rendered},
	transportNames[webMCP]:   {kind: registersServers, served: webMCP},
	transportNames[localMCP]: {kind: registersServers, served: localMCP},
}

type runner struct{ class, member string }

func (r runner) ref() memberRef { return refOf(r.class, r.member) }

func (r runner) String() string {
	switch {
	case r.class != "":
		return r.class + token.TextDoubleColon + r.member
	case r.member != "":
		return r.member + noArguments
	}
	return atTopLevel
}

type registeredDriver struct {
	kind      registrationKind
	manager   string
	name      *string
	configKey string
}

type registration struct {
	runs    runner
	closure ast.Span
	entry   EntryPoint
	driver  registeredDriver
	mixin   mixesIn
}

type mixed struct {
	method memberRef
	by     rebinding
}

type registered struct {
	entries []registration
	serving []serving
	macros  []macroClosure
	mixed   []mixed
	names   []registeredName
	untyped []string
}

func (r *registered) unattributed(by runner, what string) {
	r.untyped = append(r.untyped, by.String()+registersWord+what+unattributedError)
}

type registeringCall struct {
	object    ast.Expr
	receivers Classes
	args      ast.ArgList
}

func (r registeringCall) static() bool { return r.object.IsNil() }

func (r registeringCall) argument(at int) (ast.Expr, bool) { return argumentAt(r.args, at) }

func argumentAt(list ast.ArgList, at int) (ast.Expr, bool) {
	args := list.Args()
	if at >= args.Len() || args.At(at).Placeholder() || args.At(at).Unpack() {
		return ast.Expr{}, false
	}
	return args.At(at).Value(), true
}

func (c *collector) registers(member string, call registeringCall) {
	r, ok := fold.Lookup(registrars, member)
	if !ok {
		return
	}
	named := call.receivers
	call.receivers = c.registrarsOf(call)
	switch r.kind {
	case registersMacros:
		c.registersMacro(call, named)
	case registersMethods:
		c.registersMixin(call, named)
	case registersDrivers, registersGuards, registersUserProviders:
		c.registersDriver(call, r.kind)
	case registersExceptions:
		c.registersException(call, r)
	case registersServers:
		c.registersServer(call, r.served)
	}
}

func (c *collector) registrarsOf(call registeringCall) Classes {
	receivers := c.concrete(call.receivers)
	if len(receivers.Known) == 0 && !call.static() {
		if class, ok := c.boundTo(call.object); ok {
			return knownClasses(class)
		}
	}
	roots := Classes{Open: receivers.Open}
	for _, class := range receivers.Known {
		root, ok := c.h.FacadeRoot(class)
		switch {
		case ok:
			roots.Known = append(roots.Known, root)
		case c.isA(class, index.ClassFacade):
			roots.Open = true
		default:
			roots.Known = append(roots.Known, c.h.Canonical(class))
		}
	}
	return roots.with(roots.Known)
}

func (c *collector) isA(class, ancestor string) bool {
	return c.h.Exists(class) && c.h.Exists(ancestor) && c.h.Is(class, ancestor)
}

func (c *collector) boundTo(e ast.Expr) (string, bool) {
	switch e.Kind() {
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		if fetch.Dim().IsNil() || !c.container(fetch.Array()) {
			return "", false
		}
		return c.boundKey(fetch.Dim())
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		if name, ok := c.memberName(call.Name()); !ok || !listed([]string{methodMake, methodGet}, name) || !c.container(call.Object()) {
			return "", false
		}
		return c.boundArgument(call.Args())
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		if !c.calls(call, functionApp) && !c.calls(call, functionMake) {
			return "", false
		}
		return c.boundArgument(call.Args())
	}
	return "", false
}

func (c *collector) container(e ast.Expr) bool {
	receivers, _ := c.receiver(e)
	_, ok := receivers.matching(func(class string) bool { return c.isA(class, laravelContainer) })
	return ok && len(receivers.Known) > 0
}

func (c *collector) calls(call ast.Call, function string) bool {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return false
	}
	candidates, ok := c.source.Candidates(fetch.Name(), names.Function)
	return ok && listed(candidates, function)
}

func (c *collector) boundArgument(args ast.ArgList) (string, bool) {
	if args.Args().Len() == 0 {
		return "", false
	}
	return c.boundKey(args.Args().At(0).Value())
}

func (c *collector) boundKey(e ast.Expr) (string, bool) {
	key, ok := ast.StringValue(e, c.source.Src)
	if !ok {
		return "", false
	}
	return c.h.Bound(key)
}

func closureSpan(e ast.Expr) ast.Span {
	if e.Kind() == ast.KindClosure || e.Kind() == ast.KindArrowFunction {
		return e.Span()
	}
	return ast.Span{}
}

func (c *collector) callbackRunners(e ast.Expr) []runner {
	if closureSpan(e) != (ast.Span{}) {
		return []runner{c.runs}
	}
	references := c.callable(e)
	if partiallyApplied(e) {
		references = c.valueCallable(c.typeOf(e.ID()))
	}
	var found []runner
	for _, reference := range references {
		switch r := reference.(type) {
		case MethodUse:
			found = append(found, c.methodRunners(r.Receivers, r.Member)...)
		case StaticUse:
			found = append(found, c.methodRunners(r.Receivers, r.Member)...)
		case FunctionUse:
			if name, _, ok := c.declaredFunction(r.Candidates); ok {
				found = append(found, runner{member: name})
			}
		}
	}
	return found
}

func (c *collector) methodRunners(receivers Classes, method string) []runner {
	var found []runner
	for _, class := range c.concrete(receivers).Known {
		if lookup, ok := c.h.Lookup(target.Method, class, method); ok {
			found = append(found, runner{class: lookup.Declaring().Name(), member: lookup.Name()})
		}
	}
	return found
}

func (c *collector) staticHolders(call registeringCall, named Classes) []string {
	if !call.static() {
		return nil
	}
	return c.concrete(named).Known
}

func (c *collector) registersMacro(call registeringCall, named Classes) {
	name, hasName := call.argument(0)
	if !hasName {
		return
	}
	literal, isLiteral := c.literal(name)
	var naming naming = unreadName{}
	if isLiteral {
		naming = literalName(literal)
	}
	c.registered.names = append(c.registered.names, registeredName{holders: c.staticHolders(call, named), naming: naming})
	callback, given := call.argument(1)
	if !given {
		return
	}
	macro := c.macroOn(call)
	if isLiteral {
		macro.Name = &literal
		c.macroClosure(literal, call.receivers, callback)
	} else {
		macro.Resolution = target.ByName
	}
	for _, runs := range c.callbackRunners(callback) {
		c.registered.entries = append(c.registered.entries, registration{runs: runs, closure: closureSpan(callback), entry: macro})
	}
}

func (c *collector) literal(e ast.Expr) (string, bool) {
	texts := literalTexts(c.typeOf(e.ID()))
	if len(texts) == 1 && c.typeOf(e.ID()).Kind() != types.KindUnion {
		return texts[0], true
	}
	return ast.StringValue(e, c.source.Src)
}

func (c *collector) macroOn(call registeringCall) macroEntry {
	stores := make([]string, 0, len(call.receivers.Known))
	inherited := false
	for _, class := range call.receivers.Known {
		if store, ok := macroStore(c.h, class); ok {
			stores = append(stores, store)
		}
		if _, ok := c.h.Declaring(target.Method, class, methodMacro); !ok {
			inherited = true
		}
	}
	macro := macroEntry{kinded: kindOf(entryMacro), Classes: sortedSet(stores)}
	switch {
	case call.receivers.Open || len(stores) == 0 || len(stores) != len(call.receivers.Known):
		macro.Classes, macro.Resolution = []string{}, target.ByName
	case !call.static() && inherited:
		macro.Resolution = target.ByName
	}
	return macro
}

func macroStore(h *index.Hierarchy, class string) (string, bool) {
	if h.Exists(class) && h.UsesTrait(class, classCarbonMacro) {
		return classCarbonMacro, true
	}
	declaring, ok := h.Declaring(target.Property, class, propertyMacros)
	if !ok {
		return "", false
	}
	if user, copied := traitUser(h, class, declaring); copied {
		return user, true
	}
	return declaring, true
}

func (c *collector) registersMixin(call registeringCall, named Classes) {
	mixin, ok := call.argument(0)
	if !ok {
		return
	}
	mixedIn := c.concrete(c.classes(mixin.ID()))
	holders := c.staticHolders(call, named)
	if mixedIn.Open || len(mixedIn.Known) == 0 {
		c.registered.names = append(c.registered.names, registeredName{holders: holders, naming: unreadName{}})
		c.registered.unattributed(c.runs, registersMixin)
		return
	}
	for _, class := range mixedIn.Known {
		c.registered.names = append(c.registered.names, registeredName{holders: holders, naming: mixinName(class)})
	}
	macro := c.macroOn(call)
	by := rebinding{}
	if holder, ok := call.receivers.one(); ok {
		by = rebindsTo(holder)
	}
	for _, class := range mixedIn.Known {
		k, ok := c.h.Class(class)
		if !ok {
			continue
		}
		for m := range k.Members() {
			if m.Member().Kind() != symbols.Method || m.Visibility() == symbols.Private {
				continue
			}
			name := m.Name()
			c.registered.mixed = append(c.registered.mixed, mixed{method: refOf(m.Declaring().Name(), name), by: by})
			macro.Name = &name
			c.registered.entries = append(c.registered.entries, registration{
				runs: runner{class: m.Declaring().Name(), member: name}, entry: macro, mixin: mixesIn{holders: holders, mixin: class},
			})
		}
	}
}

func (c *collector) registersDriver(call registeringCall, kind registrationKind) {
	name, named := call.argument(0)
	callback, given := call.argument(1)
	if !named || !given {
		return
	}
	runs := c.callbackRunners(callback)
	if len(runs) == 0 {
		return
	}
	if len(call.receivers.Known) == 0 {
		c.registered.unattributed(c.runs, registersDriver)
		return
	}
	entry := driverEntry{kinded: kindOf(entryDriver)}
	driver := registeredDriver{kind: kind}
	if literal, ok := c.literal(name); ok {
		entry.Driver, driver.name = &literal, &literal
	} else {
		entry.Resolution = target.ByName
		driver.configKey, _ = configKey(c.codexSource(), name)
	}
	for _, class := range call.receivers.Known {
		family, ok := familyOf(c.h, class)
		if !ok || kind != registersDrivers && family != &authFamily {
			continue
		}
		entry.Manager, driver.manager = family.manager, class
		for _, r := range runs {
			c.registered.entries = append(c.registered.entries, registration{runs: r, closure: closureSpan(callback), entry: entry, driver: driver})
		}
	}
}

func (c *collector) registersException(call registeringCall, r registrar) {
	callback, ok := call.argument(0)
	if !ok || !slices.ContainsFunc(call.receivers.Known, func(class string) bool {
		return c.isA(class, classExceptions) || c.isA(class, classExceptionHandler)
	}) {
		return
	}
	for _, runs := range c.callbackRunners(callback) {
		entry := exceptionEntry{kinded: kindOf(entryException), Handles: r.handling, Exceptions: []string{}}
		if r.filtered {
			handled := c.handled(callback, runs)
			if handled.Open || len(handled.Known) == 0 {
				entry.Resolution = target.ByName
			} else {
				entry.Exceptions = handled.Known
			}
		}
		c.registered.entries = append(c.registered.entries, registration{runs: runs, closure: closureSpan(callback), entry: entry})
	}
}

func (c *collector) handled(callback ast.Expr, runs runner) Classes {
	if t := c.typeOf(callback.ID()); !t.IsNil() && t.Kind() == types.KindCallable && t.Len() > 0 {
		return classesOf(t.At(0).ParamType(), c.this(), readObjects)
	}
	lookup, ok := c.h.Lookup(target.Method, runs.class, runs.member)
	if !ok {
		return unknownClasses()
	}
	for param := range lookup.Params() {
		return classesOf(param.Type(), runs.class, readObjects)
	}
	return unknownClasses()
}
