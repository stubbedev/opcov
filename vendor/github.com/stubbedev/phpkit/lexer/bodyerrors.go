package lexer

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

// EscapeError is the first error among the escapes of a string's text, whose
// first byte is at start in the source. The text is that of a double-quoted or
// backquoted string, or of a heredoc.
func EscapeError(text string, start uint32) (Error, bool) {
	for i := strings.IndexByte(text, token.CharBackslash); i >= 0 && i+2 < len(text); {
		if text[i+1] == escapeUnicode && text[i+2] == token.CharLeftBrace {
			if _, _, ok := codepoint(text[i+1:]); !ok {
				at := start + uint32(i)
				return Error{Start: at, End: at + uint32(unicodeEscapeOpening), Kind: InvalidCodepoint}, true
			}
		}
		next := strings.IndexByte(text[i+2:], token.CharBackslash)
		if next < 0 {
			break
		}
		i += 2 + next
	}
	return Error{}, false
}

const unicodeEscapeOpening = 3

// HeredocError is the first error in the indentation of a heredoc or nowdoc,
// whose tokens go from its opening to its closing label.
func HeredocError(src string, tokens []Token) (Error, bool) {
	if len(tokens) < 2 || tokens[len(tokens)-1].Kind != token.EndHeredoc {
		return Error{}, false
	}
	last := len(tokens) - 1
	label := tokens[last]
	indent := label.Text(src)
	indent = indent[:skipSpaces(indent, 0)]
	if indent == token.TextNone {
		return Error{}, false
	}
	blank := indent[0]
	if strings.Trim(indent, string(blank)) != token.TextNone {
		return Error{Start: label.Start, End: label.Start + uint32(len(indent)), Kind: MixedIndentation}, true
	}
	if first := tokens[1].Kind; first != token.EncapsedAndWhitespace && first != token.EndHeredoc {
		return Error{Start: tokens[1].Start, End: tokens[1].End, Kind: ShortIndentation}, true
	}
	depth := 0
	for i := 1; i < last; i++ {
		switch t := tokens[i]; t.Kind {
		case token.CurlyOpen, token.DollarOpenCurlyBraces, token.LeftBrace:
			depth++
		case token.RightBrace:
			depth--
		case token.EncapsedAndWhitespace:
			if depth > 0 {
				continue
			}
			lines := heredocLines{text: t.Text(src), atEnd: i+1 == last}
			if at, kind, ok := lines.badIndent(i == 1, len(indent), blank); ok {
				start := t.Start + uint32(at)
				return Error{Start: start, End: min(start+1, uint32(len(src))), Kind: kind}, true
			}
		}
	}
	return Error{}, false
}

type heredocLines struct {
	text  string
	atEnd bool
}

func (l heredocLines) badIndent(lineStart bool, indent int, blank byte) (int, ErrorKind, bool) {
	at := 0
	if !lineStart {
		at = l.nextLine(0)
	}
	for ; at >= 0; at = l.nextLine(at) {
		wrong, kind := l.lineIndent(at, indent, blank)
		if kind != numErrorKinds {
			return wrong, kind, true
		}
	}
	return 0, 0, false
}

// lineIndent is where the indentation of a line goes wrong, and how. A line of
// nothing but blanks may be shorter than the indentation.
func (l heredocLines) lineIndent(from, indent int, blank byte) (int, ErrorKind) {
	for i := from; i < from+indent; i++ {
		if i == len(l.text) {
			if l.atEnd {
				return 0, numErrorKinds
			}
			return from, ShortIndentation
		}
		switch l.text[i] {
		case blank:
		case token.CharNewline, token.CharCarriageReturn:
			return 0, numErrorKinds
		case token.CharSpace, token.CharTab:
			return i, MixedIndentation
		default:
			return i, ShortIndentation
		}
	}
	return 0, numErrorKinds
}

func (l heredocLines) nextLine(from int) int {
	nl := strings.IndexAny(l.text[from:], token.TextCRLF)
	if nl < 0 {
		return -1
	}
	next, _ := newlineEnd(l.text, from+nl)
	return next
}

// OpensNowdoc reports whether t opens a nowdoc, whose text has no escapes.
func (t Token) OpensNowdoc(src string) bool {
	return t.Kind == token.StartHeredoc && strings.IndexByte(t.Text(src), token.CharSingleQuote) >= 0
}
