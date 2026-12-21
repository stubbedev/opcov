package blade

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	whatwgWhitespace = " \t\n\x0C\r"
	maskDelimiter    = "___"
	wirePrefix       = "wire:"
)

var wirePattern = newPattern(seq(
	behind(spaceSet()),
	lit(wirePrefix),
	group(1, plus(class(wordSet().union(setOf(".:-"))))),
	opt(seq(
		star(spaceClass()),
		lit("="),
		star(spaceClass()),
		alt(
			seq(lit(`"`), group(2, star(noneOf(`"`))), lit(`"`)),
			seq(lit("'"), group(3, star(noneOf("'"))), lit("'")),
		),
	)),
))

var skippedIdentifiers = []string{"JSON", "true", "false", "null", "undefined", "this", "$wire", "$event"}

var passiveDirectives = []string{
	"snapshot", "effects", "loading", "ignore", "id", "data", "key", "dirty", "offline", "confirm",
	"replace", "navigate", "transition", "cloak", "current", "ref", "stream", "island",
	"sort:item", "sort:group", "sort:group-id", "sort:handle", "sort:ignore",
}

func wireKind(name string) WireKind {
	switch {
	case name == "model":
		return WireModel
	case name == "target":
		return WireTarget
	case name == "show" || name == "text" || strings.HasPrefix(name, "bind"):
		return WireReactive
	case slices.Contains(passiveDirectives, name):
		return WireOther
	}
	return WireAction
}

func protectedEnd(expression []byte, at int) (int, bool) {
	rest := expression[at:]
	switch {
	case rest[0] == '"' || rest[0] == '\'' || rest[0] == '`':
		return quotedEnd(expression, at)
	case bytes.HasPrefix(rest, []byte(blockCommentOpen)):
		end, ok := find(expression, []byte(blockCommentClose), at+len(blockCommentOpen))
		return end + len(blockCommentClose), ok
	case bytes.HasPrefix(rest, []byte(lineComment)):
		if newline := bytes.IndexByte(rest, '\n'); newline >= 0 {
			return at + newline, true
		}
		return len(expression), true
	}
	return 0, false
}

func mask(expression string) string {
	source := []byte(expression)
	var masked strings.Builder
	masked.Grow(len(expression))
	protected := 0
	for at := 0; at < len(source); {
		if end, ok := protectedEnd(source, at); ok {
			masked.WriteString(maskDelimiter + strconv.Itoa(protected) + maskDelimiter)
			protected++
			at = end
			continue
		}
		_, width := utf8.DecodeRune(source[at:])
		masked.Write(source[at : at+width])
		at += width
	}
	return masked.String()
}

func quotedEnd(source []byte, start int) (int, bool) {
	quote := source[start]
	for at := start + 1; at < len(source); at++ {
		switch source[at] {
		case '\\':
			at++
		case quote:
			return at + 1, true
		}
	}
	return 0, false
}

func identifierLength(source string, at int) int {
	length := 0
	for at+length < len(source) && isWordByte(source[at+length]) {
		length++
	}
	return length
}

func isPlaceholder(identifier string) bool {
	rest, found := strings.CutPrefix(identifier, maskDelimiter)
	if !found {
		return false
	}
	number, found := strings.CutSuffix(rest, maskDelimiter)
	return found && number != "" && digits(number) == len(number)
}

func contextualize(expression string) []WireReference {
	masked := mask(expression)
	var references []WireReference
	for at := 0; at < len(masked); {
		preceded := at > 0 && (masked[at-1] == '.' || masked[at-1] == '$' || isWordByte(masked[at-1]))
		head := at
		if masked[at] == '$' {
			head++
		}
		starts := head < len(masked) && (isASCIIAlpha(masked[head]) || masked[head] == '_')
		if preceded || !starts {
			at++
			continue
		}
		end := head + identifierLength(masked, head)
		identifier := masked[at:end]
		at = end
		if slices.Contains(skippedIdentifiers, identifier) || isPlaceholder(identifier) || (end < len(masked) && masked[end] == ':') {
			continue
		}
		path := []string{identifier}
		cursor := end
		for cursor < len(masked) && masked[cursor] == '.' {
			length := identifierLength(masked, cursor+1)
			if length == 0 {
				break
			}
			path = append(path, masked[cursor+1:cursor+1+length])
			cursor += 1 + length
		}
		invocation := InvocationRead
		if rest := strings.TrimLeft(masked[cursor:], whatwgWhitespace); strings.HasPrefix(rest, "(") {
			invocation = InvocationCall
		}
		references = append(references, WireReference{Path: path, Invocation: invocation})
		at = cursor
	}
	return references
}

func wireReferences(kind WireKind, value *string) []WireReference {
	if value == nil {
		return nil
	}
	switch kind {
	case WireAction, WireReactive:
		return contextualize(*value)
	case WireModel:
		path := strings.Split(strings.TrimSpace(*value), ".")
		if slices.Contains(path, "") {
			return nil
		}
		return []WireReference{{Path: path, Invocation: InvocationRead}}
	case WireTarget:
		var references []WireReference
		for name := range strings.SplitSeq(*value, ",") {
			if name = strings.TrimSpace(name); name != "" {
				references = append(references, WireReference{Path: []string{name}, Invocation: InvocationRead})
			}
		}
		return references
	case WireOther:
	}
	return nil
}

func (c *compiler) scanWire(value text) error {
	matches, err := wirePattern.all(value.bytes)
	if err != nil {
		return err
	}
	for _, found := range matches {
		start, _ := found.whole()
		segments := strings.Split(found.orEmpty(value, 1).String(), ".")
		captured := found.optional(value, 2)
		if captured == nil {
			captured = found.optional(value, 3)
		}
		var raw *string
		if captured != nil {
			assigned := captured.String()
			raw = &assigned
		}
		kind := wireKind(segments[0])
		c.references.Wire = append(c.references.Wire, WireDirective{
			Name:       segments[0],
			Modifiers:  segments[1:],
			Value:      raw,
			Kind:       kind,
			References: wireReferences(kind, raw),
			Location:   c.location(value.origin(start)),
		})
	}
	return nil
}
