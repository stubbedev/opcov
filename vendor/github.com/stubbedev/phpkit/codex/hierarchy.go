package codex

import (
	"iter"
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

var filters = [...]types.ClassFilter{
	symbols.Class: types.ClassOnly, symbols.Interface: types.InterfaceOnly, symbols.Trait: types.TraitOnly, symbols.Enum: types.EnumOnly,
}

// Extends tells whether a class is, extends, implements or is an alias of ancestor.
func (c *Codebase) Extends(class, ancestor string) bool {
	k, ok := c.Class(class)
	return ok && k.Extends(ancestor)
}

func (c *Codebase) Ancestors(class string) iter.Seq[string] {
	return func(yield func(string) bool) {
		k, ok := c.Class(class)
		if !ok {
			return
		}
		if original, aliased := c.Aliased(class); aliased && !yield(original) {
			return
		}
		for ancestor := range k.Ancestors() {
			if !yield(ancestor.Name()) {
				return
			}
		}
	}
}

func (c *Codebase) Filter(class string) types.ClassFilter {
	k, ok := c.Class(class)
	if !ok {
		return types.AnyClass
	}
	return filters[k.Decl().Kind()]
}

func (c *Codebase) Final(class string) bool {
	k, ok := c.Class(class)
	return ok && (k.Decl().Flags()&symbols.Final != 0 || k.Decl().Kind() == symbols.Enum)
}

func (c *Codebase) Invokable(class string) bool {
	k, ok := c.Class(class)
	if !ok {
		return false
	}
	_, ok = k.Method(token.TextInvoke)
	return ok
}

// NamesClass tells whether PHP finds a class by the text. A class that is loaded is found in
// any case, but a class loader looks for the file or the alias by the name as it is written:
// in another case than declared it is only certain of what is loaded before all else.
func (c *Codebase) NamesClass(text string) types.Truth {
	text = lexer.TrimLeadingSeparator(text)
	k, ok := c.Class(text)
	switch {
	case !ok:
		return types.AlwaysFalsy
	case k.Name() == text, c.d.builtin(k.Decl().File()), c.d.index.FindsClass(text):
		return types.AlwaysTruthy
	}
	return types.MaybeTruthy
}

func (c *Codebase) NamesCallable(name string) types.Truth {
	if name == token.TextNone {
		return types.AlwaysFalsy
	}
	if _, ok := c.Function(name); ok {
		return types.AlwaysTruthy
	}
	if _, ok := c.Construct(name); ok {
		return types.AlwaysTruthy
	}
	class, method, ok := strings.Cut(name, token.TextDoubleColon)
	if !ok || !classPattern(class) || !lexer.IsLabel(method) {
		return types.AlwaysFalsy
	}
	k, ok := c.Class(class)
	if !ok {
		return types.MaybeTruthy
	}
	look, ok := k.Method(method)
	switch {
	case ok && look.Member().Flags()&symbols.Static != 0:
		return types.AlwaysTruthy
	case ok, k.Decl().Flags()&symbols.Final != 0:
		return types.AlwaysFalsy
	}
	return types.MaybeTruthy
}

// Construct gives the token of what is written like a function but is part of the language: exit,
// die and clone.
func (c *Codebase) Construct(name string) (token.Kind, bool) {
	name = lexer.TrimLeadingSeparator(name)
	switch {
	case strings.EqualFold(name, token.TextClone):
		return token.Clone, c.Version() >= token.PHP85
	case strings.EqualFold(name, token.TextExit), strings.EqualFold(name, token.TextDie):
		return token.Exit, true
	}
	return token.Invalid, false
}

func classPattern(name string) bool {
	if name == token.TextNone || token.IsDigit(name[0]) {
		return false
	}
	for i := range len(name) {
		if c := name[i]; c != token.CharBackslash && !lexer.IsLabelChar(c) {
			return false
		}
	}
	return true
}

// Invoked gives the signature of the __invoke() of an object.
func (c *Codebase) Invoked(dst *types.Arena, named types.Type) (types.Type, bool) {
	k, ok := c.Class(named.Class())
	if !ok {
		return types.Type{}, false
	}
	look, ok := k.Method(token.TextInvoke)
	if !ok {
		return types.Type{}, false
	}
	bind := k.Binding(dst, named)
	m := look.Member()
	params := make([]types.Type, m.NumParams())
	for i := range params {
		flags := m.Param(i).Flags()
		params[i] = dst.Param(types.ParamSpec{
			Type: orMixed(dst, dst.Map(look.ParamType(dst, i), bind)), Name: m.Param(i).Name(),
			ByRef: flags&symbols.ByRef != 0, Variadic: flags&symbols.Variadic != 0, Optional: flags&symbols.Optional != 0,
		})
	}
	return dst.Callable(types.CallableSpec{Signature: true, Params: params, Return: orMixed(dst, dst.Map(look.Type(dst), bind))}), true
}

func orMixed(dst *types.Arena, t types.Type) types.Type {
	if t.IsNil() {
		return dst.Mixed(types.MixedAny)
	}
	return t
}

func (c *Codebase) Variance(class string, i int) types.Variance {
	k, ok := c.Class(class)
	if !ok {
		return types.Invariant
	}
	if decl := k.Decl(); i < decl.NumTemplates() {
		return decl.Template(i).Variance()
	}
	return types.Invariant
}

// Lift gives an object as one of a class above it, with the templates of that.
func (c *Codebase) Lift(dst *types.Arena, named types.Type, ancestor string) (types.Type, bool) {
	k, ok := c.Class(named.Class())
	if !ok {
		return types.Type{}, false
	}
	if strings.EqualFold(k.Name(), ancestor) {
		return named, true
	}
	args, ok := k.ArgsOf(ancestor)
	if !ok {
		original, aliased := c.Aliased(ancestor)
		return named, aliased && strings.EqualFold(k.Name(), original)
	}
	lifted := make([]types.Type, len(args))
	for i, arg := range args {
		lifted[i] = dst.Map(arg, func(atom types.Type) (types.Type, bool) { return k.Bind(dst, named, atom) })
	}
	return dst.Named(ancestor, types.Exact, lifted...), true
}

func (c *Codebase) contains(container, input types.Type) bool {
	check := c.checkers.Get().(*types.Checker)
	defer c.checkers.Put(check)
	return check.Contains(container, input)
}

func (c *Codebase) Property(dst *types.Arena, class, name string) (types.Type, bool) {
	k, ok := c.Class(class)
	if !ok {
		return types.Type{}, false
	}
	p, ok := k.Property(name)
	if !ok || p.Visibility() != symbols.Public || p.Member().Flags()&symbols.Static != 0 {
		return types.Type{}, false
	}
	if t := p.Type(dst); !t.IsNil() {
		return t, true
	}
	return dst.Mixed(types.MixedAny), true
}
