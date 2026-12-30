package analyzer

import (
	"fmt"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	msgConstructorReturns = "constructor of %s declares a return type"
	msgPrivateConsistent  = "constructor of %s is private, so child classes cannot keep it consistent"
	msgInvalidProperty    = "property %s::$%s %s"

	problemVirtualDefault    = "is virtual, so it cannot have a default value"
	problemInterfaceAbstract = "is abstract already, as part of an interface"
	problemAbstractFinal     = "cannot be both abstract and final"
	problemVirtualVisibility = "is virtual and only has one hook, so it cannot have a visibility of its own for writes"
	problemReadonlyDefault   = "is readonly, so it cannot have a default value"
)

func (a *Analyzer) breach(code Code, at ast.Span, format string, values ...any) {
	if a.quiet > 0 || !a.enabled.has(code) {
		return
	}
	a.report(Issue{Code: code, Span: at, name: fmt.Sprintf(format, values...)})
}

// breachIn is breach for what is wrong in a part of the place that is reported.
func (a *Analyzer) breachIn(code Code, at, focus ast.Span, format string, values ...any) {
	if a.quiet > 0 || !a.enabled.has(code) {
		return
	}
	a.report(Issue{Code: code, Span: at, focus: focus, name: fmt.Sprintf(format, values...)})
}

func (a *Analyzer) memberRules(in codex.Class, decl symbols.ClassDecl) {
	for _, member := range decl.Members.All() {
		switch member.Kind() {
		case ast.KindTraitUse:
			a.usedTraits(in, ast.Narrow[ast.TraitUse](member))
		case ast.KindMethod:
			if method := ast.Narrow[ast.Method](member); strings.EqualFold(method.Name().Span().Text(a.src.Text), token.TextConstructor) {
				a.constructorRules(in, method)
			}
		case ast.KindProperty:
			p := ast.Narrow[ast.Property](member)
			for _, item := range p.Items().All() {
				a.propertyRules(in, declaredProperty{name: ast.VariableName(a.src.Text, item.Var()), defaulted: !item.Default().IsNil(), hooks: p.Hooks(), span: p.Span()})
			}
		}
	}
}

func (a *Analyzer) constructorRules(in codex.Class, method ast.Method) {
	owner := in.Decl()
	at := ast.Span{Start: method.Span().Start, End: method.Name().Span().End}
	if !method.ReturnType().IsNil() {
		a.breach(InvalidConstructorDeclaration, at, msgConstructorReturns, in.Name())
	}
	if _, visibility, _ := symbols.Modifiers(method.Modifiers()); visibility == symbols.Private && owner.Doc()&codex.ConsistentConstructor != 0 && owner.Flags()&symbols.Final == 0 {
		a.breach(InvalidConstructorDeclaration, at, msgPrivateConsistent, in.Name())
	}
}

type declaredProperty struct {
	name      string
	defaulted bool
	hooks     ast.Nodes[ast.PropertyHook]
	span      ast.Span
}

func (a *Analyzer) propertyRules(in codex.Class, p declaredProperty) {
	look, ok := in.Property(p.name)
	if !ok || look.Member().File() != a.file || look.Member().Span() != p.span {
		return
	}
	m := look.Member()
	invalid := func(problem string) {
		a.breach(InvalidPropertyDeclaration, memberHead(m), msgInvalidProperty, in.Name(), p.name, problem)
	}
	interfaced := in.Decl().Kind() == symbols.Interface
	switch bodiless := finalWithoutBody(p.hooks); {
	case interfaced && m.Flags()&symbols.Abstract != 0:
		invalid(problemInterfaceAbstract)
	case (interfaced || m.Flags()&symbols.Abstract != 0) && bodiless:
		invalid(problemAbstractFinal)
	case in.Decl().Kind() == symbols.Class && p.hooks.Len() > 0 && p.defaulted && !(propertyShape{hooks: p.hooks}).backed(a.src.Text, p.name):
		invalid(problemVirtualDefault)
	case m.Flags()&symbols.ExplicitSet != 0 && m.SetVisibility() != m.Visibility() && look.Restrictions() != 0:
		invalid(problemVirtualVisibility)
	}
	immutable := in.Decl().Doc()&codex.Immutable != 0 || m.Doc()&codex.Readonly != 0
	if immutable && m.Flags()&symbols.Readonly == 0 && p.defaulted && m.Doc()&codex.AllowPrivateMutation == 0 {
		invalid(problemReadonlyDefault)
	}
}

func finalWithoutBody(hooks ast.Nodes[ast.PropertyHook]) bool {
	for _, h := range hooks.All() {
		if _, _, flags := symbols.Modifiers(h.Modifiers()); flags&symbols.Final != 0 && h.Body().IsNil() {
			return true
		}
	}
	return false
}
