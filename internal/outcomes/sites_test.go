package outcomes

import (
	"fmt"
	"testing"
)

func TestASiteTheIndexedFileLacksIsAnErrorNamingIt(t *testing.T) {
	p := outcomesProject.open(t)
	for _, c := range []struct {
		sites Sites
		want  string
	}{
		{Sites{Matches: []uint32{0}}, fmt.Sprintf(errNoMatch, 0, usersPath)},
		{Sites{Branches: []Branch{{Start: 0, End: 1, Test: If}}}, fmt.Sprintf(errNoBranch, If, 0, 1, usersPath)},
		{Sites{Ends: []uint32{0}}, fmt.Sprintf(errNoEnd, 0, usersPath)},
		{Sites{Loops: []uint32{0}}, fmt.Sprintf(errNoLoop, 0, usersPath)},
	} {
		if _, _, err := p.Outcomes(usersPath, c.sites); err == nil || err.Error() != c.want {
			t.Errorf("error %v, want %s", err, c.want)
		}
	}
}
