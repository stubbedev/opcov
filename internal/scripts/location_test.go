package scripts_test

import (
	"testing"

	"github.com/stubbedev/opcov/internal/scripts"
)

const errIsPHP = "IsPHP(%q) = %v, want %v"

func TestAPathIsPHPOnlyWhenItsNameHasThePHPExtension(t *testing.T) {
	for path, want := range map[string]bool{
		"app/User.php":     true,
		"User.php":         true,
		"app/.php":         false,
		"app/User.phps":    false,
		"app.php/User.txt": false,
		"README.md":        false,
	} {
		if got := scripts.IsPHP(path); got != want {
			t.Errorf(errIsPHP, path, got, want)
		}
	}
}
