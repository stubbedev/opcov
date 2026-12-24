package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/gate"
	"github.com/stubbedev/opcov/internal/impact"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/live"
	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/output"
	"github.com/stubbedev/opcov/internal/process"
	"github.com/stubbedev/opcov/internal/serve"
	"github.com/stubbedev/opcov/internal/snapshot"
	"github.com/stubbedev/opcov/internal/stream"
)

const (
	checkName        = "check"
	checkAbout       = "Check a PHP change: run the tests that reach it, keep the report current, and gate the changed code and its consumers"
	argCommand       = "command"
	commandValue     = "COMMAND"
	checkReportHelp  = "The report the test command writes, kept as the baseline between checks; without it, coverage is not checked: check lists git's change since HEAD and its consumers, runs every test and exits 1"
	checkDepthHelp   = "Call-graph levels of consumers to gate (see opcov consumers --depth)"
	checkIgnoreHelp  = "A file or directory, relative to the root, whose changes cannot affect a test (repeatable; needs --report)"
	checkNoServeHelp = "Search for consumers in this process instead of starting or asking opcov serve"
	commandHelp      = "The test command, run in the root; --filter <expression> is appended to run a selection"
	filterFlag       = "--filter"
	setAsideSuffix   = ".base"
	removeAction     = "remove"

	restoredText    = "check: restored the baseline an interrupted check left aside"
	unchangedText   = "check: nothing changed since the last check"
	headUnchanged   = "check: nothing changed since HEAD"
	uncheckedText   = "check: coverage was not checked: ran every test, since without --report there is no test selection and no snapshot"
	wroteText       = "check: wrote the baseline %s by running %s"
	rebuiltText     = "check: rebuilt the baseline by running %s"
	reasonNone      = "no baseline yet"
	reasonReplaced  = "the report changed since the last check"
	reasonUnbounded = "the baseline cannot bound "
	reasonUnnamed   = "%d selected test(s) have no class to filter by"
	everyTest       = "every test (%s)"
	matchingTests   = "the tests matching "
	unreachedLine   = "%s:%d-%d\t%s\treached by no test\n"
	failedLine      = "check: the test command failed (%s)\n"
	checkSummary    = "check: %d changed member(s), %d consumer(s) to depth, %d by name, %d untyped use(s); %s\n"
	noTest          = "no test reaches the change"
	ranTests        = "ran "

	errMove     = "cannot move %s to %s: %s"
	errRun      = "cannot run %s: %s"
	errNoReport = "the test command wrote no report at %s; point the opcov PHPUnit extension's output at it, or leave out --report to check without coverage"
)

func checkCommand(version string) subcommand {
	return subcommand{
		spec: cli.Command{
			Name:  checkName,
			About: checkAbout,
			Args: []cli.Arg{
				{ID: argRoot, Long: argRoot, ValueName: rootValue, Help: rootHelp},
				{ID: argReport, Long: argReport, ValueName: reportValue, Help: checkReportHelp},
				{ID: argDepth, Long: argDepth, ValueName: numberName, Help: checkDepthHelp, Default: deepDepth, Accepts: cli.Uint32},
				{ID: argIgnore, Long: argIgnore, ValueName: pathValue, Help: checkIgnoreHelp, Multiple: true, Requires: argReport},
				{ID: argNoServe, Long: argNoServe, Help: checkNoServeHelp},
				{ID: argCommand, ValueName: commandValue, Help: commandHelp, Positional: true, Last: true, Multiple: true, Required: true, Accepts: cli.AnyText},
			},
		},
		run: func(matches *cli.Matches, s streams) (failure.Verdict, *failure.Failure) {
			return checkRun(matches, s, version)
		},
	}
}

type check struct {
	streams
	finder  finder
	depth   uint32
	command []string
	noServe bool
}

type baselineCheck struct {
	check
	report   string
	setAside string
	ignore   []string
}

type uncoveredCheck struct {
	check
}

type testRun struct {
	state *os.ProcessState
	tests string
}

func checkRun(matches *cli.Matches, s streams, version string) (failure.Verdict, *failure.Failure) {
	root, failed := projectRoot(matches)
	if failed != nil {
		return failure.Clean, failed
	}
	identity, failed := buildIdentity(version)
	if failed != nil {
		return failure.Clean, failed
	}
	shared := check{
		streams: s,
		finder:  finder{root: root, version: version, store: live.Store{Identity: identity, Notices: s.err}, sources: live.Autoloaded},
		depth:   uint32(matches.Number(argDepth)),
		command: matches.Values(argCommand),
		noServe: matches.Has(argNoServe),
	}
	if !matches.Has(argReport) {
		return uncoveredCheck{check: shared}.run()
	}
	return baselineCheck{
		check:    shared,
		report:   matches.Value(argReport),
		setAside: matches.Value(argReport) + setAsideSuffix,
		ignore:   matches.Values(argIgnore),
	}.run()
}

func move(from, to string) *failure.Failure {
	if err := os.Rename(from, to); err != nil {
		return failure.NewFailed(fmt.Sprintf(errMove, from, to, oserror.Describe(output.Cause(err))))
	}
	return nil
}

func (c baselineCheck) recover() (bool, *failure.Failure) {
	if !snapshot.IsFile(c.setAside) {
		return false, nil
	}
	return true, move(c.setAside, c.report)
}

func (c check) runCommand(extra ...string) (*os.ProcessState, *failure.Failure) {
	program := c.command[0]
	command := exec.Command(program, slices.Concat(c.command[1:], extra)...) //nolint:gosec
	command.Dir, command.Stdout, command.Stderr = c.finder.root, c.err, c.err
	err := command.Run()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		return nil, failure.NewFailed(fmt.Sprintf(errRun, program, oserror.Describe(process.StartCause(err))))
	}
	return command.ProcessState, nil
}

func (c baselineCheck) execute(extra ...string) (*os.ProcessState, *failure.Failure) {
	state, failed := c.runCommand(extra...)
	if failed != nil {
		return nil, failed
	}
	if !snapshot.IsFile(c.report) {
		return nil, failure.NewFailed(fmt.Sprintf(errNoReport, c.report))
	}
	return state, nil
}

func (c baselineCheck) replacing(run func() (testRun, *failure.Failure)) (testRun, *failure.Failure) {
	if failed := move(c.report, c.setAside); failed != nil {
		return testRun{}, failed
	}
	ran, failed := run()
	if failed != nil {
		if unrestored := move(c.setAside, c.report); unrestored != nil {
			return testRun{}, unrestored
		}
		return testRun{}, failed
	}
	if err := os.Remove(c.setAside); err != nil {
		return testRun{}, failure.IO(removeAction, c.setAside, err)
	}
	return ran, nil
}

func (c baselineCheck) runEverything(reason string) (testRun, *failure.Failure) {
	run := func() (testRun, *failure.Failure) {
		state, failed := c.execute()
		return testRun{state: state, tests: fmt.Sprintf(everyTest, reason)}, failed
	}
	if !snapshot.IsFile(c.report) {
		return run()
	}
	return c.replacing(run)
}

func (c baselineCheck) runSelected(selection string, patch changes.Patch) (testRun, *failure.Failure) {
	return c.replacing(func() (testRun, *failure.Failure) {
		state, failed := c.execute(filterFlag, selection)
		if failed != nil {
			return testRun{}, failed
		}
		failed = stitching{baseline: c.setAside, partial: c.report, output: c.report, base: c.finder.root, ignore: c.ignore, patch: patch}.run()
		return testRun{state: state, tests: matchingTests + selection}, failed
	})
}

func (c baselineCheck) runReached(patch changes.Patch) (testRun, bool, *failure.Failure) {
	header, failed := stream.Header(c.report)
	if failed != nil {
		return testRun{}, false, failed
	}
	result, failed := impact.Evaluate(impact.Input{Report: c.report, Header: header, Patch: patch, Base: c.finder.root, Ignore: c.ignore, Scope: impact.Files})
	if failed != nil {
		return testRun{}, false, failed
	}
	var ran testRun
	if unbounded := unboundedChanges(&result); len(unbounded) > 0 {
		ran, failed = c.runEverything(reasonUnbounded + unbounded[0])
		return ran, true, failed
	}
	switch filter := result.Filter().(type) {
	case impact.Expression:
		ran, failed = c.runSelected(filter.Text, patch)
	case impact.Unnamed:
		ran, failed = c.runEverything(fmt.Sprintf(reasonUnnamed, len(filter.Names)))
	default:
		return testRun{}, false, nil
	}
	return ran, true, failed
}

func (c check) say(text string) *failure.Failure {
	_, failed := written(failure.Clean, emit(c.out, text), standardOutput)
	return failed
}

func (c baselineCheck) rebaseline(project *index.Project, files []string, reason string, describe func(tests string) string) (failure.Verdict, *failure.Failure) {
	ran, failed := c.runEverything(reason)
	if failed != nil {
		return failure.Clean, failed
	}
	if failed := snapshot.Take(c.report, project.Root(), files); failed != nil {
		return failure.Clean, failed
	}
	if failed := c.say(describe(ran.tests)); failed != nil {
		return failure.Clean, failed
	}
	if !ran.state.Success() {
		return failure.Findings, nil
	}
	return failure.Clean, nil
}

func (c baselineCheck) run() (failure.Verdict, *failure.Failure) {
	restored, failed := c.recover()
	if failed != nil {
		return failure.Clean, failed
	}
	if restored {
		if failed := c.say(restoredText); failed != nil {
			return failure.Clean, failed
		}
	}
	project, err := index.Open(c.finder.root)
	if err != nil {
		return failure.Clean, failure.NewFailed(err.Error())
	}
	files := project.AllFiles()
	previous, taken, failed := snapshot.Load(c.report)
	if failed != nil {
		return failure.Clean, failed
	}
	if !taken || !snapshot.IsFile(c.report) {
		return c.rebaseline(project, files, reasonNone, func(tests string) string { return fmt.Sprintf(wroteText, c.report, tests) })
	}
	patch, failed := previous.Patch(project.Root(), files)
	if failed != nil {
		return failure.Clean, failed
	}
	if len(patch) == 0 {
		return failure.Clean, c.say(unchangedText)
	}
	digest, failed := snapshot.ReportDigest(c.report)
	if failed != nil {
		return failure.Clean, failed
	}
	if digest != previous.Report() {
		return c.rebaseline(project, files, reasonReplaced, func(tests string) string { return fmt.Sprintf(rebuiltText, tests) })
	}
	var tree consumers.Tree
	if failed := c.consumers(patch, func(result found) *failure.Failure {
		tree = result.answer.Tree
		return nil
	}); failed != nil {
		return failure.Clean, failed
	}
	ran, reached, failed := c.runReached(patch)
	if failed != nil {
		return failure.Clean, failed
	}
	if !reached {
		return c.reportUnreached(tree)
	}
	if failed := snapshot.Take(c.report, project.Root(), files); failed != nil {
		return failure.Clean, failed
	}
	return c.gate(patch, tree, ran)
}

func (c check) consumers(patch changes.Patch, use func(found) *failure.Failure) *failure.Failure {
	find := c.finder.search
	if !c.noServe {
		if failed := serve.Ensure(c.finder.root); failed != nil {
			return failed
		}
		find = c.finder.servedTo
	}
	return find(consumers.Query{Changes: changes.OfPatch(patch), Depth: c.depth}, use)
}

func (c uncoveredCheck) list(result found) *failure.Failure {
	out := bufio.NewWriter(c.out)
	renderText(out, result)
	if err := out.Flush(); err != nil {
		return failure.IO(writeVerb, standardOutput, err)
	}
	return nil
}

func (c uncoveredCheck) run() (failure.Verdict, *failure.Failure) {
	read, failed := readRevisions(c.finder.root, gitHead, nil)
	if failed != nil {
		return failure.Clean, failed
	}
	patch, err := changes.Parse(read.source, read.diff, gitStrip)
	if err != nil {
		return failure.Clean, failure.NewFailed(err.Error())
	}
	if len(patch) == 0 {
		return failure.Clean, c.say(headUnchanged)
	}
	if failed := c.consumers(patch, c.list); failed != nil {
		return failure.Clean, failed
	}
	state, failed := c.runCommand()
	if failed != nil {
		return failure.Clean, failed
	}
	var out strings.Builder
	if !state.Success() {
		fmt.Fprintf(&out, failedLine, process.Describe(state))
	}
	out.WriteString(uncheckedText + lineEnd)
	_, err = io.WriteString(c.out, out.String())
	return written(failure.Findings, err, standardOutput)
}

func consumerChanges(tree consumers.Tree) []changes.File {
	var files []changes.File
	for _, consumer := range tree.Consumers {
		if consumer.Gated() && consumer.First > 0 && consumer.First <= consumer.Last {
			files = append(files, changes.File{Path: consumer.Path, Ranges: []changes.LineRange{{First: consumer.First, Last: consumer.Last}}})
		}
	}
	return files
}

func summarize(out io.Writer, tree consumers.Tree, tests string) {
	fmt.Fprintf(out, checkSummary, len(tree.Changed), len(tree.Consumers), byNameCount(tree), len(tree.UnresolvedUses), tests)
}

func (c baselineCheck) reportUnreached(tree consumers.Tree) (failure.Verdict, *failure.Failure) {
	var out strings.Builder
	verdict := failure.Clean
	for _, member := range tree.Changed {
		fmt.Fprintf(&out, unreachedLine, member.Path, member.First, member.Last, member.Target)
		if member.Target.Kind.Callable() {
			verdict = failure.Findings
		}
	}
	summarize(&out, tree, noTest)
	_, err := io.WriteString(c.out, out.String())
	return written(verdict, err, standardOutput)
}

func (c baselineCheck) gate(patch changes.Patch, tree consumers.Tree, ran testRun) (failure.Verdict, *failure.Failure) {
	header, failed := stream.Header(c.report)
	if failed != nil {
		return failure.Clean, failed
	}
	if _, failed := written(failure.Clean, renderExcluded(c.err, checkName, tree), standardError); failed != nil {
		return failure.Clean, failed
	}
	input := gate.Input{Report: c.report, Header: header, Changes: changes.Union(slices.Concat(changes.OfPatch(patch), consumerChanges(tree))), Base: c.finder.root}
	result, failed := gate.Evaluate(input, projectProver{paths: header.Paths, base: c.finder.root, version: c.finder.version, store: c.finder.store})
	if failed != nil {
		return failure.Clean, failed
	}
	var out strings.Builder
	if err := gate.RenderText(&out, &result); err != nil {
		return failure.Clean, failure.IO(writeVerb, standardOutput, err)
	}
	verdict := result.Verdict()
	if !ran.state.Success() {
		verdict = failure.Findings
		fmt.Fprintf(&out, failedLine, process.Describe(ran.state))
	}
	summarize(&out, tree, ranTests+ran.tests)
	_, err := io.WriteString(c.out, out.String())
	return written(verdict, err, standardOutput)
}
