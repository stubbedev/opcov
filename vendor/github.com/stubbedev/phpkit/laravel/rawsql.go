package laravel

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const (
	statementMethod         = "statement"
	unpreparedMethod        = "unprepared"
	affectingMethod         = "affectingstatement"
	schemaParamQuery        = "query"
	sqlAlter                = "ALTER"
	sqlCreate               = "CREATE"
	sqlDrop                 = "DROP"
	sqlRename               = "RENAME"
	sqlTable                = "TABLE"
	sqlRenamedParts         = "|COLUMN|INDEX|KEY|CONSTRAINT|"
	sqlListSeparator        = ","
	sqlStatementSeparator   = string(rune(token.CharSemicolon))
	sqlQualifier            = "."
	sqlNameQuotes           = "`\"[]"
	sqlNameEnd              = "(,"
	sqlLineComment          = "--"
	sqlCommentOpen          = "/*"
	sqlCommentClose         = "*/"
	sqlSpace                = " "
	sqlWordsBeforeTableName = "|TEMPORARY|TEMP|UNLOGGED|GLOBAL|LOCAL|IF|NOT|EXISTS|ONLY|OR|REPLACE|"
	sqlWordSeparator        = "|"
)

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
	verb := strings.Fields(withoutSQLComments(r.leadingText(query)))
	if _, readable := r.f.Text(query); readable || len(verb) == 0 || definesSchema(verb[0]) {
		r.rawScript(query)
	}
}

func (r *migrationReader) rawScript(query ast.Expr) {
	if text, ok := r.f.Text(query); ok {
		for statement := range strings.SplitSeq(withoutSQLComments(text), sqlStatementSeparator) {
			r.rawDefinition(strings.Fields(statement))
		}
		return
	}
	r.emit(op{kind: opUnknownSchema})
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

func definesSchema(verb string) bool {
	switch strings.ToUpper(verb) {
	case sqlAlter, sqlCreate, sqlDrop, sqlRename:
		return true
	}
	return false
}

func (r *migrationReader) rawDefinition(words []string) {
	if len(words) == 0 || !definesSchema(words[0]) {
		return
	}
	named := afterTableWord(words[1:])
	switch {
	case len(named) == 0:
	case strings.EqualFold(words[0], sqlRename), renamesTable(named):
		r.emit(op{kind: opUnknownSchema})
	case strings.EqualFold(words[0], sqlDrop):
		for table := range strings.SplitSeq(strings.Join(named, sqlSpace), sqlListSeparator) {
			r.rawTable(strings.Fields(table))
		}
	default:
		r.rawTable(named)
	}
}

func (r *migrationReader) rawTable(named []string) {
	if len(named) > 0 {
		r.emit(op{kind: opRawTable, table: strings.Clone(sqlTableName(named[0]))})
	}
}

func afterTableWord(words []string) []string {
	for i, word := range words {
		if strings.EqualFold(word, sqlTable) {
			return withoutModifiers(words[i+1:])
		}
		if !hasSQLWord(sqlWordsBeforeTableName, word) {
			return nil
		}
	}
	return nil
}

func withoutModifiers(words []string) []string {
	for len(words) > 0 && hasSQLWord(sqlWordsBeforeTableName, words[0]) {
		words = words[1:]
	}
	return words
}

func renamesTable(words []string) bool {
	for i, word := range words[:len(words)-1] {
		if strings.EqualFold(word, sqlRename) && !hasSQLWord(sqlRenamedParts, words[i+1]) {
			return true
		}
	}
	return false
}

func hasSQLWord(words, word string) bool {
	return strings.Contains(words, sqlWordSeparator+strings.ToUpper(word)+sqlWordSeparator)
}

func sqlTableName(word string) string {
	if end := strings.IndexAny(word, sqlNameEnd); end >= 0 {
		word = word[:end]
	}
	return strings.Trim(word[strings.LastIndex(word, sqlQualifier)+1:], sqlNameQuotes)
}

func withoutSQLComments(text string) string {
	var b strings.Builder
	for {
		line, block := strings.Index(text, sqlLineComment), strings.Index(text, sqlCommentOpen)
		start, end := line, token.TextNewline
		if line < 0 || block >= 0 && block < line {
			start, end = block, sqlCommentClose
		}
		if start < 0 {
			b.WriteString(text)
			return b.String()
		}
		b.WriteString(text[:start])
		b.WriteString(sqlSpace)
		_, rest, _ := strings.Cut(text[start:], end)
		text = rest
	}
}
