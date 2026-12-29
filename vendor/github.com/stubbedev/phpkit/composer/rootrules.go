package composer

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

// RootRules are the rules that the composer.json of the project itself has, whatever its
// dependencies add to them.
type RootRules struct {
	Autoload    Rules
	AutoloadDev Rules
}

// Rules are one autoload section of a composer.json. Their paths are absolute.
type Rules struct {
	PSR4     []Rule
	PSR0     []Rule
	ClassMap []string
	Files    []string
}

// Rule gives the directories in which the classes of a prefix are. Rules are sorted by it.
type Rule struct {
	Prefix string
	Dirs   []string
}

// Root gives the rules of the project itself.
func (a *Autoload) Root() RootRules {
	return RootRules{Autoload: a.root.Autoload.mapped(a.Physical), AutoloadDev: a.root.AutoloadDev.mapped(a.Physical)}
}

func (r Rules) mapped(place func(string) string) Rules {
	each := func(paths []string) []string {
		out := make([]string, len(paths))
		for i, p := range paths {
			out[i] = place(p)
		}
		return out
	}
	ruled := func(rules []Rule) []Rule {
		out := make([]Rule, len(rules))
		for i, rule := range rules {
			out[i] = Rule{Prefix: rule.Prefix, Dirs: each(rule.Dirs)}
		}
		return out
	}
	return Rules{PSR4: ruled(r.PSR4), PSR0: ruled(r.PSR0), ClassMap: each(r.ClassMap), Files: each(r.Files)}
}

// Roots gives all directories and files that the rules name, sorted and each once.
func (r Rules) Roots() []string {
	roots := slices.Concat(r.ClassMap, r.Files)
	for _, rule := range slices.Concat(r.PSR4, r.PSR0) {
		roots = append(roots, rule.Dirs...)
	}
	slices.Sort(roots)
	return slices.Compact(roots)
}

// Namespace gives what stands before the short name of a class in a directory by the PSR-4
// rules, as App\Models\ for app/Models. Of several rules it is the one with the innermost
// directory.
func (r Rules) Namespace(dir string) (string, bool) {
	dir = filepath.Clean(dir)
	namespace, innermost := token.TextNone, -1
	for _, rule := range r.PSR4 {
		for _, ruled := range rule.Dirs {
			below, within := hostfs.Within(ruled, dir)
			if !within && !hostfs.Same(ruled, dir) || len(ruled) <= innermost {
				continue
			}
			namespace, innermost = rule.Prefix, len(ruled)
			if within {
				namespace += strings.ReplaceAll(filepath.ToSlash(below), token.TextPathSeparator, token.TextNamespaceSeparator) + token.TextNamespaceSeparator
			}
		}
	}
	return namespace, innermost >= 0
}
