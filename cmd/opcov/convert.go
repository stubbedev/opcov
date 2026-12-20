package main

import (
	"bufio"

	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/convert"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/stream"
)

const (
	convertName  = "convert"
	convertAbout = "Convert an opcov report to Clover, Cobertura, lcov or HTML"
	argReport    = "report"
	argFormat    = "format"
	reportValue  = "REPORT"
	reportHelp   = "opcov report to convert"
	formatLong   = "format"
	formatValue  = "FORMAT"
	formatHelp   = "Format to write"
	fileHelp     = "File to write"
)

func convertCommand(version string) subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  convertName,
			About: convertAbout,
			Args: []cli.Arg{
				{ID: argReport, ValueName: reportValue, Help: reportHelp, Positional: true, Required: true},
				{ID: argFormat, Long: formatLong, ValueName: formatValue, Help: formatHelp, Required: true, Values: convert.FormatNames()},
				outputArg(fileHelp),
			},
		},
		run: func(matches *cli.Matches) (failure.Verdict, *failure.Failure) {
			return failure.Clean, convertReport(matches, version)
		},
	}
}

func convertReport(matches *cli.Matches, version string) *failure.Failure {
	path := matches.Value(argReport)
	format, _ := convert.ParseFormat(matches.Value(argFormat))
	header, failed := stream.Header(path)
	if failed != nil {
		return failed
	}
	input := convert.Input{Report: path, Header: header, Format: format, Version: version}
	return writeAtomically(matches.Value(argOutput), func(out *bufio.Writer) error {
		if failed := convert.Convert(input, out); failed != nil {
			return failed
		}
		return nil
	})
}
