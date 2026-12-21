package consumers

import (
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	laravelValidationRule     = `Illuminate\Contracts\Validation\ValidationRule`
	laravelInvokableRule      = `Illuminate\Contracts\Validation\InvokableRule`
	laravelRule               = `Illuminate\Contracts\Validation\Rule`
	laravelDataAwareRule      = `Illuminate\Contracts\Validation\DataAwareRule`
	laravelValidatorAwareRule = `Illuminate\Contracts\Validation\ValidatorAwareRule`
)

var ruleHooks = []hooked{
	{requires: []string{laravelValidationRule}, members: []string{"validate"}},
	{requires: []string{laravelInvokableRule}, members: []string{token.TextInvoke}},
	{requires: []string{laravelRule}, members: []string{"passes", "message"}},
	{requires: []string{laravelDataAwareRule}, members: []string{"setData"}},
	{requires: []string{laravelValidatorAwareRule}, members: []string{"setValidator"}},
}

func (f *framework) ruleCreations(class, method string) []trigger {
	if !f.hooked(ruleHooks, class, method) {
		return nil
	}
	return []trigger{{occasions: []occasion{runs{class: class, method: method}}, resolution: target.Typed}}
}
