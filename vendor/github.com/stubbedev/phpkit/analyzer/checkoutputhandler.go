package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	functionObClean             = "ob_clean"
	functionObFlush             = "ob_flush"
	functionPhpinfo             = "phpinfo"
	functionHighlightFile       = "highlight_file"
	functionShowSource          = "show_source"
	functionPhpStripped         = "php_strip_whitespace"
	functionOutputAddRewriteVar = "output_add_rewrite_var"
)

// buffering tells which calls of a function use an output buffer.
type buffering uint8

const (
	buffersAlways buffering = iota + 1
	buffersReturning
)

// buffersOutput are the functions that PHP refuses while an output handler runs.
var buffersOutput = map[string]buffering{
	functionObStart:             buffersAlways,
	functionObClean:             buffersAlways,
	functionObFlush:             buffersAlways,
	functionObEndClean:          buffersAlways,
	functionObEndFlush:          buffersAlways,
	functionObGetClean:          buffersAlways,
	functionObGetFlush:          buffersAlways,
	functionPhpinfo:             buffersAlways,
	functionPhpStripped:         buffersAlways,
	functionOutputAddRewriteVar: buffersAlways,
	functionHighlightString:     buffersReturning,
	functionHighlightFile:       buffersReturning,
	functionShowSource:          buffersReturning,
}

type outputHandlerChecking struct{}

func (outputHandlerChecking) Callees() []Callee { return []Callee{{Name: functionObStart}} }

func (outputHandlerChecking) CheckCall(c Call) {
	if a := c.from; len(c.args) > firstArg && a.quiet == 0 && a.enabled.has(BufferingInOutputHandler) {
		a.outputHandled(c.args[firstArg])
	}
}

// outputHandled reports the first call that PHP refuses in what an output handler runs, as far
// as it is known: where it starts in a lambda, and else at the handler, which may be registered
// elsewhere too.
func (a *Analyzer) outputHandled(handler argument) {
	site, ok := a.handlerSite(handler)
	if !ok {
		return
	}
	run := handlerRun{a: a}
	name, at, refused := run.refusedIn(site)
	if !refused {
		return
	}
	span := handler.span
	if isLambda(handler.value) {
		span = at.Span()
	}
	a.reportFormatted(BufferingInOutputHandler, span, []any{name})
}

// handlerRun looks through what runs in an output handler, each function once.
type handlerRun struct {
	a    *Analyzer
	seen []calleeKey
}

// refusedIn gives the first call that PHP refuses in a body or in what it certainly calls.
func (r *handlerRun) refusedIn(site bodySite) (name string, at ast.Node, refused bool) {
	ast.Walk(site.body, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindClassDecl, ast.KindFunctionDecl:
			return false
		}
		if refused {
			return false
		}
		if name, refused = r.refuses(site, n); refused {
			at = n
		}
		return !refused
	})
	return name, at, refused
}

func (r *handlerRun) refuses(site bodySite, n ast.Node) (string, bool) {
	var few [fewTargets]declared
	targets, resolved := r.a.siteTargets(site, n, few[:0])
	if !resolved || len(targets) != 1 {
		return token.TextNone, false
	}
	target := targets[0]
	if r.a.cb.Builtin(target.member.File()) {
		return refusedInHandler(site, n, target.member.Name())
	}
	key := calleeKey{class: className(target.class), member: target.member}
	if !namesExactly(site, n, target) && !runsExactly(target) || slices.Contains(r.seen, key) {
		return token.TextNone, false
	}
	r.seen = append(r.seen, key)
	called, ok := r.a.siteOf(target)
	if !ok {
		return token.TextNone, false
	}
	name, _, refused := r.refusedIn(called)
	return name, refused
}

// namesExactly tells whether a call runs its target, whatever subclasses there are.
func namesExactly(site bodySite, call ast.Node, target declared) bool {
	switch call.Kind() {
	case ast.KindCall:
		return true
	case ast.KindMethodCall:
		return ast.Narrow[ast.MethodCall](call).Object().Kind() == ast.KindNew
	case ast.KindStaticCall:
		late := strings.EqualFold(ast.Narrow[ast.StaticCall](call).Class().Span().Text(site.src.Text), token.TextStatic)
		owner, owned := site.owner()
		return !late && (!owned || target.class != owner.class || owner.class == owner.declaring)
	}
	return false
}

// handlerSite gives the body of a written lambda, or of the function or method that a handler
// names.
func (a *Analyzer) handlerSite(handler argument) (bodySite, bool) {
	if closure, ok := ast.As[ast.Closure](handler.value); ok {
		return a.lambdaSite(closure.Body().Node()), true
	}
	if arrow, ok := ast.As[ast.ArrowFunction](handler.value); ok {
		return a.lambdaSite(arrow.Body().Node()), true
	}
	if d, ok := a.calleeOf(handler.typ); ok && !a.cb.Builtin(d.member.File()) {
		return a.siteOf(d)
	}
	return bodySite{}, false
}

func (a *Analyzer) lambdaSite(body ast.Node) bodySite {
	site := bodySite{body: body, src: a.src}
	if a.fn.inClass {
		site.ownedBy = siteOwner{class: a.fn.class, declaring: a.declaring}
	}
	return site
}

func refusedInHandler(site bodySite, n ast.Node, name string) (string, bool) {
	call, ok := ast.As[ast.Call](n)
	if !ok {
		return token.TextNone, false
	}
	switch buffersOutput[name] {
	case buffersAlways:
		return name, true
	case buffersReturning:
		args := call.Args().Args()
		return name, args.Len() > secondArg && strings.EqualFold(args.At(secondArg).Value().Span().Text(site.src.Text), token.TextTrue)
	}
	return token.TextNone, false
}
