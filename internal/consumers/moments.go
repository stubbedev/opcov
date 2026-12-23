package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/evaluate"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodToResponse         = "toResponse"
	phpThrowable             = "Throwable"
	laravelExceptionHandler  = `Illuminate\Contracts\Debug\ExceptionHandler`
	laravelHandler           = `Illuminate\Foundation\Exceptions\Handler`
	laravelFormRequest       = `Illuminate\Foundation\Http\FormRequest`
	laravelValidatesResolved = `Illuminate\Contracts\Validation\ValidatesWhenResolved`
	laravelValidatesTrait    = `Illuminate\Validation\ValidatesWhenResolvedTrait`
	laravelAppFacade         = `Illuminate\Support\Facades\App`
	laravelAppAlias          = `App`
	laravelContainer         = evaluate.ClassContainer
)

var (
	exceptionReports = []string{"report", "context", "getInnerException"}
	exceptionRenders = []string{"render"}
	handlerReports   = []string{
		"report", "mapException", "shouldntReport", "throttle", "reportThrowable", "newLogger", "mapLogLevel",
		"buildExceptionContext", "buildContextForException", "exceptionContext", "context",
	}
	handlerRenders = []string{
		"render", "renderForConsole", "finalizeRenderedResponse", "prepareException", "renderViaCallbacks", "unauthenticated",
		"convertValidationExceptionToResponse", "invalid", "invalidJson", "shouldReturnJson", "renderExceptionResponse",
		"prepareResponse", "prepareJsonResponse", "isHttpException", "convertExceptionToResponse", "toIlluminateResponse",
		"renderHttpException", "renderExceptionContent", "renderExceptionWithCustomRenderer", "renderExceptionWithSymfony",
		"registerErrorViewPaths", "getHttpExceptionView", "convertExceptionToArray",
	}
	handledReports = []string{"report"}
	handledRenders = []string{"render", "renderForConsole"}
	aborted        = []string{
		`Symfony\Component\HttpKernel\Exception\HttpException`,
		`Symfony\Component\HttpKernel\Exception\NotFoundHttpException`,
		`Illuminate\Http\Exceptions\HttpResponseException`,
	}
	validated = []string{"validateResolved"}
	validates = []string{
		"prepareForValidation", "passesAuthorization", "authorize", "failedAuthorization", "getValidatorInstance", "validator",
		"isPrecognitive", "failedValidation", "passedValidation",
	}
	formRequestHooks = []string{
		"setContainer", "setRedirector", "configureFromAttributes", "nearestClassWithAttribute", "withValidator", "after",
		"shouldFailOnUnknownFields", "validateNoUnknownFields", "setValidator", "createDefaultValidator", "validationRules", "rules",
		"validationData", "messages", "attributes", "filterPrecognitiveRules", "getRedirectUrl",
	}
	resourceHooks = []string{
		methodToArray, "toAttributes", "resolveResourceData", "resolve", "with", "withResponse", "jsonOptions",
		"paginationInformation", methodToResponse, methodJSONSerialize,
	}
	resolvers       = []string{"make", "makeWith", "get"}
	onResolve       = []moment{momentResolved}
	onThrowOrReport = []moment{momentThrown, momentReported}
	onThrow         = []moment{momentThrown}
)

type moment uint8

const (
	momentResolved moment = iota
	momentThrown
	momentReported
	momentResponded
	momentCount
)

var momentWords = [momentCount][]string{
	momentThrown:    {token.TextThrow, "throw_if", "throw_unless"},
	momentReported:  {"report", "report_if", "report_unless"},
	momentResponded: {token.TextReturn, token.TextFn, "abort", "abort_if", "abort_unless"},
}

var momentReadings = [momentCount]reading{momentResolved: readObjects, momentThrown: readClassNames, momentReported: readClassNames, momentResponded: readObjects}

type handing struct {
	function  string
	position  int
	parameter string
	moment    moment
}

var handings = []handing{
	{function: "throw_if", position: 1, parameter: "exception", moment: momentThrown},
	{function: "throw_unless", position: 1, parameter: "exception", moment: momentThrown},
	{function: "report", position: 0, parameter: "exception", moment: momentReported},
	{function: "report_if", position: 1, parameter: "exception", moment: momentReported},
	{function: "report_unless", position: 1, parameter: "exception", moment: momentReported},
	{function: "abort", position: 0, parameter: "code", moment: momentResponded},
	{function: "abort_if", position: 1, parameter: "code", moment: momentResponded},
	{function: "abort_unless", position: 1, parameter: "code", moment: momentResponded},
}

type subject uint8

const (
	ownInstance subject = iota
	anyInstance
	everyInstance
)

type momentHook struct {
	hooked  hooked
	moments []moment
	subject subject
}

func onMoments(requires string, members []string, moments []moment, s subject) momentHook {
	return momentHook{hooked: hooked{requires: []string{requires}, members: members}, moments: moments, subject: s}
}

var momentHooks = []momentHook{
	onMoments(laravelValidatesResolved, validated, onResolve, ownInstance),
	onMoments(laravelValidatesTrait, validates, onResolve, ownInstance),
	onMoments(laravelFormRequest, formRequestHooks, onResolve, ownInstance),
	onMoments(phpThrowable, exceptionReports, onThrowOrReport, ownInstance),
	onMoments(phpThrowable, exceptionRenders, onThrow, ownInstance),
	onMoments(laravelResponsable, []string{methodToResponse}, []moment{momentResponded, momentThrown}, ownInstance),
	onMoments(laravelJSONResource, resourceHooks, []moment{momentResponded}, ownInstance),
	onMoments(laravelHandler, handlerReports, onThrowOrReport, anyInstance),
	onMoments(laravelHandler, handlerRenders, onThrow, anyInstance),
	onMoments(laravelExceptionHandler, handledReports, onThrowOrReport, anyInstance),
	onMoments(laravelExceptionHandler, handledRenders, onThrow, anyInstance),
}

type handedClasses func(argument) []string

func fixed(classes []string) handedClasses { return func(argument) []string { return classes } }

func argumentNames(a argument) []string { return a.names }

type functionHand struct {
	function string
	moment   moment
	classes  handedClasses
}

var functionHands = []functionHand{
	{function: "app", moment: momentResolved, classes: argumentNames},
	{function: "resolve", moment: momentResolved, classes: argumentNames},
	{function: "abort", moment: momentThrown, classes: fixed(aborted)},
	{function: "abort_if", moment: momentThrown, classes: fixed(aborted)},
	{function: "abort_unless", moment: momentThrown, classes: fixed(aborted)},
}

type methodHand struct {
	class   string
	methods []string
	moment  moment
}

var methodHands = []methodHand{
	{class: laravelContainer, methods: resolvers, moment: momentResolved},
	{class: laravelAppFacade, methods: resolvers, moment: momentResolved},
}

func handedMet(m moment, classes []string, r target.Resolution, scope index.Scope) []occurrence {
	if len(classes) == 0 {
		return nil
	}
	return []occurrence{met{moment: m, classes: knownClasses(classes...), resolution: r, scope: scope}}
}

func (f *framework) handedByFunction(candidates []string, arg argument, scope index.Scope) []occurrence {
	var found []occurrence
	for _, h := range functionHands {
		if listed(candidates, h.function) {
			found = append(found, handedMet(h.moment, h.classes(arg), target.Typed, scope)...)
		}
	}
	return found
}

func (f *framework) handedByMethod(member string, receivers Classes, arg argument, scope index.Scope) []occurrence {
	var found []occurrence
	for _, h := range methodHands {
		if !listed(h.methods, member) {
			continue
		}
		if r, ok := anyIs(f.h, receivers, h.class); ok {
			found = append(found, handedMet(h.moment, arg.names, r, scope)...)
		}
	}
	return found
}

type HandedUse struct {
	Moment  moment
	Classes Classes
}

func (r HandedUse) appendWords(words []string) []string {
	if named := momentWords[r.Moment]; len(named) > 0 {
		return append(words, named[0])
	}
	return append(words, firstShortName(r.Classes.Known))
}

func (r HandedUse) forCopy(user, parent string) Reference {
	r.Classes = r.Classes.forCopy(user, parent)
	return r
}

type met struct {
	moment     moment
	classes    Classes
	resolution target.Resolution
	scope      index.Scope
}

func (met) occurs() {}

type meets struct {
	moment  moment
	runs    runs
	subject subject
}

func (m meets) reached(f *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(met)
	if !ok || at.moment != m.moment {
		return 0, false
	}
	if m.subject == anyInstance {
		return at.resolution, true
	}
	r, ok := at.classes.matching(func(class string) bool {
		if m.subject == everyInstance {
			return f.h.Exists(class) && f.h.Exists(m.runs.class) && f.h.Is(class, m.runs.class)
		}
		return f.h.Exists(class) && m.runs.creates(f.h, class)
	})
	return r.Max(at.resolution), ok
}

func (m moment) needles() []string {
	needles := slices.Clone(momentWords[m])
	for _, h := range handings {
		if h.moment == m {
			needles = append(needles, h.function)
		}
	}
	for _, h := range functionHands {
		if h.moment == m {
			needles = append(needles, h.function)
		}
	}
	for _, h := range methodHands {
		if h.moment == m {
			needles = append(needles, h.methods...)
		}
	}
	return needles
}

func (m meets) needles(f *framework) []string {
	needles := m.moment.needles()
	if m.moment == momentResolved && m.subject != anyInstance {
		for _, class := range f.h.Runtimes(m.runs.class) {
			needles = append(needles, index.ShortName(class))
		}
	}
	return needles
}

func (f *framework) metHooks(class, method string) []trigger {
	var found []trigger
	for _, h := range momentHooks {
		if !f.hooked([]hooked{h.hooked}, class, method) {
			continue
		}
		occasions := make([]occasion, 0, len(h.moments))
		for _, m := range h.moments {
			occasions = append(occasions, meets{moment: m, runs: runs{class: class, method: method}, subject: h.subject})
		}
		found = append(found, trigger{occasions: occasions, resolution: target.Typed})
	}
	return found
}

func (c *collector) handed(m moment, value ast.Expr) (HandedUse, bool) {
	classes := classesOf(c.typeOf(value.ID()), c.this(), momentReadings[m])
	return HandedUse{Moment: m, Classes: classes}, len(classes.Known) > 0 || classes.Open
}

func (c *collector) hand(m moment, value ast.Expr) {
	if reference, ok := c.handed(m, value); ok {
		c.push(value.Node(), reference)
	}
}

func (c *collector) handedArguments(function string, args ast.ArgList) {
	for _, h := range handings {
		if !strings.EqualFold(function, h.function) {
			continue
		}
		if value, ok := scripts.Argument(args, c.source.Src, h.position, h.parameter); ok {
			c.hand(h.moment, value)
		}
	}
}
