package main

import (
	"bufio"
	"fmt"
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
	lowUpperBoundHelp     = "Highest percentage colored as low in the text report [default: 50]"
	argHighLowerBound     = "high-lower-bound"
	highLowerBoundHelp    = "Lowest percentage colored as high in the text report [default: 90]"
	argCrap4JThreshold    = "crap4j-threshold"
	crap4jThresholdHelp   = "CRAP index from which a method counts as crappy [default: 30]"
	argExcludeSource      = "exclude-source-from-xml-coverage"
	excludeSourceHelp     = "Leave the source code out of the phpunit-xml report"
	errOptionFormats      = "--%s applies only to --format %s"
	errNotNumber          = "--%s takes a whole number, not %q"
	errBounds             = "--%s %d is larger than --%s %d"
	errFilterPath         = "cannot resolve --%s %s: %v"
	formatListSeparator   = " or "
	codeCoverageFormatsOf = "a php-code-coverage format"
)

var (
	codeCoverageFormats = []convert.Format{convert.Text, convert.Crap4J, convert.OpenClover, convert.PHPUnitXML, convert.JSONL, convert.PHP}
	textFormat          = []convert.Format{convert.Text}
	optionFormats       = map[string][]convert.Format{
		argDisableIgnore:    codeCoverageFormats,
		argIgnoreDeprecated: codeCoverageFormats,
		argOnlySummary:      textFormat,
		argShowUncovered:    textFormat,
		argColors:           textFormat,
		argLowUpperBound:    textFormat,
		argHighLowerBound:   textFormat,
		argCrap4JThreshold:  {convert.Crap4J},
		argExcludeSource:    {convert.PHPUnitXML},
	}
)

func convertCommand(version string) subcommand {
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
				{ID: argLowUpperBound, Long: argLowUpperBound, ValueName: numberName, Help: lowUpperBoundHelp},
				{ID: argHighLowerBound, Long: argHighLowerBound, ValueName: numberName, Help: highLowerBoundHelp},
				{ID: argCrap4JThreshold, Long: argCrap4JThreshold, ValueName: numberName, Help: crap4jThresholdHelp},
				{ID: argExcludeSource, Long: argExcludeSource, Help: excludeSourceHelp},
			},
		},
		run: func(matches *cli.Matches, _ streams) (failure.Verdict, *failure.Failure) {
			return failure.Clean, convertReport(matches, version)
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

func number(matches *cli.Matches, id string, fallback int) (int, *failure.Failure) {
	if !matches.Has(id) {
		return fallback, nil
	}
	value, err := strconv.Atoi(matches.Value(id))
	if err != nil {
		return 0, failure.NewFailed(fmt.Sprintf(errNotNumber, id, matches.Value(id)))
	}
	return value, nil
}

func codeCoverageOptions(matches *cli.Matches) (convert.CodeCoverageOptions, *failure.Failure) {
	options := convert.DefaultCodeCoverageOptions()
	if matches.Has(argDisableIgnore) {
		options.Analysis.Annotations = analysis.DisregardAnnotations
	}
	if matches.Has(argIgnoreDeprecated) {
		options.Analysis.Deprecated = analysis.IgnoreDeprecated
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
	low, failed := number(matches, argLowUpperBound, options.Text.Thresholds.LowUpper)
	if failed != nil {
		return options, failed
	}
	high, failed := number(matches, argHighLowerBound, options.Text.Thresholds.HighLower)
	if failed != nil {
		return options, failed
	}
	if low > high {
		return options, failure.NewFailed(fmt.Sprintf(errBounds, argLowUpperBound, low, argHighLowerBound, high))
	}
	options.Text.Thresholds = codecoverage.Thresholds{LowUpper: low, HighLower: high}
	options.Crap4JThreshold, failed = number(matches, argCrap4JThreshold, options.Crap4JThreshold)
	return options, failed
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
	target string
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

func convertReport(matches *cli.Matches, version string) *failure.Failure {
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
	input := convert.Input{Report: path, Header: header, Format: format, Version: version, Filter: filter, CodeCoverage: options}
	return convert.Convert(input, pathSink{target: matches.Value(argOutput)})
}
