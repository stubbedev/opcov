package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/fold"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	laravelRequest            = `Illuminate\Http\Request`
	laravelValidationRule     = `Illuminate\Contracts\Validation\ValidationRule`
	laravelInvokableRule      = `Illuminate\Contracts\Validation\InvokableRule`
	laravelRule               = `Illuminate\Contracts\Validation\Rule`
	laravelDataAwareRule      = `Illuminate\Contracts\Validation\DataAwareRule`
	laravelValidatorAwareRule = `Illuminate\Contracts\Validation\ValidatorAwareRule`
)

var ruleHooks = []hooked{
	{requires: []string{laravelValidationRule}, members: []string{"validate"}},
	{requires: []string{laravelInvokableRule}, members: []string{token.TextInvoke}},
	{requires: []string{laravelRule}, members: []string{"passes", "message"}},
	{requires: []string{laravelDataAwareRule}, members: []string{"setData"}},
	{requires: []string{laravelValidatorAwareRule}, members: []string{"setValidator"}},
}

func (f *framework) ruleCreations(class, method string) []trigger {
	if !f.hooked(ruleHooks, class, method) {
		return nil
	}
	return []trigger{{occasions: []occasion{runs{class: class, method: method}}, resolution: target.Typed}}
}

const (
	laravelValidatorFacade   = `Illuminate\Support\Facades\Validator`
	laravelValidationFactory = `Illuminate\Contracts\Validation\Factory`
	validatorKey             = "validator"
	validatorFunction        = "validator"
	methodRules              = "rules"
	rulesParameter           = "rules"
	ruleSeparator            = "|"
	ruleArguments            = ":"
	kebabSeparator           = "-"
	ruleValidate             = "validate"
	ruleReplace              = "replace"
)

var (
	extenders = map[string]string{
		"extend": ruleValidate, "extendimplicit": ruleValidate, "extenddependent": ruleValidate, "replacer": ruleReplace,
	}
	applicationFunctions = []string{"app", "resolve"}
	validating           = []string{"validate", "validateWithBag", "validateWith", "make", validatorFunction}
	validations          = []validationCall{
		{class: laravelRequest, method: "validate", position: 0},
		{class: laravelRequest, method: "validateWithBag", position: 1},
		{class: `Illuminate\Foundation\Validation\ValidatesRequests`, method: "validate", position: 1},
		{class: `Illuminate\Foundation\Validation\ValidatesRequests`, method: "validateWithBag", position: 2},
		{class: laravelValidationFactory, method: "make", position: 1},
		{class: `Illuminate\Validation\Factory`, method: "validate", position: 1},
		{class: laravelValidatorFacade, method: "make", position: 1},
		{class: laravelValidatorFacade, method: "validate", position: 1},
	}
)

type validationCall struct {
	class, method string
	position      int
}

type ruleExtension struct{ rule, class, method string }

func ruleSpellings(rule string) []string {
	return []string{rule, studly(rule), strings.ReplaceAll(rule, snakeSeparator, kebabSeparator)}
}

func ruleNames(text string) []string {
	var names []string
	for rule := range strings.SplitSeq(text, ruleSeparator) {
		name, _, _ := strings.Cut(rule, ruleArguments)
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, snake(studly(name)))
		}
	}
	return names
}

func arrayRuleNames(value ast.Expr, src string) []string {
	if text, ok := ast.StringValue(value, src); ok {
		return ruleNames(text)
	}
	list, ok := ast.As[ast.Array](value)
	if !ok {
		return nil
	}
	var names []string
	for _, item := range list.Items().All() {
		if !item.IsNil() {
			names = append(names, arrayRuleNames(item.Value(), src)...)
		}
	}
	return names
}

func (s *hookScan) validatorReceiver(object ast.Expr) bool {
	names := func(key ast.Expr) bool {
		text, ok := s.text(key)
		return ok && (text == validatorKey || strings.EqualFold(text, laravelValidationFactory))
	}
	first := func(args ast.ArgList) bool { return args.Args().Len() > 0 && names(args.Args().At(0).Value()) }
	switch object.Kind() {
	case ast.KindCall:
		call := ast.Narrow[ast.Call](object)
		fetch, ok := ast.As[ast.ConstFetch](call.Callee())
		return ok && listed(applicationFunctions, fetch.Name().Span().Text(s.source.Src)) && first(call.Args())
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](object)
		name, ok := memberName(call.Name(), s.source.Src)
		return ok && strings.EqualFold(name, methodMake) && first(call.Args())
	case ast.KindArrayDimFetch:
		return names(ast.Narrow[ast.ArrayDimFetch](object).Dim())
	}
	return false
}

func (s *hookScan) extension(member string, args ast.ArgList) {
	method, extending := fold.Lookup(extenders, member)
	if !extending || args.Args().Len() < 2 {
		return
	}
	rule, ok := ast.StringValue(args.Args().At(0).Value(), s.source.Src)
	if !ok {
		return
	}
	value := args.Args().At(1).Value()
	if pair, ok := ast.As[ast.Array](value); ok && pair.Items().Len() == 2 {
		class, classed := s.text(pair.Items().At(0).Value())
		named, isNamed := ast.StringValue(pair.Items().At(1).Value(), s.source.Src)
		if classed && isNamed {
			s.found.extensions = append(s.found.extensions, ruleExtension{rule: snake(rule), class: strings.TrimPrefix(class, `\`), method: named})
		}
		return
	}
	text, ok := s.text(value)
	if !ok {
		return
	}
	class, named, callback := strings.Cut(strings.TrimPrefix(text, `\`), routes.ActionSeparator)
	if !callback {
		named = method
	}
	s.found.extensions = append(s.found.extensions, ruleExtension{rule: snake(rule), class: class, method: named})
}

type extended struct{ rule string }

type ruled struct{ name string }

func (ruled) occurs() {}

func (e extended) reached(_ *framework, o occurrence) (target.Resolution, bool) {
	r, ok := o.(ruled)
	return target.Typed, ok && r.name == e.rule
}

func (e extended) needles(*framework) []string { return ruleSpellings(e.rule) }

func (f *framework) ruleExtensions(class, method string) []trigger {
	var occasions []occasion
	for _, e := range f.extensions {
		if strings.EqualFold(e.method, method) && f.h.Exists(e.class) && (runs{class: class, method: method}).creates(f.h, e.class) {
			occasions = append(occasions, extended{rule: e.rule})
		}
	}
	if len(occasions) == 0 {
		return nil
	}
	return []trigger{{occasions: occasions, resolution: target.Typed}}
}

type RuledUse struct{ Name string }

func (r RuledUse) appendWords(words []string) []string { return append(words, r.Name) }

func (r RuledUse) forCopy(string, string) Reference { return r }

func (c *collector) rules(n ast.Node, value ast.Expr, certainty target.Resolution) {
	if _, ok := ast.As[ast.Array](value); !ok {
		return
	}
	for _, name := range sortedSet(arrayRuleNames(value, c.source.Src)) {
		c.pushFloored(n, RuledUse{Name: name}, certainty)
	}
}

func (c *collector) returnedRules(value ast.Expr) {
	e := c.enclosing()
	if value.IsNil() || !strings.EqualFold(e.method, methodRules) {
		return
	}
	certainty := target.ByName
	if class := c.frame().class; class != "" && c.h.Exists(laravelFormRequest) && c.h.Is(class, laravelFormRequest) {
		certainty = target.Typed
	}
	c.rules(value.Node(), value, certainty)
}

func (c *collector) validatedByFunction(candidates []string, args ast.ArgList) {
	if !slices.ContainsFunc(candidates, func(candidate string) bool { return strings.EqualFold(index.ShortName(candidate), validatorFunction) }) {
		return
	}
	if value, ok := scripts.Argument(args, c.source.Src, 1, rulesParameter); ok {
		c.rules(value.Node(), value, target.Typed)
	}
}

func (c *collector) validatedByMethod(member string, receivers Classes, args ast.ArgList) {
	if !listed(validating, member) {
		return
	}
	for _, v := range validations {
		if !strings.EqualFold(v.method, member) {
			continue
		}
		value, ok := scripts.Argument(args, c.source.Src, v.position, rulesParameter)
		if !ok {
			continue
		}
		typed := c.h.Exists(v.class) && slices.ContainsFunc(receivers.Known, func(known string) bool {
			return c.h.Exists(known) && (c.h.Is(known, v.class) || c.h.UsesTrait(known, v.class))
		})
		switch {
		case typed:
			c.rules(value.Node(), value, target.Typed)
			return
		case receivers.Open:
			c.rules(value.Node(), value, target.ByName)
			return
		}
	}
}
