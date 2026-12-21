package blade

import (
	"maps"
	"slices"
	"strings"
)

const (
	bindPrefix         = "bind:"
	endComponentTag    = "@endComponentClass" + endComponentMarker
	sanitizeAttribute  = `\Illuminate\View\Compilers\BladeCompiler::sanitizeComponentAttribute(`
	attributeBagMarker = "$attributes"
	trueValue          = "true"
)

func characters(extra string) node { return class(wordSet().union(setOf(extra))) }

func balancedParentheses(index int) node {
	return group(index, seq(lit("("), star(alt(atomic(plus(noneOf("()"))), recurse(index))), lit(")")))
}

type attributeShape struct {
	first     int
	shorthand bool
	percent   bool
}

func attributeList(shape attributeShape) node {
	alternatives := altNode{
		seq(lit("@class"), balancedParentheses(shape.first)),
		seq(lit("@style"), balancedParentheses(shape.first+1)),
		seq(lit("{{"), star(spaceClass()), lit(attributeBagMarker), opt(lazyPlus(noneOf("}"))), star(spaceClass()), lit("}}")),
	}
	valueGroup := shape.first + 2
	if shape.shorthand {
		alternatives = append(alternatives, seq(group(shape.first+2, lit(":$")), group(shape.first+3, plus(wordClass()))))
		valueGroup = shape.first + 4
	}
	names := characters("-:.@")
	if shape.percent {
		names = characters("-:.@%")
	}
	alternatives = append(alternatives, seq(
		plus(names),
		opt(group(valueGroup, seq(
			lit("="),
			alt(
				seq(lit(`"`), star(noneOf(`"`)), lit(`"`)),
				seq(lit("'"), star(noneOf("'")), lit("'")),
				plus(noneOf(`'"=<>`)),
			),
		))),
	))
	return seq(star(seq(plus(spaceClass()), alternatives)), star(spaceClass()))
}

func tagName() node { return star(characters("-:.")) }

func quotedOrBare(inner int) node {
	return group(inner, alt(
		seq(lit(`"`), plus(noneOf(`"`)), lit(`"`)),
		seq(lit("'"), plus(noneOf("'")), lit("'")),
		plus(class(spaceSet().union(setOf(">")).negate())),
	))
}

var fullAttributes = attributeShape{first: 3, shorthand: true, percent: true}

var (
	componentOpeningPattern = newPattern(seq(
		lit("<"), star(spaceClass()), lit("x"), oneOf("-:"),
		group(1, tagName()),
		group(2, attributeList(fullAttributes)),
		notBehind(setOf("/=-")),
		lit(">"),
	))
	componentSelfClosingPattern = newPattern(seq(
		lit("<"), star(spaceClass()), lit("x"), oneOf("-:"),
		group(1, tagName()),
		star(spaceClass()),
		group(2, attributeList(fullAttributes)),
		lit("/>"),
	))
	componentClosingPattern = newPattern(seq(
		lit("</"), star(spaceClass()), lit("x"), oneOf("-:"), tagName(), star(spaceClass()), lit(">"),
	))
	componentSlotPattern = newPattern(seq(
		lit("<"), star(spaceClass()), lit("x"), oneOf("-:"), lit("slot"),
		opt(seq(lit(":"), group(1, seq(plus(wordClass()), star(seq(lit("-"), plus(wordClass()))))))),
		opt(seq(plus(spaceClass()), lit("name="), group(2, quotedOrBare(3)))),
		opt(seq(plus(spaceClass()), lit(":name="), group(4, quotedOrBare(5)))),
		group(6, attributeList(attributeShape{first: 7})),
		notBehind(setOf("/=-")),
		lit(">"),
	))
	componentSlotClosingPattern = newPattern(seq(
		lit("</"), star(spaceClass()), lit("x"), oneOf("-:"), lit("slot"), star(noneOf(">")), lit(">"),
	))
	shorthandPattern    = newPattern(seq(spaceClass(), lit(":$"), group(1, plus(wordClass()))))
	attributeBagPattern = newPattern(seq(
		alt(anchor(inputStart), plus(spaceClass())),
		lit("{{"),
		star(spaceClass()),
		group(1, seq(lit(attributeBagMarker), opt(seq(lazyPlus(noneOf("}")), notBehind(spaceSet()))))),
		star(spaceClass()),
		lit("}}"),
	))
	classStatementPattern = attributeStatementPattern("class")
	styleStatementPattern = attributeStatementPattern("style")
	bindPattern           = newPattern(seq(
		alt(anchor(lineStart), plus(spaceClass())),
		lit(":"),
		notAhead(lit(":")),
		group(1, plus(characters("-:.@"))),
		lit("="),
	))
	attributePattern = newPattern(seq(
		group(1, plus(characters("-:.@%"))),
		opt(group(2, seq(
			lit("="),
			group(3, group(4, alt(
				seq(lit(`"`), plus(noneOf(`"`)), lit(`"`)),
				seq(lit("'"), plus(noneOf("'")), lit("'")),
				plus(class(spaceSet().union(setOf(">")).negate())),
			))),
		))),
	))
)

func attributeStatementPattern(name string) *pattern {
	return newPattern(seq(
		lit("@"),
		group(1, lit(name)),
		group(2, seq(lit("("), star(group(3, alt(atomic(plus(noneOf("()"))), recurse(2)))), lit(")"))),
	))
}

type attributeEntry struct {
	key   string
	value text
}

type attributes struct {
	entries []attributeEntry
	bound   map[string]struct{}
}

func newAttributes() *attributes { return &attributes{bound: map[string]struct{}{}} }

func (a *attributes) set(key string, value text) {
	for index := range a.entries {
		if a.entries[index].key == key {
			a.entries[index].value = value
			return
		}
	}
	a.entries = append(a.entries, attributeEntry{key: key, value: value})
}

func (a *attributes) get(key string) (text, bool) {
	for _, known := range a.entries {
		if known.key == key {
			return known.value, true
		}
	}
	return text{}, false
}

func (a *attributes) remove(key string) {
	a.entries = slices.DeleteFunc(a.entries, func(known attributeEntry) bool { return known.key == key })
}

func (a *attributes) isBound(key string) bool {
	_, bound := a.bound[key]
	return bound
}

func (a *attributes) references() []Attribute {
	found := make([]Attribute, 0, len(a.entries))
	for _, known := range a.entries {
		value := AttributeValue{Kind: AttributeLiteral, Text: known.value.String()}
		switch {
		case !a.isBound(known.key):
		case known.value.is(trueValue):
			value = AttributeValue{Kind: AttributeFlag}
		default:
			value.Kind = AttributeExpression
		}
		found = append(found, Attribute{Name: known.key, Value: value})
	}
	return found
}

func concatenateEchos(echoed text, tags ShortOpenTag) (text, error) {
	escaped, err := escapeQuotesOutsidePHP(echoed, tags)
	if err != nil {
		return text{}, err
	}
	return escaped.replaceStr("<?php echo ", "'.").replaceStr("; ?>", ".'"), nil
}

func replaceWith(p *pattern, value text, render func(found captures, origin uint32) text) (text, error) {
	return p.replace(value, func(found captures) (text, error) {
		start, _ := found.whole()
		return render(found, value.origin(start)), nil
	})
}

type attributeRewrite struct {
	pattern *pattern
	render  func(value text, found captures, origin uint32) text
}

var attributeRewrites = []attributeRewrite{
	{shorthandPattern, func(value text, found captures, origin uint32) text {
		name := found.orEmpty(value, 1)
		return buildAt(origin).lit(" :").add(name).lit(`="$`).add(name).lit(`"`).done()
	}},
	{attributeBagPattern, func(value text, found captures, origin uint32) text {
		return buildAt(origin).lit(` :attributes="`).add(found.orEmpty(value, 1)).lit(`"`).done()
	}},
	{classStatementPattern, func(value text, found captures, origin uint32) text {
		return buildAt(origin).lit(`:class="\Illuminate\Support\Arr::toCssClasses`).add(found.orEmpty(value, 2).replaceStr(`"`, "'")).lit(`"`).done()
	}},
	{styleStatementPattern, func(value text, found captures, origin uint32) text {
		return buildAt(origin).lit(`:style="\Illuminate\Support\Arr::toCssStyles`).add(found.orEmpty(value, 2).replaceStr(`"`, "'")).lit(`"`).done()
	}},
	{bindPattern, func(value text, found captures, origin uint32) text {
		return buildAt(origin).lit(" " + bindPrefix).add(found.orEmpty(value, 1)).lit("=").done()
	}},
}

func flagAttribute(attribute text) text {
	origin := attribute.origin(0)
	if !attribute.startsWith(bindPrefix) {
		return concat(literal(bindPrefix, origin), attribute)
	}
	if !attribute.startsWith(bindPrefix + bindPrefix) {
		return attribute
	}
	for attribute.startsWith(bindPrefix) {
		attribute = attribute.from(len(bindPrefix))
	}
	return concat(literal(bindPrefix, origin), attribute)
}

func parseAttributes(attributeString text, settings echo, tags ShortOpenTag, into *attributes) error {
	value := attributeString
	for _, rewrite := range attributeRewrites {
		source := value
		rewritten, err := replaceWith(rewrite.pattern, source, func(found captures, origin uint32) text {
			return rewrite.render(source, found, origin)
		})
		if err != nil {
			return err
		}
		value = rewritten
	}
	matches, err := attributePattern.all(value.bytes)
	if err != nil {
		return err
	}
	for _, found := range matches {
		attribute := found.orEmpty(value, 1)
		item, valued := found.text(value, 3)
		if !valued {
			attribute = flagAttribute(attribute)
			item = literal(trueValue, attribute.origin(0))
		}
		if item.startsWith(`"`) || item.startsWith("'") {
			item = item.slice(1, max(item.len()-1, 1))
		}
		name := attribute.String()
		if unbound, isBound := strings.CutPrefix(name, bindPrefix); isBound {
			name = unbound
			into.bound[name] = struct{}{}
		} else {
			echoed, err := compileEchos(item, settings)
			if err != nil {
				return err
			}
			compiled, err := concatenateEchos(echoed, tags)
			if err != nil {
				return err
			}
			item = buildAt(item.origin(0)).lit("'").add(compiled).lit("'").done()
		}
		if strings.HasPrefix(name, HintSeparator) {
			name = name[1:]
		}
		into.set(name, item)
	}
	return nil
}

func attributesToString(entries []attributeEntry, sanitized map[string]struct{}, origin uint32) text {
	var joined text
	for index, known := range entries {
		if index > 0 {
			joined.pushStr(",", origin)
		}
		_, bound := sanitized[known.key]
		if bound && !known.value.is(trueValue) && !isNumeric(known.value.bytes) {
			joined.pushStr("'"+known.key+"' => "+sanitizeAttribute, origin)
			joined.push(known.value)
			joined.pushStr(")", origin)
			continue
		}
		joined.pushStr("'"+known.key+"' => ", origin)
		joined.push(known.value)
	}
	return joined
}

func (c *compiler) compileComponents(value text) (text, error) {
	slotted, err := c.compileSlots(value)
	if err != nil {
		return text{}, err
	}
	selfClosed, err := componentSelfClosingPattern.replace(slotted, func(found captures) (text, error) {
		tag, err := c.componentTag(slotted, found)
		if err != nil {
			return text{}, err
		}
		start, _ := found.whole()
		tag.pushStr("\n"+endComponentTag, slotted.origin(start))
		return tag, nil
	})
	if err != nil {
		return text{}, err
	}
	opened, err := componentOpeningPattern.replace(selfClosed, func(found captures) (text, error) {
		return c.componentTag(selfClosed, found)
	})
	if err != nil {
		return text{}, err
	}
	return replaceWith(componentClosingPattern, opened, func(_ captures, origin uint32) text {
		return literal(" "+endComponentTag, origin)
	})
}

func slotName(inline, named, boundName text) string {
	chosen := text{}
	for _, candidate := range []text{inline, named, boundName} {
		if candidate.truthy() {
			chosen = candidate
			break
		}
	}
	name := stripQuotes(chosen.String())
	if name == "" || name == "0" {
		name = "'slot'"
	}
	if strings.Contains(name, "-") && inline.truthy() {
		name = Camel(name)
	}
	if inline.truthy() || named.truthy() {
		name = "'" + name + "'"
	}
	return name
}

func (c *compiler) compileSlots(value text) (text, error) {
	settings, tags := c.echo(), c.environment.ShortOpenTag
	slotted, err := componentSlotPattern.replace(value, func(found captures) (text, error) {
		start, _ := found.whole()
		origin := value.origin(start)
		inline, named, boundName := found.orEmpty(value, 1), found.orEmpty(value, 2), found.orEmpty(value, 4)
		slot := newAttributes()
		if err := parseAttributes(found.orEmpty(value, 6), settings, tags, slot); err != nil {
			return text{}, err
		}
		if inline.truthy() && (named.truthy() || boundName.truthy()) {
			extra := concat(literal(":name=", origin), boundName)
			if named.truthy() {
				extra = concat(literal("name=", origin), named)
			}
			more := &attributes{bound: maps.Clone(slot.bound)}
			if err := parseAttributes(extra, settings, tags, more); err != nil {
				return text{}, err
			}
			slot.bound = more.bound
			for _, known := range more.entries {
				slot.set(known.key, known.value)
			}
		}
		return buildAt(origin).
			lit(" @slot(" + slotName(inline, named, boundName) + ", null, [").
			add(attributesToString(slot.entries, slot.bound, origin)).
			lit("]) ").
			done(), nil
	})
	if err != nil {
		return text{}, err
	}
	return replaceWith(componentSlotClosingPattern, slotted, func(_ captures, origin uint32) text {
		return literal(" @endslot", origin)
	})
}

func anonymousParameters(target ComponentTarget, component string, data []attributeEntry, origin uint32) (string, []attributeEntry) {
	view := literal("'"+target.Name+"'", origin)
	if target.Kind == ComponentMail {
		view = literal(`$__env->getContainer()->make(Illuminate\View\Factory::class)->make('`+component+"')", origin)
	}
	parameters := buildAt(origin).lit("[").add(attributesToString(data, nil, origin)).lit("]").done()
	return anonymousClass, []attributeEntry{{key: "view", value: view}, {key: "data", value: parameters}}
}

func (c *compiler) componentTag(value text, found captures) (text, error) {
	start, _ := found.whole()
	origin := value.origin(start)
	component := found.orEmpty(value, 1).String()
	tag := newAttributes()
	if err := parseAttributes(found.orEmpty(value, 2), c.echo(), c.environment.ShortOpenTag, tag); err != nil {
		return text{}, err
	}
	target, err := c.environment.Components.Resolve(component, c.environment.Views, c.lookup)
	if err != nil {
		return text{}, &ComponentError{Err: err, Location: c.location(origin)}
	}
	var namespace *string
	rest := component
	if hinted, unhinted, found := strings.Cut(component, HintSeparator); found {
		namespace, rest = &hinted, unhinted
	}
	c.references.Components = append(c.references.Components, ComponentReference{
		Name:       component,
		Namespace:  namespace,
		Segments:   strings.Split(rest, "."),
		Target:     target,
		Attributes: tag.references(),
		Location:   c.location(origin),
	})
	c.markGenerated(origin)
	data, remaining := tag.entries, tag.entries
	shape, isClass := ClassShape{}, false
	if target.Kind == ComponentClass {
		shape, isClass = c.lookup.Class(target.Name)
	}
	if isClass {
		data, remaining = partitionParameters(tag.entries, shape)
	}
	camelized := newAttributes()
	for _, known := range data {
		camelized.set(Camel(known.key), known.value)
	}
	class, parameters := target.Name, camelized.entries
	if !isClass {
		class, parameters = anonymousParameters(target, component, camelized.entries, origin)
	}
	var sanitized map[string]struct{}
	if class != dynamicClass {
		sanitized = tag.bound
	}
	return buildAt(origin).
		lit(beginComponentMarker + "@component('" + class + "', '" + component + "', [").
		add(attributesToString(parameters, nil, origin)).
		lit("])\n<?php if (isset($attributes) && $attributes instanceof Illuminate\\View\\ComponentAttributeBag): ?>\n").
		lit("<?php $attributes = $attributes->except(\\" + class + "::ignoredParameterNames()); ?>\n").
		lit("<?php endif; ?>\n<?php $component->withAttributes([").
		add(attributesToString(remaining, sanitized, origin)).
		lit("]); ?>").
		done(), nil
}

func partitionParameters(entries []attributeEntry, shape ClassShape) ([]attributeEntry, []attributeEntry) {
	var parameters, rest []attributeEntry
	for _, known := range entries {
		if slices.Contains(shape.Parameters, Camel(known.key)) {
			parameters = append(parameters, known)
		} else {
			rest = append(rest, known)
		}
	}
	return parameters, rest
}
