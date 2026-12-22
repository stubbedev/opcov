package main

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/failure"
)

const (
	binaryName   = "opcov"
	about        = "Command-line tool to merge, convert and check opcov reports"
	exitClean    = 0
	lineEnd      = "\n"
	errNoVersion = "opcov: built without a version; build it with -ldflags \"-X main.version=<version>\""
)

var version string

type streams struct {
	in  io.Reader
	out io.Writer
	err io.Writer
}

type subcommand struct {
	spec cli.Command
	run  func(*cli.Matches, streams) (failure.Verdict, *failure.Failure)
}

func subcommands(version string) []subcommand {
	return []subcommand{
		mergeCommand(), convertCommand(version), gateCommand(version), impactCommand(), stitchCommand(),
		consumersCommand(version), graphCommand(version), serveCommand(version), checkCommand(version), doctorCommand(version),
	}
}

func emit(out io.Writer, text string) error {
	_, err := io.WriteString(out, text+lineEnd)
	return err
}

func conclude(code int, written error) int {
	if written != nil {
		return failure.Failed.ExitCode()
	}
	return code
}

func run(args []string, version string, s streams) int {
	commands := subcommands(version)
	root := cli.Command{Name: binaryName, About: about, Version: version}
	for _, command := range commands {
		root.Subcommands = append(root.Subcommands, command.spec)
	}
	matches, exit := cli.Parse(&root, args)
	if exit != nil {
		if exit.Stream == cli.Stdout {
			return conclude(exitClean, emit(s.out, exit.Text))
		}
		return conclude(failure.Failed.ExitCode(), emit(s.err, exit.Text))
	}
	index := slices.IndexFunc(commands, func(command subcommand) bool { return command.spec.Name == matches.Subcommand })
	verdict, failed := commands[index].run(matches.Sub, s)
	if failed != nil {
		return conclude(failed.Severity.ExitCode(), emit(s.err, failed.Message))
	}
	return verdict.ExitCode()
}

func main() {
	if len(version) == 0 {
		fmt.Fprintln(os.Stderr, errNoVersion)
		os.Exit(failure.Failed.ExitCode())
	}
	os.Exit(run(os.Args[1:], version, streams{in: os.Stdin, out: os.Stdout, err: os.Stderr}))
}
