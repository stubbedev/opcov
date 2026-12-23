package fold

import (
	"strings"
	"testing"
)

func TestLookupIgnoresTheCaseOfAName(t *testing.T) {
	long := strings.Repeat("a", 3*longestName)
	table := map[string]int{"viarequest": 1, long: 2}
	for name, want := range map[string]int{"viaRequest": 1, "VIAREQUEST": 1, "viarequest": 1, strings.ToUpper(long): 2, "via": 0, "": 0} {
		got, ok := Lookup(table, name)
		if got != want || ok != (want != 0) || Get(table, name) != want {
			t.Errorf("Lookup(%q) = %d, %t", name, got, ok)
		}
	}
}

func TestLookupDoesNotAllocate(t *testing.T) {
	table := map[string]int{"viarequest": 1}
	if allocated := testing.AllocsPerRun(100, func() { Get(table, "viaRequest") }); allocated != 0 {
		t.Errorf("Lookup allocated %v times", allocated)
	}
}
