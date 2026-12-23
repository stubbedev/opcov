package blade

import (
	"slices"
	"strconv"
	"strings"
)

const (
	definedVars     = ", array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1])"
	gate            = `app(\Illuminate\Contracts\Auth\Access\Gate::class)`
	endIf           = "<?php endif; ?>"
	renderComponent = "<?php echo $__env->renderComponent(); ?>"
	viteClass       = `Illuminate\Foundation\Vite`
	quoteSpace      = " '\""
	arrayCall       = "array("

	propsOpening = "<?php $attributes ??= new \\Illuminate\\View\\ComponentAttributeBag;\n\n$__newAttributes = [];\n$__propNames = \\Illuminate\\View\\ComponentAttributeBag::extractPropNames("
	propsMiddle  = ");\n\nforeach ($attributes->all() as $__key => $__value) {\n    if (in_array($__key, $__propNames)) {\n        $$__key = $$__key ?? $__value;\n    } else {\n        $__newAttributes[$__key] = $__value;\n    }\n}\n\n$attributes = new \\Illuminate\\View\\ComponentAttributeBag($__newAttributes);\n\nunset($__propNames);\nunset($__newAttributes);\n\nforeach (array_filter("
	propsClosing = ", 'is_string', ARRAY_FILTER_USE_KEY) as $__key => $__value) {\n    $$__key = $$__key ?? $__value;\n}\n\n$__defined_vars = get_defined_vars();\n\nforeach ($attributes->all() as $__key => $__value) {\n    if (array_key_exists($__key, $__defined_vars)) unset($$__key);\n}\n\nunset($__defined_vars, $__key, $__value); ?>"
	awareOpening = "<?php foreach ("
	awareClosing = " as $__key => $__value) {\n    $__consumeVariable = is_string($__key) ? $__key : $__value;\n    $$__consumeVariable = is_string($__key) ? $__env->getConsumableComponentData($__key, $__value) : $__env->getConsumableComponentData($__value);\n} ?>"

	endLoop = "<?php endforeach; $__env->popLoop(); $loop = $__env->getLastLoop(); ?>"
)

var (
	foreachPattern  = loopPattern(star(anyByte()))
	forelsePattern  = loopPattern(plus(anyByte()))
	loopExitPattern = newPattern(seq(
		lit("("),
		star(spaceClass()),
		group(1, seq(opt(lit("-")), plus(class(digitSet())))),
		star(spaceClass()),
		lit(")"),
		anchor(subjectEnd),
	))
)

var singleQuoted = strings.NewReplacer(`\`, `\\`, "'", `\'`)

func loopPattern(iteration node) *pattern {
	return newPattern(seq(
		lit("("),
		star(lit(" ")),
		group(1, plus(anyByte())),
		plus(lit(" ")),
		ilit("as"),
		plus(lit(" ")),
		group(2, iteration),
		lit(")"),
		anchor(subjectEnd),
	))
}

func opened(origin uint32, prefix string, expression *text, suffix string) text {
	return buildAt(origin).lit(prefix).maybe(expression).lit(suffix).done()
}

func orLiteral(expression *text, fallback string, origin uint32) text {
	if expression == nil {
		return literal(fallback, origin)
	}
	return *expression
}

func stripped(expression *text) text {
	if expression == nil {
		return text{}
	}
	return expression.stripParentheses()
}

func optionalTruthy(expression *text) *text {
	if expression == nil || !expression.truthy() {
		return nil
	}
	return expression
}

func literalNames(expression text) []string {
	trimmed := expression.trim()
	if name, ok := stringLiteral(trimmed); ok {
		return []string{name}
	}
	var inner text
	switch {
	case trimmed.startsWith("[") && trimmed.endsWith("]"):
		inner = trimmed.slice(1, trimmed.len()-1)
	case trimmed.len() > len(arrayCall) && strings.EqualFold(string(trimmed.bytes[:len(arrayCall)]), arrayCall) && trimmed.endsWith(")"):
		inner = trimmed.slice(len(arrayCall), trimmed.len()-1)
	default:
		return nil
	}
	var names []string
	for _, argument := range arguments(inner) {
		if name, ok := stringLiteral(argument); ok {
			names = append(names, name)
		}
	}
	return names
}

func firstLiteral(parts []text, index int) []string {
	if index >= len(parts) {
		return nil
	}
	if name, ok := stringLiteral(parts[index]); ok {
		return []string{name}
	}
	return nil
}

func firstLiteralNames(parts []text) []string {
	if len(parts) == 0 {
		return nil
	}
	return literalNames(parts[0])
}

func loopExit(origin uint32, keyword string, expression *text) (text, error) {
	expression = optionalTruthy(expression)
	if expression == nil {
		return literal("<?php "+keyword+"; ?>", origin), nil
	}
	found, ok, err := loopExitPattern.find(expression.bytes)
	if err != nil {
		return text{}, err
	}
	if ok {
		level := phpMaxOne(found.orEmpty(*expression, 1).String())
		return literal("<?php "+keyword+" "+level+"; ?>", origin), nil
	}
	return buildAt(origin).lit("<?php if").add(*expression).lit(" " + keyword + "; ?>").done(), nil
}

func phpMaxOne(number string) string {
	unsigned := strings.TrimLeft(number, "-")
	significant := strings.TrimLeft(unsigned, "0")
	if strings.HasPrefix(number, "-") || significant == "" || significant == "1" {
		return "1"
	}
	return number
}

func splitPush(expression *text) (text, *text) {
	parts := stripped(expression).explodeCommas()
	if len(parts) > 2 {
		last := parts[len(parts)-1].trim()
		return implode(parts[:len(parts)-1], ",", last.origin(0)), &last
	}
	if len(parts) == 2 {
		return parts[0], &parts[1]
	}
	return parts[0], nil
}

type builtinGroup func(c *compiler, name string, expression *text, origin uint32) (text, bool, error)

func (c *compiler) builtin(name string, expression *text, origin uint32) (text, bool, error) {
	for _, compile := range [...]builtinGroup{
		(*compiler).authorizations,
		(*compiler).scoped,
		(*compiler).translations,
		(*compiler).conditionals,
		(*compiler).loops,
		(*compiler).layouts,
		(*compiler).includes,
		(*compiler).componentDirectives,
		(*compiler).stacks,
		(*compiler).helpers,
		(*compiler).internals,
	} {
		if compiled, ok, err := compile(c, name, expression, origin); err != nil || ok {
			return compiled, ok, err
		}
	}
	return text{}, false, nil
}

func (c *compiler) recordAbility(authorization Authorization, expression *text, origin uint32) {
	parts := arguments(stripped(expression))
	var abilities []string
	var rest []string
	if len(parts) > 0 {
		abilities = literalNames(parts[0])
		for _, part := range parts[1:] {
			rest = append(rest, part.String())
		}
	}
	c.references.Abilities = append(c.references.Abilities, Ability{
		Authorization: authorization,
		Abilities:     abilities,
		Arguments:     rest,
		Location:      c.location(origin),
	})
}

type gateCheck struct {
	authorization Authorization
	keyword       string
	method        string
}

var gateChecks = map[string]gateCheck{
	"can":        {AuthorizationCan, "if", "check"},
	"cannot":     {AuthorizationCannot, "if", "denies"},
	"canany":     {AuthorizationCanany, "if", "any"},
	"elsecan":    {AuthorizationElsecan, "elseif", "check"},
	"elsecannot": {AuthorizationElsecannot, "elseif", "denies"},
	"elsecanany": {AuthorizationElsecanany, "elseif", "any"},
}

func (c *compiler) authorizations(name string, expression *text, origin uint32) (text, bool, error) {
	check, ok := gateChecks[name]
	if !ok {
		return text{}, false, nil
	}
	c.recordAbility(check.authorization, expression, origin)
	return opened(origin, "<?php "+check.keyword+" ("+gate+"->"+check.method, expression, conditionClose), true, nil
}

var fixedConditionals = map[string]string{
	"production":    "<?php if(app()->environment('production')): ?>",
	"else":          "<?php else: ?>",
	"default":       "<?php default: ?>",
	"endswitch":     "<?php endswitch; ?>",
	"endcan":        endIf,
	"endcannot":     endIf,
	"endcanany":     endIf,
	"endauth":       endIf,
	"endenv":        endIf,
	"endproduction": endIf,
	"endguest":      endIf,
	"endif":         endIf,
	"endunless":     endIf,
	"endisset":      endIf,
	"endonce":       endIf,
	"endforelse":    endIf,
	"endempty":      endIf,
}

type wrapping struct{ prefix, suffix string }

var openedConditionals = map[string]wrapping{
	"env":            {"<?php if(app()->environment", conditionClose},
	"hassection":     {"<?php if (! empty(trim($__env->yieldContent", ")))" + ": ?>"},
	"hasstack":       {"<?php if (! $__env->isStackEmpty", conditionClose},
	"sectionmissing": {"<?php if (empty(trim($__env->yieldContent", ")))" + ": ?>"},
	"if":             {"<?php if", ": ?>"},
	"unless":         {"<?php if (! ", conditionClose},
	"elseif":         {"<?php elseif", ": ?>"},
	"isset":          {"<?php if(isset", conditionClose},
	"bool":           {"<?php echo (", " ? 'true' : 'false'); ?>"},
}

var attributeConditionals = []string{"checked", "disabled", "required", "readonly", "selected"}

var authGuards = map[string]wrapping{
	"auth":      {"if", "check"},
	"elseauth":  {"elseif", "check"},
	"guest":     {"if", "guest"},
	"elseguest": {"elseif", "guest"},
}

func (c *compiler) conditionals(name string, expression *text, origin uint32) (text, bool, error) {
	if compiled, ok := fixedConditionals[name]; ok {
		return literal(compiled, origin), true, nil
	}
	if wrap, ok := openedConditionals[name]; ok {
		return opened(origin, wrap.prefix, expression, wrap.suffix), true, nil
	}
	if guard, ok := authGuards[name]; ok {
		return buildAt(origin).
			lit("<?php " + guard.prefix + "(auth()->guard").
			add(orLiteral(expression, "()", origin)).
			lit("->" + guard.suffix + "()): ?>").
			done(), true, nil
	}
	if slices.Contains(attributeConditionals, name) {
		return opened(origin, "<?php if", expression, ": echo '"+name+"'; endif; ?>"), true, nil
	}
	switch name {
	case "switch":
		c.firstCaseInSwitch = true
		return opened(origin, "<?php switch", expression, ":"), true, nil
	case "case":
		if c.firstCaseInSwitch {
			c.firstCaseInSwitch = false
			return opened(origin, "case ", expression, ": ?>"), true, nil
		}
		return opened(origin, "<?php case ", expression, ": ?>"), true, nil
	case "once":
		var id text
		if expression = optionalTruthy(expression); expression != nil {
			id = expression.stripParentheses()
		} else {
			id = c.uuidLiteral(origin)
		}
		return buildAt(origin).
			lit("<?php if (! $__env->hasRenderedOnce(").add(id).
			lit(")): $__env->markAsRenderedOnce(").add(id).
			lit("); ?>").
			done(), true, nil
	}
	return text{}, false, nil
}

func (c *compiler) uuidLiteral(origin uint32) text { return literal("'"+c.uuid()+"'", origin) }

func (c *compiler) compileEmpty(expression *text, origin uint32) text {
	if expression = optionalTruthy(expression); expression != nil {
		return opened(origin, "<?php if(empty", expression, conditionClose)
	}
	empty := "$__empty_" + strconv.FormatInt(c.forElseCounter, 10)
	c.forElseCounter--
	return literal("<?php endforeach; $__env->popLoop(); $loop = $__env->getLastLoop(); if ("+empty+"): ?>", origin)
}

func (c *compiler) iteration(directive string, loop *pattern, expression *text, origin uint32) (text, text, error) {
	var value text
	if expression != nil {
		value = *expression
	}
	found, ok, err := loop.find(value.bytes)
	if err != nil {
		return text{}, text{}, err
	}
	if !ok {
		return text{}, text{}, &MalformedError{Directive: directive, Location: c.location(origin)}
	}
	return found.orEmpty(value, 1).trim(), found.orEmpty(value, 2).trim(), nil
}

var fixedLoops = map[string]string{
	"endfor":     "<?php endfor; ?>",
	"endforeach": endLoop,
	"endwhile":   "<?php endwhile; ?>",
}

func (c *compiler) loops(name string, expression *text, origin uint32) (text, bool, error) {
	if compiled, ok := fixedLoops[name]; ok {
		return literal(compiled, origin), true, nil
	}
	switch name {
	case "forelse":
		c.forElseCounter++
		empty := "$__empty_" + strconv.FormatInt(c.forElseCounter, 10)
		iterable, iteration, err := c.iteration(name, forelsePattern, expression, origin)
		if err != nil {
			return text{}, false, err
		}
		return buildAt(origin).
			lit("<?php " + empty + " = true; $__currentLoopData = ").add(iterable).
			lit("; $__env->addLoop($__currentLoopData); foreach($__currentLoopData as ").add(iteration).
			lit("): $__env->incrementLoopIndices(); $loop = $__env->getLastLoop(); " + empty + " = false; ?>").
			done(), true, nil
	case "foreach":
		iterable, iteration, err := c.iteration(name, foreachPattern, expression, origin)
		if err != nil {
			return text{}, false, err
		}
		return buildAt(origin).
			lit("<?php $__currentLoopData = ").add(iterable).
			lit("; $__env->addLoop($__currentLoopData); foreach($__currentLoopData as ").add(iteration).
			lit("): $__env->incrementLoopIndices(); $loop = $__env->getLastLoop(); ?>").
			done(), true, nil
	case "empty":
		return c.compileEmpty(expression, origin), true, nil
	case "for":
		return opened(origin, "<?php for", expression, ": ?>"), true, nil
	case "while":
		return opened(origin, "<?php while", expression, ": ?>"), true, nil
	case "break", "continue":
		compiled, err := loopExit(origin, name, expression)
		return compiled, err == nil, err
	}
	return text{}, false, nil
}

var fixedLayouts = map[string]string{
	"show":        "<?php echo $__env->yieldSection(); ?>",
	"append":      "<?php $__env->appendSection(); ?>",
	"overwrite":   "<?php $__env->stopSection(true); ?>",
	"stop":        "<?php $__env->stopSection(); ?>",
	"endsection":  "<?php $__env->stopSection(); ?>",
	"endfragment": "<?php echo $__env->stopFragment(); ?>",
}

var openedLayouts = map[string]wrapping{
	"yield":    {"<?php echo $__env->yieldContent", "; ?>"},
	"fragment": {"<?php $__env->startFragment", "; ?>"},
}

func optionalString(value *text) string {
	if value == nil {
		return ""
	}
	return value.String()
}

func (c *compiler) layouts(name string, expression *text, origin uint32) (text, bool, error) {
	if compiled, ok := fixedLayouts[name]; ok {
		return literal(compiled, origin), true, nil
	}
	if wrap, ok := openedLayouts[name]; ok {
		return opened(origin, wrap.prefix, expression, wrap.suffix), true, nil
	}
	switch name {
	case "extends", "extendsfirst":
		value := stripped(expression)
		inclusion, method, names := InclusionExtends, "make", firstLiteral(arguments(value), 0)
		if name == "extendsfirst" {
			inclusion, method, names = InclusionExtendsFirst, "first", firstLiteralNames(arguments(value))
		}
		c.recordInclusion(inclusion, names, value, origin)
		c.pushFooter(buildAt(origin).lit("<?php echo $__env->" + method + "(").add(value).lit(definedVars + ")->render(); ?>").done())
		return text{}, true, nil
	case "section":
		c.lastSection = strings.Trim(optionalString(expression), "()'\" ")
		return opened(origin, "<?php $__env->startSection", expression, "; ?>"), true, nil
	case "parent":
		section := singleQuoted.Replace(c.lastSection)
		return literal(`<?php echo \Illuminate\View\Factory::parentPlaceholder('`+section+"'); ?>", origin), true, nil
	}
	return text{}, false, nil
}

type inclusionForm struct {
	inclusion Inclusion
	names     func(parts []text) []string
	compile   func(value text, expression *text, origin uint32) text
}

func renderWith(prefix, suffix string) func(text, *text, uint32) text {
	return func(value text, _ *text, origin uint32) text {
		return buildAt(origin).lit(prefix).add(value).lit(suffix).done()
	}
}

func literalAt(index int) func([]text) []string {
	return func(parts []text) []string { return firstLiteral(parts, index) }
}

var inclusionForms = map[string]inclusionForm{
	"each": {
		inclusion: InclusionEach,
		names: func(parts []text) []string {
			names := firstLiteral(parts, 0)
			for _, empty := range firstLiteral(parts, 3) {
				if !strings.HasPrefix(empty, "raw|") {
					names = append(names, empty)
				}
			}
			return names
		},
		compile: func(_ text, expression *text, origin uint32) text {
			return opened(origin, "<?php echo $__env->renderEach", expression, "; ?>")
		},
	},
	"include": {InclusionInclude, literalAt(0), renderWith("<?php echo $__env->make(", definedVars+")->render(); ?>")},
	"includeif": {InclusionIncludeIf, literalAt(0), func(value text, _ *text, origin uint32) text {
		return buildAt(origin).lit("<?php if ($__env->exists(").add(value).lit(")) echo $__env->make(").add(value).lit(definedVars + ")->render(); ?>").done()
	}},
	"includewhen":     {InclusionIncludeWhen, literalAt(1), renderWith("<?php echo $__env->renderWhen(", definedVars+"); ?>")},
	"includeunless":   {InclusionIncludeUnless, literalAt(1), renderWith("<?php echo $__env->renderUnless(", definedVars+"); ?>")},
	"includefirst":    {InclusionIncludeFirst, firstLiteralNames, renderWith("<?php echo $__env->first(", definedVars+")->render(); ?>")},
	"includeisolated": {InclusionIncludeIsolated, literalAt(0), renderWith("<?php echo $__env->make(", ")->render(); ?>")},
}

func (c *compiler) includes(name string, expression *text, origin uint32) (text, bool, error) {
	form, ok := inclusionForms[name]
	if !ok {
		return text{}, false, nil
	}
	value := stripped(expression)
	c.recordInclusion(form.inclusion, form.names(arguments(value)), value, origin)
	return form.compile(value, expression, origin), true, nil
}

func (c *compiler) componentDirectives(name string, expression *text, origin uint32) (text, bool, error) {
	switch name {
	case "component":
		return c.compileComponent(expression, origin), true, nil
	case "endcomponent", "endcomponentfirst":
		return literal(renderComponent, origin), true, nil
	case "endcomponentclass":
		hash := ""
		if last := len(c.componentHashes) - 1; last >= 0 {
			hash, c.componentHashes = c.componentHashes[last], c.componentHashes[:last]
		}
		return literal(endComponentClass(hash), origin), true, nil
	case "slot":
		return opened(origin, "<?php $__env->slot", expression, "; ?>"), true, nil
	case "endslot":
		return literal("<?php $__env->endSlot(); ?>", origin), true, nil
	case "componentfirst":
		value := stripped(expression)
		c.recordInclusion(InclusionComponentFirst, firstLiteralNames(arguments(value)), value, origin)
		return opened(origin, "<?php $__env->startComponentFirst", expression, "; ?>"), true, nil
	case "props":
		return buildAt(origin).lit(propsOpening).maybe(expression).lit(propsMiddle).maybe(expression).lit(propsClosing).done(), true, nil
	case "aware":
		return buildAt(origin).lit(awareOpening).maybe(expression).lit(awareClosing).done(), true, nil
	}
	return text{}, false, nil
}

func (c *compiler) compileComponent(expression *text, origin uint32) text {
	var value text
	if expression != nil {
		value = *expression
	}
	var component, alias, data text
	if value.contains(",") {
		parts := value.trimWith("()").explodeN(",", 3)
		for index := range parts {
			parts[index] = parts[index].trim()
		}
		parts = append(parts, text{}, text{})
		component, alias, data = parts[0], parts[1], parts[2]
	} else {
		component = value.trimWith("()")
	}
	component = component.trimWith(quotes)
	key := component.String()
	if component.is(anonymousClass) {
		key += ":" + alias.trimWith(quotes).String()
	}
	hash := xxh128([]byte(key))
	c.componentHashes = append(c.componentHashes, hash)
	if component.contains("::class") || component.contains(namespaceSeparator) {
		return classComponentOpening(component, alias, data, hash, origin)
	}
	if !c.isGenerated(origin) {
		unwrapped := value.stripParentheses()
		c.recordInclusion(InclusionComponent, firstLiteral(arguments(unwrapped), 0), unwrapped, origin)
	}
	return opened(origin, "<?php $__env->startComponent", expression, "; ?>")
}

var fixedStacks = map[string]string{
	"endpushif":      "<?php $__env->stopPush(); endif; ?>",
	"endpushonce":    "<?php $__env->stopPush(); endif; ?>",
	"endpush":        "<?php $__env->stopPush(); ?>",
	"endprepend":     "<?php $__env->stopPrepend(); ?>",
	"endprependonce": "<?php $__env->stopPrepend(); endif; ?>",
}

var openedStacks = map[string]wrapping{
	"elsepush": {"<?php $__env->stopPush(); else: $__env->startPush", "; ?>"},
	"stack":    {"<?php echo $__env->yieldPushContent", "; ?>"},
	"push":     {"<?php $__env->startPush", "; ?>"},
	"prepend":  {"<?php $__env->startPrepend", "; ?>"},
}

var pushConditions = map[string]string{
	"pushif":     "<?php if(",
	"elsepushif": "<?php $__env->stopPush(); elseif(",
}

var onceStacks = map[string]string{
	"pushonce":    "startPush",
	"prependonce": "startPrepend",
}

func (c *compiler) stacks(name string, expression *text, origin uint32) (text, bool, error) {
	if compiled, ok := fixedStacks[name]; ok {
		return literal(compiled, origin), true, nil
	}
	if wrap, ok := openedStacks[name]; ok {
		return opened(origin, wrap.prefix, expression, wrap.suffix), true, nil
	}
	if prefix, ok := pushConditions[name]; ok {
		condition, stack := splitPush(expression)
		return buildAt(origin).lit(prefix).add(condition).lit("): $__env->startPush(").maybe(stack).lit("); ?>").done(), true, nil
	}
	method, ok := onceStacks[name]
	if !ok {
		return text{}, false, nil
	}
	parts := stripped(expression).explodeN(",", 2)
	var identifier text
	if len(parts) > 1 {
		identifier = parts[1].trim()
	}
	if !identifier.truthy() {
		identifier = c.uuidLiteral(origin)
	}
	return buildAt(origin).
		lit("<?php if (! $__env->hasRenderedOnce(").add(identifier).
		lit(")): $__env->markAsRenderedOnce(").add(identifier).
		lit(");\n$__env->" + method + "(").add(parts[0]).
		lit("); ?>").
		done(), true, nil
}

var fixedHelpers = map[string]string{
	"csrf":             "<?php echo csrf_field(); ?>",
	"vitereactrefresh": "<?php echo app('" + viteClass + "')->reactRefresh(); ?>",
}

var openedHelpers = map[string]wrapping{
	"dd":     {"<?php dd", "; ?>"},
	"dump":   {"<?php dump", "; ?>"},
	"method": {"<?php echo method_field", "; ?>"},
	"unset":  {"<?php unset", "; ?>"},
}

type defaulted struct {
	prefix, fallback, suffix string
}

var defaultedHelpers = map[string]defaulted{
	"class": {`class="<?php echo \Illuminate\Support\Arr::toCssClasses`, "([])", `; ?>"`},
	"style": {`style="<?php echo \Illuminate\Support\Arr::toCssStyles`, "([])", ` ?>"`},
	"vite":  {"<?php echo app('" + viteClass + "')", "()", "; ?>"},
	"fonts": {"<?php echo app('" + viteClass + "')->fonts", "()", "; ?>"},
}

func (c *compiler) helpers(name string, expression *text, origin uint32) (text, bool, error) {
	if compiled, ok := fixedHelpers[name]; ok {
		return literal(compiled, origin), true, nil
	}
	if wrap, ok := openedHelpers[name]; ok {
		return opened(origin, wrap.prefix, expression, wrap.suffix), true, nil
	}
	if helper, ok := defaultedHelpers[name]; ok {
		return buildAt(origin).lit(helper.prefix).add(orLiteral(expression, helper.fallback, origin)).lit(helper.suffix).done(), true, nil
	}
	switch name {
	case "inject":
		return c.compileInject(expression, origin), true, nil
	case "json":
		return compileJSON(expression, origin), true, nil
	case "js":
		if expression == nil {
			return text{}, false, nil
		}
		return buildAt(origin).lit(`<?php echo \Illuminate\Support\Js::from(`).add(expression.stripParentheses()).lit(")->toHtml() ?>").done(), true, nil
	case "php":
		if expression = optionalTruthy(expression); expression == nil {
			return literal(phpDirective, origin), true, nil
		}
		return opened(origin, "<?php ", expression, "; ?>"), true, nil
	case "use":
		return compileUse(expression, origin), true, nil
	}
	return text{}, false, nil
}

func trimmedOr(parts []text, index int, fallback string, origin uint32) text {
	if index < len(parts) {
		return parts[index].trim()
	}
	return literal(fallback, origin)
}

func compileJSON(expression *text, origin uint32) text {
	parts := stripped(expression).explodeCommas()
	return buildAt(origin).
		lit("<?php echo json_encode(").add(parts[0]).
		lit(", ").add(trimmedOr(parts, 1, "15", origin)).
		lit(", ").add(trimmedOr(parts, 2, "512", origin)).
		lit(") ?>").
		done()
}

func (c *compiler) compileInject(expression *text, origin uint32) text {
	var value text
	if expression != nil {
		value = expression.removeBytes("()")
	}
	segments := value.explodeCommas()
	variable := segments[0].trimWith(quoteSpace)
	var service text
	if len(segments) > 1 {
		service = segments[1].trim()
	}
	class, ok := classConstant(service)
	if !ok {
		class, ok = stringLiteral(service)
	}
	var injected *string
	if ok {
		injected = &class
	}
	c.references.Injections = append(c.references.Injections, Injection{
		Variable: variable.String(),
		Service:  service.String(),
		Class:    injected,
		Location: c.location(origin),
	})
	return buildAt(origin).lit("<?php $").add(variable).lit(" = app(").add(service).lit("); ?>").done()
}

func (c *compiler) internals(name string, expression *text, origin uint32) (text, bool, error) {
	switch name {
	case "classcomponentopening", "statement":
		return text{}, false, &UnsupportedError{Directive: name, Location: c.location(origin)}
	case "componenttags", "js":
		if expression == nil {
			return text{}, false, &UnsupportedError{Directive: name, Location: c.location(origin)}
		}
	case "comments", "echos", "rawechos", "regularechos", "escapedechos", "extensions", "statements":
		if expression == nil {
			return text{}, true, nil
		}
	case "string":
		var value text
		if expression != nil {
			value = *expression
		}
		compiled, err := c.compileString(value)
		return compiled, err == nil, err
	}
	if expression == nil {
		return text{}, false, nil
	}
	compiled, ok, err := c.compileInternal(name, *expression)
	return compiled, ok && err == nil, err
}

func (c *compiler) compileInternal(name string, value text) (text, bool, error) {
	var compiled text
	var err error
	switch name {
	case "comments":
		compiled, err = compileComments(value)
	case "echos":
		compiled, err = compileEchos(value, c.echo())
	case "rawechos":
		compiled, err = rawEchos(value, c.echo())
	case "escapedechos":
		compiled, err = escapedEchos(value, c.echo())
	case "regularechos":
		compiled, err = regularEchos(value, c.echo())
	case "extensions":
		compiled = value
	case "statements":
		compiled, err = statements(value, c.compileStatement)
	case "componenttags":
		compiled, err = c.compileComponents(value)
	default:
		return text{}, false, nil
	}
	return compiled, true, err
}

func classComponentOpening(component, alias, data text, hash string, origin uint32) text {
	if !data.truthy() {
		data = literal("[]", origin)
	}
	return buildAt(origin).
		lit("<?php if (isset($component)) { $__componentOriginal" + hash + " = $component; } ?>\n").
		lit("<?php if (isset($attributes)) { $__attributesOriginal" + hash + " = $attributes; } ?>\n").
		lit("<?php $component = ").add(component).
		lit("::resolve(").add(data).
		lit(" + (isset($attributes) && $attributes instanceof Illuminate\\View\\ComponentAttributeBag ? $attributes->all() : [])); ?>\n").
		lit("<?php $component->withName(").add(alias).
		lit("); ?>\n").
		lit("<?php if ($component->shouldRender()): ?>\n").
		lit("<?php $__env->startComponent($component->resolveView(), $component->data()); ?>").
		done()
}

func endComponentClass(hash string) string {
	return strings.Join([]string{
		renderComponent,
		endIf,
		"<?php if (isset($__attributesOriginal" + hash + ")): ?>",
		"<?php $attributes = $__attributesOriginal" + hash + "; ?>",
		"<?php unset($__attributesOriginal" + hash + "); ?>",
		endIf,
		"<?php if (isset($__componentOriginal" + hash + ")): ?>",
		"<?php $component = $__componentOriginal" + hash + "; ?>",
		"<?php unset($__componentOriginal" + hash + "); ?>",
		endIf,
	}, "\n")
}

var scopedOpenings = map[string]wrapping{
	"context": {"<?php $__contextArgs = [", "];\nif (context()->has($__contextArgs[0])) :\nif (isset($value)) { $__contextPrevious[] = $value; }\n$value = context()->get($__contextArgs[0]); ?>"},
	"session": {"<?php $__sessionArgs = [", "];\nif (session()->has($__sessionArgs[0])) :\nif (isset($value)) { $__sessionPrevious[] = $value; }\n$value = session()->get($__sessionArgs[0]); ?>"},
	"error":   {"<?php $__errorArgs = [", "];\n$__bag = $errors->getBag($__errorArgs[1] ?? 'default');\nif ($__bag->has($__errorArgs[0])) :\nif (isset($message)) { $__messageOriginal = $message; }\n$message = $__bag->first($__errorArgs[0]); ?>"},
}

var scopedClosings = map[string]string{
	"endcontext": "<?php unset($value);\nif (isset($__contextPrevious) && !empty($__contextPrevious)) { $value = array_pop($__contextPrevious); }\nif (isset($__contextPrevious) && empty($__contextPrevious)) { unset($__contextPrevious); }\nendif;\nunset($__contextArgs); ?>",
	"endsession": "<?php unset($value);\nif (isset($__sessionPrevious) && !empty($__sessionPrevious)) { $value = array_pop($__sessionPrevious); }\nif (isset($__sessionPrevious) && empty($__sessionPrevious)) { unset($__sessionPrevious); }\nendif;\nunset($__sessionArgs); ?>",
	"enderror":   "<?php unset($message);\nif (isset($__messageOriginal)) { $message = $__messageOriginal; }\nendif;\nunset($__errorArgs, $__bag); ?>",
}

func (c *compiler) scoped(name string, expression *text, origin uint32) (text, bool, error) {
	if wrap, ok := scopedOpenings[name]; ok {
		return buildAt(origin).lit(wrap.prefix).add(stripped(expression)).lit(wrap.suffix).done(), true, nil
	}
	if compiled, ok := scopedClosings[name]; ok {
		return literal(compiled, origin), true, nil
	}
	return text{}, false, nil
}

func (c *compiler) translations(name string, expression *text, origin uint32) (text, bool, error) {
	switch name {
	case "lang":
		switch {
		case expression == nil:
			return literal("<?php $__env->startTranslation(); ?>", origin), true, nil
		case expression.len() > 1 && expression.bytes[1] == '[':
			return opened(origin, "<?php $__env->startTranslation", expression, "; ?>"), true, nil
		}
		return opened(origin, "<?php echo app('translator')->get", expression, "; ?>"), true, nil
	case "endlang":
		return literal("<?php echo $__env->renderTranslation(); ?>", origin), true, nil
	case "choice":
		return opened(origin, "<?php echo app('translator')->choice", expression, "; ?>"), true, nil
	}
	return text{}, false, nil
}

func compileUse(expression *text, origin uint32) text {
	var value text
	if expression != nil {
		value = expression.removeBytes("()").trimWith(quoteSpace)
	}
	path := value
	var alias *text
	if !value.contains("{") {
		segments := value.explodeCommas()
		path = segments[0].trimWith(quoteSpace)
		if len(segments) > 1 {
			trimmed := segments[1].trimWith(quoteSpace)
			alias = &trimmed
		}
	}
	modifier := ""
	for _, candidate := range []string{"function ", "const "} {
		if path.startsWith(candidate) {
			modifier = candidate
			pieces := path.explodeN(" ", 2)
			path = pieces[len(pieces)-1]
			break
		}
	}
	compiled := buildAt(origin).lit("<?php use " + modifier + namespaceSeparator).add(path.ltrimWith(namespaceSeparator))
	if alias != nil {
		compiled.lit(" as ").add(*alias)
	}
	return compiled.lit("; ?>").done()
}
