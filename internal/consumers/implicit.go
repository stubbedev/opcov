package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	methodGetIterator          = "getIterator"
	methodCurrent              = "current"
	methodKey                  = "key"
	methodCount                = "count"
	methodSetState             = "__set_state"
	methodDebugInfo            = "__debugInfo"
	interfaceIterator          = "Iterator"
	interfaceIteratorAggregate = "IteratorAggregate"
	optionAllowedClasses       = "allowed_classes"
	parameterValue             = "value"
	parameterIterator          = "iterator"
	parameterPreserveKeys      = "preserve_keys"
	parameterOptions           = "options"
	offsetKeyword              = "["
	traversableValue           = 1
)

var offsetMethods = [magicCount]string{
	magicGet:   "offsetGet",
	magicSet:   "offsetSet",
	magicIsset: "offsetExists",
	magicUnset: "offsetUnset",
}

type iteration uint8

const (
	iterationAdvanced iteration = iota
	iterationValues
	iterationEntries
	iterationCount
)

var iterationSteps = []string{"rewind", "valid", "next"}

var iterationMethods = [iterationCount][]string{
	iterationAdvanced: iterationSteps,
	iterationValues:   slices.Concat(iterationSteps, []string{methodCurrent}),
	iterationEntries:  slices.Concat(iterationSteps, []string{methodCurrent, methodKey}),
}

type family uint8

const (
	familyConverted family = iota
	familyOffset
	familyIterated
	familyCounted
	familyCloned
	familySerialized
	familyUnserialized
	familyExported
	familyDumped
	familyCount
)

var familyMethods = [familyCount][]string{
	familyOffset:       slices.DeleteFunc(slices.Clone(offsetMethods[:]), func(method string) bool { return method == "" }),
	familyIterated:     slices.Concat([]string{methodGetIterator}, iterationMethods[iterationEntries]),
	familyCounted:      {methodCount},
	familyCloned:       {token.TextCloneMethod, token.TextDestructor},
	familySerialized:   {token.TextSerializeMethod, token.TextSleep},
	familyUnserialized: {token.TextUnserializeMethod, token.TextWakeup, token.TextDestructor},
	familyExported:     {methodSetState},
	familyDumped:       {methodDebugInfo},
}

var familyKeywords = [familyCount][]string{
	familyOffset:   {offsetKeyword, token.TextList},
	familyIterated: {token.TextForeach, token.TextYield, token.TextEllipsis},
	familyCloned:   {token.TextClone},
}

type implicitFunction struct {
	family family
	use    func(c *collector, call ast.Node, args ast.ArgList)
}

func onArgument(parameter string, use func(c *collector, value ast.Expr)) func(*collector, ast.Node, ast.ArgList) {
	return func(c *collector, _ ast.Node, args ast.ArgList) {
		if value, given := scripts.Argument(args, c.source.Src, 0, parameter); given {
			use(c, value)
		}
	}
}

func onEveryArgument(use func(c *collector, value ast.Expr)) func(*collector, ast.Node, ast.ArgList) {
	return func(c *collector, _ ast.Node, args ast.ArgList) {
		for _, value := range scripts.ArgumentValues(args) {
			use(c, value)
		}
	}
}

func converting(conv conversion) func(*collector, ast.Expr) {
	return func(c *collector, value ast.Expr) { c.convert(value, conv) }
}

func iterating(it iteration) func(*collector, ast.Expr) {
	return func(c *collector, value ast.Expr) { c.iterated(value, it) }
}

var implicitFunctions = map[string]implicitFunction{
	"json_encode":       {familyConverted, onArgument(parameterValue, converting(toJSON))},
	"strval":            {familyConverted, onArgument(parameterValue, converting(toText))},
	"count":             {familyCounted, onArgument(parameterValue, (*collector).counted)},
	"sizeof":            {familyCounted, onArgument(parameterValue, (*collector).counted)},
	"iterator_count":    {familyIterated, onArgument(parameterIterator, iterating(iterationAdvanced))},
	"iterator_apply":    {familyIterated, onArgument(parameterIterator, iterating(iterationAdvanced))},
	"iterator_to_array": {familyIterated, (*collector).iteratorToArray},
	"serialize":         {familySerialized, onArgument(parameterValue, (*collector).serialized)},
	"unserialize":       {familyUnserialized, (*collector).unserialized},
	"var_export":        {familyExported, onArgument(parameterValue, (*collector).exported)},
	"print_r":           {familyDumped, onArgument(parameterValue, (*collector).dumped)},
	"var_dump":          {familyDumped, onEveryArgument((*collector).dumped)},
	"debug_zval_dump":   {familyDumped, onEveryArgument((*collector).dumped)},
	"dump":              {familyDumped, onEveryArgument((*collector).dumped)},
	"dd":                {familyDumped, onEveryArgument((*collector).dumped)},
}

var impliedWords = func() map[string][]string {
	words := map[string][]string{strings.ToLower(token.TextConstructor): {newWord}, strings.ToLower(token.TextDestructor): {newWord}}
	for f, methods := range familyMethods {
		found := slices.Clone(familyKeywords[f])
		for name, function := range implicitFunctions {
			if function.family == family(f) {
				found = append(found, name)
			}
		}
		for _, method := range methods {
			lowered := strings.ToLower(method)
			words[lowered] = append(words[lowered], found...)
		}
	}
	for _, conv := range conventions {
		for _, method := range conv.handling.reached() {
			lowered := strings.ToLower(method)
			words[lowered] = append(words[lowered], conv.owner.words()...)
		}
	}
	for _, serialiser := range serialisers {
		lowered := strings.ToLower(serialiser)
		words[lowered] = append(words[lowered], respondedWords...)
	}
	return words
}()

func (c *collector) implicitFunction(call ast.Node, candidates []string, args ast.ArgList) {
	for _, candidate := range candidates {
		if _, declared := c.h.Codebase().Function(candidate); !declared {
			continue
		}
		if function, ok := implicitFunctions[strings.ToLower(candidate)]; ok {
			function.use(c, call, args)
		}
		return
	}
}

func (c *collector) implicitCalls(n ast.Node) {
	switch n.Kind() {
	case ast.KindForeach:
		foreach := ast.Narrow[ast.Foreach](n)
		it := iterationEntries
		if foreach.Key().IsNil() {
			it = iterationValues
		}
		c.iterated(foreach.Subject(), it)
		c.destructured(foreach.Value(), c.elementType(c.typeOf(foreach.Subject().ID())))
	case ast.KindYieldFrom:
		c.iterated(ast.Narrow[ast.YieldFrom](n).Operand(), iterationEntries)
	case ast.KindArg:
		if arg := ast.Narrow[ast.Arg](n); arg.Unpack() {
			c.iterated(arg.Value(), iterationEntries)
		}
	case ast.KindArrayItem:
		if item := ast.Narrow[ast.ArrayItem](n); item.Unpack() {
			c.iterated(item.Value(), iterationEntries)
		}
	case ast.KindClone:
		c.cloned(ast.Narrow[ast.Clone](n).Operand())
	}
}

func (c *collector) called(at ast.Node, member string, receivers Classes) {
	c.calledFloored(at, member, receivers, target.Typed)
}

func (c *collector) calledFloored(at ast.Node, member string, receivers Classes, floor target.Resolution) {
	for _, reference := range calls([]string{member}, receivers) {
		c.pushFloored(at, reference, floor)
	}
}

func (c *collector) offsets(container ast.Expr, u usage) {
	receivers := c.types(container.ID())
	for _, m := range usageMagics[u] {
		if method := offsetMethods[m]; method != "" {
			c.called(container.Node(), method, receivers)
		}
	}
}

func (c *collector) destructured(pattern ast.Expr, container types.Type) {
	var items ast.Nodes[ast.ArrayItem]
	switch pattern.Kind() {
	case ast.KindArray:
		items = ast.Narrow[ast.Array](pattern).Items()
	case ast.KindList:
		items = ast.Narrow[ast.List](pattern).Items()
	default:
		return
	}
	offset := c.offsetType(container)
	for _, item := range items.All() {
		if !item.IsNil() && !item.Unpack() {
			c.destructured(item.Value(), offset)
		}
	}
	c.called(pattern.Node(), offsetMethods[magicGet], classesOf(container, c.this(), readObjects))
}

func (c *collector) offsetType(container types.Type) types.Type {
	return c.joined(container, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindNamed {
			return types.Type{}, false
		}
		found, ok := c.h.Lookup(target.Method, atom.Class(), offsetMethods[magicGet])
		if !ok {
			return types.Type{}, false
		}
		returned := found.Type(c.dst)
		return returned, !returned.IsNil()
	})
}

func (c *collector) elementType(iterable types.Type) types.Type {
	return c.joined(iterable, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindNamed {
			return types.Type{}, false
		}
		return c.iteratedValue(atom)
	})
}

func (c *collector) joined(t types.Type, object func(atom types.Type) (types.Type, bool)) types.Type {
	if t.IsNil() {
		return t
	}
	var joined []types.Type
	for atom := range t.Atoms() {
		switch atom.Kind() {
		case types.KindShape, types.KindList, types.KindArray:
			joined = append(joined, arrayValues(atom)...)
			continue
		}
		if found, ok := object(atom); ok {
			joined = append(joined, found)
			continue
		}
		joined = append(joined, c.dst.Mixed(types.MixedAny))
	}
	return c.dst.Union(joined...)
}

func (c *collector) iteratedValue(named types.Type) (types.Type, bool) {
	traversable, ok := c.h.Class(interfaceTraversable)
	if !ok || traversable.Decl().NumTemplates() <= traversableValue {
		return types.Type{}, false
	}
	k, ok := c.h.Class(named.Class())
	if !ok {
		return types.Type{}, false
	}
	return templateArgument(c.h, c.dst, k, named, queried{ancestor: interfaceTraversable, template: traversable.Decl().Template(traversableValue).Name()})
}

func (c *collector) iterated(value ast.Expr, it iteration) {
	receivers := c.types(value.ID())
	aggregates := c.excluding(receivers, interfaceIterator)
	iterators := receivers.with(sortedSet(slices.Concat(c.excluding(receivers, interfaceIteratorAggregate).Known, c.producedIterators(aggregates))))
	c.called(value.Node(), methodGetIterator, aggregates)
	for _, method := range iterationMethods[it] {
		c.called(value.Node(), method, iterators)
	}
}

func (c *collector) iteratorToArray(_ ast.Node, args ast.ArgList) {
	it := iterationEntries
	if preserve, given := scripts.Argument(args, c.source.Src, 1, parameterPreserveKeys); given && c.typeOf(preserve.ID()).Kind() == types.KindFalse {
		it = iterationValues
	}
	if value, given := scripts.Argument(args, c.source.Src, 0, parameterIterator); given {
		c.iterated(value, it)
	}
}

func (c *collector) excluding(classes Classes, family string) Classes {
	return classes.with(slices.DeleteFunc(slices.Clone(classes.Known), func(class string) bool { return c.h.Is(class, family) }))
}

func (c *collector) lacking(classes Classes, method string) Classes {
	return classes.with(slices.DeleteFunc(slices.Clone(classes.Known), func(class string) bool {
		_, declared := c.h.Lookup(target.Method, class, method)
		return declared
	}))
}

func (c *collector) producedIterators(aggregates Classes) []string {
	var produced []string
	for _, class := range aggregates.Known {
		if found, ok := c.h.Lookup(target.Method, class, methodGetIterator); ok {
			produced = append(produced, classesOf(found.Type(c.dst), class, readObjects).Known...)
		}
	}
	return produced
}

func (c *collector) counted(value ast.Expr) {
	c.called(value.Node(), methodCount, c.types(value.ID()))
}

func (c *collector) cloned(value ast.Expr) {
	receivers := c.types(value.ID())
	c.called(value.Node(), token.TextCloneMethod, receivers)
	c.called(value.Node(), token.TextDestructor, receivers)
}

func (c *collector) serialized(value ast.Expr) {
	receivers := c.reachable(value, token.TextSerializeMethod)
	c.called(value.Node(), token.TextSerializeMethod, receivers)
	c.called(value.Node(), token.TextSleep, c.lacking(receivers, token.TextSerializeMethod))
}

func (c *collector) exported(value ast.Expr) {
	c.called(value.Node(), methodSetState, c.reachable(value, ""))
}

func (c *collector) dumped(value ast.Expr) {
	c.called(value.Node(), methodDebugInfo, c.reachable(value, methodDebugInfo))
}

func (c *collector) unserialized(call ast.Node, args ast.ArgList) {
	created := unknownClasses()
	if options, given := scripts.Argument(args, c.source.Src, 1, parameterOptions); given {
		created = c.allowedClasses(c.typeOf(options.ID()))
	}
	c.called(call, token.TextUnserializeMethod, created)
	c.called(call, token.TextWakeup, c.lacking(created, token.TextUnserializeMethod))
	c.called(call, token.TextDestructor, created)
}

func (c *collector) reachable(value ast.Expr, own string) Classes {
	roots := flattenedClasses(c.typeOf(value.ID()), c.this())
	reached := slices.Clone(roots.Known)
	open := roots.Open
	for i := 0; i < len(reached); i++ {
		held, ok := c.held(reached[i], own)
		if !ok {
			open = true
			continue
		}
		for _, t := range held {
			var found collected
			flatten(&found, t, reached[i])
			open = open || found.unknown
			for _, class := range found.classes {
				if !slices.ContainsFunc(reached, func(known string) bool { return strings.EqualFold(known, class) }) {
					reached = append(reached, class)
				}
			}
		}
	}
	return Classes{Known: sortedSet(reached), Open: open}
}

func (c *collector) held(class, own string) ([]types.Type, bool) {
	k, ok := c.h.Codebase().Class(class)
	if !ok {
		return nil, false
	}
	if own != "" {
		if found, ok := k.Method(own); ok {
			returned := found.Type(c.dst)
			return []types.Type{returned}, !returned.IsNil()
		}
	}
	var held []types.Type
	for found := range k.Members() {
		member := found.Member()
		if member.Kind() != symbols.Property || member.Flags()&symbols.Static != 0 {
			continue
		}
		declared := found.Type(c.dst)
		if declared.IsNil() {
			return nil, false
		}
		held = append(held, declared)
	}
	return held, true
}

func (c *collector) allowedClasses(options types.Type) Classes {
	if options.IsNil() {
		return unknownClasses()
	}
	var allowed []string
	for atom := range options.Atoms() {
		listed, ok := shapeEntry(atom, optionAllowedClasses)
		if !ok {
			return unknownClasses()
		}
		for entry := range listed.Atoms() {
			switch entry.Kind() {
			case types.KindFalse:
			case types.KindShape, types.KindList, types.KindArray:
				for _, item := range arrayValues(entry) {
					classes := classesOf(item, c.this(), readClassNames)
					if classes.Open {
						return unknownClasses()
					}
					allowed = append(allowed, classes.Known...)
				}
			default:
				return unknownClasses()
			}
		}
	}
	return knownClasses(allowed...)
}

func shapeEntry(shape types.Type, key string) (types.Type, bool) {
	for k, value := range shapeItems(shape) {
		if text, ok := literalText(k); ok && text == key {
			return value, true
		}
	}
	return types.Type{}, false
}

func arrayValues(t types.Type) []types.Type {
	if t.Kind() != types.KindShape {
		return []types.Type{t.Value()}
	}
	values := make([]types.Type, 0, t.Len())
	for _, value := range shapeItems(t) {
		values = append(values, value)
	}
	return values
}
