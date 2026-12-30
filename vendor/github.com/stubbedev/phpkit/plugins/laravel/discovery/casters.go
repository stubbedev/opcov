package discovery

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
)

const (
	ClassAsArrayObject          = `Illuminate\Database\Eloquent\Casts\AsArrayObject`
	ClassAsBinary               = `Illuminate\Database\Eloquent\Casts\AsBinary`
	ClassAsCollection           = `Illuminate\Database\Eloquent\Casts\AsCollection`
	ClassAsEncryptedArrayObject = `Illuminate\Database\Eloquent\Casts\AsEncryptedArrayObject`
	ClassAsEncryptedCollection  = `Illuminate\Database\Eloquent\Casts\AsEncryptedCollection`
	ClassAsEnumArrayObject      = `Illuminate\Database\Eloquent\Casts\AsEnumArrayObject`
	ClassAsEnumCollection       = `Illuminate\Database\Eloquent\Casts\AsEnumCollection`
	ClassAsStringable           = `Illuminate\Database\Eloquent\Casts\AsStringable`

	ofBuilder       = "of"
	usingBuilder    = "using"
	nullableBuilder = "nullable"
	uuidBuilder     = "uuid"
	ulidBuilder     = "ulid"

	classParam  = "class"
	mapParam    = "map"
	formatParam = "format"

	CastSeparator         = ":"
	CastArgumentSeparator = ","
	callableSeparator     = "@"
	callableLen           = 2
	literalPart           = -1
)

// CasterCall is a call that makes the cast of an attribute.
type CasterCall struct {
	Class  string
	Method string
	Cast   string
}

type casterBuilder struct {
	class, method string
}

type casterPart struct {
	param    string
	at       int
	text     string
	optional bool
	callable bool
}

type casterForm struct {
	builder casterBuilder
	parts   []casterPart
}

var casterBuilders = func() map[casterBuilder]casterForm {
	enumClass := []casterPart{{param: classParam}}
	collection := map[string][]casterPart{
		ofBuilder:       {{at: literalPart}, {param: mapParam, callable: true}},
		usingBuilder:    {{param: classParam}, {param: mapParam, at: 1, optional: true, callable: true}},
		nullableBuilder: {{param: classParam, optional: true}, {param: mapParam, at: 1, optional: true, callable: true}, {at: literalPart, text: nullableBuilder}},
	}
	builders := map[casterBuilder][]casterPart{
		{ClassAsEnumCollection, ofBuilder}:         enumClass,
		{ClassAsEnumArrayObject, ofBuilder}:        enumClass,
		{ClassAsArrayObject, nullableBuilder}:      {{at: literalPart, text: nullableBuilder}},
		{ClassAsBinary, uuidBuilder}:               {{at: literalPart, text: uuidBuilder}},
		{ClassAsBinary, ulidBuilder}:               {{at: literalPart, text: ulidBuilder}},
		{ClassAsBinary, ofBuilder}:                 {{param: formatParam}},
		{ClassAsEncryptedCollection, ofBuilder}:    collection[ofBuilder],
		{ClassAsEncryptedCollection, usingBuilder}: collection[usingBuilder],
		{ClassAsCollection, ofBuilder}:             collection[ofBuilder],
		{ClassAsCollection, usingBuilder}:          collection[usingBuilder],
		{ClassAsCollection, nullableBuilder}:       collection[nullableBuilder],
	}
	lowered := make(map[casterBuilder]casterForm, len(builders))
	for b, parts := range builders {
		lowered[casterBuilder{strings.ToLower(b.class), strings.ToLower(b.method)}] = casterForm{b, parts}
	}
	return lowered
}()

func (r modelReader) casterCall(x ast.Expr) CasterCall {
	call, ok := ast.As[ast.StaticCall](x)
	if !ok {
		return CasterCall{}
	}
	form, ok := casterBuilders[casterBuilder{strings.ToLower(r.f.ClassName(call.Class())), strings.ToLower(r.f.Identifier(call.Name()))}]
	if !ok {
		return CasterCall{}
	}
	texts := make([]string, len(form.parts))
	for i, part := range form.parts {
		if texts[i], ok = r.casterPart(call.Args(), part); !ok {
			return CasterCall{}
		}
	}
	cast := form.builder.class + CastSeparator + strings.Join(texts, CastArgumentSeparator)
	return CasterCall{Class: form.builder.class, Method: form.builder.method, Cast: cast}
}

func (r modelReader) casterPart(args ast.ArgList, part casterPart) (string, bool) {
	if part.at == literalPart {
		return part.text, true
	}
	x, ok := args.Find(part.at, part.param, r.f.Src)
	if !ok {
		return token.TextNone, part.optional
	}
	v := r.in.Eval(x)
	if part.callable && v.Kind() == consteval.Array && v.Items().Len() == callableLen {
		return callableText(v.Items())
	}
	return v.StringCast()
}

func callableText(items consteval.Items) (string, bool) {
	class, isClass := items.At(0).Value.StringCast()
	method, isMethod := items.At(1).Value.StringCast()
	return class + callableSeparator + method, isClass && isMethod
}
