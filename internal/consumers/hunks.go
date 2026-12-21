package consumers

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/index"
)

func overlaps(r changes.LineRange, m index.Member) bool {
	return r.First <= m.Last && m.First <= r.Last
}

func removesWithin(before uint32, m index.Member) bool { return m.First < before && before <= m.Last }

func Touches(c changes.File, m index.Member) bool {
	if c.Whole {
		return true
	}
	for _, r := range c.Ranges {
		if overlaps(r, m) {
			return true
		}
	}
	for _, deletion := range c.Deletions {
		if removesWithin(deletion.Before, m) {
			return true
		}
	}
	return false
}

type Hunks struct {
	Ranges        []changes.LineRange
	RemovedBefore []uint32
}

func Within(c changes.File, m index.Member) Hunks {
	if c.Whole {
		return Hunks{Ranges: []changes.LineRange{{First: m.First, Last: m.Last}}}
	}
	var h Hunks
	for _, r := range c.Ranges {
		if overlaps(r, m) {
			h.Ranges = append(h.Ranges, changes.LineRange{First: max(r.First, m.First), Last: min(r.Last, m.Last)})
		}
	}
	for _, deletion := range c.Deletions {
		if removesWithin(deletion.Before, m) {
			h.RemovedBefore = append(h.RemovedBefore, deletion.Before)
		}
	}
	return h
}

func Outside(c changes.File, callables []index.Member, lines uint32) Hunks {
	inside := func(line uint32) bool {
		for _, m := range callables {
			if m.Contains(line) {
				return true
			}
		}
		return false
	}
	ranges := c.Ranges
	if c.Whole {
		ranges = []changes.LineRange{{First: 1, Last: lines}}
	}
	var h Hunks
	for _, r := range ranges {
		open, opened := uint32(0), false
		for line := r.First; line <= r.Last; line++ {
			switch in := inside(line); {
			case !in && !opened:
				open, opened = line, true
			case in && opened:
				h.Ranges = append(h.Ranges, changes.LineRange{First: open, Last: line - 1})
				opened = false
			}
		}
		if opened {
			h.Ranges = append(h.Ranges, changes.LineRange{First: open, Last: r.Last})
		}
	}
	if c.Whole {
		return h
	}
	for _, deletion := range c.Deletions {
		held := false
		for _, m := range callables {
			held = held || removesWithin(deletion.Before, m)
		}
		if !held {
			h.RemovedBefore = append(h.RemovedBefore, deletion.Before)
		}
	}
	return h
}

type hunksJSON struct {
	Ranges        [][2]uint32 `json:"ranges"`
	RemovedBefore []uint32    `json:"removed_before"`
}

func (h Hunks) MarshalJSON() ([]byte, error) {
	out := hunksJSON{Ranges: make([][2]uint32, len(h.Ranges)), RemovedBefore: append([]uint32{}, h.RemovedBefore...)}
	for i, r := range h.Ranges {
		out.Ranges[i] = [2]uint32{r.First, r.Last}
	}
	return json.Marshal(out)
}

type ChangedLines map[string][]changes.LineRange

func (h Hunks) Lines() []changes.LineRange {
	lines := slices.Clone(h.Ranges)
	for _, line := range h.RemovedBefore {
		lines = append(lines, changes.LineRange{First: line, Last: line})
	}
	return lines
}

func (h Hunks) Empty() bool { return len(h.Ranges) == 0 && len(h.RemovedBefore) == 0 }

type Keys struct {
	any     bool
	literal map[string]bool
}

func (k Keys) Admits(key EntryKey) bool { return k.any || !key.Literal || k.literal[key.Name] }

func (k *Keys) absorb(other Keys) {
	if k.any || other.any {
		*k = Keys{any: true}
		return
	}
	maps.Copy(k.literal, other.literal)
}

func (h Hunks) Keys(m index.Member, entries index.Entries) Keys {
	if len(h.RemovedBefore) > 0 {
		return Keys{any: true}
	}
	changed := map[string]bool{}
	for _, r := range h.Ranges {
		first, last := max(r.First, m.First), min(r.Last, m.Last)
		if first == m.First || last == m.Last {
			return Keys{any: true}
		}
		for line := first; line <= last; line++ {
			if !entries.Covers(line) {
				return Keys{any: true}
			}
		}
		for _, key := range entries.Covering(first, last) {
			changed[key] = true
		}
	}
	if len(changed) == 0 {
		return Keys{any: true}
	}
	return Keys{literal: changed}
}
