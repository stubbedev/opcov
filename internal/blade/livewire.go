package blade

import (
	"bytes"
	"cmp"
	"crypto/md5" //nolint:gosec // Livewire names island files after an md5 prefix; this mirrors it, not a security use
	"encoding/hex"
	"hash/crc32"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	checkOpen          = `<?php if(\Livewire\Mechanisms\ExtendBlade\ExtendBlade::isRenderingLivewireComponent()): ?>`
	checkClose         = endIf
	keysClass          = `\Livewire\Features\SupportCompiledWireKeys\SupportCompiledWireKeys`
	assetsClass        = `\Livewire\Features\SupportScriptsAndAssets\SupportScriptsAndAssets`
	frontendClass      = `\Livewire\Mechanisms\FrontendAssets\FrontendAssets`
	openLoop           = "<?php " + keysClass + "::openLoop(); ?>"
	startLoopIteration = "<?php " + keysClass + "::startLoopIteration(); ?>"
	endKeyedLoop       = "<?php " + keysClass + "::endLoop(); ?>"
	closeLoop          = "<?php " + keysClass + "::closeLoop(); ?>"
	blockMarker        = "<!--[if BLOCK]><![endif]-->"
	endBlockMarker     = "<!--[if ENDBLOCK]><![endif]-->"
	islandDirective    = "island"
	endIslandDirective = "endisland"
	placeholderOpen    = "@placeholder"
	placeholderClose   = "@endplaceholder"
	islandsDirectory   = "islands"
	setAsidePrefix     = "[LIVEWIRE_DIRECTIVE:"
	md5PrefixLength    = 8
	componentKeyPrefix = "lw-"
	nullLiteral        = "null"
	emptyArray         = "[]"
)

var freshEcho = echo{format: EchoEscaped, stringables: StringablesAbsent}

type tagClosing uint8

const (
	closingOpen tagClosing = iota
	closingOpenOrSelf
)

func livewireTag(closing tagClosing) *pattern {
	nodes := seqNode{
		lit("<"),
		star(spaceClass()),
		lit("livewire"),
		oneOf("-:"),
		group(1, tagName()),
		group(2, attributeList(fullAttributes)),
	}
	switch closing {
	case closingOpen:
		nodes = append(nodes, notBehind(setOf("/=-")), lit(">"))
	case closingOpenOrSelf:
		nodes = append(nodes, opt(lit("/")), lit(">"))
	}
	return newPattern(nodes)
}

func namedDirectives(names ...string) *pattern {
	alternatives := make(altNode, 0, len(names))
	for _, name := range names {
		alternatives = append(alternatives, seq(lit("@"), ilit(name), notAhead(class(alphaSet()))))
	}
	return newPattern(alternatives)
}

var (
	livewireOpeningPattern       = livewireTag(closingOpen)
	livewireOpeningOrSelfPattern = livewireTag(closingOpenOrSelf)
	livewireClosingPattern       = newPattern(seq(
		lit("</"), star(spaceClass()), lit("livewire"), oneOf("-:"), tagName(), star(spaceClass()), lit(">"),
	))
	livewireSlotPattern = newPattern(seq(
		lit("<"), star(spaceClass()), lit("livewire"), oneOf("-:"), lit("slot"),
		opt(seq(lit(":"), group(1, seq(plus(wordClass()), star(seq(lit("-"), plus(wordClass()))))))),
		opt(seq(plus(spaceClass()), group(2, opt(lit(":"))), lit("name="), group(3, quotedOrBare(4)))),
		group(5, attributeList(attributeShape{first: 6, shorthand: true, percent: true})),
		notBehind(setOf("/=-")),
		lit(">"),
	))
	livewireSlotClosingPattern = newPattern(seq(
		lit("</"), star(spaceClass()), lit("livewire"), oneOf("-:"), lit("slot"), star(noneOf(">")), lit(">"),
	))
	keyArgumentPattern   = newPattern(seq(lit(","), lazyStar(spaceClass()), lit("key("), group(1, star(anyByte())), lit(")")))
	slotsArgumentPattern = newPattern(seq(
		lit(","),
		lazyStar(spaceClass()),
		group(1, seq(lit("$__slots"), star(spaceClass()), lit("??"), star(spaceClass()), lit(emptyArray))),
	))
	loopEmptyPattern  = newPattern(seq(ilit("@empty"), notAhead(seq(star(spaceClass()), lit("(")))))
	earlyExitPattern  = newPattern(seq(lit("@"), alt(lit("continue"), lit("break")), notAhead(class(alphaSet()))))
	isLoopPattern     = namedDirectives("foreach", "forelse", "for", "while")
	isEndLoopPattern  = namedDirectives("endforeach", "endfor", "endwhile")
	ignoredTagPattern = newPattern(alt(
		seq(lit("<"), group(1, alt(ilit("script"), ilit("style"))), opt(seq(spaceClass(), star(noneOf(">")))), lit(">")),
		seq(lit("</"), group(2, alt(ilit("script"), ilit("style"))), lit(">")),
	))
	livewireSelfClosingPattern = newPattern(seq(ilit("<livewire:"), lazyPlus(noneOf(">")), lit("/>")))
	wireKeyPattern             = newPattern(seq(
		behind(spaceSet()),
		lit("wire:key"),
		star(spaceClass()),
		lit("="),
		star(spaceClass()),
		alt(quotedKey(`"`, 1), quotedKey("'", 2)),
	))
	withAttributesPattern = newPattern(group(1, seq(
		lit(openTagPHP),
		plus(spaceClass()),
		lit("$component->withAttributes(["),
		lazyStar(anyByte()),
		lit("]);"),
		star(spaceClass()),
		lit(closeTag),
	)))
	leadingPHPPattern = newPattern(seq(
		anchor(inputStart),
		star(spaceClass()),
		lit(openTagPHP),
		group(1, lazyStar(anyByte())),
		lit(closeTag),
	))
	useDirectivePattern = newPattern(seq(
		notBehind(wordSet().union(setOf("@"))),
		lit("@use"),
		star(spaceClass()),
		lit("("),
		star(noneOf(")")),
		lit(")"),
	))
	commentPlaceholderPattern = newPattern(seq(lit("[BLADE_COMMENT:"), group(1, plus(class(digitSet()))), lit("]")))
)

func quotedKey(quote string, index int) node {
	unquoted := func() node { return star(noneOf(quote + `\`)) }
	return seq(lit(quote), group(index, seq(unquoted(), star(seq(lit(`\`), dot(), unquoted())))), lit(quote))
}

func islandPattern(level int64) *pattern {
	return newPattern(seq(
		group(1, seq(lit("[STARTISLAND:"), group(2, plus(class(digitSet()))), lit(":"+strconv.FormatInt(level, 10)+"]"))),
		lit("("),
		group(3, star(alt(possessivePlus(noneOf("()")), seq(lit("("), recurse(3), lit(")"))))),
		lit(")"),
		group(4, lazyStar(anyByte())),
		group(5, lit("[ENDISLAND:"+strconv.FormatInt(level, 10)+"]")),
	))
}

func (c *compiler) deterministicKey() string {
	key := componentKeyPrefix + strconv.FormatUint(uint64(c.livewirePathHash), 10) + "-" + strconv.FormatUint(uint64(c.livewireKeys), 10)
	c.livewireKeys++
	return key
}

func (c *compiler) scriptKey() string {
	key := strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(c.path))), 10) + "-" + strconv.FormatUint(uint64(c.livewireScripts), 10)
	c.livewireScripts++
	return key
}

func optionalText(value *text) *string {
	if value == nil {
		return nil
	}
	captured := value.String()
	return &captured
}

func (c *compiler) recordLivewire(component LivewireName, arguments LivewireArguments, key *text, origin uint32) {
	c.references.Livewire = append(c.references.Livewire, LivewireReference{
		Component: component,
		Arguments: arguments,
		Key:       optionalText(key),
		Location:  c.location(origin),
	})
}

func livewireName(component text) LivewireName {
	if name, ok := stringLiteral(component); ok {
		return LivewireName{Kind: LivewireLiteral, Name: name}
	}
	return LivewireName{Kind: LivewireDynamic, Name: component.String()}
}

var frontendMethods = map[string]string{
	"livewireScripts":      "scripts",
	"livewireScriptConfig": "scriptConfig",
	"livewireStyles":       "styles",
}

var fixedLivewireDirectives = map[string]string{
	"this":        "window.Livewire.find('{{ $_instance->getId() }}')",
	"endpersist":  "</div>",
	"endteleport": "</template>",
}

var wrappedLivewireDirectives = map[string]wrapping{
	"persist":       {`<?php app("livewire")->forceAssetInjection(); ?><div x-persist="<?php echo e(`, `); ?>">`},
	"teleport":      {`<template x-teleport="<?php echo e(`, `); ?>">`},
	islandDirective: {"<?php if (isset($__livewire)) echo $__livewire->renderIslandDirective(", "); ?>"},
}

var bufferedDirectives = map[string]func(c *compiler) string{
	"script": func(c *compiler) string {
		return "    <?php\n        $__scriptKey = '" + c.scriptKey() + "';\n        ob_start();\n    ?>"
	},
	"endscript": func(*compiler) string {
		return "    <?php\n        $__output = ob_get_clean();\n\n        \\Livewire\\store($this)->push('scripts', $__output, $__scriptKey)\n    ?>"
	},
	"assets": func(c *compiler) string {
		return "    <?php\n        $__assetKey = '" + c.scriptKey() + "';\n\n        ob_start();\n    ?>"
	},
	"endassets": func(*compiler) string {
		return "    <?php\n        $__output = ob_get_clean();\n\n        // If the asset has already been loaded anywhere during this request, skip it...\n        if (in_array($__assetKey, " + assetsClass + "::$alreadyRunAssetKeys)) {\n            // Skip it...\n        } else {\n            " + assetsClass + "::$alreadyRunAssetKeys[] = $__assetKey;\n\n            // Check if we're in a Livewire component or not and store the asset accordingly...\n            if (isset($this)) {\n                \\Livewire\\store($this)->push('assets', $__output, $__assetKey);\n            } else {\n                " + assetsClass + "::$nonLivewireAssets[$__assetKey] = $__output;\n            }\n        }\n    ?>"
	},
}

func (c *compiler) livewireDirective(s *statement, origin uint32) (text, bool, error) {
	if c.environment.Livewire == nil {
		return text{}, false, nil
	}
	value := customValue(s.arguments)
	name := s.name.String()
	if method, ok := frontendMethods[name]; ok {
		return buildAt(origin).lit("{!! " + frontendClass + "::" + method + "(").add(value).lit(") !!}").done(), true, nil
	}
	if compiled, ok := fixedLivewireDirectives[name]; ok {
		return literal(compiled, origin), true, nil
	}
	if wrap, ok := wrappedLivewireDirectives[name]; ok {
		return buildAt(origin).lit(wrap.prefix).add(value).lit(wrap.suffix).done(), true, nil
	}
	if buffered, ok := bufferedDirectives[name]; ok {
		return literal(buffered(c), origin), true, nil
	}
	switch name {
	case "livewire":
		compiled, err := c.renderLivewire(value, origin)
		return compiled, err == nil, err
	case "entangle":
		return buildAt(origin).
			lit("<?php if ((object) (").add(value).
			lit(") instanceof \\Livewire\\WireDirective) : ?>window.Livewire.find('{{ $__livewire->getId() }}').entangle('{{ ").add(value).
			lit("->value() }}'){{ ").add(value).
			lit("->hasModifier('live') ? '.live' : '' }}<?php else : ?>window.Livewire.find('{{ $__livewire->getId() }}').entangle('{{ ").add(value).
			lit(" }}')<?php endif; ?>").
			done(), true, nil
	}
	return text{}, false, nil
}

func (c *compiler) renderLivewire(value text, origin uint32) (text, error) {
	var key *text
	expression, err := keyArgumentPattern.replace(value, func(found captures) (text, error) {
		if captured := found.orEmpty(value, 1).trim(); captured.truthy() {
			key = &captured
		}
		return text{}, nil
	})
	if err != nil {
		return text{}, err
	}
	var slots *text
	withoutSlots, err := slotsArgumentPattern.replace(expression, func(found captures) (text, error) {
		captured := found.orEmpty(expression, 1).trim()
		slots = &captured
		return text{}, nil
	})
	if err != nil {
		return text{}, err
	}
	if !c.isGenerated(origin) {
		parts := arguments(withoutSlots)
		component := LivewireName{Kind: LivewireDynamic}
		var rest string
		if len(parts) > 0 {
			component = livewireName(parts[0])
		}
		if len(parts) > 1 {
			rest = parts[1].String()
		}
		c.recordLivewire(component, ExpressionArguments(rest), key, origin)
	}
	deterministic := c.deterministicKey()
	return buildAt(origin).
		lit("<?php\n$__split = function ($name, $params = []) {\n    return [$name, $params];\n};\n[$__name, $__params] = $__split(").add(withoutSlots).
		lit(");\n\n$__keyOuter = $__key ?? null;\n\n$__key = ").add(orLiteral(key, nullLiteral, origin)).
		lit(";\n$__componentSlots = ").add(orLiteral(slots, emptyArray, origin)).
		lit(";\n\n$__key ??= " + keysClass + "::generateKey('" + deterministic + "', $__key);\n\n$__html = app('livewire')->mount($__name, $__params, $__key, $__componentSlots);\n\necho $__html;\n\nunset($__html);\nunset($__key);\n$__key = $__keyOuter;\nunset($__keyOuter);\nunset($__name);\nunset($__params);\nunset($__componentSlots);\nunset($__split);\n?>").
		done(), nil
}

func (c *compiler) livewirePrecompile(value text) (text, error) {
	settings := c.environment.Livewire
	signature := value.bytes
	if c.path != "" {
		signature = []byte(c.path)
	}
	if hash := crc32.ChecksumIEEE(signature); !c.livewireHashed || c.livewirePathHash != hash {
		c.livewirePathHash, c.livewireHashed, c.livewireKeys = hash, true, 0
	}
	value, err := c.livewireTags(value)
	if err != nil {
		return text{}, err
	}
	if settings.Markers == MarkersInjected || settings.Keys == SmartKeysEnabled {
		if value, err = c.morph(value, settings.Markers, settings.Keys); err != nil {
			return text{}, err
		}
	}
	if settings.Keys == SmartKeysEnabled {
		return c.wireKeys(value)
	}
	return value, nil
}

func (c *compiler) tagAttributes(found captures, value text, index int) (*attributes, error) {
	tag := newAttributes()
	if err := parseAttributes(found.orEmpty(value, index), freshEcho, c.environment.ShortOpenTag, tag); err != nil {
		return nil, err
	}
	snapshot := slices.Clone(tag.entries)
	for index, known := range snapshot {
		if known.key != ":" || !known.value.is(trueValue) || index+1 >= len(snapshot) || !snapshot[index+1].value.is(trueValue) {
			continue
		}
		next := snapshot[index+1]
		tag.set(next.key, literal("$"+next.key, next.value.origin(0)))
		tag.remove(":")
	}
	return tag, nil
}

type livewireComponent struct {
	component  text
	attributes *attributes
	key        *text
}

var livewireAssetTags = map[string]string{
	"styles":  "@livewireStyles",
	"scripts": "@livewireScripts",
}

func (c *compiler) resolveLivewireTag(found captures, value text, origin uint32) (*livewireComponent, text, error) {
	tag, err := c.tagAttributes(found, value, 2)
	if err != nil {
		return nil, text{}, err
	}
	name := found.orEmpty(value, 1)
	if directive, ok := livewireAssetTags[name.String()]; ok {
		return nil, literal(directive, origin), nil
	}
	component := buildAt(origin).lit("'").add(name).lit("'").done()
	if name.is(dynamicAlias) || name.is("is") {
		dynamic, ok := tag.get("component")
		if !ok {
			dynamic, ok = tag.get("is")
		}
		if !ok {
			return nil, text{}, &DynamicLivewireComponentError{Location: c.location(origin)}
		}
		tag.remove("component")
		tag.remove("is")
		component = dynamic
	}
	var key *text
	if found, ok := tag.get("key"); ok {
		key = &found
	} else if found, ok := tag.get("wire:key"); ok {
		key = &found
	}
	if key != nil {
		tag.remove("key")
		tag.remove("wire:key")
	}
	c.recordLivewire(livewireName(component), AttributeArguments(tag.references()), key, origin)
	c.markGenerated(origin)
	return &livewireComponent{component: component, attributes: tag, key: key}, text{}, nil
}

func (c *compiler) livewireTags(value text) (text, error) {
	slotted, err := replaceWith(livewireSlotPattern, value, func(found captures, origin uint32) text {
		return buildAt(origin).
			lit("<?php if (isset($__slotName)) { $__slotNameOriginal = $__slotName; } ?>\n<?php $__slotName = ").
			add(found.orEmpty(value, 3)).
			lit("; ?>\n<?php ob_start(); ?>\n").
			done()
	})
	if err != nil {
		return text{}, err
	}
	closedSlots, err := replaceWith(livewireSlotClosingPattern, slotted, func(_ captures, origin uint32) text {
		return literal("<?php $__slotContent = ob_get_clean(); ?>\n<?php $__slots[$__slotName] = $__slotContent; ?>\n<?php if (isset($__slotNameOriginal)) { $__slotName = $__slotNameOriginal; unset($__slotNameOriginal); } ?>\n", origin)
	})
	if err != nil {
		return text{}, err
	}
	opened, err := livewireOpeningPattern.replace(closedSlots, func(found captures) (text, error) {
		start, _ := found.whole()
		origin := closedSlots.origin(start)
		resolved, directive, err := c.resolveLivewireTag(found, closedSlots, origin)
		if err != nil || resolved == nil {
			return directive, err
		}
		return buildAt(origin).
			lit("<?php if (isset($__component)) { $__componentOriginal = $__component; } ?>\n").
			lit("<?php if (isset($__key)) { $__keyOriginal = $__key; } ?>\n").
			lit("<?php if (isset($__attributes)) { $__attributesOriginal = $__attributes; } ?>\n").
			lit("<?php if (isset($__slots)) { $__slotsOriginal = $__slots; } ?>\n").
			lit("<?php $__component = ").add(resolved.component).
			lit("; ?>\n<?php $__key = ").add(orLiteral(resolved.key, nullLiteral, origin)).
			lit("; ?>\n<?php $__attributes = [").add(attributesToString(resolved.attributes.entries, nil, origin)).
			lit("]; ?>\n<?php $__slots = []; ?>\n<?php ob_start(); ?>\n").
			done(), nil
	})
	if err != nil {
		return text{}, err
	}
	closed, err := replaceWith(livewireClosingPattern, opened, func(_ captures, origin uint32) text {
		c.markGenerated(origin)
		return literal("<?php $__slots['default'] = ob_get_clean(); ?>\n@livewire($__component, $__attributes, key($__key), $__slots ?? [])\n<?php if (isset($__componentOriginal)) { $__component = $__componentOriginal; unset($__componentOriginal); } ?>\n<?php if (isset($__keyOriginal)) { $__key = $__keyOriginal; unset($__keyOriginal); } ?>\n<?php if (isset($__attributesOriginal)) { $__attributes = $__attributesOriginal; unset($__attributesOriginal); } ?>\n<?php if (isset($__slotsOriginal)) { $__slots = $__slotsOriginal; unset($__slotsOriginal); } ?>\n", origin)
	})
	if err != nil {
		return text{}, err
	}
	return livewireOpeningOrSelfPattern.replace(closed, func(found captures) (text, error) {
		start, _ := found.whole()
		origin := closed.origin(start)
		resolved, directive, err := c.resolveLivewireTag(found, closed, origin)
		if err != nil || resolved == nil {
			return directive, err
		}
		compiled := buildAt(origin).
			lit("@livewire(").add(resolved.component).
			lit(", [").add(attributesToString(resolved.attributes.entries, nil, origin)).
			lit("]")
		if resolved.key == nil {
			return compiled.lit(")").done(), nil
		}
		return compiled.lit(", key(").add(*resolved.key).lit("))").done(), nil
	})
}

var morphedDirectiveNames = []string{
	"if", "unless", "error", "isset", "empty", "auth", "guest", "switch", "foreach", "forelse", "while", "for",
}

func (c *compiler) morphedDirectives() morphDirectives {
	openings := slices.Clone(morphedDirectiveNames)
	for _, name := range c.environment.Directives.conditions {
		if !slices.Contains(openings, name) {
			openings = append(openings, name)
		}
	}
	closings := make([]string, len(openings))
	for index, name := range openings {
		closings[index] = endPrefix + name
	}
	return morphDirectives{opening: directivesPattern(openings), closing: directivesPattern(closings)}
}

func directivesPattern(names []string) *pattern {
	sorted := slices.Clone(names)
	slices.SortStableFunc(sorted, func(left, right string) int { return cmp.Compare(len(right), len(left)) })
	alternatives := make(altNode, 0, len(sorted))
	for _, name := range sorted {
		nodes := seqNode{lit("@"), ilit(name), notAhead(class(alphaSet()))}
		if strings.HasPrefix(name, "empty") {
			nodes = append(nodes, star(class(setOf(" \t\x0B\x0C"))), lit("("))
		}
		alternatives = append(alternatives, nodes)
	}
	return newPattern(alternatives)
}

func ignoredRanges(template []byte) ([]byteRange, error) {
	matches, err := ignoredTagPattern.all(template)
	if err != nil {
		return nil, err
	}
	type openTag struct {
		kind  string
		start int
	}
	var ranges []byteRange
	var stack []openTag
	for _, found := range matches {
		wholeStart, wholeEnd := found.whole()
		if start, end, ok := found.rangeOf(1); ok {
			stack = append(stack, openTag{kind: strings.ToLower(string(template[start:end])), start: wholeStart})
			continue
		}
		start, end, ok := found.rangeOf(2)
		if !ok {
			continue
		}
		kind := strings.ToLower(string(template[start:end]))
		for slot, open := range slices.Backward(stack) {
			if open.kind == kind {
				ranges = append(ranges, byteRange{start: open.start, end: wholeEnd})
				stack = slices.Delete(stack, slot, slot+1)
				break
			}
		}
	}
	return ranges, nil
}

func wrapCheck(inner string) string {
	if inner == "" {
		return ""
	}
	return checkOpen + inner + checkClose
}

type backward struct {
	original   text
	boundary   int
	tail       []text
	tailLength int
}

func (b *backward) len() int { return b.boundary + b.tailLength }

func (b *backward) from(at, limit int) text {
	var read text
	if at < b.boundary {
		end := b.boundary
		if limit < b.boundary-at {
			end = at + limit
		}
		read.push(b.original.slice(at, end))
	}
	skip := max(at-b.boundary, 0)
	for index := len(b.tail) - 1; index >= 0 && read.len() < limit; index-- {
		piece := b.tail[index]
		if skip >= piece.len() {
			skip -= piece.len()
			continue
		}
		wanted := limit - read.len()
		end := piece.len()
		if wanted < piece.len()-skip {
			end = skip + wanted
		}
		read.push(piece.slice(skip, end))
		skip = 0
	}
	return read
}

func (b *backward) untilParenthesis(at int) (text, uint32) {
	var segment text
	if at < b.boundary {
		piece := b.original.slice(at, b.boundary)
		if closing, ok := piece.findString(")", 0); ok {
			return piece.to(closing), piece.origin(closing)
		}
		segment.push(piece)
	}
	skip := max(at-b.boundary, 0)
	for _, piece := range slices.Backward(b.tail) {
		if skip >= piece.len() {
			skip -= piece.len()
			continue
		}
		rest := piece.from(skip)
		skip = 0
		if closing, ok := rest.findString(")", 0); ok {
			segment.push(rest.to(closing))
			return segment, rest.origin(closing)
		}
		segment.push(rest)
	}
	return segment, segment.origin(segment.len())
}

func (b *backward) replace(position, removed int, replacement text) {
	end := position + removed
	if end <= b.boundary {
		middle := b.original.slice(end, b.boundary)
		b.tailLength += middle.len() + replacement.len()
		b.tail = append(b.tail, middle, replacement)
	} else {
		rest := b.from(end, math.MaxInt)
		b.tailLength = rest.len() + replacement.len()
		b.tail = []text{rest, replacement}
	}
	b.boundary = position
}

func (b *backward) finish() text {
	joined := b.original.to(b.boundary)
	for _, piece := range slices.Backward(b.tail) {
		joined.push(piece)
	}
	return joined
}

func (b *backward) followedBy(at int, value string) bool {
	return value != "" && equalFoldASCII(b.from(at, len(value)).bytes, []byte(value))
}

func insideHTMLTag(template []byte, position int) bool {
	before := template[:position]
	for searchFrom := len(before); searchFrom > 0; {
		bracket := bytes.LastIndexByte(before[:searchFrom], '<')
		if bracket < 0 {
			return false
		}
		segment := before[bracket:]
		rest := segment[1:]
		if bytes.HasPrefix(rest, []byte("?")) || bytes.HasPrefix(rest, []byte("!--")) || !tagLike(rest) {
			searchFrom = bracket
			continue
		}
		return !closingBracket(segment)
	}
	return false
}

func tagLike(rest []byte) bool {
	unslashed := bytes.TrimPrefix(rest, []byte("/"))
	switch {
	case len(rest) > 0 && isASCIIAlpha(rest[0]):
		return true
	case len(rest) > 1 && rest[0] == '/' && isASCIIAlpha(rest[1]):
		return true
	case len(rest) > 1 && rest[0] == '!' && isASCIIAlpha(rest[1]):
		return true
	}
	return bytes.HasPrefix(unslashed, []byte("{{")) || bytes.HasPrefix(unslashed, []byte("{!!"))
}

func closingBracket(segment []byte) bool {
	single, double := false, false
	parentheses, braces := 0, 0
	for index := 1; index < len(segment); index++ {
		character, previous := segment[index], segment[index-1]
		switch {
		case !double && character == '\'' && previous != '\\':
			single = !single
		case !single && character == '"' && previous != '\\':
			double = !double
		case single || double:
		case character == '(':
			parentheses++
		case character == ')':
			parentheses = max(parentheses-1, 0)
		case character == '{':
			braces++
		case character == '}':
			braces = max(braces-1, 0)
		case character == '>' && parentheses == 0 && braces == 0:
			return true
		}
	}
	return false
}

type decision struct {
	removed     int
	replacement text
}

type morphMarkers struct {
	prefix, suffix string
}

func (b *backward) replaceOutsideTag(position int, found, replacement text, wrap morphMarkers) (decision, bool) {
	position = min(position, b.len())
	if insideHTMLTag(b.original.bytes, position) {
		return decision{}, false
	}
	origin := b.original.origin(position)
	replaced := literal(wrap.prefix, origin)
	replaced.push(replacement)
	replaced.pushStr(wrap.suffix, origin)
	return decision{removed: found.len(), replacement: replaced}, true
}

func (b *backward) prefixOpening(found text, position int, markers Markers, keys SmartKeys) (decision, bool, error) {
	var prefix, suffix string
	if markers == MarkersInjected {
		prefix += blockMarker
	}
	if keys == SmartKeysEnabled {
		isLoop, err := isLoopPattern.isMatch(found.bytes)
		if err != nil {
			return decision{}, false, err
		}
		if isLoop {
			prefix += openLoop
			suffix += startLoopIteration
		}
	}
	if prefix == "" && suffix == "" {
		return decision{}, false, nil
	}
	wrap := morphMarkers{prefix: wrapCheck(prefix), suffix: wrapCheck(suffix)}
	if b.followedBy(position+found.len(), wrap.suffix) {
		return decision{}, false, nil
	}
	made, ok := b.replaceOutsideTag(position, found, found, wrap)
	return made, ok, nil
}

func (b *backward) suffixClosing(found text, position int, markers Markers, keys SmartKeys) (decision, bool, error) {
	found = found.rtrim()
	var prefix, suffix string
	if markers == MarkersInjected {
		suffix += endBlockMarker
	}
	if keys == SmartKeysEnabled {
		isEndLoop, err := isEndLoopPattern.isMatch(found.bytes)
		if err != nil {
			return decision{}, false, err
		}
		if isEndLoop {
			prefix += endKeyedLoop
			suffix += closeLoop
		}
	}
	if prefix == "" && suffix == "" {
		return decision{}, false, nil
	}
	wrap := morphMarkers{prefix: wrapCheck(prefix), suffix: wrapCheck(suffix)}
	end := position + found.len()
	next := b.from(end, 1)
	if (!next.isEmpty() && isWordByte(next.bytes[0])) || b.followedBy(end, wrap.suffix) {
		return decision{}, false, nil
	}
	made, ok := b.replaceOutsideTag(position, found, found, wrap)
	return made, ok, nil
}

func (b *backward) suffixLoopEmpty(found text, position int, keys SmartKeys) (decision, bool) {
	found = found.rtrim()
	if keys != SmartKeysEnabled {
		return decision{}, false
	}
	wrap := morphMarkers{prefix: wrapCheck(endKeyedLoop), suffix: wrapCheck(closeLoop)}
	end := position + found.len()
	probe := end
	parenthesisFollows := false
	for {
		next := b.from(probe, 1)
		if next.isEmpty() {
			break
		}
		if strings.IndexByte(asciiWhitespace, next.bytes[0]) < 0 {
			parenthesisFollows = next.bytes[0] == '('
			break
		}
		probe++
	}
	if parenthesisFollows || b.followedBy(end, wrap.suffix) {
		return decision{}, false
	}
	return b.replaceOutsideTag(position, found, found, wrap)
}

func (b *backward) earlyExit(found text, position int, directive text, expression *text, markers Markers) (decision, bool, error) {
	if markers != MarkersInjected {
		return decision{}, false, nil
	}
	origin := found.origin(0)
	marker := wrapCheck(endBlockMarker)
	keyword := directive.String()
	replacement := literal(marker+"<?php "+keyword+"; ?>", origin)
	if expression != nil {
		level, ok, err := loopExitPattern.find(expression.bytes, 0)
		if err != nil {
			return decision{}, false, err
		}
		if ok {
			replacement = literal(marker+"<?php "+keyword+" "+phpMaxOne(level.orEmpty(*expression, 1).String())+"; ?>", origin)
		} else {
			replacement = buildAt(origin).lit("<?php if").add(*expression).lit(": ?>" + marker + "<?php " + keyword + "; ?>" + endIf).done()
		}
	}
	made, ok := b.replaceOutsideTag(position, found, replacement, morphMarkers{})
	return made, ok, nil
}

func (c *compiler) morph(template text, markers Markers, keys SmartKeys) (text, error) {
	directives := c.morphedDirectives()
	matches, err := statementPattern.all(template.bytes)
	if err != nil {
		return text{}, err
	}
	if len(matches) == 0 {
		return template, nil
	}
	excluded, err := ignoredRanges(template.bytes)
	if err != nil {
		return text{}, err
	}
	found := slices.Clone(matches)
	view := &backward{original: template, boundary: template.len()}
	for index := len(found) - 1; index >= 0; index-- {
		current := found[index]
		if current == nil {
			continue
		}
		position, _ := current.whole()
		name := current.orEmpty(template, 1)
		if name.startsWith("@") || insideAny(excluded, position) {
			continue
		}
		whole := current.orEmpty(template, 0)
		arguments := truthyCapture(current, template, 3)
		inner := truthyCapture(current, template, 4)
		for inner != nil && whole.endsWith(")") && !balanced(whole.bytes) {
			afterPosition := position + whole.len()
			if afterPosition >= view.len() {
				break
			}
			rest, parenthesis := view.untilParenthesis(afterPosition)
			closed := rest.clip()
			closed.pushStr(")", parenthesis)
			if previous := index - 1; previous >= 0 && found[previous] != nil {
				start, end := found[previous].whole()
				if closed.contains(string(template.slice(start, end).bytes)) {
					found[previous] = nil
					index = previous
				}
			}
			whole = *extended(&whole, closed)
			arguments = extended(arguments, closed)
			inner = extended(inner, rest)
		}
		made, ok, err := view.decide(whole, position, name, arguments, directives, markers, keys)
		if err != nil {
			return text{}, err
		}
		if ok {
			view.replace(position, made.removed, made.replacement)
		}
	}
	return view.finish(), nil
}

func insideAny(ranges []byteRange, position int) bool {
	for _, excluded := range ranges {
		if position >= excluded.start && position < excluded.end {
			return true
		}
	}
	return false
}

type morphDirectives struct {
	opening, closing *pattern
}

func (b *backward) decide(whole text, position int, name text, arguments *text, directives morphDirectives, markers Markers, keys SmartKeys) (decision, bool, error) {
	if matched, err := directives.opening.isMatch(whole.bytes); err != nil || matched {
		if err != nil {
			return decision{}, false, err
		}
		return b.prefixOpening(whole, position, markers, keys)
	}
	if matched, err := directives.closing.isMatch(whole.bytes); err != nil || matched {
		if err != nil {
			return decision{}, false, err
		}
		return b.suffixClosing(whole, position, markers, keys)
	}
	if matched, err := loopEmptyPattern.isMatch(whole.bytes); err != nil || matched {
		if err != nil {
			return decision{}, false, err
		}
		made, ok := b.suffixLoopEmpty(whole, position, keys)
		return made, ok, nil
	}
	matched, err := earlyExitPattern.isMatch(whole.bytes)
	if err != nil || !matched {
		return decision{}, false, err
	}
	return b.earlyExit(whole, position, name, arguments, markers)
}

func (c *compiler) wireKeys(contents text) (text, error) {
	cleaned, err := livewireSelfClosingPattern.replace(contents, func(captures) (text, error) {
		return literal("<__livewire-component-placeholder__>", 0), nil
	})
	if err != nil {
		return text{}, err
	}
	matches, err := wireKeyPattern.all(cleaned.bytes)
	if err != nil {
		return text{}, err
	}
	for _, found := range matches {
		key := found.orEmpty(cleaned, 0)
		if key.isEmpty() {
			continue
		}
		expression, err := c.keyExpression(found.orEmpty(cleaned, 1))
		if err != nil {
			return text{}, err
		}
		var replaced text
		start := 0
		for {
			at, ok := contents.find(key.bytes, start)
			if !ok {
				break
			}
			replaced.push(contents.slice(start, at))
			replaced.push(buildAt(contents.origin(at)).lit("<?php " + keysClass + "::$currentLoop['key'] = ").add(expression).lit("; ?>").done())
			replaced.push(contents.slice(at, at+key.len()))
			start = at + key.len()
		}
		replaced.push(contents.from(start))
		contents = replaced
	}
	return replaceWith(withAttributesPattern, contents, func(found captures, origin uint32) text {
		return buildAt(origin).add(found.orEmpty(contents, 1)).lit("\n<?php " + keysClass + "::processComponentKey($component); ?>\n").done()
	})
}

func (c *compiler) keyExpression(key text) (text, error) {
	echoed, err := compileEchos(key, c.echo())
	if err != nil {
		return text{}, err
	}
	switch {
	case echoed.startsWith("\r\n"):
		echoed = echoed.from(2)
	case echoed.startsWith("\n") || echoed.startsWith("\r"):
		echoed = echoed.from(1)
	}
	replaced, err := concatenateEchos(echoed, c.environment.ShortOpenTag)
	if err != nil {
		return text{}, err
	}
	return buildAt(key.origin(0)).lit("'").add(replaced).lit("'").done(), nil
}

type setAside struct {
	placeholder string
	directive   text
}

type islandState struct {
	current  int64
	max      int64
	started  int64
	setAside []setAside
	prefix   string
}

type islandSource struct {
	signature  string
	imports    *text
	occurrence string
	expression text
	inner      text
	origin     uint32
}

func (c *compiler) livewireIslands(content text) (text, error) {
	if !content.contains("@" + endIslandDirective) {
		return content, nil
	}
	signature := c.path
	if signature == "" {
		signature = strconv.FormatUint(uint64(crc32.ChecksumIEEE(content.bytes)), 10)
	}
	imports, err := extractImports(content)
	if err != nil {
		return text{}, err
	}
	var comments []text
	stripped, err := commentPattern.replace(content, func(found captures) (text, error) {
		start, _ := found.whole()
		placeholder := literal("[BLADE_COMMENT:"+strconv.Itoa(len(comments))+"]", content.origin(start))
		comments = append(comments, found.orEmpty(content, 0))
		return placeholder, nil
	})
	if err != nil {
		return text{}, err
	}
	state := &islandState{current: 1, max: 1, started: 1, prefix: setAsidePrefix}
	for stripped.contains(state.prefix) {
		state.prefix += "_"
	}
	result, err := statements(stripped, func(s *statement) (text, error) { return state.statement(s), nil })
	if err != nil {
		return text{}, err
	}
	result = restoreSetAside(result, state.setAside)
	restored := result
	result, err = commentPlaceholderPattern.replace(restored, func(found captures) (text, error) {
		index, err := strconv.Atoi(found.orEmpty(restored, 1).String())
		if err != nil || index >= len(comments) {
			return text{}, nil
		}
		return comments[index], nil
	})
	if err != nil {
		return text{}, err
	}
	for level := state.max; level >= state.current; level-- {
		current := result
		result, err = islandPattern(level).replace(current, func(found captures) (text, error) {
			start, _ := found.whole()
			origin := current.origin(start)
			inner := found.orEmpty(current, 4)
			if inner.contains(placeholderOpen) {
				inner = inner.
					replaceStr(placeholderOpen, "<?php if (isset($__placeholder)) { ob_start(); } if (isset($__placeholder)): ?>").
					replaceStr(placeholderClose, "<?php endif; if (isset($__placeholder)) { echo ob_get_clean(); return; } ?>")
			} else {
				inner = concat(literal("<?php if (isset($__placeholder)) { echo $__placeholder; return; } ?>\n\n", origin), inner)
			}
			return c.compileIsland(islandSource{
				signature:  signature,
				imports:    imports,
				occurrence: found.orEmpty(current, 2).String(),
				expression: found.orEmpty(current, 3),
				inner:      inner,
				origin:     origin,
			}), nil
		})
		if err != nil {
			return text{}, err
		}
	}
	return result, nil
}

func (s *islandState) statement(directive *statement) text {
	origin := directive.whole.origin(0)
	var compiled text
	switch {
	case directive.name.is(islandDirective):
		s.max = max(s.max, s.current)
		compiled = buildAt(origin).
			lit("[STARTISLAND:" + strconv.FormatInt(s.started, 10) + ":" + strconv.FormatInt(s.current, 10) + "](").
			add(customValue(directive.arguments)).
			lit(")").
			done()
		s.started++
		s.current++
	case directive.name.is(endIslandDirective):
		s.current--
		compiled = literal("[ENDISLAND:"+strconv.FormatInt(s.current, 10)+"]", origin)
	default:
		placeholder := s.prefix + strconv.Itoa(len(s.setAside)) + "]"
		s.setAside = append(s.setAside, setAside{placeholder: placeholder, directive: directive.whole})
		return literal(placeholder, origin)
	}
	if directive.arguments != nil {
		return compiled
	}
	return concat(compiled, directive.whitespace)
}

func restoreSetAside(result text, entries []setAside) text {
	if len(entries) == 0 {
		return result
	}
	var restored text
	for at := 0; at < result.len(); {
		var best *setAside
		for index := range entries {
			candidate := &entries[index]
			if bytes.HasPrefix(result.bytes[at:], []byte(candidate.placeholder)) && (best == nil || len(candidate.placeholder) > len(best.placeholder)) {
				best = candidate
			}
		}
		if best != nil {
			restored.push(best.directive)
			at += len(best.placeholder)
			continue
		}
		restored.push(result.slice(at, at+1))
		at++
	}
	return restored
}

func extractImports(content text) (*text, error) {
	prefix := content.explodeN("@"+islandDirective, 2)[0]
	var imports []text
	for {
		found, ok, err := leadingPHPPattern.find(prefix.bytes, 0)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		body := found.orEmpty(prefix, 1)
		ranges := useStatements(body.bytes)
		if len(ranges) > 0 {
			statements := make([]text, len(ranges))
			for index, statement := range ranges {
				statements[index] = body.slice(statement.start, statement.end)
			}
			origin := body.origin(0)
			imports = append(imports, buildAt(origin).lit(openTagPHP+"\n").add(implode(statements, "\n", origin)).lit("\n"+closeTag).done())
		}
		_, end := found.whole()
		prefix = prefix.from(end)
	}
	matches, err := useDirectivePattern.all(prefix.bytes)
	if err != nil {
		return nil, err
	}
	for _, found := range matches {
		imports = append(imports, found.orEmpty(prefix, 0))
	}
	if len(imports) == 0 {
		return nil, nil
	}
	joined := implode(imports, "\n", imports[0].origin(0))
	return &joined, nil
}

func (c *compiler) compileIsland(source islandSource) text {
	digest := md5.Sum([]byte(after(source.signature, c.environment.BasePath))) //nolint:gosec // see the import
	token := hex.EncodeToString(digest[:])[:md5PrefixLength] + "-" + source.occurrence
	path := filepath.Join(c.environment.Livewire.Cache, islandsDirectory, token+bladeExtension)
	output := literal("@island(token: '"+token+"')", source.origin)
	if !source.expression.trim().isEmpty() {
		output = buildAt(source.origin).lit("@island(").add(source.expression).lit(", token: '" + token + "')").done()
	}
	body := scopeProvider(source.expression, source.origin)
	body.push(source.inner)
	if source.imports != nil {
		body = concat(*source.imports, literal("\n\n", source.origin), body)
	}
	c.islands = append(c.islands, pendingIsland{token: token, source: body, path: path})
	return output
}

func scopeProvider(expression text, origin uint32) text {
	provider := buildAt(origin).lit(openTagPHP + "\n")
	if !expression.trim().isEmpty() {
		provider.
			lit("// Extract directive's \"with\" parameter (overrides component properties)\n$__islandScope = (function($name = null, $token = null, $lazy = false, $defer = false, $always = false, $skip = false, $with = []) {\n    return $with;\n})(").
			add(expression).
			lit(");\nif (!empty($__islandScope)) {\n    extract($__islandScope, EXTR_OVERWRITE);\n}\n\n")
	}
	return provider.
		lit("// Extract runtime \"with\" parameter if provided (overrides everything)\nif (isset($__runtimeWith) && is_array($__runtimeWith) && !empty($__runtimeWith)) {\n    extract($__runtimeWith, EXTR_OVERWRITE);\n}\n?>\n").
		done()
}
