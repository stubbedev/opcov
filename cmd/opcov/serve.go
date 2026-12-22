package main

import (
	"fmt"
	"math"
	"time"

	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/serve"
)

const (
	serveName       = serve.CommandName
	serveAbout      = "Keep the PHP index of a project warm and up to date, so opcov consumers answers in milliseconds"
	argStop         = "stop"
	argIdleTimeout  = serve.IdleTimeoutFlag
	secondsValue    = "SECONDS"
	maxIdleSeconds  = math.MaxInt64 / uint64(time.Second)
	stopHelp        = "Stop the opcov serve running for the project"
	idleHelp        = "Stop after this many seconds without a query [default: run until stopped]"
	serveRoutesHelp = "Laravel's route table, as `php artisan route:list --json -vv` writes it: the served index reads routes from it instead of from the route scripts (a query that passes another one replaces it)"
	stoppedText     = "opcov serve stopped\n"
	notRunningText  = "opcov serve is not running\n"
)

func serveCommand(version string) subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  serveName,
			About: serveAbout,
			Args: []cli.Arg{
				{ID: argRoot, Long: argRoot, ValueName: rootValue, Help: rootHelp},
				{ID: argStop, Long: argStop, Help: stopHelp},
				{ID: argIdleTimeout, Long: argIdleTimeout, ValueName: secondsValue, Help: idleHelp, ConflictsWith: argStop, Accepts: cli.Uint64},
				{ID: argRoutes, Long: argRoutes, ValueName: jsonValue, Help: serveRoutesHelp, ConflictsWith: argStop},
			},
		},
		run: func(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
			return serveRun(matches, s, version)
		},
	}
}

func serveRun(matches *cli.Matches, s streams, version string) (failure.Verdict, *failure.Failure) {
	root, failed := projectRoot(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	if matches.Has(argStop) {
		stopped, err := serve.Stop(root, version)
		if err != nil {
			return failure.Clean, failure.NewFailed(err.Error())
		}
		text := notRunningText
		if stopped {
			text = stoppedText
		}
		if _, err := fmt.Fprint(s.out, text); err != nil {
			return failure.Clean, failure.IO(writeVerb, standardOutput, err)
		}
		return failure.Clean, nil
	}
	identity, failed := buildIdentity(version)
	if failed != nil {
		return failure.Clean, failed
	}
	listed, failed := routesOf(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	options := serve.Options{Root: root, Version: version, Identity: identity, Log: s.err, Routes: listed}
	if matches.Has(argIdleTimeout) {
		options.Idle = time.Duration(min(matches.Number(argIdleTimeout), maxIdleSeconds)) * time.Second
	}
	if err := serve.Serve(options); err != nil {
		return failure.Clean, failure.NewFailed(err.Error())
	}
	return failure.Clean, nil
}
