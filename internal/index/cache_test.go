package index_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stubbedev/opcov/internal/index"
)

func TestTwoColdBuildsOfTheSameTreeEncodeTheSameCache(t *testing.T) {
	encoded := func() []byte {
		_, path := buildCached(t, open(t, filepath.Join(fixtures, projectName)), index.NewCache([]byte(cacheIdentity)))
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return written
	}
	if !bytes.Equal(encoded(), encoded()) {
		t.Error("the bytes of the cache depend on more than the tree")
	}
}

func TestABuildAfterADeletionDropsTheFileFromTheCacheOnce(t *testing.T) {
	identity := []byte(cacheIdentity)
	plain := open(t, filepath.Join(fixtures, projectName))
	deleted := overlay(t, plain, map[string]index.Overlaid{clock: index.Absent()})
	_, cold := buildCached(t, plain, index.NewCache(identity))
	warm, written := buildCached(t, deleted, readCache(t, cold, identity))
	if _, held := warm.Source(clock); held || written == "" {
		t.Fatalf("after %s was deleted: indexed %v, cache changed %v; want neither held nor unchanged", clock, held, written != "")
	}
	if _, again := buildCached(t, deleted, readCache(t, written, identity)); again != "" {
		t.Error("the build after that changes the cache again")
	}
}
