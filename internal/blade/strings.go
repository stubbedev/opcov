package blade

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	asciiWhitespace = " \t\n\x0B\x0C\r"
	quotes          = "'\""
)

var wordSeparators = strings.NewReplacer("-", " ", "_", " ")

func mapFirstRune(word string, mapping func(rune) rune) string {
	first, size := utf8.DecodeRuneInString(word)
	if size == 0 {
		return word
	}
	return string(mapping(first)) + word[size:]
}

func ucfirst(word string) string {
	if word == "" {
		return word
	}
	return string(upperASCII(word[0])) + word[1:]
}

func upperASCII(character byte) byte {
	if 'a' <= character && character <= 'z' {
		return character - 'a' + 'A'
	}
	return character
}

func isASCIIUpper(character byte) bool { return 'A' <= character && character <= 'Z' }

func isASCIILower(character byte) bool { return 'a' <= character && character <= 'z' }

func isASCIIDigit(character byte) bool { return '0' <= character && character <= '9' }

func isASCIIAlpha(character byte) bool { return isASCIIUpper(character) || isASCIILower(character) }

func isWordByte(character byte) bool {
	return isASCIIAlpha(character) || isASCIIDigit(character) || character == '_'
}

func Studly(value string) string {
	words := strings.Fields(wordSeparators.Replace(value))
	var studly strings.Builder
	for _, word := range words {
		studly.WriteString(mapFirstRune(word, unicode.ToUpper))
	}
	return studly.String()
}

func Camel(value string) string { return mapFirstRune(Studly(value), unicode.ToLower) }

func ucwords(value string) string {
	var capitalised strings.Builder
	capitalised.Grow(len(value))
	boundary := true
	for _, character := range value {
		if boundary && character < utf8.RuneSelf {
			character = rune(upperASCII(byte(character)))
		}
		capitalised.WriteRune(character)
		boundary = character < utf8.RuneSelf && strings.IndexByte(asciiWhitespace, byte(character)) >= 0
	}
	return capitalised.String()
}

func snake(value string, delimiter rune) string {
	if value != "" && strings.IndexFunc(value, func(character rune) bool {
		return character >= utf8.RuneSelf || !isASCIILower(byte(character))
	}) < 0 {
		return value
	}
	characters := []rune(strings.Join(strings.Fields(ucwords(value)), ""))
	var snaked strings.Builder
	for index, character := range characters {
		snaked.WriteRune(character)
		if next := index + 1; next < len(characters) && characters[next] < utf8.RuneSelf && isASCIIUpper(byte(characters[next])) {
			snaked.WriteRune(delimiter)
		}
	}
	return strings.ToLower(snaked.String())
}

func kebab(value string) string { return snake(value, '-') }

func after(subject, search string) string {
	if search == "" {
		return subject
	}
	if _, rest, found := strings.Cut(subject, search); found {
		return rest
	}
	return subject
}

func afterLast(subject, search string) string {
	if search == "" {
		return subject
	}
	if _, rest, found := strings.CutLast(subject, search); found {
		return rest
	}
	return subject
}

func stripQuotes(value string) string {
	if value == "" || strings.IndexByte(quotes, value[0]) < 0 {
		return value
	}
	end := max(len(value)-1, 1)
	if end < len(value) && !utf8.RuneStart(value[end]) {
		return ""
	}
	return value[1:end]
}

func isNumeric(value []byte) bool {
	trimmed := strings.Trim(string(value), asciiWhitespace)
	if trimmed == "" {
		return false
	}
	body := trimmed
	if body[0] == '+' || body[0] == '-' {
		body = body[1:]
	}
	integral := digits(body)
	rest := body[integral:]
	fraction := 0
	if strings.HasPrefix(rest, ".") {
		fraction = digits(rest[1:])
		rest = rest[1+fraction:]
	}
	if integral == 0 && fraction == 0 {
		return false
	}
	if rest != "" && (rest[0] == 'e' || rest[0] == 'E') {
		unsigned := rest[1:]
		if unsigned != "" && (unsigned[0] == '+' || unsigned[0] == '-') {
			unsigned = unsigned[1:]
		}
		exponent := digits(unsigned)
		if exponent == 0 {
			return false
		}
		rest = unsigned[exponent:]
	}
	return rest == ""
}

func digits(value string) int {
	count := 0
	for count < len(value) && isASCIIDigit(value[count]) {
		count++
	}
	return count
}
