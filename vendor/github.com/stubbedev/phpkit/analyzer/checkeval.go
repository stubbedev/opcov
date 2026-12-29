package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/project"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const evaluatedSuffix = " : eval()'d code"

// refusedCodes are what PHP stops for when it compiles a file or links the classes of it, where
// refusedWhere does not say that only some of the places are refused.
var refusedCodes = codes(
	AmbiguousConstantInheritance, AppendRead, DuplicateDeclaration, DuplicateFunction, DuplicateMember, EmptyReturn,
	ExtendFinalClass, IncompatibleConstantOverride, IncompatibleOverride, IncompatiblePropertyOverride, InvalidAssignmentTarget,
	InvalidAttributeTarget,
	InvalidConstantValue, InvalidDeclare, InvalidEnumMember, InvalidImplementation, InvalidJump, InvalidNativeType,
	InvalidOverrideAttribute, InvalidParamDefault, InvalidPropertyDefault, InvalidSetHookParameter, InvalidTraitComposition, InvalidTraversableImplementation, InvalidVariableName, LessVisibleOverride,
	MisplacedYield, NeverReturnStatement, OutsideClassScope, OverrideFinalMethod, ReadonlyMismatch, RepeatedAttribute, UnimplementedAbstractMethod, UnimplementedProperty, VoidReturnValue,
)

var refusedWhere = map[Code]func(code evaluatedCode, at ast.Span) bool{
	AppendRead:               readAlone,
	InvalidAttributeTarget:   ownAttribute,
	InvalidConstantValue:     valueWritten,
	InvalidOverrideAttribute: onMethod,
	InvalidParamDefault:      valueWritten,
	InvalidPropertyDefault:   valueWritten,
	NeverReturnStatement:     returnedByStatement,
	OutsideClassScope:        inNamedFunction,
	RepeatedAttribute:        ownAttribute,
}

type evaluatedCode struct {
	src  string
	tree *ast.File
	// around is the codebase of the file, which has what PHP declares.
	around *codex.Codebase
	names  *names.Table
}

// evalCompiler analyses the text that eval() is given like a file of its own, in a codebase that
// takes the classes the text does not declare from that of the file.
type evalCompiler struct {
	index    *project.Index
	cb       *codex.Codebase
	analyzer *Analyzer
}

func newEvalCompiler(builtins *codex.File, version token.Version) *evalCompiler {
	index := project.New(nil, version)
	cb := codex.NewWithBuiltins(index, builtins)
	cfg := Config{Strict: StrictMaybes | StrictNulls}
	for code := range registeredCodes() {
		if refusedCodes.has(code) {
			cfg.Severities[code] = Error
		}
	}
	return &evalCompiler{index: index, cb: cb, analyzer: New(cb, cfg)}
}

// refusal gives the first thing in the code that PHP does not compile.
func (e *evalCompiler) refusal(path string, code evaluatedCode, supply project.ClassSource) (Issue, bool) {
	code.names = names.Resolve(code.tree, code.src)
	table := symbols.Build(code.tree, code.src, code.names)
	scan := codex.Scan(path, code.tree, code.src, code.names, table)
	e.index.Set(path, table)
	e.cb.Set(path, scan)
	e.cb.SupplyClasses(supply)
	defer func() {
		e.cb.SupplyClasses(nil)
		e.index.Remove(path)
		e.cb.Remove(path)
	}()
	var first Issue
	found := false
	for _, i := range e.analyzer.File(Input{Tree: code.tree, Src: code.src, Names: code.names, Scan: scan}).issues {
		if where := refusedWhere[i.Code]; (where == nil || where(code, i.Span)) && (!found || i.Span.Start < first.Span.Start) {
			first, found = i, true
		}
	}
	return first, found
}

func (a *Analyzer) compiles(e ast.Eval, code types.Type) {
	var buf [literalBuffer]string
	sources, literal := literalStrings(buf[:0], code)
	if !literal || a.quiet > 0 || !a.enabled.has(InvalidEval) {
		return
	}
	for _, src := range sources {
		src = withoutDocs(src, a.cb.Version())
		tree, err := parser.ParseCode(src, a.cb.Version())
		if err != nil {
			panic(err)
		}
		if at, message, refused := a.refusedCode(evaluatedCode{src: src, tree: tree, around: a.cb}); refused {
			a.reportFormatted(InvalidEval, a.evaluatedAt(e.Operand(), src, at), []any{message})
		}
		if err := tree.Close(); err != nil {
			panic(err)
		}
	}
}

func (a *Analyzer) refusedCode(code evaluatedCode) (ast.Span, string, bool) {
	if errs := code.tree.Errors; len(errs) > 0 {
		return errs[0].Span, errs[0].Message, true
	}
	if a.evals == nil {
		a.evals = newEvalCompiler(a.cb.Builtins(), a.cb.Version())
	}
	issue, refused := a.evals.refusal(a.src.Path+evaluatedSuffix, code, a.classSource)
	if !refused {
		return ast.Span{}, token.TextNone, false
	}
	return issue.Span, issue.Message(), true
}

func (a *Analyzer) classSource(name string) (path, src string, ok bool) {
	k, ok := a.cb.Class(name)
	if !ok || !a.readable(k.Decl().File()) {
		return token.TextNone, token.TextNone, false
	}
	in := a.fileInput(k.Decl().File())
	return k.Decl().File().Path(), in.Src, in.Tree != nil
}

// withoutDocs blanks the docblocks, which say nothing to PHP.
func withoutDocs(src string, version token.Version) string {
	if !strings.Contains(src, token.TextDocCommentStart) {
		return src
	}
	blanked := []byte(src)
	for _, t := range lexer.LexCode(src, version) {
		if t.Kind != token.DocComment {
			continue
		}
		for i := t.Start; i < t.End; i++ {
			if !token.IsLineBreak(blanked[i]) {
				blanked[i] = token.CharSpace
			}
		}
	}
	return string(blanked)
}

// evaluatedAt gives where the literal has what lies at a place of its value, or the whole of it
// where the two are not written alike.
func (a *Analyzer) evaluatedAt(literal ast.Expr, value string, at ast.Span) ast.Span {
	whole := literal.Span()
	if literal.Kind() != ast.KindLiteral && literal.Kind() != ast.KindInterpolatedString {
		return whole
	}
	written, _, _ := strings.Cut(at.Text(value), token.TextNewline)
	source := whole.Text(a.src.Text)
	if written == token.TextNone || strings.Count(source, written) != strings.Count(value, written) {
		return whole
	}
	from := 0
	for range strings.Count(value[:at.Start], written) + 1 {
		from += strings.Index(source[from:], written) + len(written)
	}
	end := whole.Start + uint32(from)
	return ast.Span{Start: end - uint32(len(written)), End: end}
}

// readAlone tells whether an offset without a key is read where nothing can be created: a call
// may take its arguments by reference.
func readAlone(code evaluatedCode, at ast.Span) bool {
	alone := false
	read := func(e ast.Expr) {
		for fetched := true; fetched && !alone; e, fetched = linkedFrom(e) {
			alone = e.Span() == at
		}
	}
	ast.Walk(code.tree.Program(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindExprStmt:
			read(ast.Narrow[ast.ExprStmt](n).Expr())
		case ast.KindAssign:
			read(ast.Narrow[ast.Assign](n).Value())
		case ast.KindEcho:
			for _, e := range ast.Narrow[ast.Echo](n).Exprs().All() {
				read(e)
			}
		case ast.KindReturn:
			if value := ast.Narrow[ast.Return](n).Value(); !value.IsNil() {
				read(value)
			}
		case ast.KindArrowFunction:
			read(ast.Narrow[ast.ArrowFunction](n).Body())
		}
		return !alone
	})
	return alone
}

func linkedFrom(e ast.Expr) (ast.Expr, bool) {
	switch e.Kind() {
	case ast.KindArrayDimFetch:
		return ast.Narrow[ast.ArrayDimFetch](e).Array(), true
	case ast.KindPropertyFetch:
		return ast.Narrow[ast.PropertyFetch](e).Object(), true
	}
	return e, false
}

// innermost gives the smallest node of the kinds that covers a place.
func (c evaluatedCode) innermost(at ast.Span, kinds ...ast.Kind) (ast.Node, bool) {
	var found ast.Node
	ast.Walk(c.tree.Program(), func(n ast.Node) bool {
		if n.Kind() == ast.KindProgram {
			return true
		}
		if !n.Span().Covers(at) {
			return false
		}
		if slices.Contains(kinds, n.Kind()) {
			found = n
		}
		return true
	})
	return found, !found.IsNil()
}

// valueWritten tells whether the value of a property, a constant or a parameter names no
// constant, for which PHP waits until the value is used.
func valueWritten(code evaluatedCode, at ast.Span) bool {
	declaring, ok := code.innermost(at, ast.KindProperty, ast.KindClassConst, ast.KindParam)
	if !ok {
		return false
	}
	written := true
	ast.Walk(declaring, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassConstFetch:
			written = false
		case ast.KindConstFetch:
			text := n.Span().Text(code.src)
			written = written && (strings.EqualFold(text, token.TextNull) || strings.EqualFold(text, token.TextTrue) || strings.EqualFold(text, token.TextFalse))
		}
		return written
	})
	return written
}

// ownAttribute tells whether an attribute is one of PHP itself: only of those it reads the
// targets when it compiles, unless it is told to wait. That some classes cannot take
// #[Attribute], which targets them, it reads there from 8.5 on.
func ownAttribute(code evaluatedCode, at ast.Span) bool {
	class, ok := code.ownAttributeAt(at)
	if !ok || code.delaysTargets() {
		return false
	}
	on, _ := code.innermost(at, attributed...)
	return !strings.EqualFold(class, token.TextAttributeClass) || code.around.Version() >= token.PHP85 || !classLike(on.Kind())
}

// attributed are the declarations that take attributes.
var attributed = []ast.Kind{
	ast.KindArrowFunction, ast.KindClassConst, ast.KindClassDecl, ast.KindClosure, ast.KindConst, ast.KindEnumCase, ast.KindEnumDecl, ast.KindFunctionDecl,
	ast.KindInterfaceDecl, ast.KindMethod, ast.KindParam, ast.KindProperty, ast.KindPropertyHook, ast.KindTraitDecl,
}

func classLike(k ast.Kind) bool {
	switch k {
	case ast.KindClassDecl, ast.KindEnumDecl, ast.KindInterfaceDecl, ast.KindTraitDecl:
		return true
	}
	return false
}

func (c evaluatedCode) ownAttributeAt(at ast.Span) (class string, ok bool) {
	n, ok := c.innermost(at, ast.KindAttribute)
	if !ok {
		return token.TextNone, false
	}
	ref, ok := codex.ClassNamed(ast.Narrow[ast.Attribute](n).Name(), codex.Source{Text: c.src, Names: c.names})
	if !ok {
		return token.TextNone, false
	}
	k, ok := c.around.Class(lexer.TrimLeadingSeparator(ref.Name))
	if !ok || !c.around.Builtin(k.Decl().File()) {
		return token.TextNone, false
	}
	return k.Name(), true
}

func (c evaluatedCode) delaysTargets() bool {
	delays := false
	ast.Walk(c.tree.Program(), func(n ast.Node) bool {
		if n.Kind() == ast.KindAttribute && !delays {
			class, ok := c.ownAttributeAt(n.Span())
			delays = ok && strings.EqualFold(class, token.TextDelayedTargets)
		}
		return !delays
	})
	return delays
}

func onMethod(code evaluatedCode, at ast.Span) bool {
	_, ok := code.innermost(at, ast.KindMethod)
	return ok
}

// returnedByStatement tells whether a value is returned by a statement: an arrow function that
// never returns only fails when it does.
func returnedByStatement(code evaluatedCode, at ast.Span) bool {
	in, ok := code.innermost(at, ast.KindReturn, ast.KindArrowFunction)
	return ok && in.Kind() == ast.KindReturn
}

// inNamedFunction tells whether a place is in a function that nothing can bind to a class.
func inNamedFunction(code evaluatedCode, at ast.Span) bool {
	in, ok := code.innermost(at, ast.KindFunctionDecl, ast.KindClosure, ast.KindArrowFunction, ast.KindClassDecl)
	return ok && in.Kind() == ast.KindFunctionDecl
}
