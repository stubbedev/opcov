package index

import (
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"
)

const (
	EloquentAttribute     = `Illuminate\Database\Eloquent\Casts\Attribute`
	CastsMethod           = "casts"
	CastsProperty         = "casts"
	PrefixScope           = "scope"
	PrefixGet             = "get"
	PrefixSet             = "set"
	SuffixAttribute       = "Attribute"
	CastArguments         = ":"
	castArgumentSeparator = ","
	attributeMake         = "make"
	attributeGet          = "get"
	relatedParameter      = "related"
)

type Cast struct{ Key, Cast string }

type MethodCasts struct {
	Casts    []Cast
	Complete bool
}

type methodKey struct{ class, method string }

func methodKeyOf(class, method string) methodKey {
	return methodKey{class: strings.ToLower(class), method: strings.ToLower(method)}
}

type Relation struct {
	Model string
	Many  bool
}

type modelBodies struct {
	casts     map[string]MethodCasts
	getters   map[methodKey]string
	relations map[methodKey]Relation
	replaces  replacements
}

var (
	RelationsToOne  = []string{"hasOne", "belongsTo", "morphOne", "hasOneThrough"}
	RelationsToMany = []string{"hasMany", "belongsToMany", "morphMany", "morphToMany", "morphedByMany", "hasManyThrough"}
	modelBodyWords  = slices.Concat([]string{CastsMethod, CastsProperty, ShortName(EloquentAttribute)}, RelationsToOne, RelationsToMany, replacementWords)
)

func (h *Hierarchy) Related(declaring, method string) (Relation, bool) {
	relation, ok := h.bodies.relations[methodKeyOf(declaring, method)]
	return relation, ok
}

func (h *Hierarchy) MethodCasts(declaring string) (MethodCasts, bool) {
	casts, ok := h.bodies.casts[strings.ToLower(declaring)]
	return casts, ok
}

func (h *Hierarchy) AttributeGetter(declaring, method string) (string, bool) {
	class, ok := h.bodies.getters[methodKeyOf(declaring, method)]
	return class, ok
}

func newModelBodies() modelBodies {
	return modelBodies{casts: map[string]MethodCasts{}, getters: map[methodKey]string{}, relations: map[methodKey]Relation{}}
}

func mergedModelBodies(files []scanned) modelBodies {
	b := newModelBodies()
	for _, f := range files {
		if f.reach != everything {
			continue
		}
		read := f.source.bodies()
		maps.Copy(b.casts, read.casts)
		maps.Copy(b.getters, read.getters)
		maps.Copy(b.relations, read.relations)
		b.replaces.casts = b.replaces.casts || read.replaces.casts
		b.replaces.macros = append(b.replaces.macros, read.replaces.macros...)
	}
	return b
}

func declaresModelBodies(s *Source) bool {
	b := s.bodies()
	return len(b.casts)+len(b.getters)+len(b.relations) > 0 || b.replaces.any()
}

func readModelBodies(s *Source) modelBodies {
	if !slices.ContainsFunc(modelBodyWords, func(word string) bool { return strings.Contains(s.Src, word) }) {
		return modelBodies{}
	}
	b := newModelBodies()
	r := bodyReader{s: s, in: consteval.New(s.Src, s.Names(), consteval.Options{})}
	b.replaces.read(&r)
	declared := map[uint32]codex.ClassLike{}
	for class := range s.Scan.Classes() {
		declared[class.Span().Start] = class
	}
	ast.Walk(s.Tree().Program().Node(), func(n ast.Node) bool {
		class, ok := declared[n.Span().Start]
		if !ok {
			return true
		}
		ast.Children(n, func(member ast.Node) {
			method, ok := ast.As[ast.Method](member)
			if !ok || method.Body().IsNil() {
				return
			}
			name := method.Name().Span().Text(s.Src)
			returned := returns(method.Body().Node())
			if strings.EqualFold(name, CastsMethod) {
				b.casts[strings.ToLower(class.Name())] = r.casts(returned)
				return
			}
			if len(returned) != 1 {
				return
			}
			if relation, ok := r.relation(returned[0]); ok {
				b.relations[methodKeyOf(class.Name(), name)] = relation
				return
			}
			if getter, ok := r.getter(returned[0]); ok {
				b.getters[methodKeyOf(class.Name(), name)] = getter
			}
		})
		return true
	})
	return b
}

func returns(body ast.Node) []ast.Expr {
	var found []ast.Expr
	codex.WalkOwnCode(body, func(n ast.Node) bool {
		if n.Kind() == ast.KindClosure || n.Kind() == ast.KindArrowFunction {
			return false
		}
		if returned, ok := ast.As[ast.Return](n); ok && !returned.Value().IsNil() {
			found = append(found, returned.Value())
		}
		return true
	})
	return found
}

type bodyReader struct {
	s  *Source
	in consteval.Evaluator
}

func (r *bodyReader) casts(returned []ast.Expr) MethodCasts {
	found := MethodCasts{Complete: len(returned) == 1}
	for _, value := range returned {
		table, ok := ast.As[ast.Array](value)
		if !ok {
			found.Complete = false
			continue
		}
		for _, item := range table.Items().All() {
			if item.Unpack() || item.Key().IsNil() {
				found.Complete = false
				continue
			}
			key, ok := r.in.Eval(item.Key()).Text()
			if !ok {
				found.Complete = false
				continue
			}
			found.Casts = append(found.Casts, Cast{Key: strings.Clone(key), Cast: r.cast(item.Value())})
		}
	}
	return found
}

func (r *bodyReader) cast(value ast.Expr) string {
	call, ok := ast.As[ast.StaticCall](value)
	if !ok {
		return castText(r.in.Eval(value))
	}
	class, ok := r.class(call.Class())
	if !ok {
		return ""
	}
	parts := []string{class}
	for _, arg := range call.Args().Args().All() {
		text, isText := r.in.Eval(arg.Value()).Text()
		if arg.Unpack() || !isText {
			break
		}
		parts = append(parts, text)
	}
	return JoinCast(parts)
}

func castText(value consteval.Value) string {
	if text, ok := value.Text(); ok {
		return strings.Clone(text)
	}
	var parts []string
	for _, item := range value.Items().All() {
		text, ok := item.Value.Text()
		if !ok {
			return ""
		}
		parts = append(parts, text)
	}
	return JoinCast(parts)
}

func JoinCast(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return parts[0] + CastArguments + strings.Join(parts[1:], castArgumentSeparator)
}

func (r *bodyReader) class(e ast.Expr) (string, bool) {
	if fetch, ok := ast.As[ast.ConstFetch](e); ok {
		return r.named(fetch.Name())
	}
	name, ok := ast.As[ast.Name](e)
	if !ok {
		return "", false
	}
	return r.named(name)
}

func (r *bodyReader) named(name ast.Name) (string, bool) {
	resolved, ok := r.s.Names().Lookup(name.ID())
	return resolved.Name, ok
}

func (r *bodyReader) relation(returned ast.Expr) (Relation, bool) {
	call, ok := ast.As[ast.MethodCall](returned)
	if !ok {
		return Relation{}, false
	}
	if receiver, ok := ast.As[ast.Variable](call.Object()); !ok || receiver.Span().Text(r.s.Src) != variableSigil+token.TextThis {
		return r.relation(call.Object())
	}
	name := call.Name().Span().Text(r.s.Src)
	one := slices.ContainsFunc(RelationsToOne, func(method string) bool { return strings.EqualFold(method, name) })
	many := slices.ContainsFunc(RelationsToMany, func(method string) bool { return strings.EqualFold(method, name) })
	related, given := call.Args().Find(0, relatedParameter, r.s.Src)
	if !given || !one && !many {
		return Relation{}, false
	}
	model, ok := r.in.Eval(related).Text()
	return Relation{Model: strings.Clone(model), Many: many}, ok
}

func (r *bodyReader) getter(returned ast.Expr) (string, bool) {
	var class ast.Expr
	var args ast.ArgList
	switch returned.Kind() {
	case ast.KindStaticCall:
		call := ast.Narrow[ast.StaticCall](returned)
		name := call.Name().Span().Text(r.s.Src)
		if !strings.EqualFold(name, attributeMake) && !strings.EqualFold(name, attributeGet) {
			return "", false
		}
		class, args = call.Class(), call.Args()
	case ast.KindNew:
		created := ast.Narrow[ast.New](returned)
		if !created.Anonymous().IsNil() {
			return "", false
		}
		class, args = created.Class(), created.Args()
	default:
		return "", false
	}
	if named, ok := r.class(class); !ok || !strings.EqualFold(named, EloquentAttribute) {
		return "", false
	}
	callback, ok := args.Find(0, attributeGet, r.s.Src)
	if !ok {
		return "", false
	}
	switch callback.Kind() {
	case ast.KindArrowFunction:
		arrow := ast.Narrow[ast.ArrowFunction](callback)
		return r.returnedClass(arrow.ReturnType(), []ast.Expr{arrow.Body()})
	case ast.KindClosure:
		closure := ast.Narrow[ast.Closure](callback)
		return r.returnedClass(closure.ReturnType(), returns(closure.Body().Node()))
	}
	return "", false
}

func (r *bodyReader) returnedClass(declared ast.Type, returned []ast.Expr) (string, bool) {
	if nullable, ok := ast.As[ast.NullableType](declared); ok {
		declared = nullable.Inner()
	}
	if !declared.IsNil() {
		named, ok := ast.As[ast.NamedType](declared)
		if !ok {
			return "", false
		}
		return r.named(named.Name())
	}
	if len(returned) != 1 {
		return "", false
	}
	created, ok := ast.As[ast.New](returned[0])
	if !ok || !created.Anonymous().IsNil() {
		return "", false
	}
	return r.class(created.Class())
}
