package main

import (
	"bufio"
	"io"
	"os"

	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	mergeName        = "merge"
	mergeAbout       = "Merge opcov reports of parallel runs into one report"
	argInputs        = "inputs"
	argOutput        = "output"
	inputValue       = "INPUT"
	inputsHelp       = "Reports to merge"
	outputLong       = "output"
	outputShort      = 'o'
	outputValue      = "OUT"
	mergedOutputHelp = "Merged report to write"
)

func outputArg(help string) cli.Arg {
	return cli.Arg{ID: argOutput, Long: outputLong, Short: outputShort, ValueName: outputValue, Help: help, Required: true}
}

func mergeCommand() subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  mergeName,
			About: mergeAbout,
			Args: []cli.Arg{
				{ID: argInputs, ValueName: inputValue, Help: inputsHelp, Positional: true, Multiple: true, Required: true},
				outputArg(mergedOutputHelp),
			},
		},
		run: merge,
	}
}

func merge(matches *cli.Matches, _ streams) (failure.Verdict, *failure.Failure) {
	inputs := matches.Values(argInputs)
	return failure.Clean, writeAtomically(matches.Value(argOutput), func(out *bufio.Writer) error {
		var files []*os.File
		defer func() {
			for _, file := range files {
				_ = file.Close()
			}
		}()
		err := report.MergeStreams(inputs, func(path string) (io.Reader, error) {
			file, err := os.Open(path) //nolint:gosec
			if err != nil {
				return nil, &oserror.Error{Err: err}
			}
			files = append(files, file)
			return bufio.NewReader(file), nil
		}, out)
		if err != nil {
			return failure.Merge(err.(report.StreamMergeError), inputs) //nolint:errorlint
		}
		return nil
	})
}
