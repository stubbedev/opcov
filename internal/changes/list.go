package changes

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/stubbedev/opcov/internal/quote"
)

const (
	entrySeparator   = ":"
	partSeparator    = ","
	boundsSeparator  = "-"
	digits           = "0123456789"
	rangeCharacters  = digits + boundsSeparator + partSeparator
	leadingZero      = "0"
	errNoPath        = "%s names no path before the line ranges"
	errNotLineRange  = "%s is not a line range: expected `start-end` or `line`, with 1 <= start <= end"
	listLineEnd      = "\n"
	lineNumberBits   = 32
	lineNumberBase   = 10
	firstListLineNum = 1
)

func listLine(text string) (uint32, bool) {
	if len(text) == 0 || strings.HasPrefix(text, leadingZero) || strings.Trim(text, digits) != "" {
		return 0, false
	}
	number, err := strconv.ParseUint(text, lineNumberBase, lineNumberBits)
	return uint32(number), err == nil
}

func listRange(text string) (LineRange, bool) {
	first, last, bounded := strings.Cut(text, boundsSeparator)
	if !bounded {
		line, valid := listLine(text)
		return LineRange{First: line, Last: line}, valid
	}
	start, validStart := listLine(first)
	end, validEnd := listLine(last)
	return LineRange{First: start, Last: end}, validStart && validEnd && start <= end
}

func looksLikeRanges(text string) bool {
	return len(text) > 0 && strings.Trim(text, rangeCharacters) == ""
}

func listEntry(text string) (File, string, bool) {
	at := strings.LastIndex(text, entrySeparator)
	if at < 0 || !looksLikeRanges(text[at+len(entrySeparator):]) {
		return File{Path: text, Whole: true}, "", true
	}
	path, ranges := text[:at], text[at+len(entrySeparator):]
	if len(path) == 0 {
		return File{}, fmt.Sprintf(errNoPath, quote.Debug(text)), false
	}
	entry := File{Path: path}
	for part := range strings.SplitSeq(ranges, partSeparator) {
		parsed, valid := listRange(part)
		if !valid {
			return File{}, fmt.Sprintf(errNotLineRange, quote.Debug(part)), false
		}
		entry.Ranges = append(entry.Ranges, parsed)
	}
	return entry, "", true
}

func ParseList(source, input string) ([]File, error) {
	var files []File
	number := firstListLineNum
	for raw := range strings.SplitSeq(strings.TrimSuffix(input, listLineEnd), listLineEnd) {
		text := strings.TrimRightFunc(raw, unicode.IsSpace)
		if len(text) > 0 {
			entry, problem, valid := listEntry(text)
			if !valid {
				return nil, &Error{Source: source, Line: number, Message: problem}
			}
			files = append(files, entry)
		}
		number++
	}
	return Union(files), nil
}
