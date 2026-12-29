package lexer

import (
	"cmp"
	"slices"

	"github.com/stubbedev/phpkit/token"
)

// Checkpoint is a token from which the lexer can start again.
type Checkpoint struct {
	Token  uint32
	Offset uint32
}

type Syntax struct {
	Tokens      []Token
	Checkpoints []Checkpoint
}

// Unchanged counts the tokens at both ends that an edit left as they were.
type Unchanged struct {
	Head int
	Tail int
}

// Edit is a change of the source: what was from Start to OldEnd is now up to NewEnd.
type Edit struct {
	Start  int
	OldEnd int
	NewEnd int
}

func (e Edit) Shift() int { return e.NewEnd - e.OldEnd }

const compareChunk = 64

// Diff finds the one part in which two texts differ.
func Diff(before, after string) Edit {
	prefix := commonPrefix(before, after)
	suffix := commonSuffix(before[prefix:], after[prefix:])
	return Edit{Start: prefix, OldEnd: len(before) - suffix, NewEnd: len(after) - suffix}
}

func commonPrefix(a, b string) int {
	n, i := min(len(a), len(b)), 0
	for i+compareChunk <= n && a[i:i+compareChunk] == b[i:i+compareChunk] {
		i += compareChunk
	}
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

func commonSuffix(a, b string) int {
	n, i := min(len(a), len(b)), 0
	for i+compareChunk <= n && a[len(a)-i-compareChunk:len(a)-i] == b[len(b)-i-compareChunk:len(b)-i] {
		i += compareChunk
	}
	for i < n && a[len(a)-1-i] == b[len(b)-1-i] {
		i++
	}
	return i
}

func (s Syntax) Lex(src string, version token.Version, mode Mode) Syntax {
	l := s.lexer(src, version)
	if mode == ModeCode {
		l.scripting(false)
	}
	return l.finish()
}

func (s Syntax) Relex(old Syntax, e Edit, src string, version token.Version, mode Mode) (Syntax, Unchanged) {
	i, _ := slices.BinarySearchFunc(old.Checkpoints, uint32(e.Start), byOffset)
	if i == 0 {
		return s.Lex(src, version, mode), Unchanged{}
	}
	from := old.Checkpoints[i-1]
	l := s.lexer(src, version)
	l.tokens = append(l.tokens, old.Tokens[:from.Token]...)
	l.marks = append(l.marks, old.Checkpoints[:i]...)
	l.pos = int(from.Offset)
	l.resume = &resumption{old: old, edit: e}
	l.scripting(false)
	relexed := l.finish()
	unchanged := Unchanged{Head: int(from.Token)}
	if r := l.resume; r.stopped {
		unchanged.Tail = len(old.Tokens) - int(old.Checkpoints[r.from].Token)
	}
	return relexed, unchanged
}

func (s Syntax) lexer(src string, version token.Version) *lexer {
	tokens := slices.Grow(s.Tokens[:0], expectedTokens(src))
	return &lexer{
		version: version, src: src, tokens: tokens, fastUntil: cap(tokens),
		dropWhitespace: true, marking: true, marks: s.Checkpoints[:0],
	}
}

func (l *lexer) finish() Syntax {
	l.run()
	if r := l.resume; r != nil && r.stopped {
		l.tokens, l.marks = r.splice(l.tokens, l.marks)
	}
	return Syntax{Tokens: l.tokens, Checkpoints: l.marks}
}

func byOffset(c Checkpoint, offset uint32) int { return cmp.Compare(c.Offset, offset) }

func (l *lexer) rejoined() bool {
	if l.haltLeft != 0 || l.halted {
		return false
	}
	c := Checkpoint{Token: uint32(len(l.tokens)), Offset: uint32(l.pos)}
	if l.resume != nil && l.resume.stopsAt(c) {
		l.pos = len(l.src)
		return true
	}
	l.marks = append(l.marks, c)
	return false
}

type resumption struct {
	old     Syntax
	edit    Edit
	at      Checkpoint
	from    int
	stopped bool
}

func (r *resumption) stopsAt(c Checkpoint) bool {
	if int(c.Offset) < r.edit.NewEnd {
		return false
	}
	i, found := slices.BinarySearchFunc(r.old.Checkpoints, uint32(int(c.Offset)-r.edit.Shift()), byOffset)
	if !found {
		return false
	}
	r.at, r.from, r.stopped = c, i, true
	return true
}

func (r *resumption) splice(tokens []Token, marks []Checkpoint) ([]Token, []Checkpoint) {
	shift, from := r.edit.Shift(), r.old.Checkpoints[r.from]
	moved := int(r.at.Token) - int(from.Token)
	for _, t := range r.old.Tokens[from.Token:] {
		tokens = append(tokens, Token{Kind: t.Kind, Start: uint32(int(t.Start) + shift), End: uint32(int(t.End) + shift)})
	}
	for _, c := range r.old.Checkpoints[r.from:] {
		marks = append(marks, Checkpoint{Token: uint32(int(c.Token) + moved), Offset: uint32(int(c.Offset) + shift)})
	}
	return tokens, marks
}
