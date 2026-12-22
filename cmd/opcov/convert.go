package main

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/cli"
	"github.com/stubbedev/opcov/internal/codecoverage"
	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
	"github.com/stubbedev/opcov/internal/convert"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/output"
	"github.com/stubbedev/opcov/internal/stream"
)

const (
	convertName   = "convert"
	convertAbout  = "Convert an opcov report to Clover, Cobertura, lcov, HTML or a php-code-coverage report"
	argReport     = "report"
	argFormat     = "format"
	reportValue   = "REPORT"
	reportHelp    = "opcov report to convert"
	formatLong    = "format"
	formatValue   = "FORMAT"
	formatHelp    = "Format to write"
	fileHelp      = "File to write, or directory for phpunit-xml and jsonl"
	directoryName = "DIR"
	numberName    = "N"

	argFilter             = "coverage-filter"
	filterHelp            = "Only convert files in this directory (repeatable)"
	argDisableIgnore      = "disable-coverage-ignore"
	disableIgnoreHelp     = "Disregard @codeCoverageIgnore annotations"
	argIgnoreDeprecated   = "ignore-deprecated-code"
	ignoreDeprecatedHelp  = "Do not count code marked @deprecated"
	argOnlySummary        = "only-summary-for-coverage-text"
	onlySummaryHelp       = "Write only the summary of the text report"
	argShowUncovered      = "show-uncovered-for-coverage-text"
	showUncoveredHelp     = "List classes without executed lines in the text report"
	argColors             = "colors"
	colorsHelp            = "Color the text report"
	argLowUpperBound      = "low-upper-bound"
	lowUpperBoundHelp     = "Highest percentage colored as low in the text report"
	argHighLowerBound     = "high-lower-bound"
	highLowerBoundHelp    = "Lowest percentage colored as high in the text report"
	argCrap4JThreshold    = "crap4j-threshold"
	crap4jThresholdHelp   = "CRAP index from which a method counts as crappy"
	argExcludeSource      = "exclude-source-from-xml-coverage"
	excludeSourceHelp     = "Leave the source code out of the phpunit-xml report"
	argPathCoverage       = "path-coverage"
	pathCoverageHelp      = "Also write path coverage, from a run with opcov.path_coverage=1"
	argTargeting          = "coverage-targeting"
	targetingHelp         = "Limit each test to what its #[Covers...] attributes name, read from the test classes in this directory (repeatable)"
	argStrict             = "strict-coverage"
	strictHelp            = "Leave out tests that run code their attributes do not name"
	errOptionFormats      = "--%s applies only to --format %s"
	errNeeds              = "--%s needs --%s"
	warningPrefix         = "opcov: "
	errBounds             = "--%s %d is larger than --%s %d"
	errFilterPath         = "cannot resolve --%s %s: %v"
	formatListSeparator   = " or "
	codeCoverageFormatsOf = "a php-code-coverage format"
)

var (
	codeCoverageFormats = []convert.Format{convert.Text, convert.Crap4J, convert.OpenClover, convert.PHPUnitXML, convert.JSONL, convert.PHP, convert.PHP12}
	textFormat          = []convert.Format{convert.Text}
	optionFormats       = map[string][]convert.Format{
		argIgnoreDeprecated: codeCoverageFormats,
		argOnlySummary:      textFormat,
		argShowUncovered:    textFormat,
		argColors:           textFormat,
		argLowUpperBound:    textFormat,
		argHighLowerBound:   textFormat,
		argCrap4JThreshold:  {convert.Crap4J},
		argExcludeSource:    {convert.PHPUnitXML},
		argPathCoverage:     {convert.Text, convert.Crap4J, convert.PHPUnitXML, convert.PHP, convert.PHP12},
		argTargeting:        codeCoverageFormats,
		argStrict:           codeCoverageFormats,
	}
)

func convertCommand(version string) subcommand {
	defaults := convert.DefaultCodeCoverageOptions()
	return subcommand{
		spec: cli.Command{
			Name:  convertName,
			About: convertAbout,
			Args: []cli.Arg{
				{ID: argReport, ValueName: reportValue, Help: reportHelp, Positional: true, Required: true},
				{ID: argFormat, Long: formatLong, ValueName: formatValue, Help: formatHelp, Required: true, Values: convert.FormatNames()},
				outputArg(fileHelp),
				{ID: argFilter, Long: argFilter, ValueName: directoryName, Help: filterHelp, Multiple: true},
				{ID: argDisableIgnore, Long: argDisableIgnore, Help: disableIgnoreHelp},
				{ID: argIgnoreDeprecated, Long: argIgnoreDeprecated, Help: ignoreDeprecatedHelp},
				{ID: argOnlySummary, Long: argOnlySummary, Help: onlySummaryHelp},
				{ID: argShowUncovered, Long: argShowUncovered, Help: showUncoveredHelp},
				{ID: argColors, Long: argColors, Help: colorsHelp},
				thresholdArg(argLowUpperBound, lowUpperBoundHelp, defaults.Text.Thresholds.LowUpper),
				thresholdArg(argHighLowerBound, highLowerBoundHelp, defaults.Text.Thresholds.HighLower),
				thresholdArg(argCrap4JThreshold, crap4jThresholdHelp, defaults.Crap4JThreshold),
				{ID: argExcludeSource, Long: argExcludeSource, Help: excludeSourceHelp},
				{ID: argPathCoverage, Long: argPathCoverage, Help: pathCoverageHelp},
				{ID: argTargeting, Long: argTargeting, ValueName: directoryName, Help: targetingHelp, Multiple: true},
				{ID: argStrict, Long: argStrict, Help: strictHelp},
			},
		},
		run: func(matches *cli.Matches, out streams) (failure.Verdict, *failure.Failure) {
			return failure.Clean, convertReport(matches, version, out.err)
		},
	}
}

func formatList(formats []convert.Format) string {
	if len(formats) == len(codeCoverageFormats) {
		return codeCoverageFormatsOf
	}
	names := make([]string, len(formats))
	for index, format := range formats {
		names[index] = convert.FormatNames()[format]
	}
	return strings.Join(names, formatListSeparator)
}

func checkOptionFormats(matches *cli.Matches, format convert.Format) *failure.Failure {
	for _, option := range slices.Sorted(maps.Keys(optionFormats)) {
		if formats := optionFormats[option]; matches.Has(option) && !slices.Contains(formats, format) {
			return failure.NewFailed(fmt.Sprintf(errOptionFormats, option, formatList(formats)))
		}
	}
	return nil
}

func thresholdArg(id, help string, fallback int) cli.Arg {
	return cli.Arg{ID: id, Long: id, ValueName: numberName, Help: help, Default: strconv.Itoa(fallback), Accepts: cli.Uint32}
}

func codeCoverageOptions(matches *cli.Matches) (convert.CodeCoverageOptions, *failure.Failure) {
	options := convert.DefaultCodeCoverageOptions()
	if matches.Has(argIgnoreDeprecated) {
		options.Deprecated = analysis.IgnoreDeprecated
	}
	if matches.Has(argOnlySummary) {
		options.Text.Detail = codecoverage.SummaryOnly
	}
	if matches.Has(argShowUncovered) {
		options.Text.Uncovered = codecoverage.ShowUncovered
	}
	if matches.Has(argColors) {
		options.Text.Colors = codecoverage.Colored
	}
	if matches.Has(argExcludeSource) {
		options.Source = codecoverage.ExcludeSource
	}
	if matches.Has(argPathCoverage) {
		options.Paths = codecoverage.WithPaths
	}
	if matches.Has(argStrict) {
		if !matches.Has(argTargeting) {
			return options, failure.NewFailed(fmt.Sprintf(errNeeds, argStrict, argTargeting))
		}
		options.Targeting.Unlisted = codecoverage.RefuseUnlistedCode
	}
	options.Targeting.Tests = matches.Values(argTargeting)
	low, high := int(matches.Number(argLowUpperBound)), int(matches.Number(argHighLowerBound))
	if low > high {
		return options, failure.NewFailed(fmt.Sprintf(errBounds, argLowUpperBound, low, argHighLowerBound, high))
	}
	options.Text.Thresholds = codecoverage.Thresholds{LowUpper: low, HighLower: high}
	options.Crap4JThreshold = int(matches.Number(argCrap4JThreshold))
	return options, nil
}

func coverageFilter(matches *cli.Matches) (convert.Filter, *failure.Failure) {
	directories := make([]string, len(matches.Values(argFilter)))
	for index, directory := range matches.Values(argFilter) {
		absolute, err := filepath.Abs(directory)
		if err != nil {
			return convert.Filter{}, failure.NewFailed(fmt.Sprintf(errFilterPath, argFilter, directory, err))
		}
		directories[index] = absolute
	}
	return convert.NewFilter(directories), nil
}

type pathSink struct {
	target   string
	warnings io.Writer
}

func (s pathSink) Warn(message string) {
	fmt.Fprintln(s.warnings, warningPrefix+message)
}

func (s pathSink) WriteFile(write func(*bufio.Writer) error) error {
	if failed := writeAtomically(s.target, write); failed != nil {
		return failed
	}
	return nil
}

func (s pathSink) WriteDirectory(files []output.File) error {
	if failed := writeDirectoryAtomically(s.target, files); failed != nil {
		return failed
	}
	return nil
}

func convertReport(matches *cli.Matches, version string, warnings io.Writer) *failure.Failure {
	path := matches.Value(argReport)
	format, _ := convert.ParseFormat(matches.Value(argFormat))
	if failed := checkOptionFormats(matches, format); failed != nil {
		return failed
	}
	options, failed := codeCoverageOptions(matches)
	if failed != nil {
		return failed
	}
	filter, failed := coverageFilter(matches)
	if failed != nil {
		return failed
	}
	header, failed := stream.Header(path)
	if failed != nil {
		return failed
	}
	annotations := analysis.HonourAnnotations
	if matches.Has(argDisableIgnore) {
		annotations = analysis.DisregardAnnotations
	}
	input := convert.Input{Report: path, Header: header, Format: format, Version: version, Filter: filter, Annotations: annotations, CodeCoverage: options}
	return convert.Convert(input, pathSink{target: matches.Value(argOutput), warnings: warnings})
}
