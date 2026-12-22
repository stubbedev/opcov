package index_test

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stubbedev/opcov/internal/index"
)

func TestTwoColdBuildsOfTheSameTreeEncodeTheSameCache(t *testing.T) {
	encoded := func() []byte {
		return encodedCache(t, buildCached(t, open(t, filepath.Join(fixtures, projectName)), index.NewCache([]byte(cacheIdentity))).Cache)
	}
	if !bytes.Equal(encoded(), encoded()) {
		t.Error("the bytes of the cache depend on more than the tree")
	}
}

func TestABuildAfterADeletionDropsTheFileFromTheCacheOnce(t *testing.T) {
	identity := []byte(cacheIdentity)
	plain := open(t, filepath.Join(fixtures, projectName))
	deleted := overlay(t, plain, map[string]index.Overlaid{clock: index.Absent()})
	reloaded := func(built index.Cached) *index.Cache {
		cache, err := index.DecodeCache(encodedCache(t, built.Cache), identity)
		if err != nil {
			t.Fatal(err)
		}
		return cache
	}
	cold := buildCached(t, plain, index.NewCache(identity))
	warm := buildCached(t, deleted, reloaded(cold))
	if _, held := warm.Index.Source(clock); held || !warm.Changed {
		t.Errorf("after %s was deleted: indexed %v, cache changed %v; want neither held nor unchanged", clock, held, warm.Changed)
	}
	if again := buildCached(t, deleted, reloaded(warm)); again.Changed {
		t.Error("the build after that changes the cache again")
	}
}
