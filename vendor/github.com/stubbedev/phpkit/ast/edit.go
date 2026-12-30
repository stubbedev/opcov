package ast

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	msgOverlap     = "two edits change the same text"
	msgOutside     = "an edit lies outside of the text"
	errEditOverlap = "edits at %d-%d and %d-%d: %w"
	errEditOutside = "edit at %d-%d of %d bytes: %w"
)

var (
	ErrOverlap = errors.New(msgOverlap)
	ErrOutside = errors.New(msgOutside)
)

// TextEdit puts Text in place of what is at Span. One with an empty span inserts.
type TextEdit struct {
	Span Span
	Text string
}

// TextEdits change one source together. The spans of all are of the source before any of them.
type TextEdits []TextEdit

// Sorted gives the edits in the order of the source, those that insert at the same place in the
// order they had. The error is ErrOverlap when two change the same text.
func (e TextEdits) Sorted() (TextEdits, error) {
	sorted := slices.Clone(e)
	slices.SortStableFunc(sorted, func(x, y TextEdit) int {
		return cmp.Or(cmp.Compare(x.Span.Start, y.Span.Start), cmp.Compare(x.Span.End, y.Span.End))
	})
	for i := 1; i < len(sorted); i++ {
		if before, after := sorted[i-1].Span, sorted[i].Span; after.Start < before.End {
			return nil, fmt.Errorf(errEditOverlap, before.Start, before.End, after.Start, after.End, ErrOverlap)
		}
	}
	return sorted, nil
}

// Apply gives the source with all edits made, or ErrOverlap or ErrOutside and no source.
func (e TextEdits) Apply(src string) (string, error) {
	sorted, err := e.Sorted()
	if err != nil {
		return src[:0], err
	}
	size := len(src)
	for _, edit := range sorted {
		if edit.Span.Start > edit.Span.End || int(edit.Span.End) > len(src) {
			return src[:0], fmt.Errorf(errEditOutside, edit.Span.Start, edit.Span.End, len(src), ErrOutside)
		}
		size += len(edit.Text) - int(edit.Span.End-edit.Span.Start)
	}
	var out strings.Builder
	out.Grow(size)
	at := uint32(0)
	for _, edit := range sorted {
		out.WriteString(src[at:edit.Span.Start])
		out.WriteString(edit.Text)
		at = edit.Span.End
	}
	out.WriteString(src[at:])
	return out.String(), nil
}
