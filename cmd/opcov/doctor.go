package main

import (
	"github.com/stubbedev/opcov/internal/checkup"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/diagnosis"
	"github.com/stubbedev/opcov/internal/failure"
)

const (
	doctorName       = "doctor"
	doctorAbout      = "Check that PHP can collect coverage with opcov, or with --report diagnose a report"
	argPHP           = "php"
	binaryValue      = "BINARY"
	defaultPHP       = "php"
	doctorReportHelp = "opcov report to diagnose: list outcomes that match no source construct"
	phpHelp          = "PHP binary whose INI files and extensions to check [default: php]"
)

func doctorCommand(version string) subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  doctorName,
			About: doctorAbout,
			Args: []cli.Arg{
				{ID: argReport, Long: argReport, ValueName: reportValue, Help: doctorReportHelp},
				{ID: argPHP, Long: argPHP, ValueName: binaryValue, Help: phpHelp, ConflictsWith: argReport},
				reportFormatArg(),
			},
		},
		run: func(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
			if matches.Has(argReport) {
				return diagnoseReport(matches, s)
			}
			return checkPHP(matches, s, version)
		},
	}
}

func diagnoseReport(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
	found, failed := diagnosis.Of(matches.Value(argReport))
	if failed != nil {
		return failure.Clean, failed
	}
	render := diagnosis.RenderText
	if matches.Value(argFormat) == formatJSON {
		render = diagnosis.RenderJSON
	}
	return written(found.Verdict(), render(s.out, &found), standardOutput)
}

func checkPHP(matches *cli.Matches, s streams, version string) (failure.Verdict, *failure.Failure) {
	php := defaultPHP
	if matches.Has(argPHP) {
		php = matches.Value(argPHP)
	}
	found, failed := checkup.Run(php, version)
	if failed != nil {
		return failure.Clean, failed
	}
	render := checkup.RenderText
	if matches.Value(argFormat) == formatJSON {
		render = checkup.RenderJSON
	}
	return written(found.Verdict(), render(s.out, &found), standardOutput)
}
