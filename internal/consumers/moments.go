package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodToResponse        = "toResponse"
	phpThrowable            = "Throwable"
	laravelExceptionHandler = `Illuminate\Contracts\Debug\ExceptionHandler`
	laravelHandler          = `Illuminate\Foundation\Exceptions\Handler`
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
	onThrowOrReport = []moment{momentThrown, momentReported}
	onThrow         = []moment{momentThrown}
)

type moment uint8

const (
	momentThrown moment = iota
	momentReported
	momentResponded
	momentCount
)

var momentWords = [momentCount][]string{
	momentThrown:    {token.TextThrow, "throw_if", "throw_unless"},
	momentReported:  {"report", "report_if", "report_unless"},
	momentResponded: {token.TextReturn, token.TextFn, "abort", "abort_if", "abort_unless"},
}

var momentReadings = [momentCount]reading{momentThrown: readClassNames, momentReported: readClassNames, momentResponded: readObjects}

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
	onMoments(phpThrowable, exceptionReports, onThrowOrReport, ownInstance),
	onMoments(phpThrowable, exceptionRenders, onThrow, ownInstance),
	onMoments(laravelResponsable, []string{methodToResponse}, []moment{momentResponded, momentThrown}, ownInstance),
	onMoments(laravelHandler, handlerReports, onThrowOrReport, anyInstance),
	onMoments(laravelHandler, handlerRenders, onThrow, anyInstance),
	onMoments(laravelExceptionHandler, handledReports, onThrowOrReport, anyInstance),
	onMoments(laravelExceptionHandler, handledRenders, onThrow, anyInstance),
}

type functionHand struct {
	function string
	moment   moment
	classes  []string
}

var functionHands = []functionHand{
	{function: "abort", moment: momentThrown, classes: aborted},
	{function: "abort_if", moment: momentThrown, classes: aborted},
	{function: "abort_unless", moment: momentThrown, classes: aborted},
}

func (f *framework) handedByFunction(candidates []string) []occurrence {
	var found []occurrence
	for _, h := range functionHands {
		if slices.ContainsFunc(candidates, func(c string) bool { return strings.EqualFold(c, h.function) }) {
			found = append(found, met{moment: h.moment, classes: knownClasses(h.classes...)})
		}
	}
	return found
}

type HandedUse struct {
	Moment  moment
	Classes Classes
}

func (r HandedUse) word() string { return momentWords[r.Moment][0] }

func (r HandedUse) forCopy(user, parent string) Reference {
	r.Classes = r.Classes.forCopy(user, parent)
	return r
}

type met struct {
	moment  moment
	classes Classes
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
		return target.Typed, true
	}
	return at.classes.matching(func(class string) bool { return f.h.Exists(class) && m.runs.creates(f.h, class) })
}

func (m meets) needles(*framework) []string {
	needles := slices.Clone(momentWords[m.moment])
	for _, h := range handings {
		if h.moment == m.moment {
			needles = append(needles, h.function)
		}
	}
	for _, h := range functionHands {
		if h.moment == m.moment {
			needles = append(needles, h.function)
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
