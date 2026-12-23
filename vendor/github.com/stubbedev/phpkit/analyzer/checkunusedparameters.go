package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	msgUnusedOwnParameter     = "%s never uses its parameter $%s"
	msgUnusedOwnParameterFlow = "parameter $%[2]s of %[1]s only flows into values that are never used"
	msgUnusedClosureUse       = "%s never uses the $%s it captures"
	msgUnusedClosureUseFlow   = "%s only passes the $%s it captures into values that are never used"
)

var unusedInputCodes = codes(UnusedLocalParameter, UnusedLocalParameterFlow, UnusedConstructorParameter, UnusedConstructorParameterFlow, UnusedClosureUse, UnusedClosureUseFlow)

type unusedInput struct {
	unused, flow       Code
	msgUnused, msgFlow string
}

var (
	unusedLocalParameter       = unusedInput{UnusedLocalParameter, UnusedLocalParameterFlow, msgUnusedOwnParameter, msgUnusedOwnParameterFlow}
	unusedConstructorParameter = unusedInput{UnusedConstructorParameter, UnusedConstructorParameterFlow, msgUnusedOwnParameter, msgUnusedOwnParameterFlow}
	unusedClosureUse           = unusedInput{UnusedClosureUse, UnusedClosureUseFlow, msgUnusedClosureUse, msgUnusedClosureUseFlow}
)

func (a *Analyzer) checkedParameters(body ast.Block) (reported unusedInput, checked bool) {
	m := a.fn.member
	if a.fn.closure || m == (codex.Member{}) || a.fn.head.params.Len() == 0 {
		return unusedInput{}, false
	}
	switch {
	case a.fn.inClass && constructor(m):
		return unusedConstructorParameter, !a.dictatedConstructor(a.fn.class)
	case a.fn.inClass && (m.Visibility() != symbols.Private || strings.HasPrefix(m.Name(), token.TextMagicPrefix)):
		return unusedInput{}, false
	}
	return unusedLocalParameter, body.Stmts().Len() > 0
}

func (a *Analyzer) dictatedConstructor(k codex.Class) bool {
	if _, attribute := a.attributeFlags(k); attribute {
		return true
	}
	for ancestor := range k.Ancestors() {
		if ancestor.Kind() != symbols.Interface {
			continue
		}
		if _, declared := ancestor.DeclaredMethod(token.TextConstructor); declared {
			return true
		}
	}
	return false
}

func (a *Analyzer) unusedInputs(body ast.Block, w *writeFlow) {
	if !a.reports(unusedInputCodes) {
		return
	}
	for _, use := range a.fn.head.uses.All() {
		a.unusedInput(w, use.Var(), a.fn.head.closure, unusedClosureUse)
	}
	reported, checked := a.checkedParameters(body)
	if !checked || w.argumentsRead {
		return
	}
	for _, p := range a.fn.head.params.All() {
		name := ast.VariableName(a.src.Text, p.Var())
		if p.Modifiers().Len() > 0 || strings.HasPrefix(name, ignoredPrefix) || namedInContract(a.fn.member, name) {
			continue
		}
		a.unusedInput(w, p.Var(), memberHead(a.fn.member), reported)
	}
}

func (a *Analyzer) unusedInput(w *writeFlow, v ast.Variable, head ast.Span, reported unusedInput) {
	if a.features&FeatureReportUnusedParameters != 0 {
		head = v.Span()
	}
	name := ast.VariableName(a.src.Text, v)
	switch w.valueUse(name, v.ID()) {
	case valueUnused:
		a.breach(reported.unused, head, reported.msgUnused, a.fn.subject, name)
	case valueFeedsUnused:
		a.breach(reported.flow, head, reported.msgFlow, a.fn.subject, name)
	}
}

func namedInContract(m codex.Member, parameter string) bool {
	for assertion := range m.Assertions() {
		if assertion.Target() == parameter {
			return true
		}
	}
	if switchesOn(m.Type(), parameter) {
		return true
	}
	for p := range m.Params() {
		if switchesOn(p.Type(), parameter) {
			return true
		}
	}
	return false
}

func switchesOn(t types.Type, parameter string) bool {
	found := false
	t.Walk(func(atom types.Type) bool {
		found = found || isConditional(atom) && atom.Subject().Kind() == types.KindParamRef && atom.Subject().Name() == parameter
		return !found
	})
	return found
}
