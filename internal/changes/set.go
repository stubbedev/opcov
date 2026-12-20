package changes

import (
	"cmp"
	"slices"
)

type LineRange struct {
	First uint32
	Last  uint32
}

type File struct {
	Path      string
	Whole     bool
	Ranges    []LineRange
	Deletions []uint32
}

func OfPatch(patch Patch) []File {
	byPath := map[string]*File{}
	for _, file := range patch {
		if file.New == "" || file.Binary {
			continue
		}
		var ranges []LineRange
		var deletions []uint32
		for _, hunk := range file.Hunks {
			r, d := hunkChanges(hunk)
			ranges = append(ranges, r...)
			deletions = append(deletions, d...)
		}
		if len(ranges) == 0 && len(deletions) == 0 {
			continue
		}
		changed, ok := byPath[file.New]
		if !ok {
			changed = &File{Path: file.New}
			byPath[file.New] = changed
		}
		changed.Ranges = append(changed.Ranges, ranges...)
		changed.Deletions = append(changed.Deletions, deletions...)
	}
	files := make([]File, 0, len(byPath))
	for _, changed := range byPath {
		slices.SortFunc(changed.Ranges, func(a, b LineRange) int { return cmp.Or(cmp.Compare(a.First, b.First), cmp.Compare(a.Last, b.Last)) })
		changed.Ranges = slices.Compact(changed.Ranges)
		slices.Sort(changed.Deletions)
		changed.Deletions = slices.Compact(changed.Deletions)
		files = append(files, *changed)
	}
	slices.SortFunc(files, func(a, b File) int { return cmp.Compare(a.Path, b.Path) })
	return files
}

type run uint8

const (
	unchanged run = iota
	removed
	added
)

func hunkChanges(hunk Hunk) ([]LineRange, []uint32) {
	var ranges []LineRange
	var deletions []uint32
	next := hunk.NewFirst
	state, before := unchanged, uint32(0)
	closeBlock := func() {
		if state == removed {
			deletions = append(deletions, before)
		}
	}
	for _, line := range hunk.Lines {
		switch line.Kind {
		case Added:
			ranges = append(ranges, LineRange{First: next, Last: next})
			state = added
			next++
		case Removed:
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
