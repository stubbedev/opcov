package markdown

import "strings"

const (
	codeQuote     = "`"
	listSeparator = ", "
	cellBar       = "|"
	escapedBar    = `\|`
)

func Code(text string) string { return codeQuote + text + codeQuote }

func Codes(items []string) string {
	coded := make([]string, len(items))
	for i, item := range items {
		coded[i] = Code(item)
	}
	return List(coded)
}

func List(items []string) string { return strings.Join(items, listSeparator) }

func Cell(text string) string { return strings.ReplaceAll(text, cellBar, escapedBar) }
