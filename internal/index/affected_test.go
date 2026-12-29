package index

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"testing/fstest"
)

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

func TestAnEditNamesTheMethodsThatDoSomethingElse(t *testing.T) {
	const path, class = "src/Child.php", "<?php\nnamespace App;\nclass Child extends Base {\n    public $a;\n    public $b;\n    function run($x, $y) { %s }\n    function caller() { $this->run(1, 2); }\n    function apart() { return 1; }\n}\n"
	for _, c := range []struct {
		name, before, after string
		want                bool
	}{
		{"another result", "return 1;", "return 2;", false},
		{"another property", "$this->a = 1;", "$this->b = 1;", true},
		{"another call", "$this->one();", "$this->two();", true},
		{"a call of the parent", "return 1;", "return parent::run($x, $y);", true},
		{"another method of the parent", "parent::one();", "parent::two();", true},
		{"another argument", "$this->one($x);", "$this->one($y);", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := emptyAutoload()
			files[RootManifest] = &fstest.MapFile{Data: []byte(`{"autoload":{"classmap":["src/"]}}`)}
			files["src/Base.php"] = &fstest.MapFile{Data: []byte("<?php\nnamespace App;\nclass Base { function run($x, $y) {} function one() {} function two() {} }\n")}
			files[path] = &fstest.MapFile{Data: fmt.Appendf(nil, class, c.before)}
			root := t.TempDir()
			if err := os.CopyFS(root, files); err != nil {
				t.Fatal(err)
			}
			p, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			scans := NewScans(nil)
			x, err := Build(p, scans)
			if err := errors.Join(err, scans.Close()); err != nil {
				t.Fatal(err)
			}
			edited, err := x.Edit(path, fmt.Appendf(nil, class, c.after))
			if err := errors.Join(err, x.Close()); err != nil || edited.Rebuild != InPlace {
				t.Fatalf("%v, %v", edited.Rebuild, err)
			}
			if edited.Names["run"] != c.want || edited.Names["caller"] != c.want || edited.Names["apart"] {
				t.Errorf("the edit names %v, want run and caller: %t", edited.Names, c.want)
			}
		})
	}
}
