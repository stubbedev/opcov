package analysis

import (
	"fmt"
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"
)

const (
	errParse   = "parse PHP %s source: %w"
	errSyntax  = "parse PHP %s source: line %d: %s"
	errUnits   = "find code units: %w"
	errIgnored = "find ignored lines: %w"
	errTree    = "build syntax tree: %w"
)

type Visibility uint8

const (
	Public Visibility = iota
	Protected
	Private
)

var visibilityNames = [...]string{Public: "public", Protected: "protected", Private: "private"}

func (v Visibility) String() string {
	return visibilityNames[v]
}

type Method struct {
	Name       string
	StartLine  int
	EndLine    int
	Signature  string
	Visibility Visibility
	Complexity int
}

type Unit struct {
	Name           string
	NamespacedName string
	Namespace      string
	StartLine      int
	EndLine        int
	Parent         string
	Interfaces     []string
	Traits         []string
	Methods        []Method
}

type Function struct {
	Name           string
	NamespacedName string
	Namespace      string
	StartLine      int
	EndLine        int
	Signature      string
	Complexity     int
}

type LinesOfCode struct {
	Lines      int
	Comments   int
	NonComment int
}

type Annotations uint8

const (
	HonourAnnotations Annotations = iota
	DisregardAnnotations
)

type Deprecated uint8

const (
	KeepDeprecated Deprecated = iota
	IgnoreDeprecated
)

type Release uint8

const (
	Release14 Release = iota
	Release12
)

type Options struct {
	Annotations Annotations
	Deprecated  Deprecated
	Release     Release
}

type ExecutableLine struct {
	Line   int
	Branch int
}

type Result struct {
	Classes             []Unit
	Traits              []Unit
	Functions           []Function
	Interfaces          []string
	Lines               LinesOfCode
	Ignored             []int
	ExecutableLines     []ExecutableLine
	BranchOperatorLines []int
	DeadLines           []int
}

type SyntaxError struct {
	Version token.Version
	Line    int
	Message string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf(errSyntax, e.Version, e.Line, e.Message)
}

func inspect[T any](text string, version token.Version, analyse func(*ast.File, source) (T, error)) (T, error) {
	var result T
	var analyseErr error
	if err := parser.InspectTokens(text, version, nil, func(file *ast.File, tokens []lexer.Token) {
		src := source{text: text, tokens: tokens, lines: ast.NewLines(text)}
		if problems := slices.Concat(file.Errors, file.Warnings); len(problems) > 0 {
			analyseErr = &SyntaxError{Version: file.Version, Line: src.startLine(problems[0].Span), Message: problems[0].Message}
			return
		}
		result, analyseErr = analyse(file, src)
	}); err != nil {
		var zero T
		return zero, fmt.Errorf(errParse, version, err)
	}
	return result, analyseErr
}

func Analyse(text string, version token.Version, options Options) (Result, error) {
	return inspect(text, version, func(file *ast.File, src source) (Result, error) {
		return analyse(file, src, options)
	})
}

func IgnoredByAnnotations(text string, version token.Version) ([]int, error) {
	return inspect(text, version, func(file *ast.File, src source) ([]int, error) {
		built, err := buildTree(file, src)
		if err != nil {
			return nil, fmt.Errorf(errTree, err)
		}
		found, err := ignoredLines(file, src, names.Resolve(file, src.text), built.comments, Options{})
		if err != nil {
			return nil, fmt.Errorf(errIgnored, err)
		}
		return found.annotated.sorted(), nil
	})
}

func analyse(file *ast.File, src source, options Options) (Result, error) {
	resolved := names.Resolve(file, src.text)
	built, err := buildTree(file, src)
	if err != nil {
		return Result{}, fmt.Errorf(errTree, err)
	}
	units, err := findUnits(file, src, resolved)
	if err != nil {
		return Result{}, fmt.Errorf(errUnits, err)
	}
	ignored, err := ignoredLines(file, src, resolved, built.comments, options)
	if err != nil {
		return Result{}, fmt.Errorf(errIgnored, err)
	}
	result := Result{
		Classes:    units.classes.list(),
		Traits:     units.traits.list(),
		Functions:  units.functions.list(),
		Interfaces: units.interfaces,
		Lines:      linesOfCode(src, built.comments),
		Ignored:    ignored.all(),
	}
	if options.Release == Release12 {
		result.ExecutableLines = findExecutableLines12(built.nodes, src).list()
		return result, nil
	}
	executable := findExecutableLines(built.nodes, src)
	result.ExecutableLines = executable.list()
	result.BranchOperatorLines = executable.branchOperatorLines()
	result.DeadLines = executable.restrict(findDeadLines(built.nodes))
	return result, nil
}
