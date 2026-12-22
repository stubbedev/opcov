package evaluate

import "math"

type arrayFunction struct {
	least, most int
	call        func([]Possible) Possible
}

func merging(n numbering) arrayFunction {
	return arrayFunction{0, math.MaxInt, func(given []Possible) Possible { return merged(given, n) }}
}

func ofEntries(build func([]Entry) Possible) arrayFunction {
	return arrayFunction{1, 1, func(given []Possible) Possible { return given[0].entries(build) }}
}

func (p Possible) entries(build func([]Entry) Possible) Possible {
	return p.mapped(func(v Value) Possible {
		if v.Kind != Array {
			return unknown
		}
		return build(v.Entries)
	})
}

var (
	itself = arrayFunction{1, 1, func(given []Possible) Possible { return given[0] }}
	joined = arrayFunction{2, 2, func(given []Possible) Possible { return imploded(given[0], given[1]) }}
)

var arrayFunctions = map[string]arrayFunction{
	"array_merge":             merging(renumbered),
	"array_merge_recursive":   merging(renumbered),
	"array_replace":           merging(keepsKeys),
	"array_replace_recursive": merging(keepsKeys),
	"array_unique":            itself,
	"array_filter":            itself,
	"implode":                 joined,
	"join":                    joined,
	"array_values": ofEntries(func(entries []Entry) Possible {
		var values []Entry
		for _, e := range entries {
			values = pushed(values, e.Value)
		}
		return arrayOf(values)
	}),
	"array_keys": ofEntries(func(entries []Entry) Possible {
		var keys []Entry
		for _, e := range entries {
			keys = pushed(keys, e.Key.Value())
		}
		return arrayOf(keys)
	}),
	"array_fill_keys": {2, 2, func(given []Possible) Possible {
		return given[0].entries(func(keys []Entry) Possible {
			var filled []Entry
			for _, e := range keys {
				filled = keyed(filled, e.Value, given[1])
			}
			return arrayOf(filled)
		})
	}},
	"array_combine": {2, 2, func(given []Possible) Possible {
		return given[0].entries(func(keys []Entry) Possible {
			return given[1].entries(func(values []Entry) Possible {
				if len(keys) != len(values) {
					return unknown
				}
				var paired []Entry
				for i, e := range keys {
					paired = keyed(paired, e.Value, values[i].Value)
				}
				return arrayOf(paired)
			})
		})
	}},
}

func keyed(entries []Entry, keys, value Possible) []Entry {
	for _, k := range keys.values {
		entries = inserted(entries, k.key(), value)
	}
	return entries
}

func imploded(separators, pieces Possible) Possible {
	return separators.mapped(func(separator Value) Possible {
		if separator.Kind != Text {
			return unknown
		}
		return pieces.entries(func(entries []Entry) Possible {
			text := TextOf("")
			for i, piece := range entries {
				if i > 0 {
					text = concatenated(text, Of(separator))
				}
				text = concatenated(text, piece.Value)
			}
			return text
		})
	})
}
