package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/graph"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/live"
	"github.com/stubbedev/opcov/internal/routes"
)

const (
	graphName       = "graph"
	graphAbout      = "Describe a PHP change as a graph of its changed members and their consumers on both sides of the diff, as JSON for review tools"
	graphRootHelp   = "Project root, the directory holding composer.json and vendor/, checked out at the head of the change [default: the current directory]"
	graphDiffHelp   = "Unified diff from the base to the working tree, relative to the root (`git diff $(git merge-base origin/main HEAD)`), or `-` for standard input"
	graphDepthHelp  = "Call-graph levels of consumers to follow on each side (see opcov consumers --depth) [default: 2]"
	graphTestsHelp  = "Also index the autoload-dev sources, so the tests that use changed code are nodes"
	graphBaseHelp   = "Git revision the change merges into, instead of --diff: the change is git's diff from the merge base to --head"
	graphHeadHelp   = "Git revision to describe instead of the working tree, read from git without a checkout [default: the working tree]"
	graphRoutesHelp = "Laravel's route table at the head, as `php artisan route:list --json -vv` writes it: each route is listed on the methods it runs (its action, its controller's constructor and its middleware), and a route whose method is gone is a risk"
	graphReportHelp = "Baseline opcov report of the base: each member at the base gets its line and branch coverage and the tests that reached it, and untested ones are a risk"
	graphFormatHelp = "Output format: json, the whole graph for review tools, or markdown, a summary of its risks, changed members, entry points and namespaces for a pull request comment [default: json]"
	graphLinkHelp   = "Link each member in the markdown to its lines: {commit}, {path}, {first} and {last} are filled in, e.g. https://github.com/OWNER/REPO/blob/{commit}/{path}#L{first}-L{last}"
	graphDepth      = 2
	formatMarkdown  = "markdown"
	argLinkTemplate = "link-template"
	urlValue        = "URL"
	argHead         = "head"
	revisionValue   = "REVISION"
)

func graphCommand(version string) subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  graphName,
			About: graphAbout,
			Args: []cli.Arg{
				{ID: argRoot, Long: argRoot, ValueName: rootValue, Help: graphRootHelp},
				{ID: argDiff, Long: argDiff, ValueName: diffValue, Help: graphDiffHelp, RequiredUnless: argBase, ConflictsWith: argBase},
				{ID: argBase, Long: argBase, ValueName: revisionValue, Help: graphBaseHelp},
				{ID: argHead, Long: argHead, ValueName: revisionValue, Help: graphHeadHelp, Requires: argBase},
				{ID: argStrip, Long: argStrip, ValueName: numberName, Help: stripHelp},
				{ID: argPath, Long: argPath, ValueName: pathValue, Help: pathHelp, Multiple: true},
				{ID: argDepth, Long: argDepth, ValueName: numberName, Help: graphDepthHelp},
				{ID: argRoutes, Long: argRoutes, ValueName: jsonValue, Help: graphRoutesHelp},
				{ID: argTests, Long: argTests, Help: graphTestsHelp},
				{ID: argReport, Long: argReport, ValueName: reportValue, Help: graphReportHelp},
				{ID: argFormat, Long: formatLong, ValueName: formatValue, Help: graphFormatHelp, Values: graphFormats},
				{ID: argLinkTemplate, Long: argLinkTemplate, ValueName: urlValue, Help: graphLinkHelp, Requires: argBase},
			},
		},
		run: func(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
			return graphReport(matches, s, version)
		},
	}
}

var graphFormats = []string{formatJSON, formatMarkdown}

type graphRequest struct {
	root    string
	patch   changes.Patch
	within  []string
	depth   uint32
	sources live.Sources
	report  string
	routes  *routes.Routes
	head    map[string]index.Overlaid
	format  string
	links   *graph.Links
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
	listed, failed := routesOf(matches)
	if failed != nil {
		return graphRequest{}, failed
	}
	request := graphRequest{
		root: root, within: matches.Values(argPath), depth: depth, sources: sourcesOf(matches), routes: listed, head: map[string]index.Overlaid{},
		format: formatJSON,
	}
	if matches.Has(argFormat) {
		request.format = matches.Value(argFormat)
	}
	if !matches.Has(argBase) {
		request.patch, failed = readPatch(matches, s.in)
		if failed != nil {
			return graphRequest{}, failed
		}
	} else {
		var head *string
		if matches.Has(argHead) {
			named := matches.Value(argHead)
			head = &named
		}
		read, failed := readRevisions(root, matches.Value(argBase), head)
		if failed != nil {
			return graphRequest{}, failed
		}
		patch, err := changes.Parse(read.source, read.diff, defaultStrip)
		if err != nil {
			return graphRequest{}, failure.NewFailed(err.Error())
		}
		request.patch, request.head = patch, read.head
		if matches.Has(argLinkTemplate) {
			request.links = &graph.Links{Template: matches.Value(argLinkTemplate), Base: read.baseCommit, Head: read.headCommit}
		}
	}
	if matches.Has(argReport) {
		request.report = matches.Value(argReport)
	}
	return request, nil
}

func graphReport(matches *cli.Matches, s streams, version string) (failure.Verdict, *failure.Failure) {
	request, failed := graphRequestOf(matches, s)
	if failed != nil {
		return failure.Clean, failed
	}
	identity, failed := buildIdentity(version)
	if failed != nil {
		return failure.Clean, failed
	}
	walked, err := walkGraph(request, live.Store{Identity: identity, Notices: s.err})
	if err != nil {
		return failure.Clean, failure.Of(err)
	}
	if err := renderGraph(s.out, walked, request); err != nil {
		return failure.Clean, failure.IO(writeVerb, standardOutput, err)
	}
	return failure.Clean, nil
}

func renderGraph(w io.Writer, walked graph.Graph, request graphRequest) error {
	if request.format == formatMarkdown {
		return walked.RenderMarkdown(w, request.links)
	}
	out := bufio.NewWriter(w)
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	return errors.Join(encoder.Encode(walked), out.Flush())
}

func openRevision(p *index.Project, build func(*index.Project) (*index.Index, error), changed []changes.File) (graph.Revision, error) {
	x, err := build(p)
	if err != nil {
		return graph.Revision{}, err
	}
	return graph.Revision{Index: x, Searcher: consumers.New(x, consumers.Runtime(x)), Changes: changed}, nil
}

func walkGraph(request graphRequest, store live.Store) (graph.Graph, error) {
	p, err := index.Open(request.root)
	if err != nil {
		return graph.Graph{}, err
	}
	p = request.sources.Scoped(p)
	buildHead := func(p *index.Project) (*index.Index, error) { return store.Build(p, request.sources) }
	if len(request.head) > 0 {
		buildHead = index.Build
		p = p.Overlaid(request.head)
	}
	overlay, err := graph.BaseOverlay(request.patch, request.head, func(path string) ([]byte, error) {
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
		base, err := openRevision(p.Overlaid(overlay), index.Build, graph.BaseChanges(request.patch))
		baseOpened <- opened{revision: base, err: err}
	}()
	head, headErr := openRevision(p, buildHead, graph.HeadChanges(request.patch))
	base := <-baseOpened
	switch {
	case headErr != nil && base.err == nil:
		return graph.Graph{}, errors.Join(headErr, base.revision.Index.Close())
	case headErr == nil && base.err != nil:
		return graph.Graph{}, errors.Join(base.err, head.Index.Close())
	case headErr != nil:
		return graph.Graph{}, errors.Join(headErr, base.err)
	}
	var listed routes.Table
	if request.routes != nil {
		if err := head.Searcher.Route(*request.routes); err != nil {
			return graph.Graph{}, errors.Join(err, base.revision.Index.Close(), head.Index.Close())
		}
		listed = head.Searcher.Routes()
	}
	walked, err := graph.Walk(base.revision, head, listed, request.within, request.depth)
	if err := errors.Join(err, base.revision.Index.Close(), head.Index.Close()); err != nil || request.report == "" {
		return walked, err
	}
	covered, failed := graph.Measure(request.report, p.Root(), overlay, &walked)
	if failed != nil {
		return graph.Graph{}, failed
	}
	walked.Cover(covered)
	return walked, nil
}
