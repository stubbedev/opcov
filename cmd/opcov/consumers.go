package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/live"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/serve"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	consumersName  = "consumers"
	consumersAbout = "Find the code that uses changed PHP members: methods, functions, constants, properties and the code the framework calls"

	argRoot    = "root"
	argTarget  = "target"
	argRequest = "request"
	argPath    = "path"
	argDiff    = "diff"
	argStrip   = "strip"
	argDepth   = "depth"
	argTests   = "tests"
	argNoServe = "no-serve"
	argRoutes  = "routes"

	rootValue    = "DIR"
	targetValue  = "TARGET"
	fileValue    = "FILE"
	pathValue    = "PATH"
	diffValue    = "DIFF"
	jsonValue    = "JSON"
	rootHelp     = "Project root, the directory holding composer.json and vendor/ [default: the current directory]"
	targetHelp   = "A member to find the uses of: `method Class::name`, `constant Class::NAME`, `property Class::name`, `function name` or `global-constant NAME` (repeatable)"
	requestHelp  = "JSON request with targets and within, or `-` for standard input"
	pathHelp     = "Search only this directory or file, relative to the root (repeatable) [default: every autoloaded project source]"
	diffHelp     = "Unified diff of the change, relative to the root (`git diff -U0`), or `-` for standard input: its changed members are targets"
	stripHelp    = "Leading path components to strip from diff paths (1 removes git's `a/` and `b/`) [default: 1]"
	depthHelp    = "Call-graph levels to follow: 1 finds the code that uses the targets, 2 also the code that uses the typed consumers [default: 1]"
	consumerHelp = "Output format: text, json, or files (one `path:first-last` per typed consumer, for `opcov gate --files @-`; consumers matched by name only are left out and counted on standard error) [default: text]"
	testsHelp    = "Also index and search the autoload-dev sources, so the tests that use the targets are consumers"
	noServeHelp  = "Search in this process even when opcov serve runs for the project"
	routesHelp   = "Laravel's route table, as `php artisan route:list --json -vv` writes it: each changed member and consumer a route runs lists that route"

	formatText  = "text"
	formatJSON  = "json"
	formatFiles = "files"

	defaultStrip   = 1
	defaultDepth   = 1
	stdinName      = "-"
	stdinShown     = "standard input"
	currentDir     = "the current directory"
	readAction     = "read"
	writeVerb      = "write"
	standardOutput = "standard output"
	unresolvedKey  = "unresolved"
	resolveVerb    = "resolve"

	errNoTargets = "no targets: pass --diff, --target or a --request with targets"
	errRequest   = "%s: %v"

	outsideFunction = "(outside any function)"
	routesHead      = "entered by routes:\n"
	routeLine       = "  %s\t%s (%s)\n"
	changedHeading  = "changed members:\n"
	consumersHead   = "consumers:\n"
	changedLine     = "  %s:%d-%d\t%s\n"
	consumerLine    = "  %s:%d-%d\t%s\t[depth %d%s] uses %s\n"
	unresolvedHead  = "uses opcov could not type, so they are no consumers:\n"
	unresolvedLine  = "  %s:%d\t%s\tuses %s: %s\n"
	untypedHead     = "matched by name only, the analyzer could not type them:\n"
	untypedLine     = "  %s\t%s\n"
	unfollowedHead  = "loads opcov cannot follow, so the files they load are not searched:\n"
	filesLine       = "%s:%d-%d\n"
	usesSeparator   = ", "
	summaryLine     = "consumers: %d changed member(s), %d consumer(s), %d by name, %d untyped use(s); analysed %d of %d project file(s); %d file(s) indexed, %d model(s), %d facade(s)%s\n"
	servedSuffix    = "; answered by opcov serve"
	byNameExcluded  = "%s: left out %d consumer(s) matched by name only: no chain of typed uses connects them to a changed member, so they are not gated (`opcov consumers` lists them as `by name`)\n"
	untypedExcluded = "%s: left out %d use(s) opcov could not type: their receiver's type or member's name is unknown, so they are no consumers (`opcov consumers` lists them under `uses opcov could not type`)\n"
)

var (
	consumerFormats    = []string{formatText, formatJSON, formatFiles}
	resolutionSuffixes = map[target.Resolution]string{
		target.Typed:              "",
		target.Dispatched:         ", possible",
		target.ByName:             ", by name",
		target.UnresolvedReceiver: ", unresolved",
		target.UnresolvedName:     ", unresolved",
	}
)

type found struct {
	answer live.Answer
	served bool
}

func consumersCommand(version string) subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  consumersName,
			About: consumersAbout,
			Args: []cli.Arg{
				{ID: argRoot, Long: argRoot, ValueName: rootValue, Help: rootHelp},
				{ID: argTarget, Long: argTarget, ValueName: targetValue, Help: targetHelp, Multiple: true},
				{ID: argRequest, Long: argRequest, ValueName: fileValue, Help: requestHelp},
				{ID: argPath, Long: argPath, ValueName: pathValue, Help: pathHelp, Multiple: true},
				{ID: argDiff, Long: argDiff, ValueName: diffValue, Help: diffHelp},
				{ID: argStrip, Long: argStrip, ValueName: numberName, Help: stripHelp},
				{ID: argDepth, Long: argDepth, ValueName: numberName, Help: depthHelp},
				{ID: argFormat, Long: formatLong, ValueName: formatValue, Help: consumerHelp, Values: consumerFormats},
				{ID: argTests, Long: argTests, Help: testsHelp},
				{ID: argNoServe, Long: argNoServe, Help: noServeHelp},
				{ID: argRoutes, Long: argRoutes, ValueName: jsonValue, Help: routesHelp},
			},
		},
		run: func(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
			return consumersReport(matches, s, version)
		},
	}
}

func projectRoot(matches *cli.Matches) (string, *failure.Failure) {
	if matches.Has(argRoot) {
		return matches.Value(argRoot), nil
	}
	root, err := os.Getwd()
	if err != nil {
		return "", failure.IO(resolveVerb, currentDir, err)
	}
	return root, nil
}

func describeInput(path string) string {
	if path == stdinName {
		return stdinShown
	}
	return path
}

func readInput(path string, in io.Reader) ([]byte, *failure.Failure) {
	if path == stdinName {
		data, err := io.ReadAll(in)
		if err != nil {
			return nil, failure.IO(readAction, stdinShown, err)
		}
		return data, nil
	}
	data, err := os.ReadFile(path) //nolint:gosec
	if err != nil {
		return nil, failure.IO(readAction, path, err)
	}
	return data, nil
}

func unsigned(matches *cli.Matches, id string, fallback uint32) (uint32, *failure.Failure) {
	if !matches.Has(id) {
		return fallback, nil
	}
	value, err := strconv.ParseUint(matches.Value(id), 10, 32)
	if err != nil {
		return 0, failure.NewFailed(fmt.Sprintf(errNotNumber, id, matches.Value(id)))
	}
	return uint32(value), nil
}

func consumersRequest(matches *cli.Matches, in io.Reader, hasDiff bool) (target.Request, *failure.Failure) {
	var request target.Request
	if matches.Has(argRequest) {
		path := matches.Value(argRequest)
		data, failed := readInput(path, in)
		if failed != nil {
			return request, failed
		}
		decoded, err := target.DecodeRequest(data)
		if err != nil {
			return request, failure.NewFailed(fmt.Sprintf(errRequest, describeInput(path), err))
		}
		request = decoded
	}
	for _, written := range matches.Values(argTarget) {
		parsed, err := target.Parse(written)
		if err != nil {
			return request, failure.NewFailed(err.Error())
		}
		request.Targets = append(request.Targets, parsed)
	}
	request.Within = append(request.Within, matches.Values(argPath)...)
	if len(request.Targets) == 0 && !hasDiff {
		return request, failure.NewFailed(errNoTargets)
	}
	return request, nil
}

func consumersQuery(matches *cli.Matches, in io.Reader) (consumers.Query, *failure.Failure) {
	var query consumers.Query
	strip, failed := unsigned(matches, argStrip, defaultStrip)
	if failed != nil {
		return query, failed
	}
	depth, failed := unsigned(matches, argDepth, defaultDepth)
	if failed != nil {
		return query, failed
	}
	query.Depth = depth
	if matches.Has(argDiff) {
		path := matches.Value(argDiff)
		data, failed := readInput(path, in)
		if failed != nil {
			return query, failed
		}
		patch, err := changes.Parse(describeInput(path), data, int(strip))
		if err != nil {
			return query, failure.NewFailed(err.Error())
		}
		query.Changes = changes.OfPatch(patch)
	}
	query.Request, failed = consumersRequest(matches, in, matches.Has(argDiff))
	return query, failed
}

func sourcesOf(matches *cli.Matches) live.Sources {
	if matches.Has(argTests) {
		return live.WithTests
	}
	return live.Autoloaded
}

func consumersReport(matches *cli.Matches, s streams, version string) (failure.Verdict, *failure.Failure) {
	root, failed := projectRoot(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	query, failed := consumersQuery(matches, s.in)
	if failed != nil {
		return failure.Clean, failed
	}
	declared, failed := routesOf(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	sources := sourcesOf(matches)
	if !matches.Has(argNoServe) {
		answer, served, err := serve.Ask(root, version, query, declared, sources)
		if err != nil {
			return failure.Clean, failure.NewFailed(err.Error())
		}
		if served {
			return failure.Clean, renderFound(s, formatOf(matches), found{answer: answer, served: true})
		}
	}
	identity, failed := buildIdentity(version)
	if failed != nil {
		return failure.Clean, failed
	}
	answer, err := answerInProcess(root, query, declared, sources, live.Store{Identity: identity, Notices: s.err})
	if err != nil {
		return failure.Clean, failure.NewFailed(err.Error())
	}
	return failure.Clean, renderFound(s, formatOf(matches), found{answer: answer})
}

func routesOf(matches *cli.Matches) (*routes.Routes, *failure.Failure) {
	if !matches.Has(argRoutes) {
		return nil, nil
	}
	path := matches.Value(argRoutes)
	data, err := os.ReadFile(path) //nolint:gosec
	if err != nil {
		return nil, failure.IO(readAction, path, err)
	}
	declared, err := routes.Parse(path, data)
	if err != nil {
		return nil, failure.NewFailed(err.Error())
	}
	return &declared, nil
}

func answerInProcess(root string, query consumers.Query, declared *routes.Routes, sources live.Sources, store live.Store) (live.Answer, error) {
	l, err := live.Open(root, sources, store)
	if err != nil {
		return live.Answer{}, err
	}
	if declared != nil {
		if err := l.Route(*declared); err != nil {
			return live.Answer{}, errors.Join(err, l.Close())
		}
	}
	answer, err := l.Answer(query)
	return answer, errors.Join(err, l.Close())
}

func formatOf(matches *cli.Matches) string {
	if matches.Has(argFormat) {
		return matches.Value(argFormat)
	}
	return formatText
}

func renderFound(s streams, format string, result found) *failure.Failure {
	out := bufio.NewWriter(s.out)
	var err error
	switch format {
	case formatJSON:
		err = renderJSON(out, result)
	case formatFiles:
		renderFiles(out, result.answer.Tree)
		err = renderExcluded(s.err, consumersName, result.answer.Tree)
	default:
		renderText(out, result)
	}
	if flushed := out.Flush(); err == nil {
		err = flushed
	}
	if err != nil {
		return failure.IO(writeVerb, standardOutput, err)
	}
	return nil
}

func memberOrOutside(member string) string {
	if member == "" {
		return outsideFunction
	}
	return member
}

func byNameCount(tree consumers.Tree) int {
	count := 0
	for _, c := range tree.Consumers {
		if !c.Gated() {
			count++
		}
	}
	return count
}

func renderText(out *bufio.Writer, result found) {
	tree := result.answer.Tree
	if len(tree.Changed) > 0 {
		fmt.Fprint(out, changedHeading)
		for _, m := range tree.Changed {
			fmt.Fprintf(out, changedLine, m.Path, m.First, m.Last, m.Target)
		}
	}
	if len(tree.Consumers) > 0 {
		fmt.Fprint(out, consumersHead)
		for _, c := range tree.Consumers {
			fmt.Fprintf(out, consumerLine, c.Path, c.First, c.Last, memberOrOutside(c.Member), c.Depth, resolutionSuffixes[c.Resolution], strings.Join(c.Uses, usesSeparator))
		}
	}
	if len(tree.UnresolvedUses) > 0 {
		fmt.Fprint(out, unresolvedHead)
		for _, u := range tree.UnresolvedUses {
			fmt.Fprintf(out, unresolvedLine, u.Path, u.Line, memberOrOutside(u.Member), u.Target, u.Reason.Describe())
		}
	}
	if len(result.answer.Routes) > 0 {
		fmt.Fprint(out, routesHead)
		for _, entered := range result.answer.Routes {
			for _, entry := range entered.Routes {
				fmt.Fprintf(out, routeLine, entered.Member, entry.Route, entry.Runs)
			}
		}
	}
	if len(tree.Untyped) > 0 {
		fmt.Fprint(out, untypedHead)
		for _, u := range tree.Untyped {
			fmt.Fprintf(out, untypedLine, u.Path, u.Error)
		}
	}
	if len(result.answer.Unfollowed) > 0 {
		fmt.Fprint(out, unfollowedHead)
		for _, u := range result.answer.Unfollowed {
			fmt.Fprintf(out, untypedLine, u.Path, u.Error())
		}
	}
	served := ""
	if result.served {
		served = servedSuffix
	}
	stats := result.answer.Index
	fmt.Fprintf(out, summaryLine, len(tree.Changed), len(tree.Consumers), byNameCount(tree), len(tree.UnresolvedUses), tree.Analysed, stats.Sources, stats.Scanned, stats.Models, stats.Facades, served)
}

func renderFiles(out *bufio.Writer, tree consumers.Tree) {
	for _, c := range tree.Consumers {
		if c.Gated() {
			fmt.Fprintf(out, filesLine, c.Path, c.First, c.Last)
		}
	}
}

func renderExcluded(out io.Writer, command string, tree consumers.Tree) error {
	if excluded := byNameCount(tree); excluded > 0 {
		if _, err := fmt.Fprintf(out, byNameExcluded, command, excluded); err != nil {
			return err
		}
	}
	if untyped := len(tree.UnresolvedUses); untyped > 0 {
		if _, err := fmt.Fprintf(out, untypedExcluded, command, untyped); err != nil {
			return err
		}
	}
	return nil
}

type jsonMember struct {
	Path   string `json:"path"`
	First  uint32 `json:"first"`
	Last   uint32 `json:"last"`
	Target string `json:"target"`
}

type jsonConsumer struct {
	Depth      uint32   `json:"depth"`
	Path       string   `json:"path"`
	First      uint32   `json:"first"`
	Last       uint32   `json:"last"`
	Member     *string  `json:"member"`
	Uses       []string `json:"uses"`
	Resolution any      `json:"resolution"`
}

type jsonUnresolvedUse struct {
	Path   string  `json:"path"`
	Line   uint32  `json:"line"`
	Member *string `json:"member"`
	Target string  `json:"target"`
	Reason string  `json:"reason"`
}

type jsonUntyped struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

type jsonStats struct {
	Scanned int `json:"scanned"`
	Sources int `json:"sources"`
	Models  int `json:"models"`
	Facades int `json:"facades"`
}

type jsonFound struct {
	Changed        []jsonMember        `json:"changed"`
	Consumers      []jsonConsumer      `json:"consumers"`
	UnresolvedUses []jsonUnresolvedUse `json:"unresolved_uses"`
	Analysed       int                 `json:"analysed"`
	Untyped        []jsonUntyped       `json:"untyped"`
	Index          jsonStats           `json:"index"`
	Routes         []routes.Entered    `json:"routes"`
	Unresolved     []jsonUntyped       `json:"unresolved"`
	Served         bool                `json:"served"`
}

func optionalMember(member string) *string {
	if member == "" {
		return nil
	}
	return &member
}

func jsonResolution(r target.Resolution) any {
	if unknown, ok := r.Unknown(); ok {
		return map[string]string{unresolvedKey: unknown.String()}
	}
	return r.String()
}

func jsonOf(result found) jsonFound {
	tree, stats := result.answer.Tree, result.answer.Index
	out := jsonFound{
		Changed:        make([]jsonMember, len(tree.Changed)),
		Consumers:      make([]jsonConsumer, len(tree.Consumers)),
		UnresolvedUses: make([]jsonUnresolvedUse, len(tree.UnresolvedUses)),
		Analysed:       tree.Analysed,
		Untyped:        make([]jsonUntyped, len(tree.Untyped)),
		Index:          jsonStats(stats),
		Routes:         append([]routes.Entered{}, result.answer.Routes...),
		Unresolved:     make([]jsonUntyped, len(result.answer.Unfollowed)),
		Served:         result.served,
	}
	for i, m := range tree.Changed {
		out.Changed[i] = jsonMember{Path: m.Path, First: m.First, Last: m.Last, Target: m.Target.String()}
	}
	for i, c := range tree.Consumers {
		out.Consumers[i] = jsonConsumer{Depth: c.Depth, Path: c.Path, First: c.First, Last: c.Last, Member: optionalMember(c.Member), Uses: c.Uses, Resolution: jsonResolution(c.Resolution)}
	}
	for i, u := range tree.UnresolvedUses {
		out.UnresolvedUses[i] = jsonUnresolvedUse{Path: u.Path, Line: u.Line, Member: optionalMember(u.Member), Target: u.Target, Reason: u.Reason.String()}
	}
	for i, u := range tree.Untyped {
		out.Untyped[i] = jsonUntyped(u)
	}
	for i, u := range result.answer.Unfollowed {
		out.Unresolved[i] = jsonUntyped{Path: u.Path, Error: u.Error()}
	}
	return out
}

func renderJSON(out *bufio.Writer, result found) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(jsonOf(result))
}
