package convert

import (
	"fmt"
	"io"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/quote"
)

const (
	xmlDeclaration     = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"
	xmlIndent          = "  "
	xmlOpenEnd         = ">\n"
	xmlEmptyEnd        = "/>\n"
	xmlTagStart        = "<"
	xmlCloseStart      = "</"
	xmlAttribute       = " %s=\"%s\""
	xmlTextElement     = "%s<%s>%s</%s>\n"
	entityAmpersand    = "&amp;"
	entityLessThan     = "&lt;"
	entityGreaterThan  = "&gt;"
	entityQuote        = "&quot;"
	errUnrepresentable = "cannot write %s to XML: the character U+%04X is not allowed in XML 1.0"
	tab                = '\t'
	newline            = '\n'
	carriageReturn     = '\r'
	firstPlain         = 0x20
	lastLowPlane       = 0xD7FF
	firstPrivateUse    = 0xE000
	lastBasicPlane     = 0xFFFD
	firstSupplemental  = 0x10000
)

var (
	textEntities = map[rune]string{
		'&':            entityAmpersand,
		'<':            entityLessThan,
		'>':            entityGreaterThan,
		carriageReturn: "&#13;",
	}
	attributeEntities = withEntities(textEntities, map[rune]string{
		'"':     entityQuote,
		'\'':    "&apos;",
		tab:     "&#9;",
		newline: "&#10;",
	})
)

func withEntities(base, extra map[rune]string) map[rune]string {
	merged := maps.Clone(base)
	maps.Copy(merged, extra)
	return merged
}

type UnrepresentableError struct {
	Character rune
	Text      string
}

func (e *UnrepresentableError) Error() string {
	return fmt.Sprintf(errUnrepresentable, quote.Debug(e.Text), e.Character)
}

func allowed(character rune) bool {
	switch {
	case character == tab, character == newline, character == carriageReturn:
		return true
	case character >= firstPlain && character <= lastLowPlane:
		return true
	case character >= firstPrivateUse && character <= lastBasicPlane:
		return true
	}
	return character >= firstSupplemental && character <= utf8.MaxRune
}

func escape(text string, entities map[rune]string) (string, error) {
	var out strings.Builder
	out.Grow(len(text))
	for _, character := range text {
		if !allowed(character) {
			return "", &UnrepresentableError{Character: character, Text: text}
		}
		if entity, special := entities[character]; special {
			out.WriteString(entity)
			continue
		}
		out.WriteRune(character)
	}
	return out.String(), nil
}

type attribute struct {
	name  string
	value string
}

type xmlWriter struct {
	out   io.Writer
	depth int
}

func beginXML(out io.Writer, doctype string) (*xmlWriter, error) {
	if _, err := io.WriteString(out, xmlDeclaration+doctype); err != nil {
		return nil, err
	}
	return &xmlWriter{out: out}, nil
}

func fragment(out io.Writer, depth int) *xmlWriter {
	return &xmlWriter{out: out, depth: depth}
}

func (x *xmlWriter) raw(content []byte) error {
	_, err := x.out.Write(content)
	return err
}

func (x *xmlWriter) indent() string {
	return strings.Repeat(xmlIndent, x.depth)
}

func (x *xmlWriter) tag(name string, attributes []attribute) error {
	var out strings.Builder
	out.WriteString(x.indent() + xmlTagStart + name)
	for _, attribute := range attributes {
		text, err := escape(attribute.value, attributeEntities)
		if err != nil {
			return err
		}
		fmt.Fprintf(&out, xmlAttribute, attribute.name, text)
	}
	_, err := io.WriteString(x.out, out.String())
	return err
}

func (x *xmlWriter) open(name string, attributes ...attribute) error {
	if err := x.tag(name, attributes); err != nil {
		return err
	}
	x.depth++
	_, err := io.WriteString(x.out, xmlOpenEnd)
	return err
}

func (x *xmlWriter) close(name string) error {
	x.depth--
	_, err := io.WriteString(x.out, x.indent()+xmlCloseStart+name+xmlOpenEnd)
	return err
}

func (x *xmlWriter) element(name string, attributes []attribute, body func() error) error {
	if err := x.open(name, attributes...); err != nil {
		return err
	}
	if err := body(); err != nil {
		return err
	}
	return x.close(name)
}

func (x *xmlWriter) empty(name string, attributes ...attribute) error {
	if err := x.tag(name, attributes); err != nil {
		return err
	}
	_, err := io.WriteString(x.out, xmlEmptyEnd)
	return err
}

func (x *xmlWriter) textElement(name, text string) error {
	escaped, err := escape(text, textEntities)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(x.out, xmlTextElement, x.indent(), name, escaped, name)
	return err
}
