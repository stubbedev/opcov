package codecoverage

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	domDeclaration       = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"
	writerDeclaration    = "<?xml version=\"1.0\"?>\n"
	xmlIndent            = "  "
	xmlNewline           = "\n"
	xmlOpen              = "<"
	xmlCloseOpen         = "</"
	xmlEnd               = ">"
	xmlEmptyEnd          = "/>"
	xmlAttributeStart    = " "
	xmlAttributeValue    = "=\""
	xmlQuote             = "\""
	replacementChar      = "\uFFFD"
	replacementReference = "&#xFFFD;"
	characterReference   = "&#x%X;"
	firstHighByte        = 0x80
	lastC1Byte           = 0x9F
	tabRune              = '\t'
	newlineRune          = '\n'
	returnRune           = '\r'
	firstPrintable       = 0x20
	lastBelowSurrogate   = 0xD7FF
	firstAfterSurrogate  = 0xE000
	nonCharacterFFFE     = 0xFFFE
	nonCharacterFFFF     = 0xFFFF
)

var (
	textEscapes = map[rune]string{
		'&':  "&amp;",
		'<':  "&lt;",
		'>':  "&gt;",
		'\r': "&#13;",
	}
	attributeEscapes = map[rune]string{
		'&':  "&amp;",
		'<':  "&lt;",
		'>':  "&gt;",
		'"':  "&quot;",
		'\t': "&#9;",
		'\n': "&#10;",
		'\r': "&#13;",
	}
	sourceEscapes = map[rune]string{
		'&': "&amp;",
		'<': "&lt;",
		'>': "&gt;",
	}
	windows1252 = [...]rune{
		0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
		0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
	}
)

func windows1252Defined(text string) bool {
	for index := range len(text) {
		if b := text[index]; b >= firstHighByte && b <= lastC1Byte && windows1252[b-firstHighByte] == 0 {
			return false
		}
	}
	return true
}

func ensureUTF8(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	cp1252 := windows1252Defined(text)
	var out strings.Builder
	for index := range len(text) {
		b := text[index]
		if cp1252 && b >= firstHighByte && b <= lastC1Byte {
			out.WriteRune(windows1252[b-firstHighByte])
			continue
		}
		out.WriteRune(rune(b))
	}
	return out.String()
}

func xmlAllowed(character rune) bool {
	switch {
	case character == tabRune, character == newlineRune, character == returnRune:
		return true
	case character >= firstPrintable && character <= lastBelowSurrogate:
		return true
	}
	return character >= firstAfterSurrogate && character <= utf8.MaxRune && character != nonCharacterFFFE && character != nonCharacterFFFF
}

type characterPolicy uint8

const (
	rawNonASCII characterPolicy = iota
	referencedNonASCII
)

func serialized(out *strings.Builder, text string, escapes map[rune]string, policy characterPolicy) {
	for _, character := range text {
		if escaped, found := escapes[character]; found {
			out.WriteString(escaped)
			continue
		}
		switch {
		case character < firstPrintable:
			out.WriteString(replacementReference)
		case character < firstHighByte || policy == rawNonASCII:
			out.WriteRune(character)
		case !xmlAllowed(character):
			out.WriteString(replacementReference)
		default:
			fmt.Fprintf(out, characterReference, character)
		}
	}
}

func escapedSource(text string) string {
	var out strings.Builder
	for _, character := range text {
		if escaped, found := sourceEscapes[character]; found {
			out.WriteString(escaped)
			continue
		}
		if !xmlAllowed(character) {
			out.WriteString(replacementChar)
			continue
		}
		out.WriteRune(character)
	}
	return out.String()
}

type attribute struct {
	name  string
	value string
}

type element struct {
	name       string
	attributes []attribute
	text       string
	children   []*element
}

func newElement(name string, attributes ...attribute) *element {
	return &element{name: name, attributes: attributes}
}

func textElement(name, text string) *element {
	return &element{name: name, text: text}
}

func (e *element) add(children ...*element) *element {
	e.children = append(e.children, children...)
	return e
}

func writeAttributes(out *strings.Builder, attributes []attribute, policy characterPolicy) {
	for _, each := range attributes {
		out.WriteString(xmlAttributeStart + each.name + xmlAttributeValue)
		serialized(out, each.value, attributeEscapes, policy)
		out.WriteString(xmlQuote)
	}
}

func (e *element) render(out *strings.Builder, depth int) {
	indent := strings.Repeat(xmlIndent, depth)
	out.WriteString(indent + xmlOpen + e.name)
	writeAttributes(out, e.attributes, rawNonASCII)
	switch {
	case len(e.children) > 0:
		out.WriteString(xmlEnd + xmlNewline)
		for _, child := range e.children {
			child.render(out, depth+1)
		}
		out.WriteString(indent + xmlCloseOpen + e.name + xmlEnd + xmlNewline)
	case e.text != "":
		out.WriteString(xmlEnd)
		serialized(out, e.text, textEscapes, rawNonASCII)
		out.WriteString(xmlCloseOpen + e.name + xmlEnd + xmlNewline)
	default:
		out.WriteString(xmlEmptyEnd + xmlNewline)
	}
}

func (e *element) fragment(depth int) string {
	var out strings.Builder
	e.render(&out, depth)
	return out.String()
}

type writerFrame struct {
	name     string
	open     bool
	children bool
	text     bool
}

type streamWriter struct {
	out   *strings.Builder
	stack []writerFrame
}

func newStreamWriter() *streamWriter {
	out := &strings.Builder{}
	out.WriteString(writerDeclaration)
	return &streamWriter{out: out}
}

func (w *streamWriter) closeTag() {
	if top := len(w.stack) - 1; top >= 0 && w.stack[top].open {
		w.out.WriteString(xmlEnd)
		w.stack[top].open = false
	}
}

func (w *streamWriter) start(name string, attributes ...attribute) {
	if top := len(w.stack) - 1; top >= 0 {
		w.closeTag()
		w.stack[top].children = true
		w.out.WriteString(xmlNewline)
	}
	w.out.WriteString(strings.Repeat(xmlIndent, len(w.stack)) + xmlOpen + name)
	writeAttributes(w.out, attributes, referencedNonASCII)
	w.stack = append(w.stack, writerFrame{name: name, open: true})
}

func (w *streamWriter) raw(text string) {
	w.closeTag()
	w.stack[len(w.stack)-1].text = true
	w.out.WriteString(text)
}

func (w *streamWriter) end() {
	top := w.stack[len(w.stack)-1]
	w.stack = w.stack[:len(w.stack)-1]
	switch {
	case top.open:
		w.out.WriteString(xmlEmptyEnd)
	case top.children && !top.text:
		w.out.WriteString(xmlNewline + strings.Repeat(xmlIndent, len(w.stack)) + xmlCloseOpen + top.name + xmlEnd)
	default:
		w.out.WriteString(xmlCloseOpen + top.name + xmlEnd)
	}
}

func (w *streamWriter) element(name string, attributes ...attribute) {
	w.start(name, attributes...)
	w.end()
}

func (w *streamWriter) finish() string {
	w.out.WriteString(xmlNewline)
	return w.out.String()
}
