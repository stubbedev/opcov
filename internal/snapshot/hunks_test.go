package snapshot

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
)

const (
	seed          = 7
	randomPairs   = 2000
	randomLines   = 60
	randomLetters = 4
)

func randomFile(random *rand.Rand) []byte {
	var text []byte
	for range random.IntN(randomLines) {
		text = append(text, 'a'+byte(random.IntN(randomLetters)), '\n')
	}
	if len(text) > 0 && random.IntN(2) == 0 {
		return text[:len(text)-1]
	}
	return text
}

func numbered(prefix string, count int) []byte {
	var text []byte
	for line := range count {
		text = append(strconv.AppendInt(append(text, prefix...), int64(line), 10), '\n')
	}
	return text
}

func expectReverts(t *testing.T, old, new []byte) {
	t.Helper()
	reverted, err := changes.Original(new, hunks(old, new))
	if err != nil || !bytes.Equal(reverted, old) {
		t.Fatalf("reverting %q to %q gave %q, %v", new, old, reverted, err)
	}
}

func TestRevertingTheHunksGivesBackTheOldFile(t *testing.T) {
	random := rand.New(rand.NewPCG(seed, seed))
	for range randomPairs {
		expectReverts(t, randomFile(random), randomFile(random))
	}
	expectReverts(t, numbered("old", editBudget), numbered("new", editBudget))
}

func TestAnEditGivesOneHunkWithOnlyTheChangedLines(t *testing.T) {
	type shape struct {
		old, new uint32
		lines    int
	}
	var shapes []shape
	for _, hunk := range hunks([]byte("a\nb\nc\nd\n"), []byte("a\nB\nc\nd\ne\n")) {
		shapes = append(shapes, shape{hunk.OldFirst, hunk.NewFirst, len(hunk.Lines)})
	}
	if want := []shape{{2, 2, 2}, {5, 5, 1}}; !slices.Equal(shapes, want) {
		t.Errorf("got %v, want %v", shapes, want)
	}
}

func TestIdenticalFilesGiveNoHunks(t *testing.T) {
	if found := hunks([]byte("a\nb\n"), []byte("a\nb\n")); len(found) > 0 {
		t.Errorf("got %v", found)
	}
}
