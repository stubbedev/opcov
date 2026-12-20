package syntax_test

import (
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
	"github.com/stubbedev/opcov/internal/cfg"
	"github.com/stubbedev/opcov/internal/syntax"
)

const (
	outlineCases   = "outline.cases"
	outlineBase    = "outline_base.php"
	outlinePath    = "app/Foo.php"
	noDivergence   = "-"
	outlineInputs  = 3
	errOutlineCase = "%s: replacements %v are not pairs"
	errReplace     = "%s: %q is not in the base"
	errDivergence  = "%s: diverges at %s on the base and %s on the change, want %s and %s"
)

func outlineOf(t *testing.T, src string) syntax.Outline {
	t.Helper()
	_, outline, err := syntax.ParseOutlined(filePath(t, outlinePath), src)
	if err != nil {
		t.Fatalf(errParse, outlinePath, err)
	}
	return outline
}

func lineText(line cfg.Line, present bool) string {
	if !present {
		return noDivergence
	}
	return line.String()
}

func TestOutlinesDivergeOnlyOutsideFunctionBodies(t *testing.T) {
	base := readSource(t, outlineBase)
	for _, fields := range casefile.Read(t, outlineCases) {
		name, replacements := fields[0], fields[outlineInputs:]
		if len(replacements)%2 != 0 {
			t.Fatalf(errOutlineCase, name, replacements)
		}
		changed := base
		for index := 0; index < len(replacements); index += 2 {
			if !strings.Contains(changed, replacements[index]) {
				t.Fatalf(errReplace, name, replacements[index])
			}
			changed = strings.ReplaceAll(changed, replacements[index], replacements[index+1])
		}
		here, there := noDivergence, noDivergence
		if divergence, diverges := outlineOf(t, base).DivergesFrom(outlineOf(t, changed)); diverges {
			here, there = lineText(divergence.Here()), lineText(divergence.There())
		}
		if here != fields[1] || there != fields[2] {
			t.Errorf(errDivergence, name, here, there, fields[1], fields[2])
		}
	}
}
