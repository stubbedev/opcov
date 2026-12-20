package codecoverage

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/report"
)

const (
	xmlNamespace       = "https://schema.phpunit.de/coverage/1.0"
	xmlIndexName       = "index"
	xmlExtension       = ".xml"
	xmlRootDirectory   = "/"
	xmlPhpunit         = "phpunit"
	xmlProject         = "project"
	xmlTests           = "tests"
	xmlTest            = "test"
	xmlDirectory       = "directory"
	xmlFile            = "file"
	xmlTotals          = "totals"
	xmlLines           = "lines"
	xmlMethods         = "methods"
	xmlFunctions       = "functions"
	xmlClasses         = "classes"
	xmlTraits          = "traits"
	xmlClass           = "class"
	xmlTrait           = "trait"
	xmlNamespaceTag    = "namespace"
	xmlMethod          = "method"
	xmlFunction        = "function"
	xmlCoverage        = "coverage"
	xmlLine            = "line"
	xmlCovered         = "covered"
	xmlSource          = "source"
	xmlToken           = "token"
	attrXmlns          = "xmlns"
	attrSource         = "source"
	attrSize           = "size"
	attrStatus         = "status"
	attrTime           = "time"
	attrHref           = "href"
	attrHash           = "hash"
	attrTotal          = "total"
	attrComments       = "comments"
	attrCode           = "code"
	attrExecutable     = "executable"
	attrExecuted       = "executed"
	attrPercent        = "percent"
	attrTested         = "tested"
	attrStart          = "start"
	attrEnd            = "end"
	attrCrap           = "crap"
	attrCoverageValue  = "coverage"
	attrNr             = "nr"
	attrBy             = "by"
	attrNo             = "no"
	unknownTestValue   = "unknown"
	zeroTestTime       = "0.000000"
	singleHitCount     = "1"
	binaryData         = "{binary data}"
	firstSourceLine    = 1
	carriageReturnByte = '\r'
	lineFeedByte       = '\n'
)

var (
	singleCharacterTokenNames = map[string]string{
		"(":  "T_OPEN_BRACKET",
		")":  "T_CLOSE_BRACKET",
		"[":  "T_OPEN_SQUARE",
		"]":  "T_CLOSE_SQUARE",
		"{":  "T_OPEN_CURLY",
		"}":  "T_CLOSE_CURLY",
		";":  "T_SEMICOLON",
		".":  "T_DOT",
		",":  "T_COMMA",
		"=":  "T_EQUAL",
		"<":  "T_LT",
		">":  "T_GT",
		"+":  "T_PLUS",
		"-":  "T_MINUS",
		"*":  "T_MULT",
		"/":  "T_DIV",
		"?":  "T_QUESTION_MARK",
		"!":  "T_EXCLAMATION_MARK",
		":":  "T_COLON",
		"\"": "T_DOUBLE_QUOTES",
		"@":  "T_AT",
		"%":  "T_PERCENT",
		"|":  "T_PIPE",
		"$":  "T_DOLLAR",
		"^":  "T_CARET",
		"~":  "T_TILDE",
		"`":  "T_BACKTICK",
	}
	unitElements   = [...]string{ClassUnit: xmlClass, TraitUnit: xmlTrait}
	unicodeNewline = regexp.MustCompile("\r\n|[\n\v\f\r\u0085\u2028\u2029]")
)

type Document struct {
	Path    string
	Content string
}

type Tests struct {
	Names []string
	Ran   []report.TestIndex
}

type Source struct {
	Text    string
	Version token.Version
	SHA1    string
}

func countPercent(covered, total uint64) string {
	if total == 0 {
		return zeroDigit
	}
	return fixed(phpRound(float64(covered)/float64(total)*percent, fixedFractionSize, towardZero))
}

func countElement(w *streamWriter, name string, count, tested uint64) {
	w.element(name, attribute{attrCount, utoa(count)}, attribute{attrTested, utoa(tested)}, attribute{attrPercent, countPercent(tested, count)})
}

func writeTotals(w *streamWriter, totals *Totals) {
	w.start(xmlTotals)
	w.element(xmlLines,
		attribute{attrTotal, itoa(totals.Code.Lines)},
		attribute{attrComments, itoa(totals.Code.Comments)},
		attribute{attrCode, itoa(totals.Code.NonComment)},
		attribute{attrExecutable, utoa(totals.Lines.Total)},
		attribute{attrExecuted, utoa(totals.Lines.Covered)},
		attribute{attrPercent, countPercent(totals.Lines.Covered, totals.Lines.Total)},
	)
	countElement(w, xmlMethods, totals.Methods.Total, totals.Methods.Covered)
	countElement(w, xmlFunctions, totals.Functions.Total, totals.Functions.Covered)
	countElement(w, xmlClasses, totals.Classes.Total, totals.Classes.Covered)
	countElement(w, xmlTraits, totals.Traits.Total, totals.Traits.Covered)
	w.end()
}

type SourceInclusion uint8

const (
	IncludeSource SourceInclusion = iota
	ExcludeSource
)

func PHPUnitXML(m *Model, inclusion SourceInclusion) []Document {
	index := newStreamWriter()
	index.start(xmlPhpunit, attribute{attrXmlns, xmlNamespace})
	index.start(xmlProject, attribute{attrSource, m.Tree.Root.Name})
	index.start(xmlTests)
	for _, test := range m.Tests.Ran {
		index.element(xmlTest, attribute{attrName, ensureUTF8(m.Tests.Names[test])}, attribute{attrSize, unknownTestValue}, attribute{attrStatus, unknownTestValue}, attribute{attrTime, zeroTestTime})
	}
	index.end()
	documents := []Document{{}}
	var directory func(node *Directory, name string)
	directory = func(node *Directory, name string) {
		index.start(xmlDirectory, attribute{attrName, ensureUTF8(name)})
		writeTotals(index, &node.Totals)
		for _, child := range node.Directories {
			directory(child, child.Name)
		}
		for _, entry := range node.Files {
			index.start(xmlFile, attribute{attrName, ensureUTF8(entry.Name)}, attribute{attrHref, entry.ID + xmlExtension}, attribute{attrHash, m.Sources[entry.Index].SHA1})
			writeTotals(index, &entry.Totals)
			index.end()
			documents = append(documents, Document{Path: entry.ID + xmlExtension, Content: fileReport(m, inclusion, entry)})
		}
		index.end()
	}
	directory(m.Tree.Root, xmlRootDirectory)
	index.end()
	index.end()
	documents[0] = Document{Path: xmlIndexName + xmlExtension, Content: index.finish()}
	return documents
}

func unitElement(w *streamWriter, kind string, unit *Unit) {
	w.start(kind,
		attribute{attrName, ensureUTF8(unit.Name)},
		attribute{attrStart, itoa(unit.StartLine)},
		attribute{attrExecutable, utoa(unit.Lines.Total)},
		attribute{attrExecuted, utoa(unit.Lines.Covered)},
		attribute{attrCrap, phpFloatString(parseCrap(unit.Crap))},
	)
	w.element(xmlNamespaceTag, attribute{attrName, ensureUTF8(unit.Namespace)})
	for _, method := range unit.Methods {
		w.element(xmlMethod,
			attribute{attrName, ensureUTF8(method.Name)},
			attribute{attrSignature, ensureUTF8(method.Signature)},
			attribute{attrStart, itoa(method.StartLine)},
			attribute{attrEnd, itoa(method.EndLine)},
			attribute{attrCrap, method.Crap},
			attribute{attrExecutable, utoa(method.Lines.Total)},
			attribute{attrExecuted, utoa(method.Lines.Covered)},
			attribute{attrCoverageValue, phpFloatString(method.Coverage)},
		)
	}
	w.end()
}

func fileReport(m *Model, inclusion SourceInclusion, entry *Entry) string {
	file := m.Files[entry.Index]
	source := m.Sources[entry.Index]
	relative := strings.TrimPrefix(entry.Path, m.Tree.Root.Name)
	w := newStreamWriter()
	w.start(xmlPhpunit, attribute{attrXmlns, xmlNamespace})
	w.start(xmlFile, attribute{attrName, ensureUTF8(path.Base(relative))}, attribute{attrPath, ensureUTF8(path.Dir(relative))}, attribute{attrHash, source.SHA1})
	writeTotals(w, &entry.Totals)
	for _, unit := range file.ClassesAndTraits() {
		unitElement(w, unitElements[unit.Kind], unit)
	}
	for _, function := range file.Functions {
		w.element(xmlFunction,
			attribute{attrName, ensureUTF8(function.NamespacedName)},
			attribute{attrSignature, ensureUTF8(function.Signature)},
			attribute{attrStart, itoa(function.StartLine)},
			attribute{attrCrap, function.Crap},
			attribute{attrExecutable, utoa(function.Lines.Total)},
			attribute{attrExecuted, utoa(function.Lines.Covered)},
			attribute{attrCoverageValue, phpFloatString(function.Coverage)},
		)
	}
	w.start(xmlCoverage)
	for _, line := range file.Data.Lines {
		if len(line.Hits) == 0 {
			continue
		}
		w.start(xmlLine, attribute{attrNr, itoa(line.Number)})
		for _, test := range line.Hits {
			w.element(xmlCovered, attribute{attrBy, m.Tests.Names[test]}, attribute{attrCount, singleHitCount})
		}
		w.end()
	}
	w.end()
	if inclusion == IncludeSource {
		writeSource(w, source)
	}
	w.end()
	w.end()
	return w.finish()
}

type sourceToken struct {
	line  int
	name  string
	value string
}

func tokenLines(text string, tokens []lexer.Token) []int {
	lines := make([]int, len(tokens))
	line := firstSourceLine
	position := 0
	for index, each := range tokens {
		for ; position < int(each.Start); position++ {
			switch text[position] {
			case lineFeedByte:
				line++
			case carriageReturnByte:
				if position+1 >= len(text) || text[position+1] != lineFeedByte {
					line++
				}
			}
		}
		lines[index] = line
	}
	return lines
}

func sourceTokens(source Source) ([]sourceToken, int) {
	tokens := lexer.Lex(source.Text, source.Version)
	lines := tokenLines(source.Text, tokens)
	var found []sourceToken
	last := firstSourceLine
	for index, each := range tokens {
		text := each.Text(source.Text)
		if name, single := singleCharacterTokenNames[text]; single {
			found = append(found, sourceToken{line: last, name: name, value: text})
			continue
		}
		name := each.Kind.String()
		if !utf8.ValidString(text) {
			found = append(found, sourceToken{line: lines[index], name: name, value: binaryData})
			continue
		}
		for offset, value := range unicodeNewline.Split(text, -1) {
			last = lines[index] + offset
			if value != "" {
				found = append(found, sourceToken{line: last, name: name, value: value})
			}
		}
	}
	return found, last
}

func writeSource(w *streamWriter, source Source) {
	w.start(xmlSource, attribute{attrXmlns, xmlNamespace})
	if source.Text == "" {
		w.end()
		return
	}
	w.start(xmlLine, attribute{attrNo, strconv.Itoa(firstSourceLine)})
	current := firstSourceLine
	advance := func(to int) {
		for current < to {
			current++
			w.end()
			w.start(xmlLine, attribute{attrNo, strconv.Itoa(current)})
		}
	}
	tokens, last := sourceTokens(source)
	for _, each := range tokens {
		advance(each.line)
		w.start(xmlToken, attribute{attrName, each.name})
		w.raw(escapedSource(each.value))
		w.end()
	}
	advance(last)
	w.end()
	w.end()
}
