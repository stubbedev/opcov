package analysis

import (
	"fmt"
	"slices"

	"github.com/stubbedev/phpkit/ast"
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

type Options struct {
	Annotations Annotations
	Deprecated  Deprecated
}

type ExecutableLine struct {
	Line   int
	Branch int
}

type Result struct {
	Classes             []Unit
	Traits              []Unit
	Functions           []Function
	Lines               LinesOfCode
	Ignored             []int
	ExecutableLines     []ExecutableLine
	BranchOperatorLines []int
	DeadLines           []int
}

func Analyse(source string, version token.Version, options Options) (Result, error) {
	var result Result
	var analyseErr error
	if err := parser.Inspect(source, version, func(tree *ast.File) {
		result, analyseErr = analyse(tree, newSource(source, version), options)
	}); err != nil {
		return Result{}, fmt.Errorf(errParse, version, err)
	}
	return result, analyseErr
}

func analyse(file *ast.File, src source, options Options) (Result, error) {
	if problems := slices.Concat(file.Errors, file.Warnings); len(problems) > 0 {
		return Result{}, fmt.Errorf(errSyntax, file.Version, src.startLine(problems[0].Span), problems[0].Message)
	}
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
	executable := findExecutableLines(built.nodes, src)
	return Result{
		Classes:             units.classes.list(),
		Traits:              units.traits.list(),
		Functions:           units.functions.list(),
		Lines:               linesOfCode(src, built.comments),
		Ignored:             ignored,
		ExecutableLines:     executable.list(),
		BranchOperatorLines: executable.branchOperatorLines(),
		DeadLines:           executable.restrict(findDeadLines(built.nodes)),
	}, nil
}
