package changes

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/encoding"
	"github.com/stubbedev/opcov/internal/quote"
)

type LineKind uint8

const (
	Context LineKind = iota
	Removed
	Added
)

type HunkLine struct {
	Kind         LineKind
	Text         []byte
	Unterminated bool
}

type Hunk struct {
	OldFirst uint32
	NewFirst uint32
	Lines    []HunkLine
}

type FilePatch struct {
	Old    string
	New    string
	Binary bool
	Hunks  []Hunk
}

type Patch []FilePatch

type Error struct {
	Source  string
	Line    int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf(errAt, e.Source, e.Line, e.Message) }

const (
	errAt              = "%s line %d: %s"
	errQuotedPath      = "unterminated or invalid quoted path"
	errCannotStrip     = "cannot strip %d leading components from %s"
	errStripsAll       = "stripping %d leading components leaves no path in %s"
	errBinaryLine      = "malformed `Binary files` line"
	errHunkHeader      = "malformed hunk header"
	errHunkBeforePlus  = "hunk before a `+++` file header"
	errLineZero        = "hunk refers to line 0"
	errMarkerFirst     = "no-newline marker before any line"
	errLineCounts      = "line does not fit the hunk's line counts"
	errEndsInsideHunk  = "the diff ends inside a hunk"
	devNull            = "/dev/null"
	devNullTab         = devNull + "\t"
	gitHeader          = "diff --git "
	otherHeader        = "diff "
	minusHeader        = "--- "
	plusHeader         = "+++ "
	hunkStart          = "@@ "
	hunkMark           = "@@"
	binaryFiles        = "Binary files "
	binaryDiffer       = " differ"
	binaryNullFirst    = devNull + " and "
	binaryNullLast     = " and " + devNull
	binaryAnd          = " and "
	gitBinaryPatch     = "GIT binary patch"
	newFileMode        = "new file mode "
	deletedFileMode    = "deleted file mode "
	renameFrom         = "rename from "
	renameTo           = "rename to "
	copyTo             = "copy to "
	pathSeparator      = '/'
	headerSeparator    = " "
	rangeSeparator     = ","
	hunkFieldSeparator = " "
	oldSign            = '-'
	newSign            = '+'
	contextSign        = ' '
	noNewlineSign      = '\\'
	doubleQuote        = '"'
	carriageReturn     = '\r'
	tab                = '\t'
	lineFeed           = '\n'
	octalDigits        = 3
)

var escapes = map[byte]byte{'a': 0x07, 'b': 0x08, 'f': 0x0c, 'n': '\n', 'r': '\r', 't': '\t', 'v': 0x0b, '"': '"', '\\': '\\'}

type side struct {
	null bool
	path string
}

type block struct {
	created     bool
	deleted     bool
	header      string
	renamedFrom string
	renamedTo   string
	copiedTo    string
	minus       *side
	plus        *side
	binary      bool
	hunks       []Hunk
}

func sidePath(s *side) string {
	if s == nil || s.null {
		return ""
	}
	return s.path
}

func firstOf(paths ...string) string {
	for _, path := range paths {
		if path != "" {
			return path
		}
	}
	return ""
}

func (b *block) patch() (FilePatch, bool) {
	var old, new string
	if !b.created && (b.minus == nil || !b.minus.null) {
		old = firstOf(b.renamedFrom, sidePath(b.minus), b.header)
	}
	if !b.deleted && (b.plus == nil || !b.plus.null) {
		new = firstOf(b.renamedTo, b.copiedTo, sidePath(b.plus), b.header)
	}
	unchanged := old != "" && old == new && !b.binary && len(b.hunks) == 0
	if unchanged || old == "" && new == "" {
		return FilePatch{}, false
	}
	if b.binary {
		return FilePatch{Old: old, New: new, Binary: true}, true
	}
	return FilePatch{Old: old, New: new, Hunks: b.hunks}, true
}

type open struct {
	hunk    Hunk
	oldLeft uint32
	newLeft uint32
}

type parser struct {
	source string
	strip  int
	line   int
	block  *block
	open   *open
	files  Patch
}

func Parse(source string, input []byte, strip int) (Patch, error) {
	p := &parser{source: source, strip: strip}
	body := bytes.TrimSuffix(input, []byte{lineFeed})
	if len(body) > 0 {
		for line := range bytes.SplitSeq(body, []byte{lineFeed}) {
			p.line++
			if err := p.feed(line); err != nil {
				return nil, err
			}
		}
	}
	if p.open != nil && (p.open.oldLeft > 0 || p.open.newLeft > 0) {
		return nil, p.fail(errEndsInsideHunk)
	}
	p.closeHunk()
	p.finishBlock()
	return p.files, nil
}

func (p *parser) fail(message string) *Error {
	return &Error{Source: p.source, Line: p.line, Message: message}
}

func (p *parser) finishBlock() {
	if p.block == nil {
		return
	}
	if patch, ok := p.block.patch(); ok {
		p.files = append(p.files, patch)
	}
	p.block = nil
}

func (p *parser) startBlock() *block {
	p.finishBlock()
	p.block = &block{}
	return p.block
}

func (p *parser) current() *block {
	if p.block == nil {
		p.block = &block{}
	}
	return p.block
}

func count(text string) (uint32, bool) {
	if text == "" || strings.IndexFunc(text, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0, false
	}
	n, err := strconv.ParseUint(text, 10, 32)
	return uint32(n), err == nil
}

func hunkSide(text string, sign byte) (uint32, uint32, bool) {
	if text == "" || text[0] != sign {
		return 0, 0, false
	}
	start, length, several := strings.Cut(text[1:], rangeSeparator)
	first, ok := count(start)
	if !ok {
		return 0, 0, false
	}
	if !several {
		return first, 1, true
	}
	n, ok := count(length)
	return first, n, ok
}

func firstLine(start, length uint32) (uint32, bool) {
	if length == 0 {
		return start + 1, start+1 != 0
	}
	return start, start != 0
}

func unquote(quoted []byte) ([]byte, []byte, bool) {
	out := make([]byte, 0, len(quoted))
	rest := quoted
	for len(rest) > 0 {
		switch c := rest[0]; {
		case c == doubleQuote:
			return out, rest[1:], true
		case c == noNewlineSign && len(rest) > octalDigits && isOctal(rest[1:1+octalDigits]):
			n, err := strconv.ParseUint(string(rest[1:1+octalDigits]), 8, 8)
			if err != nil {
				return nil, nil, false
			}
			out = append(out, byte(n))
			rest = rest[1+octalDigits:]
		case c == noNewlineSign:
			if len(rest) < 2 {
				return nil, nil, false
			}
			escaped, ok := escapes[rest[1]]
			if !ok {
				return nil, nil, false
			}
			out = append(out, escaped)
			rest = rest[2:]
		default:
			out = append(out, c)
			rest = rest[1:]
		}
	}
	return nil, nil, false
}

func isOctal(digits []byte) bool {
	for _, d := range digits {
		if d < '0' || d > '7' {
			return false
		}
	}
	return true
}

func withoutCR(raw []byte) []byte { return bytes.TrimSuffix(raw, []byte{carriageReturn}) }

func isNull(raw []byte) bool {
	raw = withoutCR(raw)
	return string(raw) == devNull || bytes.HasPrefix(raw, []byte(devNullTab))
}

func beforeTab(raw []byte) []byte {
	before, _, _ := bytes.Cut(raw, []byte{tab})
	return before
}

func pair(raw []byte, separator string) ([]byte, []byte, bool) {
	raw = withoutCR(raw)
	if quoted, ok := bytes.CutPrefix(raw, []byte{doubleQuote}); ok {
		left, rest, ok := unquote(quoted)
		if !ok {
			return nil, nil, false
		}
		rest, ok = bytes.CutPrefix(rest, []byte(separator))
		if !ok {
			return nil, nil, false
		}
		if quotedRight, isQuoted := bytes.CutPrefix(rest, []byte{doubleQuote}); isQuoted {
			right, _, ok := unquote(quotedRight)
			return left, right, ok
		}
		return left, rest, true
	}
	if head, ok := bytes.CutSuffix(raw, []byte{doubleQuote}); ok {
		before, quoted, found := bytes.CutLast(head, []byte{doubleQuote})
		if !found {
			return nil, nil, false
		}
		left, ok := bytes.CutSuffix(before, []byte(separator))
		if !ok {
			return nil, nil, false
		}
		right, _, ok := unquote(slices.Concat(quoted, []byte{doubleQuote}))
		return left, right, ok
	}
	if len(raw) < len(separator) {
		return nil, nil, false
	}
	half := (len(raw) - len(separator)) / 2
	right, ok := bytes.CutPrefix(raw[half:], []byte(separator))
	return raw[:half], right, ok
}

func (p *parser) decode(raw []byte, plain func([]byte) []byte) ([]byte, error) {
	raw = withoutCR(raw)
	quoted, ok := bytes.CutPrefix(raw, []byte{doubleQuote})
	if !ok {
		return plain(raw), nil
	}
	path, _, ok := unquote(quoted)
	if !ok {
		return nil, p.fail(errQuotedPath)
	}
	return path, nil
}

func (p *parser) stripped(path []byte) (string, error) {
	shown := quote.Debug(encoding.Encode(string(path)))
	components := bytes.Split(path, []byte{pathSeparator})
	if len(components) < p.strip {
		return "", p.fail(fmt.Sprintf(errCannotStrip, p.strip, shown))
	}
	rest := components[p.strip:]
	if !slices.ContainsFunc(rest, func(component []byte) bool { return len(component) > 0 }) {
		return "", p.fail(fmt.Sprintf(errStripsAll, p.strip, shown))
	}
	return string(bytes.Join(rest, []byte{pathSeparator})), nil
}

func (p *parser) side(raw []byte) (*side, error) {
	if isNull(raw) {
		return &side{null: true}, nil
	}
	decoded, err := p.decode(raw, beforeTab)
	if err != nil {
		return nil, err
	}
	path, err := p.stripped(decoded)
	if err != nil {
		return nil, err
	}
	return &side{path: path}, nil
}

func (p *parser) unstripped(raw []byte) (string, error) {
	path, err := p.decode(raw, func(raw []byte) []byte { return raw })
	return string(path), err
}

func (p *parser) header(raw []byte) {
	header := ""
	if left, right, ok := pair(raw, headerSeparator); ok {
		l, errL := p.stripped(left)
		r, errR := p.stripped(right)
		if errL == nil && errR == nil && l == r {
			header = l
		}
	}
	p.startBlock().header = header
}

func (p *parser) binary(raw []byte) error {
	described, ok := bytes.CutSuffix(withoutCR(raw), []byte(binaryDiffer))
	if !ok {
		return p.fail(errBinaryLine)
	}
	var minus, plus *side
	var err error
	switch {
	case bytes.HasPrefix(described, []byte(binaryNullFirst)):
		minus = &side{null: true}
		plus, err = p.side(described[len(binaryNullFirst):])
	case bytes.HasSuffix(described, []byte(binaryNullLast)):
		minus, err = p.side(described[:len(described)-len(binaryNullLast)])
		plus = &side{null: true}
	default:
		left, right, paired := pair(described, binaryAnd)
		if !paired {
			return p.fail(errBinaryLine)
		}
		var l, r string
		if l, err = p.stripped(left); err == nil {
			r, err = p.stripped(right)
		}
		minus, plus = &side{path: l}, &side{path: r}
	}
	if err != nil {
		return err
	}
	b := p.current()
	b.binary = true
	if b.minus == nil {
		b.minus = minus
	}
	if b.plus == nil {
		b.plus = plus
	}
	return nil
}

func (p *parser) minus(raw []byte) error {
	s, err := p.side(raw)
	if err != nil {
		return err
	}
	b := p.block
	if b == nil || b.minus != nil || len(b.hunks) > 0 {
		b = p.startBlock()
	}
	b.minus = s
	return nil
}

func (p *parser) plus(raw []byte) error {
	s, err := p.side(raw)
	if err != nil {
		return err
	}
	p.current().plus = s
	return nil
}

func (p *parser) hunkHeader(line []byte) error {
	parts := strings.Split(string(line), hunkFieldSeparator)
	if len(parts) < 3 || parts[0] != hunkMark {
		return p.fail(errHunkHeader)
	}
	oldStart, oldLeft, okOld := hunkSide(parts[1], oldSign)
	newStart, newLeft, okNew := hunkSide(parts[2], newSign)
	if !okOld || !okNew {
		return p.fail(errHunkHeader)
	}
	if p.block == nil || p.block.plus == nil {
		return p.fail(errHunkBeforePlus)
	}
	oldFirst, okOld := firstLine(oldStart, oldLeft)
	newFirst, okNew := firstLine(newStart, newLeft)
	if !okOld || !okNew {
		return p.fail(errLineZero)
	}
	p.open = &open{hunk: Hunk{OldFirst: oldFirst, NewFirst: newFirst}, oldLeft: oldLeft, newLeft: newLeft}
	return nil
}

func (p *parser) body(o *open, line []byte) error {
	var kind LineKind
	var text []byte
	switch {
	case len(line) > 0 && line[0] == noNewlineSign:
		if len(o.hunk.Lines) == 0 {
			return p.fail(errMarkerFirst)
		}
		o.hunk.Lines[len(o.hunk.Lines)-1].Unterminated = true
		p.open = o
		return nil
	case len(line) > 0 && line[0] == newSign && o.newLeft > 0:
		o.newLeft--
		kind, text = Added, line[1:]
	case len(line) > 0 && line[0] == oldSign && o.oldLeft > 0:
		o.oldLeft--
		kind, text = Removed, line[1:]
	case (len(line) == 0 || line[0] == contextSign) && o.oldLeft > 0 && o.newLeft > 0:
		o.oldLeft--
		o.newLeft--
		kind = Context
		if len(line) > 0 {
			text = line[1:]
		}
	default:
		return p.fail(errLineCounts)
	}
	o.hunk.Lines = append(o.hunk.Lines, HunkLine{Kind: kind, Text: bytes.Clone(text)})
	p.open = o
	return nil
}

func (p *parser) closeHunk() {
	if p.open == nil {
		return
	}
	b := p.current()
	b.hunks = append(b.hunks, p.open.hunk)
	p.open = nil
}

func (p *parser) feed(line []byte) error {
	if o := p.open; o != nil {
		if o.oldLeft > 0 || o.newLeft > 0 || bytes.HasPrefix(line, []byte{noNewlineSign}) {
			p.open = nil
			return p.body(o, line)
		}
		p.closeHunk()
	}
	text := string(line)
	switch {
	case strings.HasPrefix(text, gitHeader):
		p.header(line[len(gitHeader):])
	case strings.HasPrefix(text, otherHeader):
		p.startBlock()
	case strings.HasPrefix(text, minusHeader):
		return p.minus(line[len(minusHeader):])
	case strings.HasPrefix(text, plusHeader):
		return p.plus(line[len(plusHeader):])
	case strings.HasPrefix(text, hunkStart):
		return p.hunkHeader(line)
	case strings.HasPrefix(text, binaryFiles):
		return p.binary(line[len(binaryFiles):])
	case string(withoutCR(line)) == gitBinaryPatch:
		p.current().binary = true
	case strings.HasPrefix(text, newFileMode):
		p.current().created = true
	case strings.HasPrefix(text, deletedFileMode):
		p.current().deleted = true
	case strings.HasPrefix(text, renameFrom):
		path, err := p.unstripped(line[len(renameFrom):])
		p.current().renamedFrom = path
		return err
	case strings.HasPrefix(text, renameTo):
		path, err := p.unstripped(line[len(renameTo):])
		p.current().renamedTo = path
		return err
	case strings.HasPrefix(text, copyTo):
		path, err := p.unstripped(line[len(copyTo):])
		b := p.current()
		b.created = true
		b.copiedTo = path
		return err
	}
	return nil
}
