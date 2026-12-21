package changes

import (
	"bytes"
	"cmp"
	"slices"
	"strings"
)

const (
	attributeOpen = "#["
	bracketsOpen  = "[({"
	bracketsClose = "])}"
	asciiSpace    = " \t\n\f\r"
)

type LineRange struct {
	First uint32
	Last  uint32
}

type Deletion struct {
	Before        uint32
	AttributeOnly bool
}

type File struct {
	Path      string
	Whole     bool
	Ranges    []LineRange
	Deletions []Deletion
}

func compareRanges(a, b LineRange) int {
	return cmp.Or(cmp.Compare(a.First, b.First), cmp.Compare(a.Last, b.Last))
}

func compareDeletions(a, b Deletion) int {
	if order := cmp.Compare(a.Before, b.Before); order != 0 {
		return order
	}
	switch {
	case a.AttributeOnly == b.AttributeOnly:
		return 0
	case b.AttributeOnly:
		return -1
	}
	return 1
}

func (f *File) absorb(other File) {
	if f.Whole || other.Whole {
		*f = File{Path: f.Path, Whole: true}
		return
	}
	f.Ranges = append(f.Ranges, other.Ranges...)
	f.Deletions = append(f.Deletions, other.Deletions...)
}

func Union(files []File) []File {
	byPath := map[string]*File{}
	for _, file := range files {
		if united, found := byPath[file.Path]; found {
			united.absorb(file)
			continue
		}
		united := File{Path: file.Path, Whole: file.Whole}
		united.absorb(file)
		byPath[file.Path] = &united
	}
	united := make([]File, 0, len(byPath))
	for _, file := range byPath {
		slices.SortFunc(file.Ranges, compareRanges)
		file.Ranges = slices.Compact(file.Ranges)
		slices.SortFunc(file.Deletions, compareDeletions)
		file.Deletions = slices.Compact(file.Deletions)
		united = append(united, *file)
	}
	slices.SortFunc(united, func(a, b File) int { return cmp.Compare(a.Path, b.Path) })
	return united
}

func OfPatch(patch Patch) []File {
	var files []File
	for _, file := range patch {
		if file.New == "" || file.Binary {
			continue
		}
		changed := File{Path: file.New}
		for _, hunk := range file.Hunks {
			ranges, deletions := hunkChanges(hunk)
			changed.Ranges = append(changed.Ranges, ranges...)
			changed.Deletions = append(changed.Deletions, deletions...)
		}
		if len(changed.Ranges) == 0 && len(changed.Deletions) == 0 {
			continue
		}
		files = append(files, changed)
	}
	return Union(files)
}

func bracketDepth(depth int, text []byte) int {
	for _, c := range text {
		switch {
		case strings.IndexByte(bracketsOpen, c) >= 0:
			depth++
		case strings.IndexByte(bracketsClose, c) >= 0 && depth > 0:
			depth--
		}
	}
	return depth
}

func attributeOnly(lines []HunkLine) bool {
	depth := 0
	for _, line := range lines {
		text := bytes.Trim(line.Text, asciiSpace)
		if depth == 0 && !bytes.HasPrefix(text, []byte(attributeOpen)) {
			return false
		}
		depth = bracketDepth(depth, text)
	}
	return len(lines) > 0 && depth == 0
}

type run uint8

const (
	unchanged run = iota
	removed
	added
)

func hunkChanges(hunk Hunk) ([]LineRange, []Deletion) {
	var ranges []LineRange
	var deletions []Deletion
	var removedLines []HunkLine
	next := hunk.NewFirst
	state, before := unchanged, uint32(0)
	closeBlock := func() {
		if state == removed {
			deletions = append(deletions, Deletion{Before: before, AttributeOnly: attributeOnly(removedLines)})
		}
		removedLines = removedLines[:0]
	}
	for _, line := range hunk.Lines {
		switch line.Kind {
		case Added:
			ranges = append(ranges, LineRange{First: next, Last: next})
			state = added
			removedLines = removedLines[:0]
			next++
		case Removed:
			removedLines = append(removedLines, line)
			if state == unchanged {
				state, before = removed, next
			}
		case Context:
			closeBlock()
			state = unchanged
			next++
		}
	}
	closeBlock()
	return ranges, deletions
}

func BaseChange(path string, hunks []Hunk) File {
	change := File{Path: path}
	var added []HunkLine
	flush := func(old uint32) {
		if len(added) > 0 {
			change.Deletions = append(change.Deletions, Deletion{Before: old, AttributeOnly: attributeOnly(added)})
			added = added[:0]
		}
	}
	for _, hunk := range hunks {
		old, replacing := hunk.OldFirst, false
		for _, line := range hunk.Lines {
			switch line.Kind {
			case Removed:
				flush(old)
				change.Ranges = append(change.Ranges, LineRange{First: old, Last: old})
				replacing = true
				old++
			case Added:
				if !replacing {
					added = append(added, line)
				}
			case Context:
				flush(old)
				replacing = false
				old++
			}
		}
		flush(old)
	}
	slices.SortFunc(change.Ranges, compareRanges)
	change.Ranges = slices.Compact(change.Ranges)
	slices.SortFunc(change.Deletions, compareDeletions)
	change.Deletions = slices.Compact(change.Deletions)
	return change
}
