package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const withoutNulKey = "\\without nul\\"

func withoutNul(atom types.Type) bool {
	switch {
	case isTextLiteral(atom):
		return !strings.Contains(atom.Literal(), nulByte)
	case atom.Kind() == types.KindString:
		return numericString(atom)
	case atom.Kind() == types.KindClassStringLit:
		return true
	}
	return isScalarValue(atom)
}

func (a *Analyzer) keysWithoutNul(atom types.Type) bool {
	switch {
	case isArray(atom):
		key, value := a.keyValue(atom)
		return key.IsNil() || a.allOf(key, withoutNul) && a.allOf(value, a.keysWithoutNul)
	case atom.Kind() == types.KindNamed:
		k, ok := a.classNamed(atom.Class())
		return ok && !k.Extends(token.TextStdClass) && !k.Extends(token.TextMongoSerializable)
	}
	return isString(atom) || isClassString(atom) || atom.Kind() == types.KindEnumCase || isScalarValue(atom)
}

// documentsWithoutNul tells so of the options that are named in documents, by a shape
// where an option holds others.
func (a *Analyzer) documentsWithoutNul(documents, options types.Type) bool {
	if types.IsSealedShape(options) {
		for option := range options.Elems() {
			if !a.eachNamed(documents, option.Key(), func(document types.Type) bool { return a.documentWithoutNul(document, option.Value()) }) {
				return false
			}
		}
		return true
	}
	if !isArray(options) {
		return isNull(options) || a.keysWithoutNul(options)
	}
	key, value := a.keyValue(options)
	return key.IsNil() || a.eachNamed(documents, key, func(document types.Type) bool { return a.documentWithoutNul(document, value) })
}

func (a *Analyzer) documentWithoutNul(document, held types.Type) bool {
	if document.Kind() != types.KindShape {
		return a.allOf(held, a.keysWithoutNul)
	}
	return a.allOf(held, func(atom types.Type) bool { return a.documentsWithoutNul(document, atom) })
}

// eachNamed tells whether all of the documents that a key may name satisfy a condition.
func (a *Analyzer) eachNamed(documents, key types.Type, met func(document types.Type) bool) bool {
	for document := range documents.Elems() {
		other := func(atom types.Type) bool {
			return isInt(atom) || isTextLiteral(atom) && atom.Literal() != document.Key().Literal()
		}
		if !a.allOf(key, other) && !met(document.Value()) {
			return false
		}
	}
	return true
}

func refusesNul(p codex.Param) bool { return !p.Native().IsNil() }

func refusesNulInKeys(p codex.Param) bool { return isArray(p.Native()) }

func refusesNulInDocuments(p codex.Param) bool { return p.DocType().Kind() == types.KindShape }

func refusesNulInText(p codex.Param) bool { return refusesNul(p) && !refusesNulInKeys(p) }

func trueOnlyWithoutNul(handling codex.Member) bool {
	return handling.Native().Kind() == types.KindBool
}

func neverReturnsNul(handling codex.Member) bool {
	return handling.Native().Kind() == types.KindString
}

func returnsNulOnlyFromArguments(handling codex.Member) bool {
	return handling.Native().Kind() == types.KindUnion
}

func refusesAny(handling codex.Member, refuses func(codex.Param) bool) bool {
	for p := range handling.Params() {
		if refuses(p) {
			return true
		}
	}
	return false
}

func (c thrownCall) passesNul(handling codex.Member, refuses func(codex.Param) bool, lacksNul func(p codex.Param, atom types.Type) bool) bool {
	return refusesAny(handling, refuses) && !c.passes(func(c thrownCall) bool {
		at := 0
		for p := range handling.Params() {
			if refuses(p) && !c.absentOr(at, func(atom types.Type) bool { return lacksNul(p, atom) }) && !c.args[at].withoutNul {
				return false
			}
			at++
		}
		return true
	})
}

func (a *Analyzer) thrownForNul(handling codex.Member, c thrownCall, visit func(types.Type)) {
	if c.passesNul(handling, refusesNulInText, func(_ codex.Param, atom types.Type) bool { return withoutNul(atom) }) {
		visit(a.thrownOr(handling, token.TextValueError))
	}
	if c.passesNul(handling, refusesNulInKeys, func(_ codex.Param, atom types.Type) bool { return a.keysWithoutNul(atom) }) ||
		c.passesNul(handling, refusesNulInDocuments, func(p codex.Param, atom types.Type) bool { return a.documentsWithoutNul(p.DocType(), atom) }) {
		visit(c.class(token.TextMongoUnexpectedValue))
	}
}

func (a *Analyzer) followsNullBytes() bool { return a.enabled.has(UncaughtError) }

func (a *Analyzer) nullBytesOf(d declared) (codex.Member, bool) {
	if !d.ok || !a.followsNullBytes() || !a.cb.Builtin(d.member.File()) {
		return codex.Member{}, false
	}
	if d.kind == FunctionCall {
		return codex.NullBytes(token.TextNone, d.member.Name())
	}
	return codex.NullBytes(d.look.Declaring().Name(), d.look.Name())
}

func (a *Analyzer) nullBytesPassed(d declared, args []argument, s *scope) {
	handling, ok := a.nullBytesOf(d)
	if !ok {
		return
	}
	for i, arg := range args {
		p, ok := memberParam(handling, i, arg.name)
		switch {
		case ok && refusesNulInKeys(p):
			args[i].withoutNul = a.keysLackNul(arg.value, arg.typ, s)
		case ok && refusesNulInDocuments(p):
			args[i].withoutNul = a.documentsLackNul(p.DocType(), arg.value, arg.typ, s)
		default:
			args[i].withoutNul = a.lacksNul(arg.value, arg.typ, s)
		}
	}
}

func (a *Analyzer) nullBytesRefused(d declared, args []argument, s *scope) {
	handling, ok := a.nullBytesOf(d)
	if !ok || (thrownCall{from: a, args: args}).spread() {
		return
	}
	thrown := false
	at := 0
	for p := range handling.Params() {
		if at == len(args) {
			return
		}
		if (refusesNul(p) || refusesNulInDocuments(p)) && !args[at].withoutNul {
			if !thrown {
				a.mayThrow(s)
				thrown = true
			}
			if refusesNul(p) {
				a.limitTo(withoutNulKey, args[at].value, s)
			}
		}
		at++
	}
}

func (a *Analyzer) textStored(target, value ast.Expr, held types.Type, s *scope) {
	if a.followsNullBytes() && a.anyOf(held, isString) && !a.allOf(held, withoutNul) && a.lacksNul(value, held, s) {
		a.limitTo(withoutNulKey, target, s)
	}
}

func (a *Analyzer) narrowNullBytes(c ast.Expr, s *scope, truthy bool) {
	if !a.followsNullBytes() {
		return
	}
	name, args, ok := a.calledFunction(c)
	if !ok || args.Args().Len() == 0 {
		return
	}
	tested := args.Args().At(0).Value()
	if !truthy {
		if name == functionStrContains && args.Args().Len() > 1 && a.allOf(a.quietly(args.Args().At(1).Value(), s).typ, isNul) {
			a.limitTo(withoutNulKey, tested, s)
		}
		return
	}
	if handling, ok := codex.NullBytes(token.TextNone, name); ok && trueOnlyWithoutNul(handling) {
		a.limitTo(withoutNulKey, tested, s)
	}
}

func isNul(atom types.Type) bool { return isTextLiteral(atom) && atom.Literal() == nulByte }

func (a *Analyzer) lacksNul(e ast.Expr, held types.Type, s *scope) bool {
	if a.allOf(held, withoutNul) || a.holdsLimit(withoutNulKey, e, s) {
		return true
	}
	switch e.Kind() {
	case ast.KindMagicConst:
		return true
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](e)
		return as.Op() == token.Equals && a.lacksNul(as.Value(), held, s)
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		return arithmeticOperators[b.Op()] || joinsTexts(b) && a.partLacksNul(b.Left(), s) && a.partLacksNul(b.Right(), s)
	case ast.KindCast:
		c := ast.Narrow[ast.Cast](e)
		return c.Token() == token.IntCast || c.Token() == token.FloatCast || c.Token() == token.BoolCast || a.partLacksNul(c.Operand(), s)
	case ast.KindTernary:
		t := ast.Narrow[ast.Ternary](e)
		then := t.Then()
		if then.IsNil() {
			then = t.Cond()
		}
		return a.partLacksNul(then, s) && a.partLacksNul(t.Else(), s)
	case ast.KindInterpolatedString:
		for _, part := range ast.Narrow[ast.InterpolatedString](e).Parts().All() {
			if !a.partLacksNul(part, s) {
				return false
			}
		}
		return true
	case ast.KindCall:
		return a.resultLacksNul(e, s)
	}
	return false
}

func (a *Analyzer) keysLackNul(e ast.Expr, held types.Type, s *scope) bool {
	if a.allOf(held, a.keysWithoutNul) || a.holdsLimit(withoutNulKey, e, s) {
		return true
	}
	switch e.Kind() {
	case ast.KindArray:
		_, value := a.keyValue(held)
		harmless := a.allOf(value, a.keysWithoutNul)
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if key := item.Key(); !key.IsNil() && !a.partLacksNul(key, s) || !harmless && !a.keysLackNul(item.Value(), a.typeOfPart(item.Value(), s), s) {
				return false
			}
		}
		return true
	case ast.KindCast:
		operand := ast.Narrow[ast.Cast](e).Operand()
		return a.keysLackNul(operand, a.typeOfPart(operand, s), s)
	}
	return false
}

func (a *Analyzer) documentsLackNul(documents types.Type, e ast.Expr, held types.Type, s *scope) bool {
	if a.allOf(held, func(atom types.Type) bool { return a.documentsWithoutNul(documents, atom) }) || a.holdsLimit(withoutNulKey, e, s) {
		return true
	}
	options, ok := ast.As[ast.Array](e)
	if !ok {
		return false
	}
	for _, option := range options.Items().All() {
		if option.Unpack() {
			return false
		}
		key := option.Key()
		if key.IsNil() {
			continue
		}
		held := a.typeOfPart(option.Value(), s)
		if !a.eachNamed(documents, a.typeOfPart(key, s), func(document types.Type) bool { return a.documentLacksNul(document, option.Value(), held, s) }) {
			return false
		}
	}
	return true
}

func (a *Analyzer) documentLacksNul(document types.Type, e ast.Expr, held types.Type, s *scope) bool {
	if document.Kind() != types.KindShape {
		return a.keysLackNul(e, held, s)
	}
	return a.documentsLackNul(document, e, held, s)
}

func (a *Analyzer) partLacksNul(e ast.Expr, s *scope) bool {
	if e.Kind() == ast.KindStringPart {
		text, ok := lexer.UnescapeStringPart(e.Span().Text(a.src.Text))
		return ok && !strings.Contains(text, nulByte)
	}
	return a.lacksNul(e, a.typeOfPart(e, s), s)
}

func (a *Analyzer) typeOfPart(e ast.Expr, s *scope) types.Type {
	switch e.Kind() {
	case ast.KindVariable, ast.KindLiteral, ast.KindConstFetch, ast.KindClassConstFetch:
		return a.quietly(e, s).typ
	}
	if path, ok := a.pathOf(e); ok && !strings.Contains(path, token.TextLeftParen) {
		return a.quietly(e, s).typ
	}
	return types.Type{}
}

func joinsTexts(b ast.Binary) bool { return b.Op() == token.Dot || b.Op() == token.Coalesce }

func (a *Analyzer) resultLacksNul(call ast.Expr, s *scope) bool {
	name, args, ok := a.calledFunction(call)
	if !ok {
		return false
	}
	handling, ok := codex.NullBytes(token.TextNone, name)
	if !ok || neverReturnsNul(handling) || !returnsNulOnlyFromArguments(handling) {
		return ok && neverReturnsNul(handling)
	}
	for _, arg := range args.Args().All() {
		if arg.Unpack() || !a.partLacksNul(arg.Value(), s) {
			return false
		}
	}
	return !args.RestPlaceholder()
}
