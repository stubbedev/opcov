package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/gate"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/serve"
	"github.com/stubbedev/opcov/internal/stream"
)

const (
	gateName       = "gate"
	gateAbout      = "Check the changed functions of a change set against a report"
	argFiles       = "files"
	argBase        = "base"
	entryValue     = "ENTRY"
	gateReportHelp = "opcov report to check"
	gateDiffHelp   = "Unified diff of the change (`git diff -U0`), or `-` for standard input"
	filesHelp      = "Changed files as `path[:start-end,...]`, or `@listfile` with one entry per line (`@-` reads standard input)"
	gateStripHelp  = "Leading path components to strip from diff paths (1 removes git's `a/` and `b/`) [default: 1]"
	baseHelp       = "Directory that changed paths are relative to [default: the current directory]"
	gateFormatHelp = "Output format [default: text]"
	listPrefix     = "@"
	errOneChange   = "exactly one of --%s and --%s is required"
	errListUTF8    = "file list %s is not UTF-8"
	errNoBase      = "cannot type the changed outcomes: the base %s does not exist"
	errUntyped     = "cannot type the changed outcomes in %s: %v"
	rootSeparator  = "/"
)

var gateFormats = []string{formatText, formatJSON}

func gateCommand(version string) subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  gateName,
			About: gateAbout,
			Args: []cli.Arg{
				{ID: argReport, Long: argReport, ValueName: reportValue, Help: gateReportHelp, Required: true},
				{ID: argDiff, Long: argDiff, ValueName: diffValue, Help: gateDiffHelp},
				{ID: argFiles, Long: argFiles, ValueName: entryValue, Help: filesHelp, Variadic: true},
				{ID: argStrip, Long: argStrip, ValueName: numberName, Help: gateStripHelp},
				{ID: argBase, Long: argBase, ValueName: rootValue, Help: baseHelp},
				{ID: argFormat, Long: formatLong, ValueName: formatValue, Help: gateFormatHelp, Values: gateFormats},
			},
		},
		run: func(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
			return gateRun(matches, s, version)
		},
	}
}

func readList(entry string, in io.Reader) ([]changes.File, *failure.Failure) {
	listed, isList := strings.CutPrefix(entry, listPrefix)
	if !isList {
		return parsedList(changes.ParseList(argFiles, entry))
	}
	data, failed := readInput(listed, in)
	if failed != nil {
		return nil, failed
	}
	if !utf8.Valid(data) {
		return nil, failure.NewFailed(fmt.Sprintf(errListUTF8, describeInput(listed)))
	}
	return parsedList(changes.ParseList(describeInput(listed), string(data)))
}

func parsedList(files []changes.File, err error) ([]changes.File, *failure.Failure) {
	if err != nil {
		return nil, failure.NewFailed(err.Error())
	}
	return files, nil
}

func readChanges(matches *cli.Matches, in io.Reader) ([]changes.File, *failure.Failure) {
	if matches.Has(argDiff) == matches.Has(argFiles) {
		return nil, failure.NewFailed(fmt.Sprintf(errOneChange, argDiff, argFiles))
	}
	if matches.Has(argDiff) {
		strip, failed := unsigned(matches, argStrip, defaultStrip)
		if failed != nil {
			return nil, failed
		}
		path := matches.Value(argDiff)
		data, failed := readInput(path, in)
		if failed != nil {
			return nil, failed
		}
		patch, err := changes.Parse(describeInput(path), data, int(strip))
		if err != nil {
			return nil, failure.NewFailed(err.Error())
		}
		return changes.OfPatch(patch), nil
	}
	var all []changes.File
	for _, entry := range matches.Values(argFiles) {
		files, failed := readList(entry, in)
		if failed != nil {
			return nil, failed
		}
		all = append(all, files...)
	}
	return changes.Union(all), nil
}

func gateBase(matches *cli.Matches) (string, *failure.Failure) {
	if matches.Has(argBase) {
		return matches.Value(argBase), nil
	}
	base, err := os.Getwd()
	if err != nil {
		return "", failure.IO(resolveVerb, currentDir, err)
	}
	return base, nil
}

type projectProver struct {
	paths   report.PathBase
	base    string
	version string
}

func (p projectProver) root() (string, error) {
	if root, relative := p.paths.Root(); relative {
		return root.DiskPath(), nil
	}
	resolved, found, err := gate.Canonical(p.base)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf(errNoBase, p.base)
	}
	return resolved, nil
}

func (p projectProver) Prove(wanted []gate.Wanted) (map[report.SourcePath]outcomes.Outcomes, error) {
	root, err := p.root()
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSuffix(root, rootSeparator) + rootSeparator
	files := map[string]outcomes.Sites{}
	named := map[string]report.SourcePath{}
	for _, file := range wanted {
		if relative, inside := strings.CutPrefix(p.paths.DiskPath(file.Path), prefix); inside {
			files[relative] = file.Sites
			named[relative] = file.Path
		}
	}
	proven := map[report.SourcePath]outcomes.Outcomes{}
	if len(files) == 0 {
		return proven, nil
	}
	typed, err := p.typed(root, files)
	if err != nil {
		return nil, err
	}
	for relative, answered := range typed {
		proven[named[relative]] = answered
	}
	return proven, nil
}

func (p projectProver) typed(root string, files map[string]outcomes.Sites) (typed map[string]outcomes.Outcomes, err error) {
	typed, served, err := serve.Outcomes(root, p.version, files)
	if err != nil || served {
		return typed, err
	}
	project, err := index.Open(root)
	if errors.Is(err, index.ErrNotComposer) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(errUntyped, root, err)
	}
	x, err := index.Build(project)
	if err != nil {
		return nil, fmt.Errorf(errUntyped, root, err)
	}
	defer func() { err = errors.Join(err, x.Close()) }()
	plugins, err := consumers.Runtime(x)
	if err != nil {
		return nil, fmt.Errorf(errUntyped, root, err)
	}
	return outcomes.New(x, plugins).Typed(files)
}

func gateRun(matches *cli.Matches, s streams, version string) (failure.Verdict, *failure.Failure) {
	header, failed := stream.Header(matches.Value(argReport))
	if failed != nil {
		return failure.Clean, failed
	}
	changed, failed := readChanges(matches, s.in)
	if failed != nil {
		return failure.Clean, failed
	}
	base, failed := gateBase(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	input := gate.Input{Report: matches.Value(argReport), Header: header, Changes: changed, Base: base}
	result, failed := gate.Evaluate(input, projectProver{paths: header.Paths, base: base, version: version})
	if failed != nil {
		return failure.Clean, failed
	}
	render := gate.RenderText
	if matches.Has(argFormat) && matches.Value(argFormat) == formatJSON {
		render = gate.RenderJSON
	}
	if err := render(s.out, &result); err != nil {
		return failure.Clean, failure.IO(writeVerb, standardOutput, err)
	}
	return result.Verdict(), nil
}
