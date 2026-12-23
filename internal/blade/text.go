package blade

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

const whitespace = " \t\n\r\x00\x0B"

type text struct {
	bytes []byte
	runs  []originSpan
	base  uint32
}

func sourceText(template []byte) (text, bool) {
	if uint64(len(template)) > math.MaxUint32 {
		return text{}, false
	}
	if len(template) == 0 {
		return text{}, true
	}
	return text{bytes: slices.Clip(template), runs: []originSpan{{step: stepCopied}}}, true
}

func literal(value string, origin uint32) text {
	if value == "" {
		return text{}
	}
	return text{bytes: slices.Clip([]byte(value)), runs: []originSpan{{template: origin, step: stepGenerated}}}
}

func sized(length int) text { return text{bytes: make([]byte, 0, length)} }

func (t text) len() int { return len(t.bytes) }

func (t text) isEmpty() bool { return len(t.bytes) == 0 }

func (t text) runAt(position uint32) int {
	low, high := 0, len(t.runs)
	for high-low > 1 {
		middle := int(uint(low+high) >> 1)
		if t.runs[middle].php <= position {
			low = middle
		} else {
			high = middle
		}
	}
	return low
}

func (t text) origin(at int) uint32 {
	if t.isEmpty() {
		return 0
	}
	position := t.base + uint32(min(at, t.len()-1))
	return t.runs[t.runAt(position)].at(position)
}

func (t text) slice(start, end int) text {
	end = min(end, t.len())
	start = min(start, end)
	if start == end {
		return text{}
	}
	first, last := t.runAt(t.base+uint32(start)), t.runAt(t.base+uint32(end-1))+1
	return text{bytes: t.bytes[start:end:end], runs: t.runs[first:last:last], base: t.base + uint32(start)}
}

func (t text) clip() text {
	return text{bytes: slices.Clip(t.bytes), runs: slices.Clip(t.runs), base: t.base}
}

func (t text) from(start int) text { return t.slice(start, t.len()) }

func (t text) to(end int) text { return t.slice(0, end) }

func (t *text) push(other text) {
	position := t.base + uint32(t.len())
	for _, run := range other.runs {
		start := max(run.php, other.base)
		t.pushRun(originSpan{php: position + start - other.base, template: run.at(start), step: run.step})
	}
	t.bytes = append(t.bytes, other.bytes...)
}

func (t *text) pushStr(value string, origin uint32) {
	if value == "" {
		return
	}
	t.pushRun(originSpan{php: t.base + uint32(t.len()), template: origin, step: stepGenerated})
	t.bytes = append(t.bytes, value...)
}

func (t *text) pushRun(run originSpan) {
	if count := len(t.runs); count > 0 {
		if last := t.runs[count-1]; last.step == run.step && last.at(run.php) == run.template {
			return
		}
	}
	t.runs = append(t.runs, run)
}

func concat(parts ...text) text {
	size, runs := 0, 0
	for _, part := range parts {
		size += part.len()
		runs += len(part.runs)
	}
	if size == 0 {
		return text{}
	}
	joined := text{bytes: make([]byte, 0, size), runs: make([]originSpan, 0, runs)}
	for _, part := range parts {
		joined.push(part)
	}
	return joined
}

func (t text) String() string { return lossy(t.bytes) }

func (t text) find(needle []byte, from int) (int, bool) { return find(t.bytes, needle, from) }

func (t text) findString(needle string, from int) (int, bool) {
	return t.find([]byte(needle), from)
}

func (t text) rfind(needle []byte) (int, bool) {
	if len(needle) == 0 || len(needle) > t.len() {
		return 0, false
	}
	found := bytes.LastIndex(t.bytes, needle)
	return found, found >= 0
}

func (t text) contains(needle string) bool {
	_, found := t.findString(needle, 0)
	return found
}

func (t text) startsWith(prefix string) bool { return bytes.HasPrefix(t.bytes, []byte(prefix)) }

func (t text) endsWith(suffix string) bool { return bytes.HasSuffix(t.bytes, []byte(suffix)) }

func (t text) is(value string) bool { return string(t.bytes) == value }

func (t text) truthy() bool { return len(t.bytes) != 0 && string(t.bytes) != "0" }

func (t text) trimWith(characters string) text {
	return t.rtrimWith(characters).ltrimWith(characters)
}

func (t text) ltrimWith(characters string) text {
	start := 0
	for start < t.len() && strings.IndexByte(characters, t.bytes[start]) >= 0 {
		start++
	}
	return t.from(start)
}

func (t text) rtrimWith(characters string) text {
	end := t.len()
	for end > 0 && strings.IndexByte(characters, t.bytes[end-1]) >= 0 {
		end--
	}
	return t.to(end)
}

func (t text) trim() text { return t.trimWith(whitespace) }

func (t text) rtrim() text { return t.rtrimWith(whitespace) }

func (t text) explodeCommas() []text { return t.explodeN(",", math.MaxInt) }

func (t text) explodeN(separator string, limit int) []text {
	var pieces []text
	start := 0
	for {
		found, ok := t.findString(separator, start)
		if !ok || len(pieces)+1 >= limit {
			break
		}
		pieces = append(pieces, t.slice(start, found))
		start = found + len(separator)
	}
	return append(pieces, t.from(start))
}

func implode(pieces []text, separator string, origin uint32) text {
	var joined text
	for index, piece := range pieces {
		if index > 0 {
			joined.pushStr(separator, origin)
		}
		joined.push(piece)
	}
	return joined
}

func (t text) replaceStr(search, replacement string) text {
	if search == "" || !t.contains(search) {
		return t.clip()
	}
	replaced := sized(t.len() + bytes.Count(t.bytes, []byte(search))*(len(replacement)-len(search)))
	start := 0
	for {
		found, ok := t.findString(search, start)
		if !ok {
			break
		}
		replaced.push(t.slice(start, found))
		replaced.pushStr(replacement, t.origin(found))
		start = found + len(search)
	}
	replaced.push(t.from(start))
	return replaced
}

func (t text) removeBytes(removed string) text {
	var kept text
	start := 0
	for index, character := range t.bytes {
		if strings.IndexByte(removed, character) >= 0 {
			kept.push(t.slice(start, index))
			start = index + 1
		}
	}
	kept.push(t.from(start))
	return kept
}

func (t text) stripParentheses() text {
	if t.startsWith("(") {
		return t.slice(1, max(t.len()-1, 1))
	}
	return t
}

func (t text) beforeLast(search string) text {
	if found, ok := t.rfind([]byte(search)); ok {
		return t.to(found)
	}
	return t
}

func find(haystack, needle []byte, from int) (int, bool) {
	if from > len(haystack) {
		return 0, false
	}
	found := bytes.Index(haystack[from:], needle)
	if found < 0 {
		return 0, false
	}
	return from + found, true
}

func lossy(value []byte) string {
	if utf8.Valid(value) {
		return string(value)
	}
	var valid strings.Builder
	valid.Grow(len(value))
	for len(value) > 0 {
		character, size := utf8.DecodeRune(value)
		if character != utf8.RuneError || size > 1 {
			valid.Write(value[:size])
			value = value[size:]
			continue
		}
		valid.WriteRune(utf8.RuneError)
		value = value[maximalSubpart(value):]
	}
	return valid.String()
}

func maximalSubpart(value []byte) int {
	lead := value[0]
	expected, low, high := 0, byte(0x80), byte(0xBF)
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		expected = 1
	case lead == 0xE0:
		expected, low = 2, 0xA0
	case lead == 0xED:
		expected, high = 2, 0x9F
	case lead >= 0xE1 && lead <= 0xEF:
		expected = 2
	case lead == 0xF0:
		expected, low = 3, 0x90
	case lead == 0xF4:
		expected, high = 3, 0x8F
	case lead >= 0xF1 && lead <= 0xF3:
		expected = 3
	}
	size := 1
	for size <= expected && size < len(value) {
		continuation := value[size]
		if size > 1 {
			low, high = 0x80, 0xBF
		}
		if continuation < low || continuation > high {
			break
		}
		size++
	}
	return size
}

type build struct {
	text   text
	origin uint32
}

func buildAt(origin uint32) *build { return &build{origin: origin} }

func (b *build) lit(value string) *build {
	b.text.pushStr(value, b.origin)
	return b
}

func (b *build) add(value text) *build {
	b.text.push(value)
	return b
}

func (b *build) maybe(value *text) *build {
	if value != nil {
		b.text.push(*value)
	}
	return b
}

func (b *build) done() text { return b.text }
