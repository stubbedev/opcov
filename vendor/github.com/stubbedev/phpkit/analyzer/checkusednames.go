package analyzer

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgBuiltinFunction   = "PHP has a function %s, so it cannot be declared"
	msgBuiltinClass      = "PHP has a class %s, so it cannot be declared"
	msgBuiltinConstant   = "PHP has a constant %s, so it cannot be declared"
	msgCustomAssert      = "assert() cannot be declared, because PHP compiles calls of it specially"
	msgCustomAutoload    = "__autoload() cannot be declared, because PHP no longer calls it: use spl_autoload_register()"
	msgConstantKept      = "constant %s is already defined, so PHP warns and keeps its first value"
	msgDuplicateFunction = "function %s is already declared in this file"
	msgDeclaredByFile    = "%s cannot be declared when this runs, because the code around it declares it too"
	msgNameInUse         = "%s cannot be declared, because the name is already in use"
	msgImportInUse       = "%s cannot be imported, because the name is already in use"
)

const classAliasName = 1

var usedNameCodes = codes(DuplicateDeclaration, DuplicateFunction, RefusedByPHP)

type nameSpace uint8

const (
	classNames nameSpace = iota
	functionNames
	constNames
)

func (s nameSpace) compare(a, b string) int {
	if s == constNames {
		return strings.Compare(a, b)
	}
	return token.CompareFoldASCII(a, b)
}

func importedSpace(use ast.Use, item ast.UseItem) nameSpace {
	for _, kind := range [...]token.Kind{use.Token(), item.Token()} {
		switch kind {
		case token.Function:
			return functionNames
		case token.Const:
			return constNames
		}
	}
	return classNames
}

type nameOrigin uint8

const (
	// nameImported is an import of a name of another namespace.
	nameImported nameOrigin = iota
	// nameOwnImport imports the name a declaration here would have anyway.
	nameOwnImport
	nameDeclared
	// nameNested is declared inside another statement, so maybe never. A constant
	// of a namespace with capitals counts as one, since PHP only compares constants
	// with later imports under the lowercase name of the namespace.
	nameNested
	// nameInBody is declared whenever the function around it runs.
	nameInBody
)

func (o nameOrigin) imports() bool { return o == nameImported || o == nameOwnImport }

type usedName struct {
	name   string
	at     ast.Span
	space  nameSpace
	origin nameOrigin
}

func (a *Analyzer) namesInUse(program ast.Program) {
	if !a.enabled.intersects(usedNameCodes) {
		return
	}
	scope := nameScope{end: program.Span().End}
	a.usedNames = a.usedNames[:0]
	a.refusedFunctions()
	a.straightEnd = program.Span().End
	if start, ok := a.mayLeave(program.Stmts()); ok {
		a.straightEnd = start
	}
	for _, st := range program.Stmts().All() {
		ns, ok := ast.As[ast.Namespace](st)
		if !ok {
			if scope.namespace == token.TextNone {
				a.redeclaredBuiltin(st)
			}
			scope.imports = a.usedName(st, scope.namespace) || scope.imports
			continue
		}
		a.repeatedNames(scope.until(ns.Span().Start))
		scope = nameScope{start: ns.Span().Start, end: scope.end}
		if !ns.Name().IsNil() {
			scope.namespace = ns.Name().Span().Text(a.src.Text)
		}
		for _, inner := range ns.Stmts().All() {
			if scope.namespace == token.TextNone {
				a.redeclaredBuiltin(inner)
			}
			scope.imports = a.usedName(inner, scope.namespace) || scope.imports
		}
	}
	a.repeatedNames(scope)
}

// nameScope is the part of a file whose names must not repeat.
type nameScope struct {
	namespace  string
	start, end uint32
	imports    bool
}

func (s nameScope) until(end uint32) nameScope {
	s.end = end
	return s
}

func (s nameScope) holds(at ast.Span) bool { return s.start <= at.Start && at.End <= s.end }

// usedName collects the names a statement uses up and reports whether it imports
// them.
func (a *Analyzer) usedName(st ast.Stmt, namespace string) bool {
	switch st.Kind() {
	case ast.KindUse:
		use := ast.Narrow[ast.Use](st)
		for _, item := range use.Items().All() {
			a.usedNames = append(a.usedNames, a.importedName(use, item, namespace))
		}
		return true
	case ast.KindConst:
		origin := nameNested
		if namespace == strings.ToLower(namespace) {
			origin = nameDeclared
		}
		for _, item := range ast.Narrow[ast.Const](st).Items().All() {
			a.usedNames = append(a.usedNames, usedName{name: item.Name().Span().Text(a.src.Text), at: item.Name().Span(), space: constNames, origin: origin})
		}
	case ast.KindFunctionDecl:
		a.declaredName(st, nameDeclared)
		a.namesInBody(ast.Narrow[ast.FunctionDecl](st).Body())
	case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		a.declaredName(st, nameDeclared)
		decl, _ := symbols.ClassDeclOf(st.Node())
		for _, m := range decl.Members.All() {
			if method, ok := ast.As[ast.Method](m); ok {
				a.namesInBody(method.Body())
			}
		}
	}
	return false
}

func (a *Analyzer) declaredName(st ast.Stmt, origin nameOrigin) {
	var name ast.Identifier
	space := classNames
	if fn, ok := ast.As[ast.FunctionDecl](st); ok {
		name, space = fn.Name(), functionNames
	} else if decl, ok := symbols.ClassDeclOf(st.Node()); ok {
		name = decl.Name
	}
	if !name.IsNil() {
		a.usedNames = append(a.usedNames, usedName{name: name.Span().Text(a.src.Text), at: name.Span(), space: space, origin: origin})
	}
}

func (a *Analyzer) namesInBody(body ast.Block) {
	if body.IsNil() || !a.enabled.has(RefusedByPHP) {
		return
	}
	end := body.Span().End
	if start, ok := a.mayLeave(body.Stmts()); ok {
		end = start
	}
	for _, st := range body.Stmts().All() {
		if st.Span().Start >= end {
			return
		}
		a.declaredName(st, nameInBody)
	}
}

func (a *Analyzer) refusedFunctions() {
	for fn := range a.file.Functions() {
		switch at := fn.NameSpan(); {
		case a.refusesAssert(at.Text(a.src.Text)):
			a.breach(DuplicateFunction, at, msgCustomAssert)
		case a.cb.Version() >= token.PHP80 && token.EqualFoldASCII(fn.Name(), token.TextAutoload):
			a.breach(DuplicateFunction, at, msgCustomAutoload)
		}
	}
}

func (a *Analyzer) refusesAssert(name string) bool {
	return a.cb.Version() >= token.PHP80 && token.EqualFoldASCII(name, token.TextAssert)
}

func (a *Analyzer) mayLeave(stmts ast.Nodes[ast.Stmt]) (start uint32, found bool) {
	for _, st := range stmts.All() {
		switch st.Kind() {
		case ast.KindUse, ast.KindDeclare, ast.KindConst, ast.KindFunctionDecl, ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			continue
		case ast.KindNamespace:
			if start, found := a.mayLeave(ast.Narrow[ast.Namespace](st).Stmts()); found {
				return start, true
			}
			continue
		case ast.KindExprStmt:
			if a.defines(ast.Narrow[ast.ExprStmt](st).Expr()) {
				continue
			}
		}
		return st.Span().Start, true
	}
	return 0, false
}

func (a *Analyzer) defines(e ast.Expr) bool {
	call, ok := ast.As[ast.Call](e)
	if !ok {
		return false
	}
	name, ok := ast.As[ast.ConstFetch](call.Callee())
	return ok && token.EqualFoldASCII(lexer.TrimLeadingSeparator(name.Name().Span().Text(a.src.Text)), token.TextDefine)
}

func (a *Analyzer) runsStraight(at ast.Span) bool {
	return a.fn.body.IsNil() && at.Start < a.straightEnd
}

// redeclaredBuiltin reports a global declaration with the name of a builtin that
// no build of PHP lacks. PHP declares functions before it runs the file, but a
// class or a constant only when it gets there.
func (a *Analyzer) redeclaredBuiltin(st ast.Stmt) {
	switch st.Kind() {
	case ast.KindFunctionDecl:
		at := ast.Narrow[ast.FunctionDecl](st).Name().Span()
		name := at.Text(a.src.Text)
		if !builtins.PermanentFunction(name) || a.refusesAssert(name) {
			return
		}
		for fn := range a.cb.Builtins().Functions() {
			if token.EqualFoldASCII(fn.Name(), name) {
				a.breach(DuplicateFunction, at, msgBuiltinFunction, fn.Name())
				return
			}
		}
	case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
		decl, _ := symbols.ClassDeclOf(st.Node())
		if !a.runsStraight(st.Span()) || !builtins.PermanentClass(decl.Name.Span().Text(a.src.Text)) {
			return
		}
		at := decl.Name.Span()
		for k := range a.cb.Builtins().Classes() {
			if token.EqualFoldASCII(k.Name(), at.Text(a.src.Text)) {
				a.breach(DuplicateDeclaration, at, msgBuiltinClass, k.Name())
				return
			}
		}
	case ast.KindConst:
		if !a.runsStraight(st.Span()) {
			return
		}
		for _, item := range ast.Narrow[ast.Const](st).Items().All() {
			if at := item.Name().Span(); a.permanentConstant(at.Text(a.src.Text)) {
				a.breach(DuplicateDeclaration, at, msgBuiltinConstant, at.Text(a.src.Text))
			}
		}
	}
}

func (a *Analyzer) permanentConstant(name string) bool {
	if !builtins.PermanentConstant(name) {
		return false
	}
	for k := range a.cb.Builtins().Constants() {
		if k.Name() == name {
			return true
		}
	}
	return false
}

// repeatedInBlock reports functions and classes that a block declares twice. The
// names at the top of a file are compared by namesInUse.
func (a *Analyzer) repeatedInBlock(stmts ast.Nodes[ast.Stmt]) {
	if !a.enabled.intersects(usedNameCodes) {
		return
	}
	a.usedNames = a.usedNames[:0]
	for _, st := range stmts.All() {
		if st.Kind() != ast.KindUse && st.Kind() != ast.KindConst {
			a.usedName(st, token.TextNone)
		}
	}
	if len(a.usedNames) > 1 {
		a.repeatedNames(nameScope{})
	}
}

func (a *Analyzer) nestedNames(scope nameScope) {
	top := a.usedNames
	add := func(at ast.Span, space nameSpace) {
		if at != (ast.Span{}) && scope.holds(at) && !slices.ContainsFunc(top, func(u usedName) bool { return u.at == at && u.origin != nameInBody }) {
			a.usedNames = append(a.usedNames, usedName{name: at.Text(a.src.Text), at: at, space: space, origin: nameNested})
		}
	}
	for c := range a.file.Classes() {
		add(c.NameSpan(), classNames)
	}
	for fn := range a.file.Functions() {
		add(fn.NameSpan(), functionNames)
	}
}

func (a *Analyzer) importedName(use ast.Use, item ast.UseItem, namespace string) usedName {
	full := lexer.TrimLeadingSeparator(item.Name().Span().Text(a.src.Text))
	if !use.Prefix().IsNil() {
		full = lexer.TrimLeadingSeparator(use.Prefix().Span().Text(a.src.Text)) + token.TextNamespaceSeparator + full
	}
	space := importedSpace(use, item)
	if space == classNames {
		a.importedCase(full, item.Span())
	}
	last := strings.LastIndexByte(full, token.CharBackslash) + 1
	name, origin := full[last:], nameImported
	if !item.Alias().IsNil() {
		name = item.Alias().Span().Text(a.src.Text)
	}
	if strings.EqualFold(strings.TrimSuffix(full[:last], token.TextNamespaceSeparator), namespace) && space.compare(full[last:], name) == 0 {
		origin = nameOwnImport
	}
	return usedName{name: name, at: item.Span(), space: space, origin: origin}
}

func (a *Analyzer) repeatedNames(scope nameScope) {
	if scope.imports {
		a.nestedNames(scope)
	}
	used := a.usedNames
	a.usedNames = used[:0]
	slices.SortFunc(used, func(x, y usedName) int {
		return cmp.Or(cmp.Compare(x.space, y.space), x.space.compare(x.name, y.name), cmp.Compare(x.at.Start, y.at.Start))
	})
	for from := 0; from < len(used); {
		to := from + 1
		for to < len(used) && used[to].space == used[from].space && used[from].space.compare(used[to].name, used[from].name) == 0 {
			to++
		}
		for i, u := range used[from:to] {
			for _, earlier := range used[from : from+i] {
				if a.repeatedName(u, earlier) {
					break
				}
			}
		}
		from = to
	}
}

func (a *Analyzer) repeatedName(u, earlier usedName) bool {
	switch {
	case u.origin == nameInBody && earlier.origin == nameDeclared:
		a.breach(RefusedByPHP, u.at, msgDeclaredByFile, u.name)
	case u.origin == nameDeclared && earlier.origin == nameInBody:
		a.breach(RefusedByPHP, earlier.at, msgDeclaredByFile, earlier.name)
		return false
	case u.origin == nameInBody, earlier.origin == nameInBody:
		return false
	case u.space == constNames && !u.origin.imports() && !earlier.origin.imports():
		a.breach(RefusedByPHP, u.at, msgConstantKept, u.name)
	case u.origin.imports() && earlier.origin.imports(), u.origin == nameImported && earlier.origin == nameDeclared:
		a.breach(DuplicateDeclaration, u.at, msgImportInUse, u.name)
	case u.origin.imports(), earlier.origin == nameOwnImport, earlier.origin == nameNested, u.origin == nameNested && earlier.origin == nameDeclared:
		return false
	case u.space == functionNames && earlier.origin == nameDeclared:
		a.breach(DuplicateFunction, u.at, msgDuplicateFunction, u.name)
	default:
		a.breach(DuplicateDeclaration, u.at, msgNameInUse, u.name)
	}
	return true
}

type classAliasChecking struct{}

func (classAliasChecking) Callees() []Callee { return []Callee{{Name: token.TextClassAlias}} }

func (classAliasChecking) CheckCall(c Call) {
	if len(c.Args) <= classAliasName {
		return
	}
	if alias, ok := c.from.classFetched(c.args[classAliasName].value); ok {
		c.from.checkAliasExists(alias, c.args[classAliasName].span)
	}
	if name := c.Args[classAliasName]; name.Kind() == types.KindStringLit {
		c.checkAliasName(name.Literal())
	}
}

func (a *Analyzer) checkAliasExists(alias string, at ast.Span) {
	if k, known := a.classNamed(alias); known && !strings.EqualFold(k.Name(), alias) && !a.infersAsPsalm() {
		a.report(named(NonExistentClass, at, alias))
	}
}

func (c Call) checkAliasName(alias string) {
	if name := lexer.LastSegment(alias); token.IsReservedClassName(name, c.from.cb.Version()) {
		c.Report(InvalidClassAlias, classAliasName, name)
	}
}
