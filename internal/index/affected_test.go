package index

import "testing"

func TestANameIsMentionedHoweverItIsWritten(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      bool
	}{
		{"fullName", "$user->full_name", true},
		{"fullName", "$user->_FULLNAME", true},
		{"fullName", "$user->full_names", false},
		{"fullName", "$fullName = 1;", false},
		{"fullName", "User::$fullName = 1;", true},
		{"scopeActive", "$query->active()", true},
		{"éclair", "$bakery->Éclair()", true},
		{"kelvin", "$bakery->\u212aelvin()", true},
		{"_", "$user->_()", true},
	} {
		names := Names{}
		names.Add(c.name)
		if got := names.MentionedIn(c.src); got != c.want {
			t.Errorf("%q mentioned in %q = %v, want %v", c.name, c.src, got, c.want)
		}
	}
}
