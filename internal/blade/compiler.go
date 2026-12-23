package blade

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	rawBlockPrefix       = "__raw_block_"
	rawBlockSuffix       = "__"
	beginComponentMarker = "##BEGIN-COMPONENT-CLASS##"
	endComponentMarker   = "##END-COMPONENT-CLASS##"
	bladeCompilerSetup   = "<?php $__bladeCompiler = app('blade.compiler'); ?>"
	verbatimDirective    = "@verbatim"
	phpDirective         = "@php"
)

var (
	verbatimPattern = newPattern(seq(
		notBehind(setOf("@")),
		lit(verbatimDirective),
		group(1, star(spaceClass())),
		group(2, lazyStar(anyByte())),
		lit("@endverbatim"),
	))
	phpBlockPattern = newPattern(seq(
		notBehind(setOf("@")),
		lit(phpDirective),
		group(1, lazyStar(anyByte())),
		lit("@endphp"),
	))
	commentPattern        = newPattern(seq(lit("{{--"), group(1, lazyStar(anyByte())), lit("--}}")))
	rawPlaceholderPattern = newPattern(seq(lit("@"+rawBlockPrefix), group(1, plus(class(digitSet()))), lit(rawBlockSuffix+"@")))
	statementPattern      = newPattern(seq(
		anchor(nonWordBoundary),
		lit("@"),
		group(1, seq(opt(lit("@")), plus(wordClass()), opt(seq(lit(HintSeparator), plus(wordClass()))))),
		group(2, star(oneOf(" \t"))),
		opt(group(3, seq(lit("("), group(4, lazyStar(anyByte())), lit(")")))),
	))
	rawEchoPattern     = echoPattern("{!!", "!!}")
	regularEchoPattern = echoPattern("{{", "}}")
	escapedEchoPattern = echoPattern("{{{", "}}}")
)

func echoPattern(open, closing string) *pattern {
	return newPattern(seq(
		opt(group(1, lit("@"))),
		lit(open),
		star(spaceClass()),
		group(2, lazyPlus(anyByte())),
		star(spaceClass()),
		lit(closing),
		opt(group(3, seq(opt(lit("\r")), lit("\n")))),
	))
}

type statement struct {
	whole      text
	name       text
	whitespace text
	arguments  *text
	inner      *text
}

func truthyCapture(found captures, value text, index int) *text {
	captured := found.optional(value, index)
	if captured == nil || !captured.truthy() {
		return nil
	}
	return captured
}

func extended(value *text, tail text) *text {
	if value == nil {
		return nil
	}
	grown := value.clip()
	grown.push(tail)
	return &grown
}

type forward struct {
	done       text
	directives []int
	rest       text
	cursor     int
}

func (f *forward) global(restIndex int) int { return f.done.len() + max(restIndex-f.cursor, 0) }

func (f *forward) append(piece text) {
	base := f.done.len()
	for offset, character := range piece.bytes {
		if character == '@' {
			f.directives = append(f.directives, base+offset)
		}
	}
	f.done.push(piece)
}

func (f *forward) first(needle []byte) (int, bool) {
	if len(needle) > 0 && needle[0] == '@' {
		for _, start := range f.directives {
			if bytes.HasPrefix(f.done.bytes[start:], needle) {
				return start, true
			}
		}
	} else if found, ok := f.done.find(needle, 0); ok {
		return found, true
	}
	overlap := max(len(needle)-1, 0)
	windowStart := max(f.done.len()-overlap, 0)
	window := slices.Clone(f.done.from(windowStart).bytes)
	window = append(window, f.rest.slice(f.cursor, min(f.cursor+overlap, f.rest.len())).bytes...)
	if found, ok := find(window, needle, 0); ok {
		return windowStart + found, true
	}
	if found, ok := f.rest.find(needle, f.cursor); ok {
		return f.global(found), true
	}
	return 0, false
}

func (f *forward) untilParenthesis(start int) (text, uint32) {
	var segment text
	if start < f.done.len() {
		piece := f.done.from(start)
		if closing, ok := piece.findString(")", 0); ok {
			return piece.to(closing), piece.origin(closing)
		}
		segment.push(piece)
	}
	restStart := f.cursor + max(start-f.done.len(), 0)
	tail, ok := f.rest.findString(")", restStart)
	if !ok {
		tail = f.rest.len()
	}
	segment.push(f.rest.slice(restStart, tail))
	return segment, f.rest.origin(tail)
}

func (f *forward) replaceFirst(needle []byte, replacement text) {
	if found, ok := f.rest.find(needle, f.cursor); ok {
		f.append(f.rest.slice(f.cursor, found))
		f.append(replacement)
		f.cursor = found + len(needle)
		return
	}
	full := f.done
	full.push(f.rest.from(f.cursor))
	f.done, f.directives, f.rest, f.cursor = text{}, nil, full, 0
}

func (f *forward) finish() text {
	f.done.push(f.rest.from(f.cursor))
	return f.done
}

func statements(template text, handler func(*statement) (text, error)) (text, error) {
	matches, err := statementPattern.all(template.bytes)
	if err != nil {
		return text{}, err
	}
	if len(matches) == 0 {
		return template.clip(), nil
	}
	found := make([]*statement, len(matches))
	for index, match := range matches {
		found[index] = &statement{
			whole:      match.orEmpty(template, 0),
			name:       match.orEmpty(template, 1),
			whitespace: match.orEmpty(template, 2),
			arguments:  truthyCapture(match, template, 3),
			inner:      truthyCapture(match, template, 4),
		}
	}
	cursor := &forward{done: sized(template.len()), rest: template}
	for index := 0; index < len(found) && found[index] != nil; index++ {
		current := *found[index]
		for current.inner != nil && current.whole.endsWith(")") && !balanced(current.whole.bytes) {
			position, ok := cursor.first(current.whole.bytes)
			if !ok {
				break
			}
			rest, parenthesis := cursor.untilParenthesis(position + current.whole.len())
			closed := rest.clip()
			closed.pushStr(")", parenthesis)
			if next := index + 1; next < len(found) && found[next] != nil && closed.contains(string(found[next].whole.bytes)) {
				found[next] = nil
				index = next
			}
			current.whole = *extended(&current.whole, closed)
			current.arguments = extended(current.arguments, closed)
			current.inner = extended(current.inner, rest)
		}
		replacement, err := handler(&current)
		if err != nil {
			return text{}, err
		}
		cursor.replaceFirst(current.whole.bytes, replacement)
	}
	return cursor.finish(), nil
}

type echo struct {
	format      EchoFormat
	stringables Stringables
}

func wrapInEchoHandler(value text, settings echo) text {
	unwrapped := value.trim()
	if value.endsWith(";") {
		unwrapped = unwrapped.beforeLast(";")
	}
	if settings.stringables == StringablesAbsent {
		return unwrapped
	}
	return buildAt(value.origin(0)).lit("$__bladeCompiler->applyEchoHandler(").add(unwrapped).lit(")").done()
}

func doubledNewline(found captures, value text) text {
	newline := found.orEmpty(value, 3)
	return concat(newline, newline)
}

func rawEchos(value text, settings echo) (text, error) {
	return rawEchoPattern.replace(value, func(found captures) (text, error) {
		whole := found.orEmpty(value, 0)
		if found.matched(1) {
			return whole.from(1), nil
		}
		return buildAt(whole.origin(0)).
			lit("<?php echo ").
			add(wrapInEchoHandler(found.orEmpty(value, 2), settings)).
			lit("; ?>").
			add(doubledNewline(found, value)).
			done(), nil
	})
}

func escapedEchos(value text, settings echo) (text, error) {
	return escapedEchoPattern.replace(value, func(found captures) (text, error) {
		whole := found.orEmpty(value, 0)
		if found.matched(1) {
			return whole, nil
		}
		return buildAt(whole.origin(0)).
			lit("<?php echo e(").
			add(wrapInEchoHandler(found.orEmpty(value, 2), settings)).
			lit("); ?>").
			add(doubledNewline(found, value)).
			done(), nil
	})
}

var echoSuffixes = map[EchoFormat]string{
	EchoEscaped:          ")",
	EchoDoubleEncoded:    ", true)",
	EchoNotDoubleEncoded: ", false)",
}

func regularEchos(value text, settings echo) (text, error) {
	return regularEchoPattern.replace(value, func(found captures) (text, error) {
		whole := found.orEmpty(value, 0)
		if found.matched(1) {
			return whole.from(1), nil
		}
		return buildAt(whole.origin(0)).
			lit("<?php echo e(").
			add(wrapInEchoHandler(found.orEmpty(value, 2), settings)).
			lit(echoSuffixes[settings.format]).
			lit("; ?>").
			add(doubledNewline(found, value)).
			done(), nil
	})
}

func compileEchos(value text, settings echo) (text, error) {
	raw, err := rawEchos(value, settings)
	if err != nil {
		return text{}, err
	}
	escaped, err := escapedEchos(raw, settings)
	if err != nil {
		return text{}, err
	}
	return regularEchos(escaped, settings)
}

func compileComments(value text) (text, error) {
	return commentPattern.replace(value, func(captures) (text, error) { return text{}, nil })
}

func isRawPlaceholder(name string) bool {
	rest, found := strings.CutPrefix(name, rawBlockPrefix)
	if !found {
		return false
	}
	number, found := strings.CutSuffix(rest, rawBlockSuffix)
	return found && number != "" && digits(number) == len(number)
}

type pendingIsland struct {
	token  string
	source text
	path   string
}

type compiler struct {
	environment       *Environment
	lookup            Lookup
	path              string
	template          []byte
	lines             []uint32
	footer            []text
	rawBlocks         []text
	firstCaseInSwitch bool
	forElseCounter    int64
	lastSection       string
	componentHashes   []string
	onceCounter       uint32
	depth             uint32
	references        References
	generated         map[uint32]struct{}
	livewirePathHash  uint32
	livewireHashed    bool
	livewireKeys      uint32
	livewireScripts   uint32
	islands           []pendingIsland
}

func newCompiler(environment *Environment, lookup Lookup, path string, template []byte, lines []uint32) *compiler {
	return &compiler{
		environment:       environment,
		lookup:            lookup,
		path:              path,
		template:          template,
		lines:             lines,
		firstCaseInSwitch: true,
		generated:         map[uint32]struct{}{},
	}
}

func sortByLocation[T any](references []T, locate func(T) Location) {
	slices.SortStableFunc(references, func(left, right T) int {
		return compareLocations(locate(left), locate(right))
	})
}

func (c *compiler) finish() (References, []pendingIsland) {
	references := c.references
	sortByLocation(references.Views, func(reference ViewReference) Location { return reference.Location })
	sortByLocation(references.Components, func(reference ComponentReference) Location { return reference.Location })
	sortByLocation(references.Livewire, func(reference LivewireReference) Location { return reference.Location })
	sortByLocation(references.Wire, func(reference WireDirective) Location { return reference.Location })
	sortByLocation(references.Injections, func(reference Injection) Location { return reference.Location })
	sortByLocation(references.Abilities, func(reference Ability) Location { return reference.Location })
	sortByLocation(references.Directives, func(reference DirectiveReference) Location { return reference.Location })
	return references, c.islands
}

func (c *compiler) location(origin uint32) Location { return location(c.lines, origin) }

func (c *compiler) echo() echo {
	return echo{format: c.environment.Echo, stringables: c.environment.Stringables}
}

func (c *compiler) isGenerated(origin uint32) bool {
	_, generated := c.generated[origin]
	return generated
}

func (c *compiler) markGenerated(origin uint32) { c.generated[origin] = struct{}{} }

func (c *compiler) compileString(value text) (text, error) {
	c.footer = c.footer[:0]
	c.depth++
	top := c.depth == 1
	var err error
	if c.environment.Livewire != nil {
		if value, err = c.livewireIslands(value); err != nil {
			return text{}, err
		}
	}
	if value, err = c.storeUncompiledBlocks(value); err != nil {
		return text{}, err
	}
	uncommented, err := compileComments(value)
	if err != nil {
		return text{}, err
	}
	if top {
		if err := c.scanWire(uncommented); err != nil {
			return text{}, err
		}
	}
	if value, err = c.compileComponents(uncommented); err != nil {
		return text{}, err
	}
	if c.environment.Livewire != nil {
		if value, err = c.livewirePrecompile(value); err != nil {
			return text{}, err
		}
	}
	result, err := c.compileRegions(value)
	if err != nil {
		return text{}, err
	}
	if len(c.rawBlocks) > 0 {
		if result, err = c.restoreRawContent(result); err != nil {
			return text{}, err
		}
	}
	if len(c.footer) > 0 {
		result = c.addFooters(result)
	}
	if c.environment.Stringables == StringablesRegistered {
		result = concat(literal(bladeCompilerSetup, 0), result)
	}
	c.depth--
	return result.replaceStr(beginComponentMarker, "").replaceStr(endComponentMarker, ""), nil
}

func (c *compiler) compileRegions(value text) (text, error) {
	found, err := regions(value.bytes, c.environment.ShortOpenTag)
	if err != nil {
		return text{}, err
	}
	parts := make([]text, 0, len(found))
	for _, piece := range found {
		part := value.slice(piece.start, piece.end)
		if piece.kind == regionPHP {
			parts = append(parts, part)
			continue
		}
		compiled, err := statements(part, c.compileStatement)
		if err != nil {
			return text{}, err
		}
		echoed, err := compileEchos(compiled, c.echo())
		if err != nil {
			return text{}, err
		}
		parts = append(parts, echoed)
	}
	if len(parts) == 1 {
		return parts[0], nil
	}
	return concat(parts...), nil
}

func (c *compiler) storeUncompiledBlocks(value text) (text, error) {
	if value.contains(verbatimDirective) {
		var verbatim []text
		source := value
		replaced, err := verbatimPattern.replace(source, func(found captures) (text, error) {
			block := found.orEmpty(source, 2)
			verbatim = append(verbatim, block)
			start, _ := found.whole()
			return concat(found.orEmpty(source, 1), c.storeRawBlock(block, source.origin(start))), nil
		})
		if err != nil {
			return text{}, err
		}
		value = replaced
		if c.depth == 1 {
			for _, block := range verbatim {
				if err := c.scanWire(block); err != nil {
					return text{}, err
				}
			}
		}
	}
	if !value.contains(phpDirective) {
		return value, nil
	}
	source := value
	return phpBlockPattern.replace(source, func(found captures) (text, error) {
		whole := found.orEmpty(source, 0)
		block := buildAt(whole.origin(0)).lit(openTagPHP).add(found.orEmpty(source, 1)).lit(closeTag).done()
		start, _ := found.whole()
		return c.storeRawBlock(block, source.origin(start)), nil
	})
}

func (c *compiler) storeRawBlock(block text, origin uint32) text {
	c.rawBlocks = append(c.rawBlocks, block)
	return literal("@"+rawBlockPrefix+strconv.Itoa(len(c.rawBlocks)-1)+rawBlockSuffix+"@", origin)
}

func (c *compiler) restoreRawContent(result text) (text, error) {
	restored, err := rawPlaceholderPattern.replace(result, func(found captures) (text, error) {
		index, err := strconv.Atoi(found.orEmpty(result, 1).String())
		if err != nil || index >= len(c.rawBlocks) {
			return text{}, nil
		}
		return c.rawBlocks[index], nil
	})
	if err != nil {
		return text{}, err
	}
	c.rawBlocks = c.rawBlocks[:0]
	return restored, nil
}

func (c *compiler) addFooters(result text) text {
	joined := result.ltrimWith("\n").clip()
	origin := result.origin(result.len())
	joined.pushStr("\n", origin)
	footers := slices.Clone(c.footer)
	slices.Reverse(footers)
	joined.push(implode(footers, "\n", origin))
	return joined
}

func (c *compiler) pushFooter(footer text) { c.footer = append(c.footer, footer) }

func (c *compiler) compileStatement(s *statement) (text, error) {
	if s.name.contains("@") {
		tail := s.whitespace
		if s.arguments != nil {
			tail = *s.arguments
		}
		return concat(s.name, tail), nil
	}
	origin := s.whole.origin(0)
	compiled, recognised, err := c.compileKnown(s, origin)
	if err != nil {
		return text{}, err
	}
	if !recognised {
		if !isRawPlaceholder(strings.ToLower(s.name.String())) {
			c.recordDirective(s, RecognitionUnknown, origin)
		}
		return s.whole, nil
	}
	if s.arguments != nil {
		return compiled, nil
	}
	return concat(compiled, s.whitespace), nil
}

func (c *compiler) compileKnown(s *statement, origin uint32) (text, bool, error) {
	if handler, ok := c.environment.Directives.get(s.name.String()); ok {
		return handler.compile(c, s, customValue(s.arguments), origin), true, nil
	}
	if compiled, ok, err := c.livewireDirective(s, origin); err != nil || ok {
		return compiled, ok, err
	}
	return c.builtin(strings.ToLower(s.name.String()), s.arguments, origin)
}

func (c *compiler) recordDirective(s *statement, recognition Recognition, origin uint32) {
	var arguments *string
	if s.arguments != nil {
		value := s.arguments.String()
		arguments = &value
	}
	c.references.Directives = append(c.references.Directives, DirectiveReference{
		Name:        s.name.String(),
		Arguments:   arguments,
		Recognition: recognition,
		Location:    c.location(origin),
	})
}

func customValue(arguments *text) text {
	if arguments == nil {
		return text{}
	}
	value := *arguments
	if value.startsWith("(") && value.endsWith(")") {
		value = value.slice(1, max(value.len()-1, 1))
	}
	return value.trim()
}

func (c *compiler) recordInclusion(inclusion Inclusion, names []string, expression text, origin uint32) {
	c.references.Views = append(c.references.Views, ViewReference{
		Inclusion:  inclusion,
		Names:      names,
		Expression: expression.String(),
		Location:   c.location(origin),
	})
}

func (c *compiler) uuid() string {
	c.onceCounter++
	seed := c.template
	if c.path != "" {
		seed = []byte(c.path)
	}
	hex := xxh128(fmt.Appendf(slices.Clone(seed), ":once:%d", c.onceCounter))
	return hex[0:8] + "-" + hex[8:12] + "-4" + hex[13:16] + "-8" + hex[17:20] + "-" + hex[20:32]
}
