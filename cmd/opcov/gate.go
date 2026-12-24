package main

import (
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/canonical"
	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/gate"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/live"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/serve"
	"github.com/stubbedev/opcov/internal/stream"
)

const (
	gateName         = "gate"
	gateAbout        = "Check the changed functions of a change set against a report"
	argFiles         = "files"
	argBase          = "base"
	entryValue       = "ENTRY"
	changesGroup     = "changes"
	gateReportHelp   = "opcov report to check"
	gateDiffHelp     = "Unified diff of the change (`git diff -U0`), or `-` for standard input"
	filesHelp        = "Changed files as `path[:start-end,...]`, or `@listfile` with one entry per line (`@-` reads standard input)"
	baseHelp         = "Directory that changed paths are relative to [default: the current directory]"
	reportFormatHelp = "Output format"
	listPrefix       = "@"
	argumentName     = "argument"
	errListUTF8      = "file list %s is not UTF-8"
	errNoBase        = "cannot type the changed outcomes: the base %s does not exist"
	errUntyped       = "cannot type the changed outcomes in %s: %v"
	rootSeparator    = "/"
	argPaths         = "paths"
	percentValue     = "PERCENT"
	gatePathsHelp    = "Also require this share (1 to 100) of the feasible paths of every changed function, from a run with opcov.path_coverage=1"
	argPathLimit     = "path-limit"
	pathLimitHelp    = "Do not hold a function with more feasible paths than this to --paths; it is still named with its path count"
	errPathLimit     = "--%s takes a number of paths from 1, not %d"
	errPercent       = "--%s takes a percentage from 1 to 100, not %d"
)

var reportFormats = []string{formatText, formatJSON}

func gateCommand(version string) subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  gateName,
			About: gateAbout,
			Args: []cli.Arg{
				{ID: argReport, Long: argReport, ValueName: reportValue, Help: gateReportHelp, Required: true},
				{ID: argDiff, Long: argDiff, ValueName: diffValue, Help: gateDiffHelp},
				{ID: argFiles, Long: argFiles, ValueName: entryValue, Help: filesHelp, Variadic: true, Accepts: cli.AnyText},
				stripArg(),
				{ID: argBase, Long: argBase, ValueName: rootValue, Help: baseHelp},
				{ID: argPaths, Long: argPaths, ValueName: percentValue, Help: gatePathsHelp, Accepts: cli.Uint64},
				{ID: argPathLimit, Long: argPathLimit, ValueName: numberName, Help: pathLimitHelp, Accepts: cli.Uint64, Requires: argPaths},
				reportFormatArg(),
			},
			Groups: []cli.ExactlyOne{{ID: changesGroup, Args: []string{argDiff, argFiles}}},
		},
		run: func(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
			return gateRun(matches, s, version)
		},
	}
}

func reportFormatArg() cli.Arg {
	return cli.Arg{ID: argFormat, Long: formatLong, ValueName: formatValue, Help: reportFormatHelp, Default: formatText, Values: reportFormats}
}

func readList(entry string, in io.Reader) ([]changes.File, *failure.Failure) {
	listed, isList := strings.CutPrefix(entry, listPrefix)
	if !isList {
		return parsedList(changes.ParseList(argumentName, entry))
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
	if matches.Has(argDiff) {
		patch, failed := readPatch(matches, in)
		if failed != nil {
			return nil, failed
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
		return "", failure.IO(canonical.Verb, currentDir, err)
	}
	return base, nil
}

type projectProver struct {
	paths   report.PathBase
	base    string
	version string
	store   live.Store
}

func (p projectProver) root() (string, error) {
	if root, relative := p.paths.Root(); relative {
		return root.DiskPath(), nil
	}
	resolved, found, err := canonical.Path(p.base)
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
	x, err := p.store.Build(project, live.Autoloaded)
	if err != nil {
		return nil, fmt.Errorf(errUntyped, root, err)
	}
	defer func() { err = errors.Join(err, x.Close()) }()
	return outcomes.New(x, consumers.Runtime(x)).Typed(files)
}

func pathRule(matches *cli.Matches) (*gate.PathRule, *failure.Failure) {
	if !matches.Has(argPaths) {
		return nil, nil
	}
	percent := matches.Number(argPaths)
	if percent < 1 || percent > gate.FullPercent {
		return nil, failure.NewFailed(fmt.Sprintf(errPercent, argPaths, percent))
	}
	rule := &gate.PathRule{Threshold: uint8(percent)}
	if matches.Has(argPathLimit) {
		limit := matches.Number(argPathLimit)
		if limit < 1 {
			return nil, failure.NewFailed(fmt.Sprintf(errPathLimit, argPathLimit, limit))
		}
		rule.Limit = new(big.Int).SetUint64(limit)
	}
	return rule, nil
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
	rule, failed := pathRule(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	identity, failed := buildIdentity(version)
	if failed != nil {
		return failure.Clean, failed
	}
	input := gate.Input{Report: matches.Value(argReport), Header: header, Changes: changed, Base: base, Paths: rule}
	prover := projectProver{paths: header.Paths, base: base, version: version, store: live.Store{Identity: identity, Notices: s.err}}
	result, failed := gate.Evaluate(input, prover)
	if failed != nil {
		return failure.Clean, failed
	}
	render := gate.RenderText
	if matches.Value(argFormat) == formatJSON {
		render = gate.RenderJSON
	}
	if err := render(s.out, &result); err != nil {
		return failure.Clean, failure.IO(writeVerb, standardOutput, err)
	}
	return result.Verdict(), nil
}
