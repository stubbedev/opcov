package convert

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/canonical"
	"github.com/stubbedev/opcov/internal/codecoverage"
	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/codecoverage/targeting"
	"github.com/stubbedev/opcov/internal/filter"
	"github.com/stubbedev/opcov/internal/gate"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/source"
)

const (
	errList      = "cannot list the PHP files under %s: %w"
	errCanonical = "cannot resolve %s: %w"
	errMissing   = "cannot resolve %s: it does not exist"
)

type Targeting struct {
	Tests    []string
	Unlisted codecoverage.UnlistedCode
}

func (t Targeting) enabled() bool {
	return len(t.Tests) > 0
}

func phpFiles(root string) ([]string, error) {
	var found []string
	err := hostfs.Walk(hostfs.OS(), root, func(path string, directory bool) bool {
		if !directory && scripts.IsPHP(path) {
			found = append(found, strings.Clone(path))
		}
		return true
	})
	if err != nil {
		return nil, fmt.Errorf(errList, root, err)
	}
	return found, nil
}

func readAll[T any](paths []string, read func(path, text string) (T, error)) ([]T, error) {
	values, errs := make([]T, len(paths)), make([]error, len(paths))
	parallel.For(len(paths), func(index int) {
		content, err := os.ReadFile(paths[index])
		if err != nil {
			errs[index] = &source.ReadError{Path: paths[index], Err: err}
			return
		}
		values[index], errs[index] = read(paths[index], string(content))
	})
	if index := slices.IndexFunc(errs, func(err error) bool { return err != nil }); index >= 0 {
		return nil, errs[index]
	}
	return values, nil
}

func readSuite(directories []string, version token.Version, release analysis.Release) (targeting.Suite, error) {
	var paths []string
	for _, directory := range directories {
		root, err := canonicalPath(directory)
		if err != nil {
			return targeting.Suite{}, err
		}
		found, err := phpFiles(root)
		if err != nil {
			return targeting.Suite{}, err
		}
		paths = append(paths, found...)
	}
	slices.Sort(paths)
	suites, err := readAll(slices.Compact(paths), func(path, text string) (targeting.Suite, error) {
		return targeting.ReadClasses(targeting.TestFile{Path: path, Text: text}, version, release)
	})
	return targeting.MergeSuites(suites), err
}

func canonicalPath(path string) (string, error) {
	resolved, exists, err := canonical.Path(path)
	if err != nil {
		return "", fmt.Errorf(errCanonical, path, err)
	}
	if !exists {
		return "", fmt.Errorf(errMissing, path)
	}
	return resolved, nil
}

func (c *context) absolute(path string) string {
	root, relative := c.Header.Paths.Root()
	if !relative || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root.DiskPath(), path)
}

type collected struct {
	files       []string
	directories []string
}

func (c *context) collected() (collected, error) {
	selected, failed := gate.Selection(c.Header.Settings, c.absolute(""))
	if failed != nil {
		return collected{}, failed
	}
	var found collected
	for _, entry := range c.Header.Settings.CollectPaths.Items() {
		root, err := canonicalPath(c.absolute(entry))
		if err != nil {
			return collected{}, err
		}
		if hostfs.IsDir(hostfs.OS(), root) {
			found.directories = append(found.directories, root)
		}
		paths, err := phpFiles(root)
		if err != nil {
			return collected{}, err
		}
		for _, path := range paths {
			if _, skipped := selected.Decide(filter.ResolvedFile(path), filter.Unmatched); !skipped && c.Filter.admits(path) {
				found.files = append(found.files, path)
			}
		}
	}
	return found, nil
}

func (c *context) sources(processed []codecoverage.Processed, version token.Version, options analysis.Options) (*targeting.Sources, error) {
	collected, err := c.collected()
	if err != nil {
		return nil, err
	}
	analysed := make(map[string]analysis.Result, len(processed))
	for _, each := range processed {
		analysed[each.Path] = each.Found
	}
	unreported := slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(collected.files))), func(path string) bool {
		_, reported := analysed[path]
		return reported
	})
	files, err := readAll(unreported, func(path, text string) (targeting.File, error) {
		found, err := analysis.Analyse(text, version, options)
		if _, unparsable := errors.AsType[*analysis.SyntaxError](err); unparsable {
			err = nil
		}
		return targeting.File{Path: path, Found: found}, err
	})
	if err != nil {
		return nil, err
	}
	for _, path := range slices.Sorted(maps.Keys(analysed)) {
		files = append(files, targeting.File{Path: path, Found: analysed[path]})
	}
	slices.SortFunc(files, func(a, b targeting.File) int { return strings.Compare(a.Path, b.Path) })
	return targeting.NewSources(files, collected.directories), nil
}

func (c *context) attribute(processed []codecoverage.Processed, version token.Version, options analysis.Options) ([]codecoverage.Processed, error) {
	suite, err := readSuite(c.CodeCoverage.Targeting.Tests, version, options.Release)
	if err != nil {
		return nil, err
	}
	sources, err := c.sources(processed, version, options)
	if err != nil {
		return nil, err
	}
	plan, err := targeting.NewPlan(suite, sources, c.Header.Tests, func(path string) (string, bool, error) {
		return canonical.Path(c.absolute(path))
	})
	if err != nil {
		return nil, err
	}
	if c.CodeCoverage.Targeting.Unlisted == codecoverage.RefuseUnlistedCode {
		executed := make([]codecoverage.Data, len(processed))
		for index, each := range processed {
			executed[index] = each.Data
		}
		plan = plan.RefuseUnlisted(executed, sources, options.Release)
	}
	for _, notice := range plan.Notices() {
		c.warn(notice.String())
	}
	attributed := make([]codecoverage.Processed, len(processed))
	for index, each := range processed {
		each.Data = each.Data.Within(plan.Scope)
		attributed[index] = each
	}
	return attributed, nil
}
