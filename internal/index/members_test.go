package index_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	hierarchyProject = "testdata/hierarchy"
	membersPath      = "app/Members.php"
	membersCases     = "members.cases"
	entriesCases     = "entries.cases"
	hierarchyCases   = "hierarchy.cases"
	seesCases        = "sees.cases"
	memberFormat     = "%s %d %d"
	keySeparator     = ","
	yes              = "yes"

	errNoSource  = "no source %s"
	errMembers   = "members of %s:\n got %q\nwant %q"
	errEntries   = "entries of %s covering %s-%s = %q, want %q"
	errRelation  = "%s(%s, %s) = %v, want %v"
	errSees      = "Sees(%s %s, audience of %s) = %v, want %v"
	errBadTarget = "target %s: %v"
	errLine      = "line %s: %v"
)

func built(t *testing.T, root string) *index.Index {
	t.Helper()
	x, err := index.Build(open(t, root), index.NewScans(nil))
	if err != nil {
		t.Fatalf(errBuild, root, err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	return x
}

func members(t *testing.T, x *index.Index) index.Members {
	t.Helper()
	source, ok := x.Source(membersPath)
	if !ok {
		t.Fatalf(errNoSource, membersPath)
	}
	return source.Members()
}

func parseTarget(t *testing.T, text string) target.Target {
	t.Helper()
	parsed, err := target.Parse(text)
	if err != nil {
		t.Fatalf(errBadTarget, text, err)
	}
	return parsed
}

func line(t *testing.T, text string) uint32 {
	t.Helper()
	parsed, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		t.Fatalf(errLine, text, err)
	}
	return uint32(parsed)
}

func TestMembersAreTheDeclarationsWithTheirLines(t *testing.T) {
	var want []string
	for _, c := range casefile.Fixed(t, membersCases, 1) {
		want = append(want, c[0])
	}
	var got []string
	for _, m := range members(t, built(t, hierarchyProject)).Found {
		got = append(got, fmt.Sprintf(memberFormat, m.Target, m.First, m.Last))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf(errMembers, membersPath, got, want)
	}
}

func TestPropertyDefaultsListTheirLiteralKeys(t *testing.T) {
	found := members(t, built(t, hierarchyProject))
	for _, c := range casefile.Fixed(t, entriesCases, 4) {
		got := strings.Join(found.Entries[parseTarget(t, c[0])].Covering(line(t, c[1]), line(t, c[2])), keySeparator)
		if got != c[3] {
			t.Errorf(errEntries, c[0], c[1], c[2], got, c[3])
		}
	}
}

func TestHierarchyRelatesClassesInterfacesAndTraits(t *testing.T) {
	h := built(t, hierarchyProject).Hierarchy()
	relations := map[string]func(string, string) bool{"is": h.Is, "uses": h.UsesTrait}
	for _, c := range casefile.Fixed(t, hierarchyCases, 4) {
		if got, want := relations[c[0]](c[1], c[2]), c[3] == yes; got != want {
			t.Errorf(errRelation, c[0], c[1], c[2], got, want)
		}
	}
}

func TestAMembersAudienceSeesItFromItsHierarchyOnly(t *testing.T) {
	h := built(t, hierarchyProject).Hierarchy()
	kinds := map[string]index.ScopeKind{"outside": index.Outside, "class": index.InClass, "derived": index.Derived, "unbound": index.Unbound}
	for _, c := range casefile.Fixed(t, seesCases, 4) {
		member := parseTarget(t, c[2])
		audience := h.Audience(member.Kind, member.Class, member.Member)
		got := h.Sees(index.Scope{Kind: kinds[c[0]], Class: c[1]}, audience)
		if want := c[3] == yes; got != want {
			t.Errorf(errSees, c[0], c[1], c[2], got, want)
		}
	}
}
