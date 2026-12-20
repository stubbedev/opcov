package consumers_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	treeCases      = "testdata/tree"
	changedLine    = "changed %s:%d-%d %s"
	consumerLine   = "consumer %d %s:%d-%d %s %s uses %s"
	unresolvedLine = "unresolved %s:%d %s %s %s"
	usesSeparator  = ", "
)

type changeCase struct {
	Path      string      `json:"path"`
	Ranges    [][2]uint32 `json:"ranges"`
	Deletions []uint32    `json:"deletions"`
}

type queryCase struct {
	Changes []changeCase `json:"changes"`
	Targets []string     `json:"targets"`
	Within  []string     `json:"within"`
	Depth   uint32       `json:"depth"`
}

func (c queryCase) query(t *testing.T) consumers.Query {
	t.Helper()
	q := consumers.Query{Depth: c.Depth, Request: target.Request{Within: c.Within}}
	for _, written := range c.Targets {
		parsed, err := target.Parse(written)
		if err != nil {
			t.Fatalf("target %s: %v", written, err)
		}
		q.Request.Targets = append(q.Request.Targets, parsed)
	}
	for _, change := range c.Changes {
		fc := changes.File{Path: change.Path}
		for _, before := range change.Deletions {
			fc.Deletions = append(fc.Deletions, changes.Deletion{Before: before})
		}
		for _, r := range change.Ranges {
			fc.Ranges = append(fc.Ranges, changes.LineRange{First: r[0], Last: r[1]})
		}
		q.Changes = append(q.Changes, fc)
	}
	return q
}

func TestTree(t *testing.T) {
	eachArchive(t, treeCases, func(t *testing.T, a archive) []string {
		var c queryCase
		if err := json.Unmarshal([]byte(a.header), &c); err != nil {
			t.Fatalf("query: %v", err)
		}
		tree := searcher(t, a.project(t, a.overlay())).Answer(c.query(t))
		var got []string
		for _, m := range tree.Changed {
			got = append(got, fmt.Sprintf(changedLine, m.Path, m.First, m.Last, m.Target))
		}
		for _, consumer := range tree.Consumers {
			got = append(got, fmt.Sprintf(consumerLine, consumer.Depth, consumer.Path, consumer.First, consumer.Last, consumer.Member, consumer.Resolution, strings.Join(consumer.Uses, usesSeparator)))
		}
		for _, u := range tree.UnresolvedUses {
			got = append(got, fmt.Sprintf(unresolvedLine, u.Path, u.Line, u.Member, u.Target, u.Reason))
		}
		return got
	})
}
