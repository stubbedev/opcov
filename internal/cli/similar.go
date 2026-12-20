package cli

import (
	"cmp"
	"slices"
)

const similarityThreshold = 0.7

func jaro(left, right string) float64 {
	a, b := []rune(left), []rune(right)
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	searchRange := max(max(len(a), len(b))/2-1, 0)
	aMatched := make([]bool, len(a))
	bMatched := make([]bool, len(b))
	matches := 0
	for i, aRune := range a {
		low := max(i-searchRange, 0)
		high := min(len(b), i+searchRange+1)
		for j := low; j < high; j++ {
			if aRune == b[j] && !bMatched[j] {
				aMatched[i], bMatched[j] = true, true
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return 0
	}
	transpositions := 0
	j := 0
	for i, aRune := range a {
		if !aMatched[i] {
			continue
		}
		for !bMatched[j] {
			j++
		}
		if aRune != b[j] {
			transpositions++
		}
		j++
	}
	m := float64(matches)
	return (m/float64(len(a)) + m/float64(len(b)) + (m-float64(transpositions/2))/m) / 3
}

type candidate struct {
	confidence float64
	name       string
}

func similar(value string, names []string) []string {
	var candidates []candidate
	for _, name := range names {
		if confidence := jaro(value, name); confidence > similarityThreshold {
			candidates = append(candidates, candidate{confidence: confidence, name: name})
		}
	}
	slices.SortStableFunc(candidates, func(x, y candidate) int { return cmp.Compare(x.confidence, y.confidence) })
	found := make([]string, len(candidates))
	for index, each := range candidates {
		found[index] = each.name
	}
	return found
}

func mostSimilar(value string, names []string) (string, bool) {
	found := similar(value, names)
	if len(found) == 0 {
		return "", false
	}
	return found[len(found)-1], true
}
