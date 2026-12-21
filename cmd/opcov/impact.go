package main

import (
	"fmt"
	"io"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/impact"
	"github.com/stubbedev/opcov/internal/stream"
)

const (
	impactName       = "impact"
	impactAbout      = "Choose the tests a change can affect from a baseline report, and show the baseline coverage of the changed functions"
	argIgnore        = "ignore"
	argWholeFiles    = "whole-files"
	impactReportHelp = "Baseline report: a run of the commit the diff starts from"
	impactDiffHelp   = "Unified diff from the baseline's commit to the working tree (`git diff -U0 <commit>`), or `-` for standard input"
	ignoreHelp       = "File or directory, relative to the base, whose changes cannot affect a test (repeatable)"
	wholeFilesHelp   = "Also select every test that ran a changed file, as `opcov stitch` needs"
	impactFormatHelp = "Output format: text, json, or a PHPUnit/Pest --filter expression [default: text]"
	formatFilter     = "filter"
	errUnnamedFilter = "impact: run every test, a --filter cannot select %d selected test(s) that are not Class::method, such as %s"
	standardError    = "standard error"
)

var impactFormats = []string{formatText, formatJSON, formatFilter}

func impactCommand() subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  impactName,
			About: impactAbout,
			Args: []cli.Arg{
				{ID: argReport, Long: argReport, ValueName: reportValue, Help: impactReportHelp, Required: true},
				{ID: argDiff, Long: argDiff, ValueName: diffValue, Help: impactDiffHelp, Required: true},
				{ID: argStrip, Long: argStrip, ValueName: numberName, Help: gateStripHelp},
				{ID: argBase, Long: argBase, ValueName: rootValue, Help: baseHelp},
				{ID: argIgnore, Long: argIgnore, ValueName: pathValue, Help: ignoreHelp, Multiple: true},
				{ID: argWholeFiles, Long: argWholeFiles, Help: wholeFilesHelp},
				{ID: argFormat, Long: formatLong, ValueName: formatValue, Help: impactFormatHelp, Values: impactFormats},
			},
		},
		run: impactRun,
	}
}

func readPatch(matches *cli.Matches, in io.Reader) (changes.Patch, *failure.Failure) {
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
	return patch, nil
}

func impactRun(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
	header, failed := stream.Header(matches.Value(argReport))
	if failed != nil {
		return failure.Clean, failed
	}
	patch, failed := readPatch(matches, s.in)
	if failed != nil {
		return failure.Clean, failed
	}
	base, failed := gateBase(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	scope := impact.Functions
	if matches.Has(argWholeFiles) {
		scope = impact.Files
	}
	input := impact.Input{Report: matches.Value(argReport), Header: header, Patch: patch, Base: base, Ignore: matches.Values(argIgnore), Scope: scope}
	result, failed := impact.Evaluate(input)
	if failed != nil {
		return failure.Clean, failed
	}
	format := formatText
	if matches.Has(argFormat) {
		format = matches.Value(argFormat)
	}
	switch format {
	case formatFilter:
		return emitFilter(&result, s)
	case formatJSON:
		return written(result.Verdict(), impact.RenderJSON(s.out, &result), standardOutput)
	}
	return written(result.Verdict(), impact.RenderText(s.out, &result), standardOutput)
}

func written(verdict failure.Verdict, err error, stream string) (failure.Verdict, *failure.Failure) {
	if err != nil {
		return failure.Clean, failure.IO(writeVerb, stream, err)
	}
	return verdict, nil
}

func emitFilter(result *impact.Result, s streams) (failure.Verdict, *failure.Failure) {
	if result.Verdict() == failure.Findings {
		return written(failure.Findings, impact.RenderText(s.err, result), standardError)
	}
	switch filter := result.Filter().(type) {
	case impact.Expression:
		return written(failure.Clean, emit(s.out, filter.Text), standardOutput)
	case impact.Unnamed:
		return written(failure.Findings, emit(s.err, fmt.Sprintf(errUnnamedFilter, len(filter.Names), filter.Names[0])), standardError)
	}
	return failure.Clean, nil
}
