package outcomes

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/laravel"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
)

const (
	upMethod     = "up"
	downMethod   = "down"
	schemaFacade = `Illuminate\Support\Facades\Schema`
	createTable  = "create"
	changeTable  = "table"

	tablePosition     = 0
	blueprintPosition = 1
)

var migrationLoaders = []string{"loadmigrationsfrom", "migrator"}

type migration struct{ path, src string }

type migrated struct {
	schema laravel.Schema
	files  []migration
}

func unknownKeys(string) (laravel.ModelKey, laravel.Presence) {
	return laravel.ModelKey{}, laravel.Unknown
}

func readMigrated(x *index.Index) migrated {
	for _, source := range slices.Concat(x.Sources(), x.ProviderSources()) {
		text := strings.ToLower(source.Src)
		if slices.ContainsFunc(migrationLoaders, func(loader string) bool { return strings.Contains(text, loader) }) {
			return migrated{}
		}
	}
	return migratedFrom(x.Project().FS(), laravel.MigrationsDir(x.Project().Autoload().Dir()))
}

func migratedFrom(fsys fs.FS, dir string) migrated {
	files, err := migrationsIn(fsys, dir)
	if err != nil {
		return migrated{}
	}
	read, err := laravel.ReadMigrations(fsys, dir)
	if err != nil {
		return migrated{}
	}
	return migrated{schema: read.Schema(unknownKeys), files: files}
}

func migrationsIn(fsys fs.FS, dir string) ([]migration, error) {
	var files []migration
	var unread error
	err := hostfs.Walk(fsys, dir, func(path string, isDir bool) bool {
		if isDir || unread != nil || !strings.EqualFold(filepath.Ext(path), token.TextSourceExtension) {
			return true
		}
		src, err := hostfs.ReadString(fsys, path)
		unread = err
		files = append(files, migration{path: path, src: src})
		return true
	})
	if err != nil {
		return nil, err
	}
	return files, unread
}

func (m migrated) integer(table, column string) (nullable, isInteger bool) {
	declared, presence := m.schema.Column(table, column)
	if presence != laravel.Present || declared.Type != laravel.ColumnInt && declared.Type != laravel.ColumnNonNegativeInt {
		return false, false
	}
	return declared.Nullable, !slices.ContainsFunc(m.files, func(file migration) bool { return !file.declaresPlainly(column) })
}

func (m migration) declaresPlainly(column string) bool {
	if !names(m.src, column) {
		return true
	}
	plain := false
	err := phpfile.Inspect(m.path, m.src, func(file *phpfile.File) {
		plain = len(file.Tree.Errors) == 0 && !namedElsewhere(file, column, plainDefinitions(file))
	})
	return err == nil && plain
}

func namedElsewhere(file *phpfile.File, column string, definitions []ast.Span) bool {
	found := false
	ast.Walk(file.Tree.Program().Node(), func(n ast.Node) bool {
		if method, isMethod := ast.As[ast.Method](n); isMethod && strings.EqualFold(method.Name().Span().Text(file.Src), downMethod) {
			return false
		}
		if slices.Contains(definitions, n.Span()) {
			return false
		}
		isText := n.Kind() == ast.KindLiteral || n.Kind() == ast.KindStringPart
		found = found || isText && names(n.Span().Text(file.Src), column)
		return !found
	})
	return found
}

func plainDefinitions(file *phpfile.File) []ast.Span {
	var definitions []ast.Span
	ast.Walk(file.Tree.Program().Node(), func(n ast.Node) bool {
		method, isMethod := ast.As[ast.Method](n)
		if !isMethod {
			return true
		}
		if strings.EqualFold(method.Name().Span().Text(file.Src), upMethod) && !method.Body().IsNil() {
			for _, stmt := range method.Body().Stmts().All() {
				definitions = append(definitions, blueprintCalls(file, stmt)...)
			}
		}
		return false
	})
	return definitions
}

func blueprintCalls(file *phpfile.File, stmt ast.Stmt) []ast.Span {
	expression, isExpression := ast.As[ast.ExprStmt](stmt)
	if !isExpression {
		return nil
	}
	call, isCall := ast.As[ast.StaticCall](expression.Expr())
	if !isCall || !strings.EqualFold(file.ClassName(call.Class()), schemaFacade) {
		return nil
	}
	if name := file.Identifier(call.Name()); name != createTable && name != changeTable {
		return nil
	}
	args := call.Args().Args()
	if args.Len() <= blueprintPosition || anyOf(args, func(arg ast.Arg) bool { return arg.Unpack() || !arg.Name().IsNil() }) {
		return nil
	}
	if _, isLiteral := ast.StringValue(args.At(tablePosition).Value(), file.Src); !isLiteral {
		return nil
	}
	closure, isClosure := ast.As[ast.Closure](args.At(blueprintPosition).Value())
	if !isClosure || closure.Params().Len() == 0 {
		return nil
	}
	blueprint := file.Variable(closure.Params().At(0).Var())
	var calls []ast.Span
	for _, defining := range closure.Body().Stmts().All() {
		if definition, isDefinition := ast.As[ast.ExprStmt](defining); isDefinition && calledOn(file, definition.Expr(), blueprint) {
			calls = append(calls, definition.Span())
		}
	}
	return calls
}

func calledOn(file *phpfile.File, e ast.Expr, variable string) bool {
	for {
		call, isCall := ast.As[ast.MethodCall](e)
		if !isCall {
			break
		}
		e = call.Object()
	}
	v, isVariable := ast.As[ast.Variable](e)
	return isVariable && file.Variable(v) == variable
}

func names(text, column string) bool {
	for {
		at := strings.Index(text, column)
		if at < 0 {
			return false
		}
		end := at + len(column)
		if (at == 0 || !wordByte(text[at-1])) && (end == len(text) || !wordByte(text[end])) {
			return true
		}
		text = text[end:]
	}
}

func wordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}
