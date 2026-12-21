package main

import (
	"maps"
	"path/filepath"
	"slices"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/graph"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/live"
	"github.com/stubbedev/opcov/internal/serve"
)

const (
	graphName        = "graph"
	graphAbout       = "Describe a PHP change as a graph of its changed members and their consumers on both sides of the diff, as JSON for review tools"
	graphRootHelp    = "Project root, the directory holding composer.json and vendor/, checked out at the head of the change [default: the current directory]"
	graphDiffHelp    = "Unified diff from the base to the working tree, relative to the root (`git diff $(git merge-base origin/main HEAD)`), or `-` for standard input"
	graphDepthHelp   = "Call-graph levels of consumers to follow on each side (see opcov consumers --depth) [default: 2]"
	graphTestsHelp   = "Also index the autoload-dev sources, so the tests that use changed code are nodes"
	graphBaseHelp    = "Git revision the change merges into, instead of --diff: the change is git's diff from the merge base to --head"
	graphHeadHelp    = "Git revision to describe instead of the working tree, read from git without a checkout [default: the working tree]"
	graphRoutesHelp  = "Laravel's route table at the head, as `php artisan route:list --json -vv` writes it: each route is listed on the methods it runs (its action, its controller's constructor and its middleware), and a route whose method is gone is a risk"
	graphReportHelp  = "Baseline opcov report of the base: each member at the base gets its line and branch coverage and the tests that reached it, and untested ones are a risk"
	graphFormatHelp  = "Output format: json, the whole graph for review tools, or markdown, a summary of its risks, changed members, entry points and namespaces for a pull request comment [default: json]"
	graphLinkHelp    = "Link each member in the markdown to its lines: {commit}, {path}, {first} and {last} are filled in, e.g. https://github.com/OWNER/REPO/blob/{commit}/{path}#L{first}-L{last}"
	graphNoServeHelp = "Describe the change in this process even when opcov serve runs for the project"
	graphDepth       = 2
	formatMarkdown   = "markdown"
	argLinkTemplate  = "link-template"
	urlValue         = "URL"
	argHead          = "head"
	revisionValue    = "REVISION"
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
				{ID: argFormat, Long: formatLong, ValueName: formatValue, Help: graphFormatHelp, Values: slices.Sorted(maps.Keys(graphFormats))},
				{ID: argLinkTemplate, Long: argLinkTemplate, ValueName: urlValue, Help: graphLinkHelp, Requires: argBase},
				{ID: argNoServe, Long: argNoServe, Help: graphNoServeHelp},
			},
		},
		run: func(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
			return graphReport(matches, s, version)
		},
	}
}

var graphFormats = map[string]graph.Format{formatJSON: graph.JSON, formatMarkdown: graph.Markdown}

type graphRequest struct {
	root     string
	sources  live.Sources
	head     map[string]index.Overlaid
	inServer bool
	graph    live.GraphRequest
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
		root: root, sources: sourcesOf(matches), head: map[string]index.Overlaid{},
		graph: live.GraphRequest{Within: matches.Values(argPath), Depth: depth, Routes: listed, Format: graph.JSON},
	}
	request.inServer = !matches.Has(argNoServe) && request.sources == live.Autoloaded && !matches.Has(argHead)
	if matches.Has(argFormat) {
		request.graph.Format = graphFormats[matches.Value(argFormat)]
	}
	if matches.Has(argReport) {
		report, err := filepath.Abs(matches.Value(argReport))
		if err != nil {
			return graphRequest{}, failure.IO(resolveVerb, matches.Value(argReport), err)
		}
		request.graph.Report = report
	}
	if !matches.Has(argBase) {
		request.graph.Patch, failed = readPatch(matches, s.in)
		return request, failed
	}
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
	request.graph.Patch, request.head = patch, read.head
	if matches.Has(argLinkTemplate) {
		request.graph.Links = &graph.Links{Template: matches.Value(argLinkTemplate), Base: read.baseCommit, Head: read.headCommit}
	}
	return request, nil
}

func graphReport(matches *cli.Matches, s streams, version string) (failure.Verdict, *failure.Failure) {
	request, failed := graphRequestOf(matches, s)
	if failed != nil {
		return failure.Clean, failed
	}
	rendered, failed := describeGraph(request, s, version)
	if failed != nil {
		return failure.Clean, failed
	}
	if _, err := s.out.Write(rendered); err != nil {
		return failure.Clean, failure.IO(writeVerb, standardOutput, err)
	}
	return failure.Clean, nil
}

func describeGraph(request graphRequest, s streams, version string) ([]byte, *failure.Failure) {
	if request.inServer {
		rendered, served, err := serve.Graph(request.root, version, request.graph)
		if err != nil {
			return nil, failure.NewFailed(err.Error())
		}
		if served {
			return rendered, nil
		}
	}
	identity, failed := buildIdentity(version)
	if failed != nil {
		return nil, failed
	}
	rendered, err := live.Store{Identity: identity, Notices: s.err}.Describe(request.root, request.sources, request.head, request.graph)
	if err != nil {
		return nil, failure.Of(err)
	}
	return rendered, nil
}
