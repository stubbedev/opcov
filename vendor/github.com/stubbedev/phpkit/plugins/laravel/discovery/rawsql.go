package discovery

import (
	"iter"
	"slices"
	"strings"

	"github.com/ajitpratap0/GoSQLX/pkg/highlight"
	sqlast "github.com/ajitpratap0/GoSQLX/pkg/sql/ast"
	"github.com/ajitpratap0/GoSQLX/pkg/sql/keywords"
	"github.com/ajitpratap0/GoSQLX/pkg/sql/parser"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	statementMethod       = "statement"
	unpreparedMethod      = "unprepared"
	affectingMethod       = "affectingstatement"
	schemaParamQuery      = "query"
	sqlAlter              = "ALTER"
	sqlCreate             = "CREATE"
	sqlDrop               = "DROP"
	sqlRename             = "RENAME"
	sqlTable              = "TABLE"
	sqlQualifier          = "."
	sqlStatementSeparator = string(rune(token.CharSemicolon))
)

// sqlDialects are those of the databases that Laravel supports, as a migration
// does not say which one it runs on.
var sqlDialects = [...]keywords.SQLDialect{keywords.DialectMySQL, keywords.DialectPostgreSQL, keywords.DialectSQLite, keywords.DialectSQLServer}

func (r *migrationReader) rawStatement(name ast.Expr, args ast.ArgList) {
	method := strings.ToLower(r.f.Identifier(name))
	switch method {
	case statementMethod, unpreparedMethod, affectingMethod:
	default:
		return
	}
	query, ok := args.Find(0, schemaParamQuery, r.f.Src)
	if !ok {
		return
	}
	if method == unpreparedMethod {
		r.rawScript(query)
		return
	}
	if _, readable := r.f.Text(query); readable || mayDefineSchema(r.leadingText(query)) {
		r.rawScript(query)
	}
}

func (r *migrationReader) rawScript(query ast.Expr) {
	text, ok := r.f.Text(query)
	if !ok {
		r.emit(op{kind: opUnknownSchema})
		return
	}
	if script, ok := parseSQL(text); ok {
		r.rawDefinitions(script)
		return
	}
	for statement := range statements(text) {
		if script, ok := parseSQL(statement); ok {
			r.rawDefinitions(script)
		} else if mayDefineSchema(statement) && namesTable(statement) {
			r.emit(op{kind: opUnknownSchema})
		}
	}
}

// statements are the parts of a script between its semicolons.
func statements(script string) iter.Seq[string] {
	return func(yield func(string) bool) {
		start := 0
		for _, span := range highlight.Spans(script) {
			if script[span.Start:span.End] != sqlStatementSeparator {
				continue
			}
			if !yield(script[start:span.Start]) {
				return
			}
			start = span.End
		}
		yield(script[start:])
	}
}

func parseSQL(text string) (*sqlast.AST, bool) {
	for _, dialect := range sqlDialects {
		if script, err := parser.ParseWithDialect(text, dialect); err == nil {
			return script, true
		}
	}
	return nil, false
}

func (r *migrationReader) leadingText(x ast.Expr) string {
	switch x.Kind() {
	case ast.KindBinary:
		if b := ast.Narrow[ast.Binary](x); b.Op() == token.Dot {
			return r.leadingText(b.Left())
		}
	case ast.KindInterpolatedString:
		if first := ast.Narrow[ast.InterpolatedString](x).Parts().At(0); first.Kind() == ast.KindStringPart {
			return first.Span().Text(r.f.Src)
		}
	}
	text, _ := r.literal(x)
	return text
}

// mayDefineSchema tells whether SQL that is cut off or cannot be parsed starts
// like a statement that changes the schema, or starts unreadably.
func mayDefineSchema(text string) bool {
	for _, span := range highlight.Spans(text) {
		switch span.Category {
		case highlight.Comment:
			continue
		case highlight.Error:
			return true
		}
		switch strings.ToUpper(text[span.Start:span.End]) {
		case sqlAlter, sqlCreate, sqlDrop, sqlRename:
			return true
		}
		return false
	}
	return true
}

func namesTable(text string) bool {
	return slices.ContainsFunc(highlight.Spans(text), func(span highlight.Span) bool {
		return span.Category == highlight.Error || strings.EqualFold(text[span.Start:span.End], sqlTable)
	})
}

func (r *migrationReader) rawDefinitions(script *sqlast.AST) {
	for _, statement := range script.Statements {
		switch s := statement.(type) {
		case *sqlast.AlterStatement:
			switch {
			case s.Type != sqlast.AlterTypeTable:
			case slices.ContainsFunc(s.Operations, renamesTable):
				r.emit(op{kind: opUnknownSchema})
			default:
				r.rawTable(s.Name)
			}
		case *sqlast.CreateTableStatement:
			r.rawTable(s.Name)
		case *sqlast.DropStatement:
			if strings.EqualFold(s.ObjectType, sqlTable) {
				for _, table := range s.Names {
					r.rawTable(table)
				}
			}
		case *sqlast.UtilityStatement:
			if strings.EqualFold(s.Kind, sqlRename) {
				r.emit(op{kind: opUnknownSchema})
			}
		}
	}
}

func renamesTable(o sqlast.AlterOperation) bool {
	alter, ok := o.(*sqlast.AlterTableOperation)
	return ok && alter.Type == sqlast.RenameTable
}

func (r *migrationReader) rawTable(name string) {
	r.emit(op{kind: opRawTable, table: strings.Clone(name[strings.LastIndex(name, sqlQualifier)+1:])})
}
