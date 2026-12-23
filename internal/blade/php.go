package blade

import (
	"bytes"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

type ShortOpenTag uint8

const (
	ShortOpenTagDisabled ShortOpenTag = iota
	ShortOpenTagEnabled
)

const (
	phpVersion        = token.Latest
	openTagPHP        = "<?php"
	openTagEcho       = "<?="
	openTagShort      = "<?"
	closeTag          = "?>"
	blockCommentOpen  = "/*"
	blockCommentClose = "*/"
	lineComment       = "//"
	classKeyword      = "class"
)

var notClassNames = []string{"self", "parent", "true", "false", "null"}

type regionKind uint8

const (
	regionInline regionKind = iota
	regionPHP
)

type region struct {
	kind       regionKind
	start, end int
}

func lexFailure(src string, tokens []lexer.Token) (int, bool) {
	for _, current := range tokens {
		if offset, failed := tokenFailure(src, current); failed {
			return offset, true
		}
	}
	return 0, false
}

func tokenFailure(src string, current lexer.Token) (int, bool) {
	body := current.Text(src)
	switch current.Kind {
	case token.BadCharacter:
		return int(current.Start), true
	case token.Comment, token.DocComment:
		unterminated := strings.HasPrefix(body, blockCommentOpen) &&
			(len(body) < len(blockCommentOpen)+len(blockCommentClose) || !strings.HasSuffix(body, blockCommentClose))
		return int(current.End), unterminated
	case token.IntegerLiteral, token.FloatLiteral:
		offset, invalid := invalidOctal(body)
		return int(current.Start) + offset, invalid
	}
	return 0, false
}

func invalidOctal(number string) (int, bool) {
	if len(number) < 2 || number[0] != '0' || (!isASCIIDigit(number[1]) && number[1] != '_') || strings.ContainsAny(number, ".eE") {
		return 0, false
	}
	offset := strings.IndexAny(number, "89")
	return offset, offset >= 0
}

func lexScript(src []byte) ([]lexer.Token, error) {
	code := string(src)
	tokens := lexer.LexCode(code, phpVersion)
	if offset, failed := lexFailure(code, tokens); failed {
		return nil, &LexerError{Offset: offset}
	}
	return tokens, nil
}

func firstCloseTag(source string, code int) (int, bool, error) {
	script := source[code:]
	searched := 0
	for {
		candidate := strings.Index(script[searched:], closeTag)
		end := len(script)
		if candidate >= 0 {
			end = searched + candidate + len(closeTag)
		}
		prefix := script[:end]
		tokens := lexer.LexCode(prefix, phpVersion)
		closing := slices.IndexFunc(tokens, func(current lexer.Token) bool { return current.Kind == token.CloseTag })
		if closing < 0 && candidate >= 0 {
			searched += candidate + 1
			continue
		}
		before := tokens
		if closing >= 0 {
			before = tokens[:closing]
		}
		if offset, failed := lexFailure(prefix, before); failed {
			return 0, false, &LexerError{Offset: code + offset}
		}
		if closing < 0 {
			return 0, false, nil
		}
		return code + int(tokens[closing].Start), true, nil
	}
}

func openTag(source []byte, at int, tags ShortOpenTag) (int, bool) {
	rest := source[at:]
	if !bytes.HasPrefix(rest, []byte(openTagShort)) {
		return 0, false
	}
	if bytes.HasPrefix(rest, []byte(openTagEcho)) {
		return len(openTagEcho), true
	}
	if len(rest) >= len(openTagPHP) && bytes.EqualFold(rest[:len(openTagPHP)], []byte(openTagPHP)) {
		after := rest[len(openTagPHP):]
		switch {
		case len(after) == 0:
			return len(openTagPHP), true
		case bytes.HasPrefix(after, []byte("\r\n")):
			return len(openTagPHP) + 2, true
		case strings.IndexByte(" \t\n\r", after[0]) >= 0:
			return len(openTagPHP) + 1, true
		}
	}
	if tags == ShortOpenTagEnabled {
		return len(openTagShort), true
	}
	return 0, false
}

func closeTagEnd(source []byte, at int) int {
	after := at + len(closeTag)
	rest := source[after:]
	switch {
	case bytes.HasPrefix(rest, []byte("\r\n")):
		return after + 2
	case len(rest) > 0 && (rest[0] == '\n' || rest[0] == '\r'):
		return after + 1
	}
	return after
}

func regions(source []byte, tags ShortOpenTag) ([]region, error) {
	var found []region
	inlineStart, at := 0, 0
	var code string
	for at < len(source) {
		candidate, ok := find(source, []byte(openTagShort), at)
		if !ok {
			break
		}
		at = candidate
		open, ok := openTag(source, at, tags)
		if !ok {
			at++
			continue
		}
		if inlineStart < at {
			found = append(found, region{kind: regionInline, start: inlineStart, end: at})
		}
		if code == "" {
			code = string(source)
		}
		closing, closed, err := firstCloseTag(code, at+open)
		if err != nil {
			return nil, err
		}
		end := len(source)
		if closed {
			end = closeTagEnd(source, closing)
		}
		found = append(found, region{kind: regionPHP, start: at, end: end})
		at, inlineStart = end, end
	}
	if inlineStart < len(source) {
		found = append(found, region{kind: regionInline, start: inlineStart, end: len(source)})
	}
	return found, nil
}

func balanced(expression []byte) bool {
	tokens, err := lexScript(expression)
	if err != nil || len(tokens) == 0 || tokens[len(tokens)-1].Kind != token.RightParen {
		return false
	}
	depth := 0
	for _, current := range tokens {
		switch current.Kind {
		case token.LeftParen:
			depth++
		case token.RightParen:
			depth--
		}
	}
	return depth == 0
}

func escapeQuotesOutsidePHP(value text, tags ShortOpenTag) (text, error) {
	found, err := regions(value.bytes, tags)
	if err != nil {
		return text{}, err
	}
	var escaped text
	for _, piece := range found {
		part := value.slice(piece.start, piece.end)
		if piece.kind == regionInline {
			part = part.replaceStr("'", "\\'")
		}
		escaped.push(part)
	}
	return escaped, nil
}

func opensNesting(kind token.Kind) bool {
	switch kind {
	case token.LeftParen, token.LeftBracket, token.LeftBrace, token.DollarOpenCurlyBraces, token.CurlyOpen, token.Attribute:
		return true
	}
	return false
}

func closesNesting(kind token.Kind) bool {
	switch kind {
	case token.RightParen, token.RightBracket, token.RightBrace:
		return true
	}
	return false
}

func arguments(expression text) []text {
	tokens, err := lexScript(expression.bytes)
	if err != nil {
		return []text{expression.trim()}
	}
	depth, start := 0, 0
	var pieces []text
	for _, current := range tokens {
		switch {
		case opensNesting(current.Kind):
			depth++
		case closesNesting(current.Kind):
			depth = max(depth-1, 0)
		case current.Kind == token.Comma && depth == 0:
			pieces = append(pieces, expression.slice(start, int(current.Start)).trim())
			start = int(current.End)
		}
	}
	last := expression.from(start).trim()
	if !last.isEmpty() || len(pieces) > 0 {
		pieces = append(pieces, last)
	}
	return pieces
}

func stringLiteral(expression text) (string, bool) {
	raw := expression.trim().bytes
	tokens, err := lexScript(raw)
	if err != nil || len(tokens) != 1 || tokens[0].Kind != token.ConstantString {
		return "", false
	}
	quote, body := raw[0], raw[1:len(raw)-1]
	if quote == '"' && bytes.IndexByte(body, '$') >= 0 && !bytes.Contains(body, []byte("\\$")) {
		return "", false
	}
	value := unescape(quote, body)
	if !utf8.Valid(value) {
		return "", false
	}
	return string(value), true
}

func unescape(quote byte, body []byte) []byte {
	value := make([]byte, 0, len(body))
	for index := 0; index < len(body); index++ {
		character := body[index]
		if character != '\\' || index+1 == len(body) {
			value = append(value, character)
			continue
		}
		index++
		escaped := body[index]
		if resolved, ok := escapeSequence(quote, escaped); ok {
			value = append(value, resolved)
			continue
		}
		value = append(value, character, escaped)
	}
	return value
}

func escapeSequence(quote, escaped byte) (byte, bool) {
	switch quote {
	case '\'':
		return escaped, escaped == '\'' || escaped == '\\'
	case '"':
		return doubleQuotedEscape(escaped)
	}
	return 0, false
}

func doubleQuotedEscape(escaped byte) (byte, bool) {
	switch escaped {
	case '"', '\\', '$':
		return escaped, true
	case 'n':
		return '\n', true
	case 't':
		return '\t', true
	case 'r':
		return '\r', true
	case 'v':
		return '\x0B', true
	case 'e':
		return '\x1B', true
	case 'f':
		return '\x0C', true
	}
	return 0, false
}

func classConstant(expression text) (string, bool) {
	trimmed := expression.trim()
	tokens, err := lexScript(trimmed.bytes)
	if err != nil || len(tokens) != 3 {
		return "", false
	}
	name, separator, class := tokens[0], tokens[1], tokens[2]
	source := string(trimmed.bytes)
	value := name.Text(source)
	named := lexer.IsQualifiedName(name.Kind) || name.Kind == token.Identifier
	if !named || separator.Kind != token.DoubleColon || !strings.EqualFold(class.Text(source), classKeyword) {
		return "", false
	}
	for _, reserved := range notClassNames {
		if strings.EqualFold(value, reserved) {
			return "", false
		}
	}
	return value, true
}

type byteRange struct{ start, end int }

func useStatements(contents []byte) []byteRange {
	var found []byteRange
	for at := 0; at < len(contents); {
		rest := contents[at:]
		if bytes.HasPrefix(rest, []byte(lineComment)) {
			end := bytes.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			at += max(end, 1)
			continue
		}
		if bytes.HasPrefix(rest, []byte(blockCommentOpen)) {
			if end, ok := find(rest, []byte(blockCommentClose), len(blockCommentOpen)); ok {
				at += end + len(blockCommentClose)
				continue
			}
		}
		if end, ok := useStatement(contents, at); ok {
			found = append(found, byteRange{start: at, end: end})
			at = end
			continue
		}
		at++
	}
	return found
}

func useStatement(contents []byte, at int) (int, bool) {
	const keyword = "use"
	if !bytes.HasPrefix(contents[at:], []byte(keyword)) || (at > 0 && isWordByte(contents[at-1])) {
		return 0, false
	}
	after := at + len(keyword)
	spaces := 0
	for after+spaces < len(contents) && strings.IndexByte(asciiWhitespace, contents[after+spaces]) >= 0 {
		spaces++
	}
	if spaces == 0 {
		return 0, false
	}
	body := after + spaces
	length := 0
	for body+length < len(contents) && strings.IndexByte(";()", contents[body+length]) < 0 {
		length++
	}
	semicolon := body + length
	if semicolon >= len(contents) || contents[semicolon] != ';' || (length == 0 && spaces < 2) {
		return 0, false
	}
	return semicolon + 1, true
}
