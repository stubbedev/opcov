package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/graph"
	"github.com/stubbedev/opcov/internal/index"
)

const (
	graphName      = "graph"
	graphAbout     = "Describe a PHP change as a graph of its changed members and their consumers on both sides of the diff, as JSON for review tools"
	graphRootHelp  = "Project root, the directory holding composer.json and vendor/, checked out at the head of the change [default: the current directory]"
	graphDiffHelp  = "Unified diff from the base to the working tree, relative to the root (`git diff $(git merge-base origin/main HEAD)`), or `-` for standard input"
	graphDepthHelp = "Call-graph levels of consumers to follow on each side (see opcov consumers --depth) [default: 2]"
	graphTestsHelp = "Also index the autoload-dev sources, so the tests that use changed code are nodes"
	graphDepth     = 2
)

func graphCommand() subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  graphName,
			About: graphAbout,
			Args: []cli.Arg{
				{ID: argRoot, Long: argRoot, ValueName: rootValue, Help: graphRootHelp},
				{ID: argDiff, Long: argDiff, ValueName: diffValue, Help: graphDiffHelp, Required: true},
				{ID: argStrip, Long: argStrip, ValueName: numberName, Help: stripHelp},
				{ID: argPath, Long: argPath, ValueName: pathValue, Help: pathHelp, Multiple: true},
				{ID: argDepth, Long: argDepth, ValueName: numberName, Help: graphDepthHelp},
				{ID: argTests, Long: argTests, Help: graphTestsHelp},
			},
		},
		run: graphReport,
	}
}

type graphRequest struct {
	root   string
	patch  changes.Patch
	within []string
	depth  uint32
	tests  bool
}

func graphRequestOf(matches *cli.Matches, s streams) (graphRequest, *failure.Failure) {
	root, failed := projectRoot(matches)
	if failed != nil {
		return graphRequest{}, failed
	}
	depth, failed := unsigned(matches, argDepth, graphDepth)
	if failed != nil {
		return graphRequest{}, failed
	}
	patch, failed := readPatch(matches, s.in)
	if failed != nil {
		return graphRequest{}, failed
	}
	return graphRequest{root: root, patch: patch, within: matches.Values(argPath), depth: depth, tests: matches.Has(argTests)}, nil
}

func graphReport(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
	request, failed := graphRequestOf(matches, s)
	if failed != nil {
		return failure.Clean, failed
	}
	walked, err := walkGraph(request)
	if err != nil {
		return failure.Clean, failure.NewFailed(err.Error())
	}
	out := bufio.NewWriter(s.out)
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	if err := errors.Join(encoder.Encode(walked), out.Flush()); err != nil {
		return failure.Clean, failure.IO(writeVerb, standardOutput, err)
	}
	return failure.Clean, nil
}

func openRevision(p *index.Project, changed []changes.File) (graph.Revision, error) {
	x, err := index.Build(p)
	if err != nil {
		return graph.Revision{}, err
	}
	plugins, err := consumers.Runtime(x)
	if err != nil {
		return graph.Revision{}, errors.Join(err, x.Close())
	}
	return graph.Revision{Index: x, Searcher: consumers.New(x, plugins), Changes: changed}, nil
}

func walkGraph(request graphRequest) (graph.Graph, error) {
	p, err := index.Open(request.root)
	if err != nil {
		return graph.Graph{}, err
	}
	if request.tests {
		p = p.WithDevelopment()
	}
	overlay, err := graph.BaseOverlay(request.patch, func(path string) ([]byte, error) {
		disk := filepath.Join(p.Root(), path)
		contents, err := os.ReadFile(disk) //nolint:gosec
		if err != nil {
			return nil, failure.IO(readAction, disk, err)
		}
		return contents, nil
	})
	if err != nil {
		return graph.Graph{}, err
	}
	type opened struct {
		revision graph.Revision
		err      error
	}
	baseOpened := make(chan opened, 1)
	go func() {
		base, err := openRevision(p.Overlaid(overlay), graph.BaseChanges(request.patch))
		baseOpened <- opened{revision: base, err: err}
	}()
	head, headErr := openRevision(p, graph.HeadChanges(request.patch))
	base := <-baseOpened
	switch {
	case headErr != nil && base.err == nil:
		return graph.Graph{}, errors.Join(headErr, base.revision.Index.Close())
	case headErr == nil && base.err != nil:
		return graph.Graph{}, errors.Join(base.err, head.Index.Close())
	case headErr != nil:
		return graph.Graph{}, errors.Join(headErr, base.err)
	}
	walked, err := graph.Walk(base.revision, head, request.within, request.depth)
	return walked, errors.Join(err, base.revision.Index.Close(), head.Index.Close())
}
